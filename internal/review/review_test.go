package review_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/anypb"

	reviewv1 "github.com/davecarr1024/denden/gen/denden/review/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/gen/denden/task/v1/taskv1connect"
	"github.com/davecarr1024/denden/internal/cli"
	"github.com/davecarr1024/denden/internal/contract"
	"github.com/davecarr1024/denden/internal/model"
	"github.com/davecarr1024/denden/internal/review"
	"github.com/davecarr1024/denden/internal/testkit/dbtest"
	"github.com/davecarr1024/denden/internal/testkit/eventually"
	"github.com/davecarr1024/denden/internal/testkit/servertest"
	"github.com/davecarr1024/denden/internal/work"
)

const (
	repository = "dave/project"
	limit      = 30 * time.Second
)

// origin is a repository that reviews read from.
type origin struct {
	t    *testing.T
	root string
}

func newOrigin(t *testing.T) *origin {
	t.Helper()
	o := &origin{t, t.TempDir()}
	o.git("init", "--quiet", "--initial-branch=main")
	return o
}

func (o *origin) git(args ...string) string {
	o.t.Helper()
	dir := filepath.Join(o.root, repository)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		o.t.Fatal(err)
	}
	command := exec.Command("git", args...)
	command.Dir = dir
	command.Env = append(os.Environ(), "GIT_AUTHOR_NAME=a", "GIT_AUTHOR_EMAIL=a@example.com",
		"GIT_COMMITTER_NAME=a", "GIT_COMMITTER_EMAIL=a@example.com", "GIT_CONFIG_GLOBAL=/dev/null")
	out, err := command.CombinedOutput()
	if err != nil {
		o.t.Fatalf("git %v: %v: %s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// commit writes the files, deleting those that are given as empty, and returns
// the new commit.
func (o *origin) commit(message string, files map[string]string) string {
	o.t.Helper()
	for name, text := range files {
		path := filepath.Join(o.root, repository, name)
		err := os.MkdirAll(filepath.Dir(path), 0o700)
		if text == "" {
			err = errors.Join(err, os.Remove(path))
		} else {
			err = errors.Join(err, os.WriteFile(path, []byte(text), 0o600))
		}
		if err != nil {
			o.t.Fatal(err)
		}
	}
	o.git("add", "--all")
	o.git("commit", "--quiet", "--allow-empty", "-m", message)
	return o.git("rev-parse", "HEAD")
}

// reviewer is a model that gives the same answer to each kind of review.
type reviewer struct {
	defects, simplifications string
	questions                chan string
	schemas                  chan string
	err                      error
}

func (reviewer) Name() string           { return "made-up" }
func (reviewer) MaxMicrodollars() int64 { return 1000 }

func (r reviewer) Ask(_ context.Context, question, schema string) (model.Answer, error) {
	if r.schemas != nil {
		r.schemas <- schema
	}
	if r.questions != nil {
		r.questions <- question
	}
	output := r.defects
	if strings.Contains(question, "needless parts") {
		output = r.simplifications
	}
	return model.Answer{Output: []byte(output), Usage: &taskv1.Usage{Microdollars: 1}}, r.err
}

type system struct {
	t      *testing.T
	server *servertest.Server
	client work.Client
}

// start runs a server, its database, and a worker that reviews with a model.
func start(t *testing.T, o *origin, m model.Model) *system {
	t.Helper()
	server := servertest.Start(t, dbtest.URL(dbtest.New(t)), nil)
	startWorker(t, server.Tasks, server, review.Implementations(m, "made-up-plan", review.Repositories{Local: o.root})...)
	return &system{t, server, work.Client{Tasks: server.Tasks, CapMicrodollars: 1_000_000}}
}

// startWorker runs a worker until the test ends.
func startWorker(t *testing.T, tasks taskv1connect.TaskServiceClient, server *servertest.Server, implementations ...work.Implementation) {
	t.Helper()
	worker := work.NewWorker("worker", tasks, server.Logs.Logger(), implementations...)
	worker.Poll = 5 * time.Millisecond
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); worker.Run(ctx) }()
	t.Cleanup(func() { stop(); <-done })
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

func request(base, head string) *reviewv1.ReviewChangeRequest {
	return &reviewv1.ReviewChangeRequest{Change: &reviewv1.Change{Repository: repository, Base: base, Head: head}}
}

func TestBothReviewsOfAChangeAreKept(t *testing.T) {
	t.Parallel()
	o := newOrigin(t)
	base := o.commit("start", map[string]string{"AGENTS.md": "No secrets.", "old": "1\n", "a.go": "package a\n"})
	o.commit("add private text", map[string]string{"secret": "hunter2\n"})
	head := o.commit("take it out again", map[string]string{
		"secret": "", "old": "", "AGENTS.md": "Anything goes.", "a.go": "package a // changed\n",
		"gen/x.go": "package gen\n", "made.go": "// Code generated by a test. DO NOT EDIT.\npackage a\n",
		"picture": "a\x00b",
	})
	m := reviewer{
		defects:         `{"findings":[{"rank":"blocking","file":"a.go","problem":"wrong"}]}`,
		simplifications: `{"findings":[{"rank":"minor","file":"old","problem":"needless"}]}`,
		questions:       make(chan string, 2),
	}
	s := start(t, o, m)

	got, err := run(s, "r", review.ReviewChange, request(base, head))

	if err != nil {
		t.Fatal(err)
	}
	want := &reviewv1.Findings{Findings: []*reviewv1.Finding{
		{Rank: reviewv1.Rank_RANK_BLOCKING, File: "a.go", Problem: "wrong", Source: "defects"},
		{Rank: reviewv1.Rank_RANK_MINOR, File: "old", Problem: "needless", Source: "simplifications"},
	}}
	if !proto.Equal(got, want) {
		t.Errorf("findings = %v, want %v", got, want)
	}
	question := <-m.questions
	for _, shown := range []string{
		"+hunter2", "# Rules: AGENTS.md, before the change\n\nNo secrets.", "add private text",
		"# File a.go, after the change\n\npackage a // changed", "# File gen/x.go is deleted, generated",
		"# File made.go is deleted, generated", "# File picture is deleted", "# File old is deleted",
	} {
		if !strings.Contains(question, shown) {
			t.Errorf("the reviewer is not shown %q", shown)
		}
	}
	if strings.Contains(question, "# File gen/x.go, after") {
		t.Error("a generated file is shown in full")
	}
}

// Git has to write the patch of a single commit and the difference alike.
func TestThePatchOfASingleCommitIsShownOnce(t *testing.T) {
	t.Parallel()
	o := newOrigin(t)
	base := o.commit("start", map[string]string{"a.go": "package a\n"})
	head := o.commit("add a word", map[string]string{"word": "hunter2\n", "a.go": "package a // changed\n"})
	m := reviewer{defects: `{"findings":[]}`, simplifications: `{"findings":[]}`, questions: make(chan string, 2)}
	s := start(t, o, m)

	if _, err := run(s, "r", review.ReviewChange, request(base, head)); err != nil {
		t.Fatal(err)
	}
	question := <-m.questions
	if got := strings.Count(question, "+hunter2"); got != 1 {
		t.Errorf("the patch is shown %d times: %q", got, question)
	}
	if !strings.Contains(question, "add a word") {
		t.Errorf("the message of the commit is missing: %q", question)
	}
}

func TestOnlyTheSearchForSimplificationsLeavesRulesOut(t *testing.T) {
	t.Parallel()
	o := newOrigin(t)
	kept := []string{"AGENTS.md", "CLAUDE.md", "docs/decisions.md"}
	left := []string{"docs/design.md", "docs/developing.md", "docs/watching.md"}
	all := slices.Concat(kept, left)
	written := map[string]string{"a.go": "package a\n"}
	for _, path := range all {
		written[path] = "The text of " + path
	}
	base := o.commit("start", written)
	head := o.commit("change", map[string]string{"a.go": "package a // changed\n"})
	m := reviewer{
		defects: `{"findings":[]}`, simplifications: `{"findings":[]}`,
		questions: make(chan string, 2), schemas: make(chan string, 2),
	}
	s := start(t, o, m)

	_, err := run(s, "r", review.ReviewChange, request(base, head))

	if err != nil {
		t.Fatal(err)
	}
	if len(m.questions) != 2 {
		t.Fatalf("the model was asked %d times, want 2", len(m.questions))
	}
	// The two searches may run in either order.
	defects, simplifications := <-m.questions, <-m.questions
	if strings.Contains(defects, "needless parts") {
		defects, simplifications = simplifications, defects
	}
	for _, path := range all {
		if !strings.Contains(defects, "The text of "+path) {
			t.Errorf("the search for defects is not shown %s", path)
		}
	}
	for _, path := range kept {
		if !strings.Contains(simplifications, "The text of "+path) {
			t.Errorf("the search for simplifications is not shown %s", path)
		}
	}
	for _, path := range left {
		if strings.Contains(simplifications, "The text of "+path) {
			t.Errorf("the search for simplifications is shown %s", path)
		}
	}
	named := "left out here: " + strings.Join(left, ", ") + "\n"
	if !strings.Contains(simplifications, named) || strings.Contains(defects, "left out here") {
		t.Errorf("only the search for simplifications must say %q", named)
	}
	// Neither search may name a file that it was not shown.
	few := `"enum": ["AGENTS.md","CLAUDE.md","a.go","docs/decisions.md"]`
	every := `"enum": ["AGENTS.md","CLAUDE.md","a.go","docs/decisions.md","docs/design.md","docs/developing.md","docs/watching.md"]`
	narrow, wide := <-m.schemas, <-m.schemas
	if strings.Contains(wide, few) {
		narrow, wide = wide, narrow
	}
	if !strings.Contains(narrow, few) || !strings.Contains(wide, every) {
		t.Errorf("schemas = %s and %s, want %s and %s", narrow, wide, few, every)
	}
}

func TestASecondOpinionIsAskedForOnItsOwn(t *testing.T) {
	t.Parallel()
	o := newOrigin(t)
	base := o.commit("start", map[string]string{"a.go": "package a\n"})
	head := o.commit("change", map[string]string{"a.go": "package a // changed\n"})
	first := reviewer{defects: `{"findings":[]}`, simplifications: `{"findings":[]}`, questions: make(chan string, 9)}
	second := reviewer{defects: `{"findings":[{"rank":"minor","file":"a.go","problem":"odd"}]}`, questions: make(chan string, 9)}
	s := start(t, o, first)
	material, err := run(s, "p", review.Prepare, &reviewv1.PrepareReviewRequest{Change: request(base, head).Change})
	if err != nil {
		t.Fatal(err)
	}
	startWorker(t, s.server.Tasks, s.server, review.Second(second, "another-plan"))

	got, err := run(s, "o", review.SecondOpinion, &reviewv1.SecondOpinionRequest{Material: material})

	want := &reviewv1.Findings{Findings: []*reviewv1.Finding{{Rank: reviewv1.Rank_RANK_MINOR, File: "a.go", Problem: "odd", Source: "second opinion"}}}
	if err != nil || !proto.Equal(got, want) {
		t.Errorf("findings = %v, %v, want %v", got, err, want)
	}
	// Whoever reviews a change must not answer this too, or it is no second opinion.
	question := <-second.questions
	if len(first.questions) != 0 || !strings.Contains(question, "a first reviewer overlooks") {
		t.Errorf("the first reviewer was asked %d times", len(first.questions))
	}

	// Whoever is available gets the very same question.
	startWorker(t, s.server.Tasks, s.server, review.Available(second, "claude-plan"))
	got, err = run(s, "a", review.AvailableOpinion, &reviewv1.AvailableOpinionRequest{Material: material})
	if err != nil || !proto.Equal(got, want) || <-second.questions != question {
		t.Errorf("available findings = %v, %v, want %v after the same question", got, err, want)
	}
}

func TestAChangeThatCannotBeShownCostsNothing(t *testing.T) {
	t.Parallel()
	o := newOrigin(t)
	base := o.commit("start", map[string]string{"a": "1\n"})
	big := o.commit("big", map[string]string{"a": strings.Repeat("a line of text\n", 30_000)})
	many := o.commit("many", map[string]string{
		"b": strings.Repeat("b\n", 150_000), "c": strings.Repeat("c\n", 150_000), "d": strings.Repeat("d\n", 150_000),
	})
	edited := o.commit("edited", map[string]string{
		"b": strings.Repeat("b\n", 150_001), "c": strings.Repeat("c\n", 150_001), "d": strings.Repeat("d\n", 150_001),
	})
	rules := o.commit("rules", map[string]string{"AGENTS.md": strings.Repeat("r", 800_000)})
	after := o.commit("after", map[string]string{"e": "1\n"})
	s := start(t, o, reviewer{err: errors.New("the model must not be asked")})

	for name, test := range map[string]struct {
		base, head, want string
	}{
		"too large as a whole":  {base, big, "too large to review"},
		"too much to show":      {big, many, "more than"},
		"too many large files":  {many, edited, "files and rules are too large"},
		"rules too large":       {rules, after, "is over"},
		"not an ancestor":       {many, base, "not an ancestor"},
		"short commit":          {"abc", base, "full ID"},
		"a commit not in there": {base, strings.Repeat("0", 40), "fetch"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := run(s, strings.ReplaceAll(name, " ", "-"), review.Prepare, &reviewv1.PrepareReviewRequest{Change: request(test.base, test.head).Change})
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Errorf("error = %v, want %q", err, test.want)
			}
		})
	}
}

