//go:build integration

package propose_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/anypb"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	decisionv1 "github.com/davecarr1024/denden/gen/denden/decision/v1"
	proposalv1 "github.com/davecarr1024/denden/gen/denden/proposal/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/cli"
	"github.com/davecarr1024/denden/internal/config"
	"github.com/davecarr1024/denden/internal/contract"
	"github.com/davecarr1024/denden/internal/decision"
	"github.com/davecarr1024/denden/internal/model"
	"github.com/davecarr1024/denden/internal/propose"
	"github.com/davecarr1024/denden/internal/testkit/dbtest"
	"github.com/davecarr1024/denden/internal/testkit/eventually"
	"github.com/davecarr1024/denden/internal/testkit/githubtest"
	"github.com/davecarr1024/denden/internal/testkit/servertest"
	"github.com/davecarr1024/denden/internal/work"
)

const limit = 30 * time.Second

// writer is a model that gives the same proposal each time, and chooses these parts.
type writer struct {
	output    string
	parts     string
	err       error
	questions chan string
}

func (writer) Name() string           { return "made-up" }
func (writer) MaxMicrodollars() int64 { return 1000 }

func (w writer) Ask(_ context.Context, question, schema string) (model.Answer, error) {
	if !json.Valid([]byte(schema)) {
		return model.Answer{}, errors.New("the schema is no JSON")
	}
	w.questions <- question
	output := w.output
	if strings.HasPrefix(question, "Somebody will propose") {
		output = w.parts
	}
	return model.Answer{Output: []byte(output), Usage: &taskv1.Usage{Microdollars: 1}}, w.err
}

const good = `{"reply": "Here it is.", "title": "Hear about decisions", "gain": "You hear at once.", "reason": "You wait less.",
	"drawback": "It can ring at night.", "risk": "low", "by_hand": "",
	"stages": [{"label": "A question waits", "new": false}, {"label": "The phone rings", "new": true}],
	"steps": [{"title": "Ring", "text": "Make it ring.", "may_change": ["internal/a_test.go"]}, {"title": "Stop", "text": "Make it stop.", "may_change": []}],
	"sources": ["docs/roadmap.md", "made/up.md"]}`

type system struct {
	t      *testing.T
	server *servertest.Server
	hub    *githubtest.GitHub
	asked  chan string
	db     *pgxpool.Pool
}

// start runs a server, and a worker that proposes with a model of this answer.
func start(t *testing.T, output string, err error) system {
	t.Helper()
	return startOn(t, "The plan.\n", writer{output: output, err: err})
}

// startOn is start for a project with this roadmap.
func startOn(t *testing.T, roadmap string, w writer) system {
	t.Helper()
	db := dbtest.New(t)
	s := system{
		t: t, hub: githubtest.New(t, map[string]string{"docs/roadmap.md": roadmap, "code.go": "package code\n"}), asked: make(chan string, 20),
		server: servertest.Start(t, dbtest.URL(db), map[string]string{config.HumanContracts: decision.Decide.Name}), db: db,
	}
	w.questions = s.asked
	worker := work.NewWorker("worker", s.server.Tasks, s.server.Logs.Logger(), propose.Implementations(
		w, "made-up-plan", propose.Repositories{Local: s.hub.Repositories})...)
	worker.Poll = 5 * time.Millisecond
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); worker.Run(ctx) }()
	t.Cleanup(func() { stop(); <-done })
	return s
}

func (s system) client() work.Client { return work.Client{Tasks: s.server.Tasks, CapMicrodollars: 1e6} }

func submit[In, Out proto.Message](s system, c contract.Contract[In, Out], in In) work.Handle[Out] {
	s.t.Helper()
	h, err := work.Submit(s.t.Context(), s.client(), "r", c, in)
	if err != nil {
		s.t.Fatal(err)
	}
	return h
}

func await[Out proto.Message](s system, h work.Handle[Out]) (Out, error) {
	ctx, cancel := context.WithTimeout(s.t.Context(), limit)
	defer cancel()
	return work.Await(ctx, s.client(), h)
}

