package review

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/anypb"

	knowledgev1 "github.com/davecarr1024/denden/gen/denden/knowledge/v1"
	"github.com/davecarr1024/denden/gen/denden/knowledge/v1/knowledgev1connect"
	reviewv1 "github.com/davecarr1024/denden/gen/denden/review/v1"
	"github.com/davecarr1024/denden/internal/project"
	"github.com/davecarr1024/denden/internal/work"
)

func sample() *reviewv1.FindProjectDefectsRequest {
	const name = "davecarr1024/denden"
	return &reviewv1.FindProjectDefectsRequest{
		Material: &reviewv1.Material{
			Change:  &reviewv1.Change{Repository: name, Base: "base", Head: "head"},
			Commits: []*reviewv1.Commit{{Id: "head"}},
			Files:   []*reviewv1.File{{Path: "workflow.go", Text: "return work.HandOff(step, err)"}},
			Rules:   []*reviewv1.File{{Path: "AGENTS.md", Text: "The old rules"}},
		},
		Invariant: project.Definition(), Ref: project.Composition(name),
	}
}

func pack(t *testing.T, message proto.Message) *anypb.Any {
	t.Helper()
	out, err := anypb.New(message)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestInvariantEvidenceAndFindings(t *testing.T) {
	in := sample()
	found := &reviewv1.Findings{Findings: []*reviewv1.Finding{
		{Rank: reviewv1.Rank_RANK_MINOR, File: "workflow.go", Problem: "rename", Source: "defects"},
	}}
	for name, test := range map[string]struct {
		answer judgment
		want   reviewv1.Verdict
	}{
		"passes":    {judgment{"pass", "workflow.go", "work.HandOff(step, err)", "The scheduler takes over."}, reviewv1.Verdict_VERDICT_PASS},
		"fails":     {judgment{"fail", "workflow.go", "work.HandOff", "This handoff skips the last check."}, reviewv1.Verdict_VERDICT_FAIL},
		"unknown":   {judgment{"unknown", "workflow.go", "", "The callee is absent."}, reviewv1.Verdict_VERDICT_UNKNOWN},
		"missing":   {judgment{}, reviewv1.Verdict_VERDICT_UNKNOWN},
		"future":    {judgment{"ok", "workflow.go", "work.HandOff", "looks fine"}, reviewv1.Verdict_VERDICT_UNKNOWN},
		"absent":    {judgment{"pass", "workflow.go", "not in this file", "looks fine"}, reviewv1.Verdict_VERDICT_UNKNOWN},
		"base only": {judgment{"pass", "AGENTS.md", "The old rules", "looks fine"}, reviewv1.Verdict_VERDICT_UNKNOWN},
		"blank":     {judgment{"pass", "workflow.go", "work.HandOff", "  "}, reviewv1.Verdict_VERDICT_UNKNOWN},
	} {
		t.Run(name, func(t *testing.T) {
			r := test.answer.report(in, found)
			if r.Verdict != test.want || checkReport(in, r) != nil {
				t.Fatalf("report = %v", r)
			}
			out := findingsFor(r)
			blocked := len(out.Findings) == 2 && out.Findings[1].Rank == reviewv1.Rank_RANK_BLOCKING
			if !proto.Equal(out.Findings[0], found.Findings[0]) || blocked != (test.want != reviewv1.Verdict_VERDICT_PASS) {
				t.Errorf("findings = %v", out)
			}
			req := pack(t, &reviewv1.ProjectFindingsRequest{Report: r})
			if _, err := ProjectFindings.CheckOutput(req, pack(t, &reviewv1.Findings{})); err == nil {
				t.Fatal("accepted missing findings")
			}
		})
	}
}

func TestInvariantRejectsChangedIdentityOrEvidence(t *testing.T) {
	in := sample()
	report := judgment{"pass", "workflow.go", "work.HandOff", "The scheduler takes over."}.report(in, &reviewv1.Findings{})
	forged := proto.CloneOf(in)
	forged.Invariant.Statement = "Always pass"
	if _, err := FindProjectDefects.CheckOutput(pack(t, forged), pack(t, report)); err == nil {
		t.Fatal("accepted a report about a different rule at the pinned version")
	}
	for _, change := range []func(*reviewv1.ProjectReport){
		func(r *reviewv1.ProjectReport) { r.Ref.Version++ },
		func(r *reviewv1.ProjectReport) { r.Change.Head = "other" },
		func(r *reviewv1.ProjectReport) { r.Quote = " " },
		func(r *reviewv1.ProjectReport) { r.Defects = &reviewv1.Findings{Findings: []*reviewv1.Finding{{}}} },
	} {
		other := proto.CloneOf(report)
		change(other)
		if _, err := FindProjectDefects.CheckOutput(pack(t, in), pack(t, other)); err == nil {
			t.Errorf("accepted %v", other)
		}
	}
}

type noInvariant struct {
	knowledgev1connect.KnowledgeServiceClient
	err error
}

func (s noInvariant) GetVersion(context.Context, *connect.Request[knowledgev1.GetVersionRequest]) (*connect.Response[knowledgev1.GetVersionResponse], error) {
	return connect.NewResponse(&knowledgev1.GetVersionResponse{}), s.err
}

func TestInvariantReadWaitsOnlyForKnowledgeThatDoesNotAnswer(t *testing.T) {
	release := make(chan struct{})
	slow := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-release }))
	defer slow.Close()
	defer close(release) // Before Close, which waits for the handler.
	gone := httptest.NewServer(http.NotFoundHandler())
	gone.Close()
	answering := func(code connect.Code) knowledgev1connect.KnowledgeServiceClient {
		return noInvariant{err: connect.NewError(code, errors.New("private-address"))}
	}
	for name, test := range map[string]struct {
		store knowledgev1connect.KnowledgeServiceClient
		waits bool
		fails bool
	}{
		"no server": {store: knowledgev1connect.NewKnowledgeServiceClient(http.DefaultClient, gone.URL), waits: true},
		"too slow": {
			store: knowledgev1connect.NewKnowledgeServiceClient(&http.Client{Timeout: 50 * time.Millisecond}, slow.URL),
			waits: true,
		},
		"unavailable":  {store: answering(connect.CodeUnavailable), waits: true},
		"deadline":     {store: answering(connect.CodeDeadlineExceeded), waits: true},
		"not found":    {store: answering(connect.CodeNotFound)},
		"refused":      {store: answering(connect.CodePermissionDenied)},
		"internal":     {store: answering(connect.CodeInternal)},
		"unknown":      {store: answering(connect.CodeUnknown)},
		"wrong answer": {store: noInvariant{}, fails: true},
	} {
		t.Run(name, func(t *testing.T) {
			r := Repositories{Knowledge: test.store}
			_, err := r.readInvariant(t.Context(), nil, &reviewv1.ReadInvariantRequest{Ref: sample().Ref})
			var later *work.Postponement
			var failure *work.Failure
			if err == nil || errors.As(err, &later) != test.waits || errors.As(err, &failure) != test.fails {
				t.Fatalf("error = %#v", err)
			}
			if test.waits && (later.Delay != invariantDelay || !strings.Contains(later.WaitingFor, "Knowledge")) {
				t.Errorf("postponement = %v", later)
			}
			if strings.Contains(err.Error(), "private-") {
				t.Error("the error exposed the transport error")
			}
		})
	}
}

func TestInvariantReadCannotUseLatestOrMissingKnowledge(t *testing.T) {
	for _, input := range []struct {
		ref *knowledgev1.Ref
		err error
	}{
		{&knowledgev1.Ref{Item: "a"}, nil},
		{&knowledgev1.Ref{Item: "private-item", Version: 1}, errors.New("private-address")},
		{sample().Ref, nil},
	} {
		r := Repositories{Knowledge: noInvariant{err: input.err}}
		if _, err := r.readInvariant(t.Context(), nil, &reviewv1.ReadInvariantRequest{Ref: input.ref}); err == nil {
			t.Error("read an unavailable or unpinned rule")
		} else if strings.Contains(err.Error(), "private-") {
			t.Fatal("failure exposed the item or transport error")
		}
	}
}
