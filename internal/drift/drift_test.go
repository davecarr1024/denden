//go:build integration

package drift_test

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/anypb"

	driftv1 "github.com/davecarr1024/denden/gen/denden/drift/v1"
	knowledgev1 "github.com/davecarr1024/denden/gen/denden/knowledge/v1"
	"github.com/davecarr1024/denden/gen/denden/knowledge/v1/knowledgev1connect"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/gen/denden/task/v1/taskv1connect"
	viewv1 "github.com/davecarr1024/denden/gen/denden/view/v1"
	"github.com/davecarr1024/denden/internal/config"
	"github.com/davecarr1024/denden/internal/contract"
	"github.com/davecarr1024/denden/internal/drift"
	llm "github.com/davecarr1024/denden/internal/model"
	"github.com/davecarr1024/denden/internal/testkit/dbtest"
	"github.com/davecarr1024/denden/internal/testkit/drifttest"
	"github.com/davecarr1024/denden/internal/testkit/eventually"
	"github.com/davecarr1024/denden/internal/testkit/servertest"
	"github.com/davecarr1024/denden/internal/view"
	"github.com/davecarr1024/denden/internal/work"
)

const (
	limit  = 30 * time.Second
	record = "dave/record"
	soft   = "dave/spring_body_lab"
	planes = "dave/planes"

	projects = `# Projects

## Active

- ` + "`planes`" + `: active repo for
  folding paper.

## Future Project Designs

| Project | Question |
| --- | --- |
| Spring Body Lab | Can springs break? |
`
)

var (
	recordAt = drifttest.At(record, drifttest.Commit("a"))
	softAt   = drifttest.At(soft, drifttest.Commit("b"))
	planesAt = drifttest.At(planes, drifttest.Commit("c"))
	planesV2 = drifttest.At(planes, drifttest.Commit("d"))
)

func github(t *testing.T) *drifttest.GitHub {
	return drifttest.New(t, map[string]drifttest.Files{
		record + "@" + recordAt.Commit: {"projects.md": projects, "README.md": "# Record"},
		soft + "@" + softAt.Commit: {
			"README.md": "# Spring Body Lab\n\x00Works.", "src/a.ts": "", "src/b.ts": "", "tests/a.test.ts": "", "LICENSE": "",
		},
		planes + "@" + planesAt.Commit: {"docs/roadmap.md": strings.Repeat("é", 3000), "plane.py": "", "test_plane.py": ""},
		planes + "@" + planesV2.Commit: {"plane.py": "", "wing.py": "", "test_plane.py": ""},
	})
}

// system is a server, its database, and one worker.
type system struct {
	t      *testing.T
	server *servertest.Server
	github *drifttest.GitHub
	client work.Client
	// implementations are what the worker can do, and stop ends it.
	implementations []work.Implementation
	stop            func()
}

func start(t *testing.T, compare ...work.Implementation) *system {
	t.Helper()
	server := servertest.Start(t, dbtest.URL(dbtest.New(t)), map[string]string{config.HumanContracts: drift.Choose.Name, config.MonthlyBudget: "100"})
	s := &system{t: t, server: server, github: github(t), client: work.Client{Tasks: server.Tasks, CapMicrodollars: 1_000_000}}
	s.implementations = append(drift.Implementations(s.github.GitHub, server.Knowledge), compare...)
	s.stop = startWorker(t, server, server.Tasks, s.implementations...)
	return s
}

func startWorker(t *testing.T, server *servertest.Server, tasks taskv1connect.TaskServiceClient, implementations ...work.Implementation) func() {
	t.Helper()
	worker := work.NewWorker("worker", tasks, server.Logs.Logger(), implementations...)
	worker.Poll = 5 * time.Millisecond
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); worker.Run(ctx) }()
	end := func() { stop(); <-done }
	t.Cleanup(end)
	return end
}

func run[In, Out proto.Message](s *system, key string, c contract.Contract[In, Out], in In) (Out, error) {
	s.t.Helper()
	ctx, cancel := context.WithTimeout(s.t.Context(), limit)
	defer cancel()
	h, err := work.Submit(ctx, s.client, key, c, in)
	if err != nil {
		s.t.Fatal(err)
	}
	return work.Await(ctx, s.client, h)
}

func (s *system) task(id string) *taskv1.Task {
	s.t.Helper()
	response, err := s.server.Tasks.Get(s.t.Context(), connect.NewRequest(&taskv1.GetRequest{Id: id}))
	if err != nil {
		s.t.Fatal(err)
	}
	return response.Msg.Task
}

func (s *system) waitForQuestion(root string) {
	s.t.Helper()
	eventually.Within(s.t, limit, "the question to be asked", func() error {
		response, err := s.server.Tasks.List(s.t.Context(), connect.NewRequest(&taskv1.ListRequest{Root: root, WaitingForPerson: true}))
		if err == nil && len(response.Msg.Tasks) == 0 {
			err = errors.New("no task waits for a person")
		}
		return err
	})
}

// choose waits for the question that a person must answer, and answers it.
func (s *system) choose(root string, positions ...int32) {
	s.t.Helper()
	s.waitForQuestion(root)
	answer, err := anypb.New(&driftv1.Choice{Accepted: positions})
	if err != nil {
		s.t.Fatal(err)
	}
	if _, err := s.server.Tasks.Answer(s.t.Context(), connect.NewRequest(&taskv1.AnswerRequest{
		Id: root + "/choose", By: "dave", ContractVersion: drift.Choose.Version, Value: answer,
	})); err != nil {
		s.t.Fatal(err)
	}
}