func (s system) at(commit string) *changev1.Repository {
	return &changev1.Repository{Name: githubtest.Name, Commit: commit}
}

// answer waits for a question, answers it, and returns its brief.
func (s system) answer(response *decisionv1.Response) *decisionv1.Brief {
	s.t.Helper()
	brief, err := s.try(response)
	if err != nil {
		s.t.Fatal(err)
	}
	return brief
}

// try is answer for a response that may be refused.
func (s system) try(response *decisionv1.Response) (*decisionv1.Brief, error) {
	s.t.Helper()
	var waiting *taskv1.Task
	eventually.Within(s.t, limit, "a question", func() error {
		listed, err := s.server.Tasks.List(s.t.Context(), connect.NewRequest(&taskv1.ListRequest{WaitingForPerson: true}))
		if err != nil {
			return err
		}
		if len(listed.Msg.Tasks) != 1 {
			return errors.New("nothing waits")
		}
		waiting = listed.Msg.Tasks[0]
		return nil
	})
	asked, value := &decisionv1.DecideRequest{}, &anypb.Any{}
	if err := errors.Join(waiting.CompleteInput.UnmarshalTo(asked), value.MarshalFrom(response)); err != nil {
		s.t.Fatal(err)
	}
	_, err := s.server.Tasks.Answer(s.t.Context(), connect.NewRequest(&taskv1.AnswerRequest{Id: waiting.Id, By: "dave", ContractVersion: decision.Decide.Version, Value: value}))
	return asked.Brief, err
}

// unsure is a model's answer to a request that it cannot tell the meaning of.
const unsure = `{"question": "Which bell should ring?", "reply": "", "title": "", "gain": "", "reason": "", "drawback": "",
	"risk": "low", "by_hand": "", "stages": [], "sources": [], "steps": []}`

func TestARequestThatIsNotUnderstoodIsAskedAbout(t *testing.T) {
	t.Parallel()
	s := start(t, unsure, nil)
	h := submit(s, propose.Propose, &proposalv1.ProposeRequest{Repository: s.at(s.hub.Base), Wish: "bell thing"})

	brief := s.answer(&decisionv1.Response{Text: "The one at the door."})
	if brief.Title != "Denden does not understand this request" || brief.Summary != "Which bell should ring?" ||
		len(brief.Sections) != 1 || brief.Sections[0].Text != "bell thing" || len(brief.Facts) != 0 ||
		len(brief.Options) != 1 || brief.Options[0].Key != "no" {
		t.Errorf("got the brief %v", brief)
	}
	if _, err := s.try(&decisionv1.Response{Choice: "yes"}); err == nil {
		t.Error("a yes to a question was taken")
	}
	s.answer(&decisionv1.Response{Choice: "no"})

	got, err := await(s, h)
	if err != nil || got.Approved || got.Proposal.GetQuestion() != "Which bell should ring?" || len(got.Proposal.GetSteps()) != 0 {
		t.Errorf("got %v, %v", got, err)
	}
	if len(s.asked) != 2 {
		t.Fatalf("the model was asked %d times", len(s.asked))
	}
	<-s.asked
	second := <-s.asked
	for _, shown := range []string{"bell thing", "Which bell should ring?", "The one at the door."} {
		if !strings.Contains(second, shown) {
			t.Errorf("the model was not shown %q", shown)
		}
	}
}

func TestAQuestionIsNeverApproved(t *testing.T) {
	t.Parallel()
	s := start(t, good, nil)
	question := &proposalv1.Proposal{Question: "Which bell?"}
	yes := &decisionv1.Response{Choice: "yes"}
	got, err := await(s, submit(s, propose.FollowUp, &proposalv1.FollowUpRequest{Proposal: question, Response: yes}))
	if err != nil || got.Approved {
		t.Errorf("got %v, %v", got, err)
	}
	decided := &proposalv1.Decided{Approved: true, Proposal: question}
	for name, err := range map[string]error{
		"Propose":  refusal(t, propose.Propose, &proposalv1.ProposeRequest{}, decided),
		"FollowUp": refusal(t, propose.FollowUp, &proposalv1.FollowUpRequest{}, decided),
	} {
		if err == nil || !strings.Contains(err.Error(), "never approved") {
			t.Errorf("%s gave %v", name, err)
		}
	}
}