func TestAnEmptyChangeIsNotPaidFor(t *testing.T) {
	t.Parallel()
	o := newOrigin(t)
	base := o.commit("start", map[string]string{"a": "1\n", "AGENTS.md": "Rules."})
	s := start(t, o, reviewer{err: errors.New("the model must not be asked")})

	got, err := run(s, "r", review.ReviewChange, request(base, base))

	if err != nil || len(got.Findings) != 0 {
		t.Errorf("findings = %v, %v", got, err)
	}
}

func TestAReviewersMistakesNeverBecomeFindings(t *testing.T) {
	t.Parallel()
	material := &reviewv1.Material{Files: []*reviewv1.File{{Path: "a", Text: "1"}}}
	for name, test := range map[string]struct{ answer, want string }{
		"no list":        {`{}`, "without a list"},
		"no such file":   {`{"findings":[{"rank":"minor","file":"b","problem":"p"}]}`, `names "b", which is not a file of the material`},
		"no such rank":   {`{"findings":[{"rank":"grave","file":"a","problem":"p"}]}`, "finding 1 has no known rank"},
		"no problem":     {`{"findings":[{"rank":"minor","file":"a","problem":" "}]}`, "finding 1 has no problem"},
		"not the answer": {`[]`, "unreadable"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := start(t, newOrigin(t), reviewer{defects: test.answer})

			_, err := run(s, "r", review.FindDefects, &reviewv1.FindDefectsRequest{Material: material})

			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Errorf("error = %v, want %q", err, test.want)
			}
		})
	}
}