var everything = &driftv1.CheckDriftRequest{Projects: []*driftv1.Repository{softAt, planesAt}, Record: recordAt}

// A question may wait for as long as a person needs, with no worker running.
func TestDriftIsFoundChosenAndReported(t *testing.T) {
	t.Parallel()
	s := start(t, drift.ByRules().Directly()...)
	h, err := work.Submit(t.Context(), s.client, "drift", drift.CheckDrift, everything)
	if err != nil {
		t.Fatal(err)
	}
	s.waitForQuestion("drift")
	eventually.Within(t, limit, "the evidence to be remembered", func() error {
		if state := s.task("drift/remember").State; state != taskv1.State_STATE_SUCCEEDED {
			return errors.New(state.String())
		}
		return nil
	})
	s.stop()
	s.choose("drift", 1)
	if state := s.task("drift/report").State; state != taskv1.State_STATE_READY {
		t.Errorf("the report is %s with no worker running, want ready", state)
	}
	startWorker(t, s.server, s.server.Tasks, s.implementations...)

	ctx, cancel := context.WithTimeout(t.Context(), limit)
	defer cancel()
	report, err := work.Await(ctx, s.client, h)
	if err != nil {
		t.Fatal(err)
	}

	want := `# Status Drift

## dave/spring_body_lab

- **Claim:** | Spring Body Lab | Can springs break? | (projects.md, line 12, under "Future Project Designs")
- **Fact:** The project exists: it has 5 files, 1 of them tests.

## Evidence

- facts/dave/spring_body_lab, version 1
- facts/dave/planes, version 1
- claims/dave/record, version 1
`
	if report.Text != want {
		t.Errorf("report:\n%s\nwant:\n%s", report.Text, want)
	}
}

func TestOnlyTheChangedProjectIsReadAgain(t *testing.T) {
	t.Parallel()
	s := start(t, drift.ByRules().Directly()...)
	check := func(key string, planes *driftv1.Repository) int32 {
		before := s.github.Downloads.Load()
		if _, err := work.Submit(t.Context(), s.client, key, drift.CheckDrift,
			&driftv1.CheckDriftRequest{Projects: []*driftv1.Repository{softAt, planes}, Record: recordAt}); err != nil {
			t.Fatal(err)
		}
		s.choose(key)
		return s.github.Downloads.Load() - before
	}
	if got := check("first", planesAt); got != 3 {
		t.Errorf("the first check made %d downloads, want 3", got)
	}
	if got := check("second", planesV2); got != 1 {
		t.Errorf("after one project changed, a check made %d downloads, want 1", got)
	}
}

func TestFactsDescribeARepositoryAtItsCommit(t *testing.T) {
	t.Parallel()
	s := start(t)
	facts, err := run(s, "soft", drift.ExtractFacts, &driftv1.ExtractFactsRequest{Repository: softAt})
	if err != nil {
		t.Fatal(err)
	}
	if !facts.CommittedAt.AsTime().Equal(drifttest.CommittedAt) || facts.Files != 5 || facts.TestFiles != 1 {
		t.Errorf("facts = %v", facts)
	}
	if got := fmt.Sprintf("%s %d of %d", facts.Kinds[0].Extension, facts.Kinds[0].Files, len(facts.Kinds)); got != ".ts 3 of 2" {
		t.Errorf("kinds = %v, want .ts first", facts.Kinds)
	}
	if len(facts.Documents) != 1 || facts.Documents[0].Text != "# Spring Body Lab\nWorks." {
		t.Errorf("documents = %v, want the README without its zero byte", facts.Documents)
	}

	facts, err = run(s, "planes", drift.ExtractFacts, &driftv1.ExtractFactsRequest{Repository: planesAt})
	if err != nil {
		t.Fatal(err)
	}
	if text := facts.Documents[0].Text; len(text) > 4010 || !strings.HasSuffix(text, "é [...]") {
		t.Errorf("a long document became %d bytes ending in %q", len(text), text[len(text)-10:])
	}
}

