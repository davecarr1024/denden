//go:build integration

package assess_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/anypb"
	"google.golang.org/protobuf/types/known/structpb"

	knowledgev1 "github.com/davecarr1024/denden/gen/denden/knowledge/v1"
	"github.com/davecarr1024/denden/gen/denden/knowledge/v1/knowledgev1connect"
	reviewv1 "github.com/davecarr1024/denden/gen/denden/review/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/assess"
	"github.com/davecarr1024/denden/internal/contract"
	"github.com/davecarr1024/denden/internal/model"
	"github.com/davecarr1024/denden/internal/project"
	"github.com/davecarr1024/denden/internal/review"
	"github.com/davecarr1024/denden/internal/testkit/dbtest"
	"github.com/davecarr1024/denden/internal/testkit/servertest"
	"github.com/davecarr1024/denden/internal/work"
)

const (
	prefix     = "project/davecarr1024/denden/"
	repository = "davecarr1024/denden"
)

// judge answers by the statement that it is asked about.
type judge struct {
	mu      sync.Mutex
	answers map[string]string // by the title of the statement
	asked   []string
}

func (*judge) Name() string           { return "made-up" }
func (*judge) MaxMicrodollars() int64 { return 1000 }

func (j *judge) Ask(_ context.Context, question, schema string) (model.Answer, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	usage := &taskv1.Usage{Microdollars: 1}
	if !json.Valid([]byte(schema)) {
		return model.Answer{Usage: usage}, errors.New("the schema is no JSON")
	}
	j.asked = append(j.asked, question)
	for title, answer := range j.answers {
		if strings.Contains(question, fmt.Sprintf("The statement, from %s:", title)) {
			if answer == "" {
				return model.Answer{Usage: usage}, &work.Failure{Reason: taskv1.Reason_REASON_NOT_POSSIBLE, Explanation: "no answer"}
			}
			return model.Answer{Output: []byte(answer), Usage: usage}, nil
		}
	}
	return model.Answer{Output: []byte(`{"standing":"unaffected","quote":"x","explanation":"Not touched.","follow_up":"","remedy":"none"}`), Usage: usage}, nil
}

type system struct {
	t      *testing.T
	server *servertest.Server
	judge  *judge
	root   string
}

func start(t *testing.T, answers map[string]string) *system {
	t.Helper()
	s := &system{t: t, server: servertest.Start(t, dbtest.URL(dbtest.New(t)), nil), judge: &judge{answers: answers}, root: t.TempDir()}
	s.git("init", "--quiet", "--initial-branch=main")
	offers := slices.Concat(
		assess.Implementations(s.judge, "plan", s.server.Knowledge),
		review.Implementations(s.judge, "plan", review.Repositories{Local: s.root}),
		[]work.Implementation{project.PieceRecorder(s.server.Knowledge, s.server.Logs.Logger())})
	worker := work.NewWorker("worker", s.server.Tasks, s.server.Logs.Logger(), offers...)
	worker.Poll = 5 * time.Millisecond
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); worker.Run(ctx) }()
	t.Cleanup(func() { stop(); <-done })
	return s
}

