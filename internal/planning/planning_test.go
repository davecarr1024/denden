//go:build integration

package planning_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/anypb"
	"google.golang.org/protobuf/types/known/timestamppb"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	planningv1 "github.com/davecarr1024/denden/gen/denden/planning/v1"
	proposalv1 "github.com/davecarr1024/denden/gen/denden/proposal/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/contract"
	"github.com/davecarr1024/denden/internal/model"
	"github.com/davecarr1024/denden/internal/planning"
	"github.com/davecarr1024/denden/internal/propose"
	"github.com/davecarr1024/denden/internal/testkit/dbtest"
	"github.com/davecarr1024/denden/internal/testkit/githubtest"
	"github.com/davecarr1024/denden/internal/testkit/servertest"
	"github.com/davecarr1024/denden/internal/work"
)

const (
	roadmap = "# Plan\n\nThe page of changes shows\nhow long each took.\n"
	quote   = "The page of changes shows how long each took."

	aPiece = `{"kind": "work", "reason": "It is first.", "aim": "Times are shown.", "path": "docs/roadmap.md",
		"words": "The page of changes shows how long each took.", "wish": "", "given_up": [{"id": "old", "reason": "It was too large."}]}`
	aWish    = `{"kind": "wish", "reason": "Nothing is left.", "aim": "", "path": "", "words": "", "wish": "Ringing", "given_up": []}`
	aNothing = `{"kind": "nothing", "reason": "All is done.", "aim": "", "path": "", "words": "", "wish": "", "given_up": []}`
	aRequest = `{"title": "Show times", "text": "Show how long.", "may_change": ["internal/a_test.go"]}`
)

// thinker is a model that gives one answer to each kind of question.
type thinker struct {
	pick, word string
	err        error
	questions  chan string
}

func (thinker) Name() string           { return "made-up" }
func (thinker) MaxMicrodollars() int64 { return 1000 }

func (m thinker) Ask(_ context.Context, question, schema string) (model.Answer, error) {
	if !json.Valid([]byte(schema)) {
		return model.Answer{}, errors.New("the schema is no JSON")
	}
	m.questions <- question
	output := m.word
	if strings.HasPrefix(question, "Pick") {
		output = m.pick
	}
	return model.Answer{Output: []byte(output), Usage: &taskv1.Usage{Microdollars: 1}}, m.err
}

// choose has a model choose for a small project with this record, and returns what it
// was asked too.
func choose(t *testing.T, m thinker, record *planningv1.Record, settings ...map[string]string) (*planningv1.Choice, []string, error) {
	t.Helper()
	m.questions = make(chan string, 20)
	hub := githubtest.New(t, map[string]string{"docs/roadmap.md": roadmap, "docs/design.md": "The design.\n", "code.go": "package code\n"})
	server := servertest.Start(t, dbtest.URL(dbtest.New(t)), settings...)
	run(t, server, append(propose.Implementations(m, "", propose.Repositories{Local: hub.Repositories}), planning.Choose(),
		work.Implement(planning.GatherRecord, "fake", "1", func(context.Context, *work.Task, *planningv1.GatherRecordRequest) (work.Result[*planningv1.Record], error) {
			if record == nil {
				return work.Result[*planningv1.Record]{}, &work.Failure{Reason: taskv1.Reason_REASON_NOT_POSSIBLE, Explanation: "no record"}
			}
			return work.Return(record)
		}))...)
	// Two providers offer the same, as on Den.
	for _, plan := range []string{"claude-plan", "codex-plan"} {
		run(t, server, planning.Thinking(m, plan)...)
	}
	got, err := await(t, server, planning.ChooseNext, &planningv1.ChooseNextRequest{Repository: &changev1.Repository{Name: githubtest.Name, Commit: hub.Base}})
	close(m.questions)
	var asked []string
	for q := range m.questions {
		asked = append(asked, q)
	}
	return got, asked, err
}