func TestADraftThatAsksIsJustTheQuestion(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		wish     string
		proposal *proposalv1.Proposal
		want     string
	}{
		"just the question": {"bell thing", &proposalv1.Proposal{Question: "Which bell?"}, ""},
		"with steps": {"bell thing", &proposalv1.Proposal{Question: "Which bell?", Steps: []*proposalv1.Step{{Title: "Ring", Text: "Make it ring."}}},
			"nothing of a proposal"},
		"without a request": {"", &proposalv1.Proposal{Question: "Which bell?"}, "no request"},
		"blank":             {"bell thing", &proposalv1.Proposal{Question: " "}, "is empty"},
		"too long":          {"bell thing", &proposalv1.Proposal{Question: strings.Repeat("x", 701)}, "more than 700 bytes"},
	} {
		err := refusal(t, propose.DraftProposal, &proposalv1.DraftProposalRequest{Wish: test.wish}, test.proposal)
		if (err == nil) != (test.want == "") || err != nil && !strings.Contains(err.Error(), test.want) {
			t.Errorf("%s: got %v, want %q", name, err, test.want)
		}
	}
}

func TestAPersonTalksAboutAProposalUntilTheyDecide(t *testing.T) {
	t.Parallel()
	s := start(t, good, nil)
	var out bytes.Buffer
	person := cli.CLI{Tasks: s.server.Tasks, Out: &out, Now: time.Now, Command: "denden", MaxCap: cli.MaxCap}
	if err := person.Run(t.Context(), "propose", []string{"-cap", "1", "-key", "r", githubtest.Name + "@" + s.hub.Base, "ringing"}); err != nil {
		t.Fatal(err)
	}

	brief := s.answer(&decisionv1.Response{Defer: true})
	again := s.answer(&decisionv1.Response{TellMore: true, Text: "Does it cost anything?"})
	s.answer(&decisionv1.Response{Defer: true, Text: "Only by day."})
	s.answer(&decisionv1.Response{Text: "Make it quieter."})
	s.answer(&decisionv1.Response{Choice: "yes", Text: "But softly."})

	got, err := await(s, work.Handle[*proposalv1.Decided]{ID: "r"})
	if err != nil || !got.Approved || got.Note != "But softly." || len(got.Proposal.GetSteps()) != 2 {
		t.Errorf("got %v, %v", got, err)
	}
	if !proto.Equal(brief, again) {
		t.Errorf("after a deferral the question was %v, not %v", again, brief)
	}
	if brief.Facts[0].Value != "2 changes" || brief.Facts[2].Value != "$24 counted" || brief.Facts[3].Value != "Nothing" || !strings.Contains(brief.Sections[2].Details[0].Text, "internal/a_test.go") {
		t.Errorf("got the brief %v", brief)
	}
	if want := "https://github.com/" + githubtest.Name + "/blob/" + s.hub.Base + "/docs/roadmap.md"; len(brief.Links) != 1 || brief.Links[0].GetUrl() != want {
		t.Errorf("got the links %v", brief.Links)
	}
	if len(s.asked) != 3 {
		t.Fatalf("the model was asked %d times", len(s.asked))
	}
	first, second, third := <-s.asked, <-s.asked, <-s.asked
	for _, shown := range []string{"about this:\n\nringing", "# File docs/roadmap.md\n\nThe plan.", "\ncode.go\n"} {
		if !strings.Contains(first, shown) {
			t.Errorf("the model was not shown %q", shown)
		}
	}
	if strings.Contains(first, "You have proposed") || !strings.Contains(second, "Tell me more before I decide") || !strings.Contains(second, "Does it cost anything?") ||
		!strings.Contains(third, "Does it cost anything?") || !strings.Contains(third, "Only by day.") || !strings.Contains(third, "Make it quieter.") {
		t.Errorf("the model was asked again with:\n%s", third)
	}
}