func (s *system) git(args ...string) string {
	s.t.Helper()
	dir := filepath.Join(s.root, repository)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		s.t.Fatal(err)
	}
	command := exec.Command("git", args...)
	command.Dir = dir
	command.Env = append(os.Environ(), "GIT_AUTHOR_NAME=a", "GIT_AUTHOR_EMAIL=a@example.com",
		"GIT_COMMITTER_NAME=a", "GIT_COMMITTER_EMAIL=a@example.com", "GIT_CONFIG_GLOBAL=/dev/null")
	out, err := command.CombinedOutput()
	if err != nil {
		s.t.Fatalf("git %v: %v: %s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func (s *system) commit(message string, files map[string]string) string {
	s.t.Helper()
	for name, text := range files {
		path := filepath.Join(s.root, repository, name)
		if err := errors.Join(os.MkdirAll(filepath.Dir(path), 0o700), os.WriteFile(path, []byte(text), 0o600)); err != nil {
			s.t.Fatal(err)
		}
	}
	s.git("add", "--all")
	s.git("commit", "--quiet", "--allow-empty", "-m", message)
	return s.git("rev-parse", "HEAD")
}

func (s *system) client() work.Client {
	return work.Client{Tasks: s.server.Tasks, CapMicrodollars: 1_000_000}
}

func run[In, Out proto.Message](s *system, key string, c contract.Contract[In, Out], in In) (Out, error) {
	s.t.Helper()
	ctx, cancel := context.WithTimeout(s.t.Context(), 30*time.Second)
	defer cancel()
	h, err := work.Submit(ctx, s.client(), key, c, in)
	if err != nil {
		s.t.Fatal(err)
	}
	return work.Await(ctx, s.client(), h)
}

// edition records documents, and returns the outline of their pieces.
func (s *system) edition(files map[string]any) *knowledgev1.Ref {
	s.t.Helper()
	texts, err := structpb.NewStruct(files)
	value := &anypb.Any{}
	if err := errors.Join(err, value.MarshalFrom(texts)); err != nil {
		s.t.Fatal(err)
	}
	got, err := s.server.Knowledge.PutVersion(s.t.Context(), connect.NewRequest(&knowledgev1.PutVersionRequest{
		Item: prefix + "documents", Value: value, Source: &knowledgev1.Source{Uri: "https://github.com/" + repository, Revision: "c"},
	}))
	if err != nil {
		s.t.Fatal(err)
	}
	if _, err := run(s, "pieces", project.RecordPieces, &reviewv1.RecordPiecesRequest{Documents: got.Msg.Ref}); err != nil {
		s.t.Fatal(err)
	}
	return &knowledgev1.Ref{Item: project.Outline, Version: 1}
}

func (s *system) get(item string, into proto.Message) *knowledgev1.Version {
	s.t.Helper()
	got, err := s.server.Knowledge.GetVersion(s.t.Context(), connect.NewRequest(&knowledgev1.GetVersionRequest{Item: item}))
	if err != nil {
		s.t.Fatalf("%s: %v", item, err)
	}
	if err := got.Msg.Version.Value.UnmarshalTo(into); err != nil {
		s.t.Fatalf("%s: %v", item, err)
	}
	return got.Msg.Version
}

func documents() map[string]any {
	design := "# Design\n\n## Names\n\nA list.\n"
	for i := range 8 {
		design += fmt.Sprintf("\n## Part %d\n\nIt uses `internal/loop` and %s.\n", i, strings.Repeat("`MakeLoop` ", i%2))
	}
	return map[string]any{
		"AGENTS.md":          "# Guide\n\n## Invariants\n\n- **One job.** A worker does one thing.\n- **Use [names](docs/design.md#names).** Always.\n- **Lost.** Never.\n",
		"docs/roadmap.md":    "# Plan\n\n## The Goal\n\nIt develops itself.\n",
		"docs/philosophy.md": "# Why\n\n## What I Do Not Want Denden To Become\n\nBusywork.\n",
		"docs/design.md":     design + "\n## Elsewhere\n\nIt uses `internal/other` and `person`.\n",
	}
}

func TestWhatLandedIsJudgedAgainstEachStatement(t *testing.T) {
	t.Parallel()
	s := start(t, map[string]string{
		`AGENTS.md, "One job"`:        `{"standing":"violated","quote":"+// It retries everything.","explanation":"The worker loops.","follow_up":"Move the retry to the scheduler.","remedy":"code"}`,
		`docs/roadmap.md, "The Goal"`: `{"standing":"holds","quote":"Add a loop","explanation":"It is a step.","follow_up":"ignored","remedy":"none"}`,
		`docs/design.md, "Part 1"`:    `{"standing":"violated","quote":"made up","explanation":"It says so.","follow_up":"Do something.","remedy":"document"}`,
		`AGENTS.md, "Lost"`:           "",
	})
	base := s.commit("start", map[string]string{"README.md": "Hello.\n"})
	head := s.commit("Add a loop", map[string]string{
		"internal/loop/loop.go": "package loop\n\n// It retries everything.\nfunc MakeLoop() {}\n", "gen/loop.go": "package gen // generated\n",
	})
	change := &reviewv1.Change{Repository: repository, Base: base, Head: head}
	outline := s.edition(documents())

	got, err := run(s, "review", assess.ReviewProject, &reviewv1.ReviewProjectRequest{Change: change, Outline: outline})
	if err != nil {
		t.Fatal(err)
	}

	// Two goals, three invariants, and six of the eight parts that name what changed.
	if len(s.judge.asked) != 11 || len(got.LeftOut) != 2 {
		t.Errorf("asked %d times, and left out %v", len(s.judge.asked), got.LeftOut)
	}
	if len(got.Assessments) != 3 || len(got.Violated) != 1 || len(got.Unjudged) != 1 || !strings.HasSuffix(got.Unjudged[0].Item, "/lost") {
		t.Fatalf("review = %v", got)
	}
	job := &reviewv1.Assessment{}
	recorded := s.get(prefix+"assessments/agents.md/invariants/one-job", job)
	if job.Remedy != reviewv1.Remedy_REMEDY_CODE || !proto.Equal(job.Change, change) || recorded.Source.Revision != head ||
		len(recorded.Links) != 1 || recorded.Links[0].Relation != "about" || recorded.Links[0].Item != job.Claim.Item || !proto.Equal(got.Violated[0], recorded.Ref) {
		t.Errorf("recorded = %v", recorded)
	}
	goal, part := &reviewv1.Assessment{}, &reviewv1.Assessment{}
	s.get(prefix+"assessments/docs/roadmap.md/the-goal", goal)
	s.get(prefix+"assessments/docs/design.md/part-1", part)
	if goal.Standing != reviewv1.Standing_STANDING_HOLDS || goal.FollowUp != "" || part.Standing != reviewv1.Standing_STANDING_UNVERIFIED ||
		!strings.Contains(part.Explanation, "quote is not in the evidence") {
		t.Errorf("goal = %v, part = %v", goal, part)
	}
	last := &reviewv1.ProjectReview{}
	if v := s.get(project.Review, last); !proto.Equal(last, got) || len(v.Links) != 1 || v.Links[0].Item != recorded.Ref.Item {
		t.Errorf("last review = %v", v)
	}
	shown := 0
	for _, question := range s.judge.asked {
		if strings.Contains(question, "generated") || strings.Contains(question, `"Elsewhere"`) || !strings.Contains(question, "Add a loop") {
			t.Errorf("question = %s", question)
		}
		if strings.Contains(question, "It refers to this, from docs/design.md, \"Names\":\n\nA list.") {
			shown++
		}
	}
	if shown != 1 {
		t.Errorf("%d statements brought along what they refer to", shown)
	}

	// The same statements and evidence need no new judgment, and add no version.
	again, err := run(s, "again", assess.ReviewProject, &reviewv1.ReviewProjectRequest{Change: change, Outline: outline})
	if err != nil || !proto.Equal(again, got) || len(s.judge.asked) != 12 { // The one that failed is asked again.
		t.Errorf("again = %v, %v, asked %d times", again, err, len(s.judge.asked))
	}
}

func TestNothingChangedCostsNothing(t *testing.T) {
	t.Parallel()
	s := start(t, nil)
	base := s.commit("start", map[string]string{"README.md": "Hello.\n"})
	got, err := run(s, "review", assess.ReviewProject, &reviewv1.ReviewProjectRequest{
		Change: &reviewv1.Change{Repository: repository, Base: base, Head: base}, Outline: s.edition(documents()),
	})
	if err != nil || len(got.Assessments) != 0 || len(s.judge.asked) != 0 {
		t.Errorf("review = %v, %v, asked %d times", got, err, len(s.judge.asked))
	}
}

func TestAReviewNeedsACompleteEdition(t *testing.T) {
	t.Parallel()
	touched := &reviewv1.Evidence{Difference: "+x\n"}
	for name, test := range map[string]struct {
		without, want string
		ref           *knowledgev1.Ref
	}{
		"no outline":    {want: "a pinned outline"},
		"other version": {ref: &knowledgev1.Ref{Item: project.Outline, Version: 7}, want: "no usable"},
		"no invariants": {without: "AGENTS.md", ref: &knowledgev1.Ref{Item: project.Outline, Version: 1}, want: "no invariants"},
		"no goal":       {without: "docs/roadmap.md", ref: &knowledgev1.Ref{Item: project.Outline, Version: 1}, want: "the-goal"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := start(t, nil)
			files := documents()
			delete(files, test.without)
			s.edition(files)
			_, err := run(s, "claims", assess.SelectClaims, &reviewv1.SelectClaimsRequest{Evidence: touched, Outline: test.ref})
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Errorf("error = %v, want %q", err, test.want)
			}
		})
	}
}

// failing is a Knowledge that loses some calls.
type failing struct {
	knowledgev1connect.KnowledgeServiceClient
	reads int // how many reads still work
}

func (f *failing) GetVersion(ctx context.Context, req *connect.Request[knowledgev1.GetVersionRequest]) (*connect.Response[knowledgev1.GetVersionResponse], error) {
	if f.reads--; f.reads < 0 {
		return nil, errors.New("a private response")
	}
	return f.KnowledgeServiceClient.GetVersion(ctx, req)
}

func (f *failing) PutVersion(context.Context, *connect.Request[knowledgev1.PutVersionRequest]) (*connect.Response[knowledgev1.PutVersionResponse], error) {
	return nil, errors.New("a private response")
}