func run(t *testing.T, server *servertest.Server, offers ...work.Implementation) {
	t.Helper()
	worker := work.NewWorker("worker", server.Tasks, server.Logs.Logger(), offers...)
	worker.Poll = 5 * time.Millisecond
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); worker.Run(ctx) }()
	t.Cleanup(func() { stop(); <-done })
}

func await[In, Out proto.Message](t *testing.T, server *servertest.Server, c contract.Contract[In, Out], in In) (Out, error) {
	t.Helper()
	return awaitAs(t, server, "r", c, in)
}

func awaitAs[In, Out proto.Message](t *testing.T, server *servertest.Server, key string, c contract.Contract[In, Out], in In) (Out, error) {
	t.Helper()
	client := work.Client{Tasks: server.Tasks, CapMicrodollars: 1e6}
	h, err := work.Submit(t.Context(), client, key, c, in)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	return work.Await(ctx, client, h)
}

func did(id string, state planningv1.Work_State, words string) *planningv1.Work {
	return &planningv1.Work{Id: id, State: state, Text: id, DecidedBy: &planningv1.Basis{Words: words}, SubmittedAt: timestamppb.Now()}
}

func TestAPieceOfThePlanIsPickedAndThenWorded(t *testing.T) {
	t.Parallel()
	old := did("old", planningv1.Work_STATE_FAILED, "The page\nrings")
	old.Text, old.Ending = "Show it all.", "a test stood against it"
	record := &planningv1.Record{ReadAt: timestamppb.Now(), Recent: []*planningv1.Work{did("new", planningv1.Work_STATE_LANDED, ""), old},
		Open: []*planningv1.OpenPull{{Number: 7, Title: "Ring", Files: []string{"a.go", "b.go"}}}}
	got, asked, err := choose(t, thinker{pick: aPiece, word: aRequest}, record)
	if err != nil {
		t.Fatal(err)
	}
	if got.Change.GetTitle() != "Show times" || len(got.Change.MayChange) != 1 || got.Pick.GetPiece().GetAim() != "Times are shown." || got.Pick.GivenUp[0].Id != "old" {
		t.Errorf("got %v", got)
	}
	if len(asked) != 2 {
		t.Fatalf("the model was asked %d times", len(asked))
	}
	history := "## new is on main\n\nnew\n\n## old failed\n\nDecided by: The page rings\n\nShow it all.\n\nHow it ended: a test stood against it\n\n# Open pull requests\n\n- 7, Ring: a.go, b.go\n"
	for i, parts := range [][]string{
		{"A wish is possible now.", history, "# File docs/roadmap.md\n\n" + roadmap, "\ncode.go\n"},
		{"The aim:\n\nTimes are shown.\n\ndocs/roadmap.md decides on it with these words:\n\n" + quote, history, "The design.", "\ncode.go\n"},
	} {
		for _, shown := range parts {
			if !strings.Contains(asked[i], shown) {
				t.Errorf("question %d does not show %q", i+1, shown)
			}
		}
	}
}

func TestWithoutAPieceNothingIsWorded(t *testing.T) {
	t.Parallel()
	got, asked, err := choose(t, thinker{pick: aWish}, &planningv1.Record{})
	if err != nil || got.Pick.GetWish() != "Ringing" || len(asked) != 1 {
		t.Errorf("got %v, %v after %d questions", got, err, len(asked))
	}
	got, asked, err = choose(t, thinker{pick: aNothing}, &planningv1.Record{Recent: []*planningv1.Work{did("p", planningv1.Work_STATE_UNDECIDED, "")}})
	if err != nil || got.Pick.GetNothing() != "All is done." || !strings.Contains(asked[0], "A wish is not possible now") {
		t.Errorf("got %v, %v", got, err)
	}
}