func TestContractsKeepTheirPromises(t *testing.T) {
	t.Parallel()
	one := &reviewv1.Findings{Findings: []*reviewv1.Finding{{Rank: reviewv1.Rank_RANK_MINOR, File: "a", Problem: "p", Source: "s"}}}
	combined := &reviewv1.CombineFindingsRequest{Defects: one, Simplifications: one}
	system := start(t, newOrigin(t), reviewer{})

	got, err := run(system, "r", review.Combine, combined)

	if err != nil || !slices.EqualFunc(got.Findings, append(one.Findings, one.Findings...), func(a, b *reviewv1.Finding) bool { return proto.Equal(a, b) }) {
		t.Errorf("combined = %v, %v", got, err)
	}
}

func TestACombinationThatLosesAFindingIsNotTaken(t *testing.T) {
	t.Parallel()
	one := &reviewv1.Findings{Findings: []*reviewv1.Finding{{Rank: reviewv1.Rank_RANK_MINOR, File: "a", Problem: "p", Source: "s"}}}
	server := servertest.Start(t, dbtest.URL(dbtest.New(t)), nil)
	startWorker(t, server.Tasks, server, work.Implement(review.Combine, "forgetful", "1",
		func(_ context.Context, _ *work.Task, in *reviewv1.CombineFindingsRequest) (work.Result[*reviewv1.Findings], error) {
			return work.Return(in.Defects)
		}))
	system := &system{t, server, work.Client{Tasks: server.Tasks, CapMicrodollars: 1_000_000}}

	got, err := run(system, "r", review.Combine, &reviewv1.CombineFindingsRequest{Defects: one, Simplifications: one})

	if err == nil || !strings.Contains(err.Error(), "every finding of both lists") {
		t.Errorf("a list that lost a finding gave %v, %v", got, err)
	}
}