func TestANoEndsAProposal(t *testing.T) {
	t.Parallel()
	one := strings.ReplaceAll(good, `, {"title": "Stop", "text": "Make it stop.", "may_change": []}`, "")
	s := start(t, strings.ReplaceAll(one, `"by_hand": ""`, `"by_hand": "Tap Allow"`), nil)
	h := submit(s, propose.Propose, &proposalv1.ProposeRequest{Repository: s.at(s.hub.Base)})

	brief := s.answer(&decisionv1.Response{Choice: "no"})

	got, err := await(s, h)
	if err != nil || got.Approved || got.Proposal.GetTitle() != "Hear about decisions" {
		t.Errorf("got %v, %v", got, err)
	}
	if brief.Facts[0].Value != "1 change" || brief.Facts[3].Value != "Tap Allow" {
		t.Errorf("got the facts %v", brief.Facts)
	}
}

func TestAQuestionIsNotAskedForEver(t *testing.T) {
	t.Parallel()
	s := start(t, good, nil)
	h := submit(s, propose.Propose, &proposalv1.ProposeRequest{Repository: s.at(s.hub.Base)})
	for range 12 {
		s.answer(&decisionv1.Response{Defer: true, Text: "Not today."})
	}
	got, err := await(s, h)
	if err != nil || got.Approved || !propose.Unanswered(got) || !strings.Contains(got.Note, "asked 12 times") || !strings.Contains(got.Note, "Not today.") {
		t.Errorf("got %v, %v", got, err)
	}
}

// It is refused whoever wrote it.
func TestAProposalThatNobodyCanDecideOnIsNotTaken(t *testing.T) {
	t.Parallel()
	steps := func(n int) (all []*proposalv1.Step) {
		for range n {
			all = append(all, &proposalv1.Step{Title: "Ring", Text: "Make it ring."})
		}
		return all
	}
	for want, spoil := range map[string]func(*proposalv1.Proposal){
		"":                     func(*proposalv1.Proposal) {},
		"from 1 to 5 steps":    func(p *proposalv1.Proposal) { p.Steps = steps(6) },
		"at most 7 stages":     func(p *proposalv1.Proposal) { p.Stages = make([]*decisionv1.Stage, 8) },
		"how high its risk is": func(p *proposalv1.Proposal) { p.Risk = decisionv1.Level_LEVEL_UNSPECIFIED },
		"more than 700 bytes":  func(p *proposalv1.Proposal) { p.Reply = strings.Repeat("x", 701) },
		"is empty":             func(p *proposalv1.Proposal) { p.Reason = " " },
		"the text of step 2":   func(p *proposalv1.Proposal) { p.Steps[1].Text = "" },
		"longer than a line":   func(p *proposalv1.Proposal) { p.Steps[0].Title = "Ring\nring" },
		"at most 12 dollars":   func(p *proposalv1.Proposal) { p.StepCap = 13 },
		`no file "made/up.md"`: func(p *proposalv1.Proposal) { p.Sources = []string{"made/up.md"} },
	} {
		proposal := &proposalv1.Proposal{
			Title: "Hear", Gain: "You hear.", Reason: "You wait.", Drawback: "It rings.", Risk: decisionv1.Level_LEVEL_LOW,
			Stages: []*decisionv1.Stage{{Label: "It rings"}}, Steps: steps(2), StepCap: 12, Sources: []string{"a.md"},
		}
		spoil(proposal)
		if err := refusal(t, propose.DraftProposal, &proposalv1.DraftProposalRequest{Project: &proposalv1.Project{Files: []string{"a.md"}}}, proposal); (err == nil) != (want == "") || err != nil && !strings.Contains(err.Error(), want) {
			t.Errorf("got %v, want %q", err, want)
		}
	}
}