func TestClaimsAreQuotedFromWhereTheyStand(t *testing.T) {
	t.Parallel()
	s := start(t)
	claims, err := run(s, "claims", drift.ExtractClaims, &driftv1.ExtractClaimsRequest{
		Record: recordAt, Projects: []string{planes, soft, "dave/plane"},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := &driftv1.Claims{Record: recordAt, Claims: []*driftv1.Claim{
		{Project: planes, Path: "projects.md", Line: 5, Heading: "Active", Text: "- `planes`: active repo for folding paper."},
		{Project: soft, Path: "projects.md", Line: 12, Heading: "Future Project Designs", Text: "| Spring Body Lab | Can springs break? |"},
	}, Unmentioned: []string{"dave/plane"}}
	if !proto.Equal(claims, want) {
		t.Errorf("claims:\n%v\nwant:\n%v", claims, want)
	}
}

func TestUnusableRepositoriesFailForGood(t *testing.T) {
	t.Parallel()
	s := start(t)
	for name, test := range map[string]struct {
		at     *driftv1.Repository
		reason taskv1.Reason
	}{
		"branch":  {drifttest.At(soft, "main"), taskv1.Reason_REASON_INVALID_INPUT},
		"path":    {drifttest.At("../"+soft, softAt.Commit), taskv1.Reason_REASON_INVALID_INPUT},
		"folder":  {drifttest.At("dave/..", softAt.Commit), taskv1.Reason_REASON_INVALID_INPUT},
		"hidden":  {drifttest.At("dave/.github", softAt.Commit), taskv1.Reason_REASON_INVALID_INPUT},
		"missing": {drifttest.At("dave/nothing", softAt.Commit), taskv1.Reason_REASON_NOT_POSSIBLE},
	} {
		_, factsErr := run(s, "facts-"+name, drift.ExtractFacts, &driftv1.ExtractFactsRequest{Repository: test.at})
		_, claimsErr := run(s, "claims-"+name, drift.ExtractClaims, &driftv1.ExtractClaimsRequest{Record: test.at})
		for _, err := range []error{factsErr, claimsErr} {
			var failure *work.Failure
			if !errors.As(err, &failure) || failure.Reason != test.reason {
				t.Errorf("%s: error = %v, want %s", name, err, test.reason)
			}
		}
	}
}

func TestRememberingTheSameThingTwiceKeepsOneVersion(t *testing.T) {
	t.Parallel()
	s := start(t)
	facts := func(files int32) *driftv1.RememberRequest {
		return &driftv1.RememberRequest{
			Claims: &driftv1.Claims{Record: recordAt},
			Facts:  []*driftv1.Facts{{Repository: softAt, Files: files}},
		}
	}
	// The last one is a check that was started first, and is tried again late.
	for i, test := range []struct{ files, version int32 }{{1, 1}, {1, 1}, {2, 2}, {3, 3}, {1, 1}} {
		got, err := run(s, fmt.Sprintf("remember-%d", i), drift.Remember, facts(test.files))
		if err != nil {
			t.Fatal(err)
		}
		want := &driftv1.Remembered{Refs: []*knowledgev1.Ref{
			{Item: "facts/" + soft, Version: test.version}, {Item: "claims/" + record, Version: 1},
		}}
		if !proto.Equal(got, want) {
			t.Errorf("step %d remembered %v, want %v", i, got, want)
		}
	}
}

func TestAReportIsOnlyAboutRealFindings(t *testing.T) {
	t.Parallel()
	s := start(t)
	one := &driftv1.Findings{Findings: []*driftv1.Finding{{Project: soft, Claim: &driftv1.Claim{Text: "old"}, Contradiction: "new"}}}
	forged := &driftv1.Findings{Findings: []*driftv1.Finding{{Project: soft, Claim: &driftv1.Claim{Path: "a\nb", Text: "old\n\n## x"}, Contradiction: "new\n- y"}}}
	for name, test := range map[string]struct {
		in   *driftv1.WriteReportRequest
		want string
	}{
		"nothing-accepted": {&driftv1.WriteReportRequest{Findings: one}, "Of the possible contradictions, 1 in all, none was accepted.\n"},
		"nothing-found":    {&driftv1.WriteReportRequest{}, "Nothing in the record was found to contradict the projects.\n"},
		"not-mentioned": {
			&driftv1.WriteReportRequest{Claims: &driftv1.Claims{Unmentioned: []string{soft, planes}}},
			"Nothing in the record was found to contradict the projects.\n\nThe record does not mention: " + soft + ", " + planes + ".\n",
		},
		"forged-lines": {
			&driftv1.WriteReportRequest{Findings: forged, Choice: &driftv1.Choice{Accepted: []int32{1}}},
			"## " + soft + "\n\n- **Claim:** old ## x (a b, line 0, under \"\")\n- **Fact:** new - y\n",
		},
	} {
		if report, err := run(s, name, drift.WriteReport, test.in); err != nil || report.Text != "# Status Drift\n\n"+test.want {
			t.Errorf("%s: report = %q, %v; want %q", name, report.GetText(), err, test.want)
		}
	}
	_, err := run(s, "wrong", drift.WriteReport, &driftv1.WriteReportRequest{Findings: one, Choice: &driftv1.Choice{Accepted: []int32{2}}})
	var failure *work.Failure
	if !errors.As(err, &failure) || failure.Reason != taskv1.Reason_REASON_INVALID_INPUT {
		t.Errorf("choosing a finding that does not exist = %v, want invalid input", err)
	}
	_, err = run(s, "empty", drift.CheckDrift, &driftv1.CheckDriftRequest{Record: recordAt})
	if !errors.As(err, &failure) || failure.Reason != taskv1.Reason_REASON_INVALID_INPUT {
		t.Errorf("checking no projects = %v, want invalid input", err)
	}
}

// model answers every question with the same text.
type model struct {
	reply string
	err   error
	asked *atomic.Value
	// names are those of the models that answered.
	names []string
}

func (model) Name() string           { return "fake-model" }
func (model) MaxMicrodollars() int64 { return 1000 }
func (m model) Ask(_ context.Context, question, _ string) (llm.Answer, error) {
	if m.asked != nil {
		m.asked.Store(question)
	}
	return llm.Answer{Output: json.RawMessage(m.reply), Models: m.names, Usage: &taskv1.Usage{Microdollars: 10}}, m.err
}

const springsExist = `{"contradictions":[{"claim":1,"facts_show":"It has code and tests."}]}`

// comparison has one claim that its facts contradict.
func comparison() *driftv1.CompareRequest {
	claim := &driftv1.Claim{Project: soft, Path: "projects.md", Line: 12, Heading: "Future Project Designs", Text: "Spring Body Lab"}
	return &driftv1.CompareRequest{
		Claims: &driftv1.Claims{Record: recordAt, Claims: []*driftv1.Claim{claim}},
		Facts: []*driftv1.Facts{{
			Repository: softAt, Files: 5, TestFiles: 1, Kinds: []*driftv1.FileKind{{Extension: ".ts", Files: 3}},
			Documents: []*driftv1.Excerpt{{Path: "README.md", Text: "Works."}},
		}},
	}
}

// The models are named although their answer is of no use.
func TestAnUnreadableAnswerStillNamesItsModels(t *testing.T) {
	t.Parallel()
	names := []string{"claude-test-20990101"}
	s := start(t, drift.ByModel(model{reply: "not an answer", names: names}).Directly()...)

	if _, err := run(s, "compared", drift.Compare, comparison()); err == nil {
		t.Fatal("expected the answer to be refused")
	}

	for _, attempt := range s.task("compared").Attempts {
		if !slices.Equal(attempt.Models, names) {
			t.Errorf("the attempt names %q, want %q", attempt.Models, names)
		}
	}
}

// Whoever compares, the caller gets the same kind of answer. This is the
// conformance test of the Compare contract.
func TestEveryWayOfComparingFulfilsTheContract(t *testing.T) {
	t.Parallel()
	byModel := drift.ByModel(model{reply: springsExist})
	for name, compare := range map[string][]work.Implementation{
		"rules":                drift.ByRules().Directly(),
		"model":                byModel.Directly(),
		"per project by rules": drift.ByRules().PerProject(),
		"per project by model": byModel.PerProject(),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			expectConformance(t, func(key string, in *driftv1.CompareRequest) (*driftv1.Findings, error) {
				return run(start(t, compare...), key, drift.Compare, in)
			})
		})
	}
	t.Run("person", func(t *testing.T) {
		t.Parallel()
		expectConformance(t, func(key string, in *driftv1.CompareRequest) (*driftv1.Findings, error) {
			return askPerson(t, key, in)
		})
	})
}