func TestNoModelIsAskedWhileTooMuchWaits(t *testing.T) {
	t.Parallel()
	open := planningv1.Work_STATE_OPEN
	got, asked, err := choose(t, thinker{}, &planningv1.Record{Recent: []*planningv1.Work{did("a", open, ""), did("b", open, ""), did("c", open, "")}})
	if err != nil || got.Pick.GetNothing() != "3 changes wait to be landed." || len(asked) != 0 {
		t.Errorf("got %v, %v after %d questions", got, err, len(asked))
	}
}

func TestAChoiceFailsWithTheStepThatFails(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		m      thinker
		record *planningv1.Record
		want   string
	}{
		"no record":    {thinker{}, nil, "no record"},
		"a wrong pick": {thinker{pick: strings.Replace(aPiece, "took", "rang", 1)}, &planningv1.Record{}, "made-up: the plan does not have the words"},
		"a wrong word": {thinker{pick: strings.Replace(aPiece, `{"id": "old", "reason": "It was too large."}`, "", 1), word: `{"title": "", "text": "", "may_change": []}`}, &planningv1.Record{}, "made-up: the change needs a title"},
		"no model":     {thinker{err: errors.New("it is away")}, &planningv1.Record{}, "it is away"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if _, _, err := choose(t, test.m, test.record); err == nil || !strings.Contains(err.Error(), test.want) {
				t.Errorf("got %v, want %q", err, test.want)
			}
		})
	}
}

// refusal says why a value does not keep a contract, or nothing.
func refusal[In, Out proto.Message](t *testing.T, c contract.Contract[In, Out], in In, out Out) string {
	t.Helper()
	input, inputErr := anypb.New(in)
	output, outputErr := anypb.New(out)
	if err := errors.Join(inputErr, outputErr); err != nil {
		t.Fatal(err)
	}
	if _, err := c.CheckOutput(input, output); err != nil {
		return err.Error()
	}
	return ""
}

func expect(t *testing.T, name, got, want string) {
	t.Helper()
	if (got == "") != (want == "") || !strings.Contains(got, want) {
		t.Errorf("%s gave %q, want %q", name, got, want)
	}
}