// What follows a response knows only yes and no.
func TestAProposalIsAnsweredWithYesOrNo(t *testing.T) {
	t.Parallel()
	brief := &decisionv1.Brief{Title: "Hear", Summary: "You hear.", Options: []*decisionv1.Option{{Key: "approve", Label: "Approve"}, {Key: "no", Label: "No"}}}
	if err := refusal(t, propose.BriefProposal, &proposalv1.BriefProposalRequest{}, brief); err == nil || !strings.Contains(err.Error(), `"yes" or "no"`) {
		t.Errorf("got %v", err)
	}
	asks := &proposalv1.BriefProposalRequest{Proposal: &proposalv1.Proposal{Question: "Which bell?"}}
	brief.Options[0].Key = "yes"
	if err := refusal(t, propose.BriefProposal, asks, brief); err == nil || !strings.Contains(err.Error(), `the one option "no"`) {
		t.Errorf("got %v", err)
	}
}

// refusal says why a value does not keep a contract, or nothing.
func refusal[In, Out proto.Message](t *testing.T, c contract.Contract[In, Out], in In, out Out) error {
	t.Helper()
	input, inputErr := anypb.New(in)
	output, outputErr := anypb.New(out)
	if err := errors.Join(inputErr, outputErr); err != nil {
		t.Fatal(err)
	}
	_, err := c.CheckOutput(input, output)
	return err
}

func TestWhatCannotBeProposedFails(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		output string
		err    error
		want   string
	}{
		"a bad proposal": {strings.Replace(good, "You wait less.", " ", 1), nil, "is empty"},
		"no answer":      {good, errors.New("the model is away"), "the model is away"},
		// The draft below is asked for without a request.
		"unasked": {unsure, nil, "no request to ask"},
	} {
		s := start(t, test.output, test.err)
		if _, err := await(s, submit(s, propose.DraftProposal, &proposalv1.DraftProposalRequest{Project: &proposalv1.Project{}})); err == nil || !strings.Contains(err.Error(), test.want) {
			t.Errorf("%s gave %v", name, err)
		}
	}
}

func TestNothingIsDecidedWithoutAProposal(t *testing.T) {
	t.Parallel()
	s := start(t, good, nil)
	yes := &decisionv1.Response{Choice: "yes"}
	if _, err := await(s, submit(s, propose.FollowUp, &proposalv1.FollowUpRequest{Response: yes})); err == nil || !strings.Contains(err.Error(), "there is no proposal") {
		t.Errorf("got %v", err)
	}
	brief, err := work.Submit(t.Context(), s.client(), "brief", propose.BriefProposal, &proposalv1.BriefProposalRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := await(s, brief); err == nil || !strings.Contains(err.Error(), "there is no proposal") {
		t.Errorf("got %v", err)
	}
}

func TestAProjectThatCannotBeReadSaysWhy(t *testing.T) {
	t.Parallel()
	s := start(t, good, nil)
	s.hub.Commit("docs/roadmap.md", strings.Repeat("long\n", 200_000))
	for name, test := range map[string]struct {
		in   *proposalv1.GatherProjectRequest
		want string
	}{
		"too long":  {&proposalv1.GatherProjectRequest{Repository: s.at(s.hub.Base), Documents: []string{"docs/roadmap.md"}}, "the project cannot be read"},
		"no commit": {&proposalv1.GatherProjectRequest{Repository: s.at("main")}, "full ID"},
	} {
		h, err := work.Submit(t.Context(), s.client(), strings.ReplaceAll(name, " ", "-"), propose.GatherProject, test.in)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := await(s, h); err == nil || !strings.Contains(err.Error(), test.want) {
			t.Errorf("%s gave %v", name, err)
		}
	}
}

func TestWrongArgumentsForAProposalAreRefused(t *testing.T) {
	t.Parallel()
	person := cli.CLI{Now: time.Now, MaxCap: cli.MaxCap}
	for args, want := range map[string]string{
		"-nope a": "wrong arguments", "-cap 1": "wrong arguments", "-cap 1 a b c": "wrong arguments", "a": "-cap", "-cap 1 a": "owner/name",
	} {
		if err := person.Run(t.Context(), "propose", strings.Fields(args)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q gave %v", args, err)
		}
	}
}