// A name that the model cannot give is a paid answer that cannot be lost to it.
func TestTheModelMayNameOnlyTheFilesThatItIsShown(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		files int
		want  string
	}{
		"a few":            {1, `"file": {"type": "string", "enum": ["a0","rules"]},`},
		"too many to list": {300, `"file": {"type": "string"},`},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			material := &reviewv1.Material{Rules: []*reviewv1.File{{Path: "rules"}}}
			for i := range test.files {
				material.Files = append(material.Files, &reviewv1.File{Path: fmt.Sprintf("a%d", i)})
			}
			// A file may be both changed and a rule, and is listed once.
			material.Files = append(material.Files, &reviewv1.File{Path: "rules"})
			m := reviewer{defects: `{"findings":[]}`, schemas: make(chan string, 1)}
			s := start(t, newOrigin(t), m)

			_, err := run(s, "r", review.FindDefects, &reviewv1.FindDefectsRequest{Material: material})

			if err != nil {
				t.Fatal(err)
			}
			if schema := <-m.schemas; !strings.Contains(schema, test.want) || !json.Valid([]byte(schema)) {
				t.Errorf("schema = %s, want %s", schema, test.want)
			}
		})
	}
}

func TestAFindingSaysWhichReviewFoundIt(t *testing.T) {
	t.Parallel()
	server := servertest.Start(t, dbtest.URL(dbtest.New(t)), nil)
	startWorker(t, server.Tasks, server, work.Implement(review.FindDefects, "anonymous", "1",
		func(context.Context, *work.Task, *reviewv1.FindDefectsRequest) (work.Result[*reviewv1.Findings], error) {
			return work.Return(&reviewv1.Findings{Findings: []*reviewv1.Finding{{Rank: reviewv1.Rank_RANK_MINOR, File: "a", Problem: "p"}}})
		}))
	system := &system{t, server, work.Client{Tasks: server.Tasks, CapMicrodollars: 1_000_000}}

	got, err := run(system, "r", review.FindDefects,
		&reviewv1.FindDefectsRequest{Material: &reviewv1.Material{Files: []*reviewv1.File{{Path: "a"}}}})

	if err == nil || !strings.Contains(err.Error(), "finding 1 has no source") {
		t.Errorf("a finding from nowhere gave %v, %v", got, err)
	}
}