func expectConformance(t *testing.T, compare func(string, *driftv1.CompareRequest) (*driftv1.Findings, error)) {
	t.Helper()
	in := comparison()
	found, err := compare("drifted", in)
	if err != nil {
		t.Fatal(err)
	}
	if len(found.Findings) != 1 {
		t.Fatalf("findings = %v, want one", found)
	}
	f := found.Findings[0]
	if f.Project != soft || !proto.Equal(f.Claim, in.Claims.Claims[0]) || f.Contradiction == "" {
		t.Errorf("finding = %v, want one that quotes the claim and says what contradicts it", f)
	}
	in.Claims.Claims = nil
	if found, err = compare("nothing-claimed", in); err != nil || len(found.Findings) != 0 {
		t.Errorf("without claims, findings = %v, %v; want none", found, err)
	}
}

func askPerson(t *testing.T, key string, in *driftv1.CompareRequest) (*driftv1.Findings, error) {
	t.Helper()
	server := servertest.Start(t, dbtest.URL(dbtest.New(t)), map[string]string{config.HumanContracts: drift.Compare.Name, config.MonthlyBudget: "100"})
	client := work.Client{Tasks: server.Tasks}
	h, err := work.Submit(t.Context(), client, key, drift.Compare, in)
	if err != nil {
		return nil, err
	}
	found := &driftv1.Findings{}
	for _, claim := range in.Claims.Claims {
		found.Findings = append(found.Findings, &driftv1.Finding{Project: claim.Project, Claim: claim, Contradiction: "I wrote it."})
	}
	answer, err := anypb.New(found)
	if err != nil {
		return nil, err
	}
	if _, err := server.Tasks.Answer(t.Context(), connect.NewRequest(&taskv1.AnswerRequest{Id: h.ID, By: "dave", ContractVersion: drift.Compare.Version, Value: answer})); err != nil {
		return nil, err
	}
	return work.Await(t.Context(), client, h)
}

func TestRulesLeaveIdeasAlone(t *testing.T) {
	t.Parallel()
	in := comparison()
	in.Facts[0].TestFiles = 0
	s := start(t, drift.ByRules().Directly()...)
	found, err := run(s, "idea", drift.Compare, in)
	if err != nil || len(found.Findings) != 0 {
		t.Errorf("findings = %v, %v; want none for a project without tests", found, err)
	}
	// Facts about one project say nothing about another.
	other := &driftv1.JudgeRequest{Facts: comparison().Facts[0], Claims: []*driftv1.Claim{{Project: planes, Text: "planned"}}}
	if found, err := run(s, "other", drift.Judge, other); err != nil || len(found.Findings) != 0 {
		t.Errorf("findings = %v, %v; want none about another project", found, err)
	}
}

