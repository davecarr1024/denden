package review

import (
	"errors"
	"strings"
	"testing"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/anypb"

	knowledgev1 "github.com/davecarr1024/denden/gen/denden/knowledge/v1"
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

func TestARuleOnTrialHoldsNothingUp(t *testing.T) {
	t.Parallel()
	trials := project.Trials("davecarr1024/denden")
	if len(trials) == 0 {
		t.Skip("no rule is on trial")
	}
	in := sample()
	asked := question(defects, in.Material, in.Invariant)
	trusted := asked[strings.LastIndex(asked, "\n--- end of material "):]
	for _, one := range trials {
		if !strings.Contains(trusted, one.Mark+" "+one.Statement+" "+one.Test) {
			t.Errorf("the question does not ask about %s", one.Mark)
		}
	}
	if other := question(opinion, in.Material, nil); strings.Contains(other, trials[0].Mark) {
		t.Error("a review without the project's rules tries one out")
	}
	if trialQuestion(nil) != "" {
		t.Error("it asks about rules on trial where there are none")
	}

	blocking := reviewv1.Rank_RANK_BLOCKING
	found := &reviewv1.Findings{Findings: []*reviewv1.Finding{
		{Rank: blocking, Problem: trials[0].Mark + " An outage ends the work."},
		{Rank: blocking, Problem: "An outage loses the answer."},
	}}
	onTrial(found)
	if found.Findings[0].Rank != reviewv1.Rank_RANK_MINOR || found.Findings[1].Rank != blocking {
		t.Errorf("findings = %v, want only the first made minor", found)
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

// During an upgrade an older program may be handed a version that only the newer one knows.
func TestAReviewNeverGoesOnWithoutItsInvariant(t *testing.T) {
	ref := sample().Ref
	if _, err := readInvariant(t.Context(), nil, &reviewv1.ReadInvariantRequest{Ref: ref}); err != nil {
		t.Fatal(err)
	}
	for name, test := range map[string]struct {
		ref   *knowledgev1.Ref
		waits bool
	}{
		"a later version": {&knowledgev1.Ref{Item: ref.Item, Version: ref.Version + 1}, true},
		"no version":      {&knowledgev1.Ref{Item: ref.Item}, false},
		"another rule":    {&knowledgev1.Ref{Item: "private-item", Version: ref.Version}, false},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := readInvariant(t.Context(), nil, &reviewv1.ReadInvariantRequest{Ref: test.ref})
			var later *work.Postponement
			var failure *work.Failure
			if errors.As(err, &later) != test.waits || errors.As(err, &failure) == test.waits {
				t.Fatalf("error = %#v", err)
			}
			if test.waits && later.Delay != upgradeDelay {
				t.Errorf("it waits for %v", later.Delay)
			}
			if strings.Contains(err.Error(), "private-") {
				t.Error("the error exposed the item")
			}
		})
	}
}