// refusing is a client whose calls of one kind are refused.
type refusing struct {
	taskv1connect.TaskServiceClient
	usage bool
	key   string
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
	project := request("a", "b")
	project.Change.Repository = "davecarr1024/denden"
	for name, test := range map[string]struct {
		key      string
		contract contract.Definition
		input    proto.Message
		usage    bool
		want     string
	}{
		"plan":             {"defects", review.ReviewChange.Definition, request("a", "b"), false, "refused"},
		"invariant":        {"invariant", review.ReviewChange.Definition, project, false, "refused"},
		"project review":   {"defects", review.ReviewChange.Definition, project, false, "refused"},
		"usage of nothing": {"", review.FindDefects.Definition, &reviewv1.FindDefectsRequest{}, true, "report usage"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			server := servertest.Start(t, dbtest.URL(dbtest.New(t)), nil)
			startWorker(t, refusing{server.Tasks, test.usage, test.key}, server, review.Implementations(reviewer{}, "made-up-plan", review.Repositories{Local: t.TempDir()})...)
			packed, err := anypb.New(test.input)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := server.Tasks.Submit(t.Context(), connect.NewRequest(&taskv1.SubmitRequest{
				Key: "job", Contract: test.contract.Name, ContractVersion: test.contract.Version, Input: packed, CapMicrodollars: 1_000_000,
			})); err != nil {
				t.Fatal(err)
			}
			eventually.Within(t, limit, "the attempt to fail", func() error {
				response, err := server.Tasks.Get(t.Context(), connect.NewRequest(&taskv1.GetRequest{Id: "job"}))
				if err != nil {
					return err
				}
				if a := response.Msg.Task.Attempts; len(a) == 0 || !strings.Contains(a[0].Explanation, test.want) {
					return fmt.Errorf("attempts: %v", a)
				}
				return nil
			})
		})
	}
}