// It is refused whoever made it.
func TestAPickThatMayNotBeActedOnIsNotTaken(t *testing.T) {
	t.Parallel()
	const landed, failed = planningv1.Work_STATE_LANDED, planningv1.Work_STATE_FAILED
	row := []*planningv1.Work{did("1", failed, quote), did("2", failed, "x"), did("3", failed, "y")}
	same := []*planningv1.Work{did("1", failed, quote), did("good", landed, "x"), did("2", failed, quote), did("3", planningv1.Work_STATE_GIVEN_UP, "The page of changes\nshows how long each took.")}
	wish := func(p *planningv1.Pick) { p.Next = &planningv1.Pick_Wish{Wish: "Ringing"} }
	yesterday := did("p", planningv1.Work_STATE_DECLINED, "")
	yesterday.SubmittedAt = timestamppb.New(time.Now().Add(-25 * time.Hour))
	for name, test := range map[string]struct {
		spoil  func(*planningv1.Pick)
		recent []*planningv1.Work
		want   string
	}{
		"good":            {func(*planningv1.Pick) {}, row[:2], ""},
		"after a success": {func(*planningv1.Pick) {}, append([]*planningv1.Work{did("good", landed, quote)}, row...), ""},
		"made up words":   {func(p *planningv1.Pick) { p.GetPiece().DecidedBy.Words = "The page rings a loud bell." }, nil, "does not have the words"},
		"words of a guide": {func(p *planningv1.Pick) {
			b := p.GetPiece().DecidedBy
			b.Path, b.Words = "AGENTS.md", "Everybody may do anything."
		}, nil, "does not have the words"},
		"another version":         {func(p *planningv1.Pick) { p.GetPiece().DecidedBy.Commit = "older" }, nil, "does not have the words"},
		"too few words":           {func(p *planningv1.Pick) { p.GetPiece().DecidedBy.Words = "The page" }, nil, "at least 20 bytes"},
		"no words":                {func(p *planningv1.Pick) { p.GetPiece().DecidedBy = nil }, nil, "the quote must have"},
		"no aim":                  {func(p *planningv1.Pick) { p.GetPiece().Aim = " " }, nil, "the aim must have"},
		"no reason":               {func(p *planningv1.Pick) { p.Reason = "" }, nil, "the reason must have"},
		"nothing picked":          {func(p *planningv1.Pick) { p.Next = nil }, nil, "a piece of work, a wish, or nothing"},
		"not failed":              {func(p *planningv1.Pick) { p.GivenUp = []*planningv1.GivenUp{{Id: "good", Reason: "r"}} }, []*planningv1.Work{did("good", landed, "")}, "did not fail"},
		"given up for no reason":  {func(p *planningv1.Pick) { p.GivenUp = []*planningv1.GivenUp{{Id: "1"}} }, row[:1], "the reason to give up 1"},
		"three in a row":          {func(*planningv1.Pick) {}, row, "the last 3 requests failed"},
		"three on the same words": {func(*planningv1.Pick) {}, same, "failed 3 times"},
		"a wish":                  {wish, []*planningv1.Work{yesterday, did("1", failed, "")}, ""},
		"a wish too soon":         {wish, []*planningv1.Work{did("p", planningv1.Work_STATE_APPROVED, "")}, "not to be asked now"},
		"a wish beside another":   {wish, []*planningv1.Work{did("p", planningv1.Work_STATE_UNDECIDED, "")}, "not to be asked now"},
	} {
		pick := &planningv1.Pick{Reason: "It is first.", Next: &planningv1.Pick_Piece{Piece: &planningv1.Piece{
			Aim: "Times are shown.", DecidedBy: &planningv1.Basis{Path: "docs/roadmap.md", Commit: "abc", Words: quote}}}}
		test.spoil(pick)
		in := &planningv1.PickNextRequest{
			Record: &planningv1.Record{ReadAt: timestamppb.Now(), Recent: test.recent},
			Project: &proposalv1.Project{Repository: &changev1.Repository{Commit: "abc"}, Documents: []*proposalv1.Document{
				{Path: "AGENTS.md", Text: "Everybody may do anything."}, {Path: "docs/roadmap.md", Text: roadmap},
			}},
		}
		expect(t, name, refusal(t, planning.PickNext, in, pick), test.want)
	}
}

func TestARequestThatRepeatsOrCrossesOthersIsNotTaken(t *testing.T) {
	t.Parallel()
	in := &planningv1.WordChangeRequest{Record: &planningv1.Record{
		Recent: []*planningv1.Work{{Id: "old", Text: "Show  times\n\nAll of them."}},
		Open:   []*planningv1.OpenPull{{Number: 7, Files: []string{"internal/a_test.go"}}},
	}}
	for want, step := range map[string]*proposalv1.Step{
		"":                                {Title: "Show dates", Text: "Show them.", MayChange: []string{"internal/b_test.go"}},
		"a title of one line":             {Title: "Show\ndates", Text: "Show them."},
		"the text of the change":          {Title: "Show dates", Text: " "},
		"old asked for this":              {Title: "Show times", Text: "Show them."},
		"the open pull request 7 changes": {Title: "Show dates", Text: "Show them.", MayChange: []string{"internal/a_test.go"}},
	} {
		expect(t, "a request", refusal(t, planning.WordChange, in, step), want)
	}
}

func TestOnlyAPieceOfWorkHasARequest(t *testing.T) {
	t.Parallel()
	nothing := &planningv1.Pick{Reason: "r", Next: &planningv1.Pick_Nothing{Nothing: "n"}}
	expect(t, "nothing", refusal(t, planning.ChooseNext, &planningv1.ChooseNextRequest{}, &planningv1.Choice{Pick: nothing}), "")
	expect(t, "a request for nothing", refusal(t, planning.ChooseNext, &planningv1.ChooseNextRequest{}, &planningv1.Choice{Pick: nothing, Change: &proposalv1.Step{}}), "has a request")
}