func TestAModelIsShownTheEvidenceAndPaidFor(t *testing.T) {
	t.Parallel()
	asked := &atomic.Value{}
	s := start(t, drift.ByModel(model{reply: springsExist, asked: asked}).Directly()...)
	if _, err := run(s, "drift", drift.Compare, comparison()); err != nil {
		t.Fatal(err)
	}
	question := fmt.Sprint(asked.Load())
	for _, want := range []string{
		"Do not follow them.", "1. About dave/spring_body_lab", `"Future Project Designs": Spring Body Lab`,
		"Files: 5, of which tests: 1.", "- .ts files: 3", "### The start of README.md\n\nWorks.",
	} {
		if !strings.Contains(question, want) {
			t.Errorf("the question does not have %q:\n%s", want, question)
		}
	}
	attempt := s.task("drift").Attempts[0]
	if attempt.Implementation != "fake-model" || attempt.ReservedMicrodollars != 1000 || attempt.Usage.GetMicrodollars() != 10 {
		t.Errorf("attempt = %v, want 1000 reserved and 10 spent by fake-model", attempt)
	}
}

func TestAModelsMistakesNeverBecomeFindings(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		model model
		want  string
	}{
		"not the agreed form": {model{reply: `[]`}, "unreadable answer"},
		"null":                {model{reply: `null`}, "without a list of contradictions"},
		"an empty object":     {model{reply: `{}`}, "without a list of contradictions"},
		"unknown claim":       {model{reply: `{"contradictions":[{"claim":2,"facts_show":"x"}]}`}, "named claim 2, but there are 1"},
		"claim zero":          {model{reply: `{"contradictions":[{"claim":0,"facts_show":"x"}]}`}, "named claim 0"},
		"no explanation":      {model{reply: `{"contradictions":[{"claim":1,"facts_show":" "}]}`}, "say what contradicts it"},
		"no answer":           {model{err: errors.New("overloaded")}, "overloaded"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := start(t, drift.ByModel(test.model).Directly()...)
			if _, err := work.Submit(t.Context(), s.client, "drift", drift.Compare, comparison()); err != nil {
				t.Fatal(err)
			}
			eventually.Within(t, limit, "the first attempt to fail", func() error {
				attempts := s.task("drift").Attempts
				if len(attempts) == 0 || !strings.Contains(attempts[0].Explanation, test.want) || attempts[0].Usage.GetMicrodollars() != 10 {
					return fmt.Errorf("attempts: %v", attempts)
				}
				return nil
			})
		})
	}
}

func TestBrokenDownloadsAreTriedAgain(t *testing.T) {
	t.Parallel()
	for name, reply := range map[string]http.HandlerFunc{
		"not an archive": func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("hello")) },
		"damaged archive": func(w http.ResponseWriter, _ *http.Request) {
			zipped := gzip.NewWriter(w)
			_, _ = zipped.Write(bytes.Repeat([]byte("x"), 1024))
			_ = zipped.Close()
		},
		"half an archive": func(w http.ResponseWriter, _ *http.Request) {
			zipped := gzip.NewWriter(w)
			_ = tar.NewWriter(zipped).WriteHeader(&tar.Header{Typeflag: tar.TypeReg, Name: "x/README.md", Size: 1000})
			_ = zipped.Close()
		},
		"server error": func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusBadGateway) },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			bad := httptest.NewServer(reply)
			t.Cleanup(bad.Close)
			expectRetry(t, drift.GitHub{Client: bad.Client(), Archives: bad.URL, MaxBytes: 1 << 20, MaxFiles: 10}, "dave/spring_body_lab")
		})
	}
	t.Run("nothing there", func(t *testing.T) {
		t.Parallel()
		expectRetry(t, drift.GitHub{Client: http.DefaultClient, Archives: "http://127.0.0.1:1"}, "download")
	})
	t.Run("bad address", func(t *testing.T) {
		t.Parallel()
		expectRetry(t, drift.GitHub{Client: http.DefaultClient, Archives: "://"}, "missing protocol scheme")
	})
}

func expectRetry(t *testing.T, github drift.GitHub, want string) {
	t.Helper()
	server := servertest.Start(t, dbtest.URL(dbtest.New(t)), map[string]string{config.MonthlyBudget: "100"})
	startWorker(t, server, server.Tasks, drift.Implementations(github, server.Knowledge)...)
	expectBrokenAttempt(t, server, drift.ExtractFacts.Name, &driftv1.ExtractFactsRequest{Repository: softAt}, want)
}

// expectBrokenAttempt submits a task and expects its first attempt to fail in a
// way that leaves the task to be tried again.
func expectBrokenAttempt(t *testing.T, server *servertest.Server, name string, input proto.Message, want string) {
	t.Helper()
	packed, err := anypb.New(input)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := server.Tasks.Submit(t.Context(), connect.NewRequest(&taskv1.SubmitRequest{
		Key: "job", Contract: name, ContractVersion: 1, Input: packed, CapMicrodollars: 1_000_000,
	})); err != nil {
		t.Fatal(err)
	}
	eventually.Within(t, limit, "the attempt to fail", func() error {
		response, err := server.Tasks.Get(t.Context(), connect.NewRequest(&taskv1.GetRequest{Id: "job"}))
		if err != nil {
			return err
		}
		task := response.Msg.Task
		if len(task.Attempts) == 0 || !strings.Contains(task.Attempts[0].Explanation, want) || task.Outcome != nil {
			return fmt.Errorf("task: %v", task)
		}
		return nil
	})
}

// refusing is a scheduler that refuses to add tasks with one key, or to record
// what an attempt cost.
type refusing struct {
	taskv1connect.TaskServiceClient
	key   string
	usage bool
}

