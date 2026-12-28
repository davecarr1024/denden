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

// writer is a model that gives the same proposal each time.
type writer struct {
	output    string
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
	return model.Answer{Output: []byte(w.output), Usage: &taskv1.Usage{Microdollars: 1}}, w.err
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
}

// start runs a server, and a worker that proposes with a model of this answer.
func start(t *testing.T, output string, err error) system {
	t.Helper()
	s := system{
		t: t, hub: githubtest.New(t, map[string]string{"docs/roadmap.md": "The plan.\n", "code.go": "package code\n"}), asked: make(chan string, 20),
		server: servertest.Start(t, dbtest.URL(dbtest.New(t)), map[string]string{config.HumanContracts: decision.Decide.Name}),
	}
	worker := work.NewWorker("worker", s.server.Tasks, s.server.Logs.Logger(), propose.Implementations(
		writer{output: output, err: err, questions: s.asked}, "made-up-plan", propose.Repositories{Local: s.hub.Repositories})...)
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
	if _, err := s.server.Tasks.Answer(s.t.Context(), connect.NewRequest(&taskv1.AnswerRequest{Id: waiting.Id, By: "dave", ContractVersion: 1, Value: value})); err != nil {
		s.t.Fatal(err)
	}
	return asked.Brief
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
	again := s.answer(&decisionv1.Response{MoreContext: true, Text: "Does it cost anything?"})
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
	first, second, third := <-s.asked, <-s.asked, <-s.asked
	for _, shown := range []string{"about this:\n\nringing", "# File docs/roadmap.md\n\nThe plan.", "\ncode.go\n"} {
		if !strings.Contains(first, shown) {
			t.Errorf("the model was not shown %q", shown)
		}
	}
	if strings.Contains(first, "You have proposed") || !strings.Contains(second, "Tell me more before I decide") || !strings.Contains(second, "Does it cost anything?") ||
		!strings.Contains(third, "Does it cost anything?") || !strings.Contains(third, "Make it quieter.") {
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
		s.answer(&decisionv1.Response{Defer: true})
	}
	got, err := await(s, h)
	if err != nil || got.Approved || !strings.Contains(got.Note, "asked 12 times") {
		t.Errorf("got %v, %v", got, err)
	}
}

func TestAProposalThatNobodyCanDecideOnIsNotTaken(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("x", 7000)
	for name, test := range map[string]struct{ old, now, want string }{
		"no steps":        {`"steps": [`, `"steps": [], "other": [`, "from 1 to 5 steps"},
		"many stages":     {`"stages": [`, `"stages": [{}, {}, {}, {}, {}, {}, `, "at most 7 stages"},
		"no risk":         {`"low"`, `"none"`, "how high its risk is"},
		"a long reply":    {"Here it is.", long, "more than 700 bytes"},
		"no reason":       {"You wait less.", " ", "is empty"},
		"an empty step":   {"Make it stop.", "", "the text of step 2"},
		"a title of two":  {`"Ring"`, `"Ring\nring"`, "longer than a line"},
		"no usable model": {"", "", "no answer"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var failure error
			if test.old == "" {
				failure = errors.New("no answer")
			}
			s := start(t, strings.Replace(good, test.old, test.now, 1), failure)
			h := submit(s, propose.DraftProposal, &proposalv1.DraftProposalRequest{Project: &proposalv1.Project{}})
			if _, err := await(s, h); err == nil || !strings.Contains(err.Error(), test.want) {
				t.Errorf("got %v, want %q", err, test.want)
			}
		})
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

// A step never counts more than the program allows, whoever writes the proposal.
func TestAStepCannotCountMoreThanTheLimit(t *testing.T) {
	t.Parallel()
	in, inErr := anypb.New(&proposalv1.DraftProposalRequest{})
	out, outErr := anypb.New(&proposalv1.Proposal{Steps: []*proposalv1.Step{{}}, StepCap: 13})
	if err := errors.Join(inErr, outErr); err != nil {
		t.Fatal(err)
	}
	if _, err := propose.DraftProposal.CheckOutput(in, out); err == nil || !strings.Contains(err.Error(), "at most 12 dollars") {
		t.Errorf("got %v", err)
	}
}