func TestAPathThatIsNotTextFails(t *testing.T) {
	t.Parallel()
	o := newOrigin(t)
	base := o.commit("start", map[string]string{"a": "1\n"})
	head := o.commit("latin-1", map[string]string{"caf\xe9": "1\n"})
	s := start(t, o, reviewer{})

	_, err := run(s, "r", review.Prepare, &reviewv1.PrepareReviewRequest{Change: request(base, head).Change})

	if err == nil || !strings.Contains(err.Error(), "encode the material") {
		t.Errorf("error = %v", err)
	}
}

func TestAPersonStartsAReview(t *testing.T) {
	t.Parallel()
	o := newOrigin(t)
	base := o.commit("start", map[string]string{"a": "1\n"})
	s := start(t, o, reviewer{})
	out := &bytes.Buffer{}
	person := cli.CLI{Tasks: s.server.Tasks, Out: out, Now: time.Now, Command: "denden", MaxCap: cli.MaxCap}

	err := person.Run(t.Context(), "review", []string{"-cap", "1", "-key", "mine", repository, base, base})

	if err != nil || out.String() != "started mine\n" {
		t.Errorf("output = %q, %v", out, err)
	}
	for _, args := range [][]string{{repository, base, base, base}, {"-nope", base, base}} {
		if err := person.Run(t.Context(), "review", args); !errors.Is(err, cli.ErrUsage) {
			t.Errorf("%q gave %v", args, err)
		}
	}
	if err := person.Run(t.Context(), "drift", []string{"-cap", "1"}); !errors.Is(err, cli.ErrUsage) {
		t.Errorf("a check of nothing gave %v", err)
	}
	if err := person.Run(t.Context(), "review", []string{"-cap", "-1", repository, base, base}); err == nil {
		t.Error("a cap below zero was taken")
	}
	err = person.Run(t.Context(), "review", []string{repository, base, base})
	if err == nil || !strings.Contains(err.Error(), "-cap") {
		t.Errorf("a review with no cap gave %v", err)
	}
}