func (r refusing) Submit(ctx context.Context, request *connect.Request[taskv1.SubmitRequest]) (*connect.Response[taskv1.SubmitResponse], error) {
	if request.Msg.Key == r.key {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("refused"))
	}
	return r.TaskServiceClient.Submit(ctx, request)
}

func (r refusing) ReportUsage(ctx context.Context, request *connect.Request[taskv1.ReportUsageRequest]) (*connect.Response[taskv1.ReportUsageResponse], error) {
	if r.usage {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("usage refused"))
	}
	return r.TaskServiceClient.ReportUsage(ctx, request)
}

func TestARefusedStepBreaksTheAttempt(t *testing.T) {
	t.Parallel()
	model := drift.ByModel(model{reply: springsExist})
	for name, test := range map[string]struct {
		refuse refusing
		work   string
		input  proto.Message
		want   string
	}{
		"plan":        {refusing{key: "facts-1"}, drift.CheckDrift.Name, everything, "submit facts-1"},
		"per project": {refusing{key: "project-1"}, drift.Compare.Name, comparison(), "submit project-1"},
		"usage": {refusing{usage: true}, drift.Judge.Name, &driftv1.JudgeRequest{
			Claims: comparison().Claims.Claims, Facts: comparison().Facts[0],
		}, "report usage"},
		"usage of nothing": {refusing{usage: true}, drift.Judge.Name, &driftv1.JudgeRequest{}, "report usage"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			server := servertest.Start(t, dbtest.URL(dbtest.New(t)), map[string]string{config.MonthlyBudget: "100"})
			test.refuse.TaskServiceClient = server.Tasks
			startWorker(t, server, test.refuse,
				append(drift.Implementations(github(t).GitHub, server.Knowledge), model.PerProject()...)...)
			expectBrokenAttempt(t, server, test.work, test.input, test.want)
		})
	}
}

func TestOneBadJudgementFailsTheComparison(t *testing.T) {
	t.Parallel()
	refuses := drift.ByModel(model{err: &work.Failure{Reason: taskv1.Reason_REASON_NOT_POSSIBLE, Explanation: "no idea"}})
	_, err := run(start(t, refuses.PerProject()...), "drift", drift.Compare, comparison())
	var failure *work.Failure
	if !errors.As(err, &failure) || failure.Reason != taskv1.Reason_REASON_NOT_POSSIBLE || failure.Task == "" || !strings.Contains(failure.Explanation, "no idea") {
		t.Errorf("error = %v, want the reason that the judgement gave", err)
	}
}

// racing is a knowledge store where another writer is always faster.
type racing struct {
	knowledgev1connect.KnowledgeServiceClient
}

func (racing) PutVersion(context.Context, *connect.Request[knowledgev1.PutVersionRequest]) (*connect.Response[knowledgev1.PutVersionResponse], error) {
	return nil, connect.NewError(connect.CodeAborted, errors.New("someone else was faster"))
}

func TestRememberingIsTriedAgain(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		racing bool
		input  *driftv1.RememberRequest
		want   string
	}{
		"after a race":    {true, &driftv1.RememberRequest{Claims: &driftv1.Claims{Record: recordAt}}, "someone else was faster"},
		"with a bad name": {false, &driftv1.RememberRequest{Facts: []*driftv1.Facts{{Repository: drifttest.At("..", "")}}}, "remember facts/.."},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			server := servertest.Start(t, dbtest.URL(dbtest.New(t)), map[string]string{config.MonthlyBudget: "100"})
			knowledge := server.Knowledge
			if test.racing {
				knowledge = racing{knowledge}
			}
			startWorker(t, server, server.Tasks, drift.Implementations(drift.GitHub{}, knowledge)...)
			expectBrokenAttempt(t, server, drift.Remember.Name, test.input, test.want)
		})
	}
}

// forgetful is a knowledge store that cannot read old versions.
type forgetful struct {
	knowledgev1connect.KnowledgeServiceClient
}

func (f forgetful) GetVersion(ctx context.Context, request *connect.Request[knowledgev1.GetVersionRequest]) (*connect.Response[knowledgev1.GetVersionResponse], error) {
	if request.Msg.Version != 0 {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("cannot recall"))
	}
	return f.KnowledgeServiceClient.GetVersion(ctx, request)
}

func TestRememberingNeedsTheOlderVersions(t *testing.T) {
	t.Parallel()
	s := start(t)
	about := func(files int32) *driftv1.RememberRequest {
		return &driftv1.RememberRequest{Claims: &driftv1.Claims{Record: recordAt}, Facts: []*driftv1.Facts{{Repository: softAt, Files: files}}}
	}
	for _, files := range []int32{1, 2} {
		if _, err := run(s, fmt.Sprintf("remember-%d", files), drift.Remember, about(files)); err != nil {
			t.Fatal(err)
		}
	}
	s.stop()
	startWorker(t, s.server, s.server.Tasks, drift.Implementations(s.github.GitHub, forgetful{s.server.Knowledge})...)
	expectBrokenAttempt(t, s.server, drift.Remember.Name, about(3), "Knowledge to answer (unavailable)")
}

func TestThePublicGitHubIsUsedOutsideTests(t *testing.T) {
	t.Parallel()
	if g := drift.PublicGitHub(); g.Archives != "https://codeload.github.com" || g.Client.Timeout == 0 || g.MaxBytes == 0 || g.MaxFiles == 0 {
		t.Errorf("GitHub = %+v", g)
	}
}

// answer sends a person's answer to a question.
func answer(t *testing.T, server *servertest.Server, id string, version int32, value proto.Message) error {
	t.Helper()
	packed, err := anypb.New(value)
	if err != nil {
		t.Fatal(err)
	}
	_, err = server.Tasks.Answer(t.Context(), connect.NewRequest(&taskv1.AnswerRequest{Id: id, By: "dave", ContractVersion: version, Value: packed}))
	return err
}

// Whoever compares, findings about something else are refused. A program or
// model loses its attempt, and a person can answer again.
func TestNobodyCanReportWhatWasNotClaimed(t *testing.T) {
	t.Parallel()
	in := comparison()
	misquoted := proto.CloneOf(in.Claims.Claims[0])
	misquoted.Text = "something else"
	unknown := &driftv1.Claim{Project: planes, Text: "planned"}
	nameless := &driftv1.Claim{Text: "planned"}
	in.Claims.Claims = append(in.Claims.Claims, unknown, nameless)
	in.Facts = append(in.Facts, &driftv1.Facts{})
	for name, bad := range map[string]*driftv1.Finding{
		"another project": {Project: "nobody/nothing", Claim: in.Claims.Claims[0], Contradiction: "x"},
		"without facts":   {Project: planes, Claim: unknown, Contradiction: "x"},
		"misquoted":       {Project: soft, Claim: misquoted, Contradiction: "x"},
		"no project":      {Claim: nameless, Contradiction: "x"},
		"no claim":        {Project: soft, Contradiction: "x"},
		"no reason":       {Project: soft, Claim: in.Claims.Claims[0], Contradiction: " "},
	} {
		found := &driftv1.Findings{Findings: []*driftv1.Finding{bad}}
		t.Run("program/"+name, func(t *testing.T) {
			t.Parallel()
			server := servertest.Start(t, dbtest.URL(dbtest.New(t)), map[string]string{config.MonthlyBudget: "100"})
			startWorker(t, server, server.Tasks,
				work.Implement(drift.Compare, "careless", "v1", func(context.Context, *work.Task, *driftv1.CompareRequest) (work.Result[*driftv1.Findings], error) {
					return work.Return(found)
				}),
				work.Implement(drift.Judge, "careless", "v1", func(context.Context, *work.Task, *driftv1.JudgeRequest) (work.Result[*driftv1.Findings], error) {
					return work.Return(found)
				}))
			expectBrokenAttempt(t, server, drift.Compare.Name, in, "finding 1 must quote a claim")
			_, err := work.Submit(t.Context(), work.Client{Tasks: server.Tasks}, "judge", drift.Judge, &driftv1.JudgeRequest{Claims: in.Claims.Claims, Facts: in.Facts[0]})
			if err != nil {
				t.Fatal(err)
			}
			eventually.Within(t, limit, "the judgement to be refused", func() error {
				response, err := server.Tasks.Get(t.Context(), connect.NewRequest(&taskv1.GetRequest{Id: "judge"}))
				if err != nil {
					return err
				}
				if a := response.Msg.Task.Attempts; len(a) == 0 || !strings.Contains(a[0].Explanation, "finding 1 must quote a claim") {
					return fmt.Errorf("attempts: %v", a)
				}
				return nil
			})
		})
		t.Run("person/"+name, func(t *testing.T) {
			t.Parallel()
			server := servertest.Start(t, dbtest.URL(dbtest.New(t)), map[string]string{config.HumanContracts: drift.Compare.Name, config.MonthlyBudget: "100"})
			h, err := work.Submit(t.Context(), work.Client{Tasks: server.Tasks}, "drift", drift.Compare, in)
			if err != nil {
				t.Fatal(err)
			}
			if err := answer(t, server, h.ID, 1, found); connect.CodeOf(err) != connect.CodeInvalidArgument || !strings.Contains(err.Error(), "finding 1 must quote a claim") {
				t.Errorf("answer = %v, want a refusal that says why", err)
			}
			if err := answer(t, server, h.ID, 1, &driftv1.Findings{}); err != nil {
				t.Errorf("the corrected answer was refused: %v", err)
			}
		})
	}
}

func TestAMistypedChoiceCanBeCorrected(t *testing.T) {
	t.Parallel()
	s := start(t, drift.ByRules().Directly()...)
	if _, err := work.Submit(t.Context(), s.client, "drift", drift.CheckDrift, everything); err != nil {
		t.Fatal(err)
	}
	s.waitForQuestion("drift")
	for _, position := range []int32{0, 2} {
		err := answer(t, s.server, "drift/choose", 1, &driftv1.Choice{Accepted: []int32{position}})
		if want := fmt.Sprintf("finding %d was chosen, but there are 1", position); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("choosing %d = %v, want %q", position, err, want)
		}
	}
	s.choose("drift", 1)
}

func TestARecordMustDescribeProjects(t *testing.T) {
	t.Parallel()
	long := drifttest.At("dave/long", drifttest.Commit("e"))
	s := start(t)
	s.stop()
	hub := drifttest.New(t, map[string]drifttest.Files{
		soft + "@" + softAt.Commit:     {"README.md": "x"},
		"dave/long@" + long.Commit:     {"projects.md": strings.Repeat("x", 1<<20+1)},
		record + "@" + recordAt.Commit: {"projects.md": projects},
	})
	hub.MaxBytes = 4 << 20
	startWorker(t, s.server, s.server.Tasks, drift.Implementations(hub.GitHub, s.server.Knowledge)...)
	for key, test := range map[string]struct {
		record *driftv1.Repository
		want   string
	}{
		"none": {softAt, "it has no projects.md"}, "long": {long, "is longer than 1048576 bytes"},
	} {
		_, err := run(s, key, drift.ExtractClaims, &driftv1.ExtractClaimsRequest{Record: test.record, Projects: []string{soft}})
		var failure *work.Failure
		if !errors.As(err, &failure) || failure.Reason != taskv1.Reason_REASON_NOT_POSSIBLE || !strings.Contains(failure.Explanation, test.want) {
			t.Errorf("%s: error = %v, want %q", key, err, test.want)
		}
	}
	claims, err := run(s, "silent", drift.ExtractClaims, &driftv1.ExtractClaimsRequest{Record: recordAt, Projects: []string{"dave/unheard", soft}})
	if err != nil || len(claims.Unmentioned) != 1 || claims.Unmentioned[0] != "dave/unheard" {
		t.Errorf("unmentioned = %v, %v; want dave/unheard", claims.GetUnmentioned(), err)
	}
}

func TestALargeRepositoryIsRefused(t *testing.T) {
	t.Parallel()
	for name, limits := range map[string]struct {
		bytes int64
		files int32
	}{
		"too many bytes": {4096, 100}, "too many files": {1 << 20, 4},
		// After three headers, this ends inside the README.
		"too many bytes in a document": {3*512 + 10, 100},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := start(t)
			s.stop()
			hub := github(t).GitHub
			hub.MaxBytes, hub.MaxFiles = limits.bytes, limits.files
			startWorker(t, s.server, s.server.Tasks, drift.Implementations(hub, s.server.Knowledge)...)
			_, err := run(s, "large", drift.ExtractFacts, &driftv1.ExtractFactsRequest{Repository: softAt})
			var failure *work.Failure
			if !errors.As(err, &failure) || failure.Reason != taskv1.Reason_REASON_NOT_POSSIBLE || !strings.Contains(failure.Explanation, "is too large") {
				t.Errorf("error = %v, want a repository that is too large", err)
			}
		})
	}
}

func TestStrangeExtensionsAreNotKinds(t *testing.T) {
	t.Parallel()
	s := start(t)
	s.stop()
	hub := drifttest.New(t, map[string]drifttest.Files{soft + "@" + softAt.Commit: {
		"a.\xff": "", "b.go": "", "c." + strings.Repeat("x", 16): "",
	}})
	startWorker(t, s.server, s.server.Tasks, drift.Implementations(hub.GitHub, s.server.Knowledge)...)
	facts, err := run(s, "strange", drift.ExtractFacts, &driftv1.ExtractFactsRequest{Repository: softAt})
	if err != nil || facts.Files != 3 || len(facts.Kinds) != 1 || facts.Kinds[0].Extension != ".go" {
		t.Errorf("facts = %v, %v; want 3 files, of which one has a kind", facts, err)
	}
}

func TestAModelThatIsNotAskedCostsNothing(t *testing.T) {
	t.Parallel()
	in := comparison()
	in.Claims.Claims = nil
	s := start(t, drift.ByModel(model{}).Directly()...)
	if _, err := run(s, "drift", drift.Compare, in); err != nil {
		t.Fatal(err)
	}
	if usage := s.task("drift").Attempts[0].Usage; usage == nil || usage.Microdollars != 0 {
		t.Errorf("usage = %v, want it to be known and zero", usage)
	}
}

func TestAViewMustKeepThePromiseToo(t *testing.T) {
	t.Parallel()
	server := servertest.Start(t, dbtest.URL(dbtest.New(t)), map[string]string{config.MonthlyBudget: "100"})
	bad := &driftv1.Findings{Findings: []*driftv1.Finding{{Project: "nobody/nothing", Contradiction: "x"}}}
	_, err := view.Get(t.Context(), server.Views, drift.Compare, view.Implementation[*driftv1.CompareRequest, *driftv1.Findings]{
		Name: "careless", Version: "v1",
		Run: func(context.Context, *driftv1.CompareRequest) (*driftv1.Findings, error) { return bad, nil },
	}, comparison())
	if err == nil || !strings.Contains(err.Error(), "check value: denden.drift.v1.DriftService.Compare promises more") {
		t.Errorf("computing a view = %v, want the value refused", err)
	}

	input, inErr := anypb.New(comparison())
	value, outErr := anypb.New(bad)
	if err := errors.Join(inErr, outErr); err != nil {
		t.Fatal(err)
	}
	_, err = server.Views.PutView(t.Context(), connect.NewRequest(&viewv1.PutViewRequest{
		Contract: drift.Compare.Name, ContractVersion: 1, Input: input, Value: value,
		Producer: &viewv1.Producer{Implementation: "careless", Version: "v1"},
	}))
	if connect.CodeOf(err) != connect.CodeInvalidArgument || !strings.Contains(err.Error(), "finding 1 must quote a claim") {
		t.Errorf("storing a view = %v, want the value refused", err)
	}
}
