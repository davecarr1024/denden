//go:build integration

package propose_test

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/anypb"
	"google.golang.org/protobuf/types/known/timestamppb"

	decisionv1 "github.com/davecarr1024/denden/gen/denden/decision/v1"
	proposalv1 "github.com/davecarr1024/denden/gen/denden/proposal/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/config"
	"github.com/davecarr1024/denden/internal/decision"
	"github.com/davecarr1024/denden/internal/propose"
	"github.com/davecarr1024/denden/internal/task"
	"github.com/davecarr1024/denden/internal/testkit/dbtest"
	"github.com/davecarr1024/denden/internal/testkit/eventually"
	"github.com/davecarr1024/denden/internal/testkit/githubtest"
	"github.com/davecarr1024/denden/internal/testkit/servertest"
	"github.com/davecarr1024/denden/internal/trouble"
	"github.com/davecarr1024/denden/internal/work"
)

const week = 7 * 24 * time.Hour

// boxed starts a request as the box does, and returns its key.
func (s system) boxed(wish string) string {
	s.t.Helper()
	key := propose.NewWishKey()
	box := work.Client{Tasks: s.server.Tasks, CapMicrodollars: 1e6, Origin: &taskv1.Origin{Kind: "box"}}
	if _, err := work.Submit(s.t.Context(), box, key, propose.Propose, &proposalv1.ProposeRequest{Repository: s.at(s.hub.Base), Wish: wish}); err != nil {
		s.t.Fatal(err)
	}
	return key
}

// question waits for the one task that waits for a person.
func (s system) question() (found *taskv1.Task) {
	s.t.Helper()
	eventually.Within(s.t, limit, "a question", func() error {
		listed, err := s.server.Tasks.List(s.t.Context(), connect.NewRequest(&taskv1.ListRequest{WaitingForPerson: true}))
		if err != nil {
			return err
		}
		if len(listed.Msg.Tasks) != 1 {
			return errors.New("nothing waits")
		}
		found = listed.Msg.Tasks[0]
		return nil
	})
	return found
}

func (s system) read(id string) *taskv1.Task {
	s.t.Helper()
	got, err := s.server.Tasks.Get(s.t.Context(), connect.NewRequest(&taskv1.GetRequest{Id: id}))
	if err != nil {
		s.t.Fatal(err)
	}
	return got.Msg.Task
}

func (s system) history(root string) []*taskv1.Transition {
	s.t.Helper()
	got, err := s.server.Tasks.History(s.t.Context(), connect.NewRequest(&taskv1.HistoryRequest{Root: root}))
	if err != nil {
		s.t.Fatal(err)
	}
	return got.Msg.Transitions
}

// tree returns every task of a request.
func (s system) tree(root string) (all []*taskv1.Task) {
	s.t.Helper()
	seen := map[string]bool{}
	for _, change := range s.history(root) {
		if !seen[change.Task] {
			seen[change.Task] = true
			all = append(all, s.read(change.Task))
		}
	}
	return all
}

// age moves the time at which a question lapses earlier, as if it had waited that
// much longer.
func (s system) age(id string, by time.Duration) {
	s.t.Helper()
	var record []byte
	stored := &taskv1.Task{}
	err := s.db.QueryRow(s.t.Context(), "SELECT record FROM tasks WHERE id = $1", id).Scan(&record)
	if err := errors.Join(err, proto.Unmarshal(record, stored)); err != nil {
		s.t.Fatal(err)
	}
	at := stored.ExpiresAt.AsTime().Add(-by)
	stored.ExpiresAt = timestamppb.New(at)
	record, err = proto.Marshal(stored)
	if err == nil {
		_, err = s.db.Exec(s.t.Context(), "UPDATE tasks SET record = $2, deadline = $3 WHERE id = $1", id, record, at)
	}
	if err != nil {
		s.t.Fatal(err)
	}
}

func attempts(tasks []*taskv1.Task) (n int) {
	for _, t := range tasks {
		n += len(t.Attempts)
	}
	return n
}

func TestAnUnansweredQuestionOfTheBoxLapsesAfterAWeek(t *testing.T) {
	t.Parallel()
	s := start(t, unsure, nil)
	key := s.boxed("bell thing")
	question := s.question()
	eventually.Within(t, limit, "the request to hand off", func() error {
		if s.read(key).State != taskv1.State_STATE_HANDED_OFF {
			return errors.New("it still runs")
		}
		return nil
	})
	var asked time.Time
	for _, change := range s.history(key) {
		if change.Task == question.Id && change.To == taskv1.State_STATE_READY {
			asked = change.At.AsTime()
		}
	}
	if got := question.ExpiresAt.AsTime().Sub(asked); got != week {
		t.Errorf("the question lapses %v after it was asked", got)
	}
	before := attempts(s.tree(key))

	s.age(question.Id, week+time.Second)
	eventually.Within(t, limit, "the request to end", func() error {
		if s.read(key).State != taskv1.State_STATE_CANCELLED {
			return errors.New("it has not ended")
		}
		return nil
	})

	root, in := s.read(key), &proposalv1.ProposeRequest{}
	if why := root.Outcome.GetFailure().GetExplanation(); why != task.Lapsed {
		t.Errorf("it ended because %q", why)
	}
	if err := root.Input.UnmarshalTo(in); err != nil || in.Wish != "bell thing" {
		t.Errorf("the request reads %q, %v", in.Wish, err)
	}
	all := s.tree(key)
	for _, one := range all {
		if !task.Final(one.State) {
			t.Errorf("%s is still %s", one.Id, one.State)
		}
	}
	for _, id := range []string{question.Id, key + "/follow-up"} {
		if got := s.read(id); got.State != taskv1.State_STATE_CANCELLED || len(got.Attempts) != 0 {
			t.Errorf("%s is %s after %d attempts", id, got.State, len(got.Attempts))
		}
	}
	if after := attempts(all); after != before || len(s.asked) != 1 {
		t.Errorf("there are %d attempts, not %d, and the model was asked %d times", after, before, len(s.asked))
	}
	if cases := trouble.Find(all, map[string]time.Time{}, time.Now(), false); len(cases) != 0 {
		t.Errorf("there is trouble: %v", cases)
	}

	value, err := anypb.New(&decisionv1.Response{Text: "The one at the door."})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.server.Tasks.Answer(t.Context(), connect.NewRequest(&taskv1.AnswerRequest{Id: question.Id, By: "dave", ContractVersion: decision.Decide.Version, Value: value})); err == nil {
		t.Error("a late answer was taken")
	}

	if status, body := servertest.Get(t, s.server.URL+"/for-you"); status != http.StatusOK || strings.Contains(body, key) {
		t.Errorf("For you = %d, want it without the request:\n%s", status, body)
	}
	if status, body := servertest.Get(t, s.server.URL+"/task?id="+key); status != http.StatusOK || !strings.Contains(body, "The question was not answered within a week.") {
		t.Errorf("the page of the request = %d:\n%s", status, body)
	}
}

func TestAnAnswerInTimeCountsAndEachQuestionHasItsOwnWeek(t *testing.T) {
	t.Parallel()
	s := start(t, unsure, nil)
	key := s.boxed("bell thing")
	first := s.question()
	s.age(first.Id, week-time.Minute)
	s.answer(&decisionv1.Response{Text: "The one at the door."})

	second := s.question()
	if !second.ExpiresAt.AsTime().After(first.ExpiresAt.AsTime()) {
		t.Errorf("the second question lapses at %v, the first at %v", second.ExpiresAt.AsTime(), first.ExpiresAt.AsTime())
	}
	s.age(second.Id, week-time.Minute)
	s.answer(&decisionv1.Response{Defer: true})

	third := s.question()
	if !third.ExpiresAt.AsTime().After(second.ExpiresAt.AsTime()) {
		t.Errorf("the question asked again lapses at %v", third.ExpiresAt.AsTime())
	}
	s.answer(&decisionv1.Response{Choice: "no"})
	if got, err := await(s, work.Handle[*proposalv1.Decided]{ID: key}); err != nil || got.Approved {
		t.Errorf("got %v, %v", got, err)
	}
}

// run has a worker offer these until the returned function is called.
func (s system) run(name string, offers ...work.Implementation) (stop func()) {
	worker := work.NewWorker(name, s.server.Tasks, s.server.Logs.Logger(), offers...)
	worker.Poll = 5 * time.Millisecond
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); worker.Run(ctx) }()
	stop = func() { cancel(); <-done }
	s.t.Cleanup(stop)
	return stop
}

// An upgrade can come after an attempt has asked and before it has handed off.
func TestAnAttemptGoesOnWithAQuestionThatWasAskedWithoutTheMark(t *testing.T) {
	t.Parallel()
	db := dbtest.New(t)
	s := system{
		t: t, hub: githubtest.New(t, map[string]string{"code.go": "package code\n"}), db: db,
		server: servertest.Start(t, dbtest.URL(db), map[string]string{config.HumanContracts: decision.Decide.Name}),
	}
	key := propose.NewWishKey()
	box := work.Client{Tasks: s.server.Tasks, CapMicrodollars: 1e6, Origin: &taskv1.Origin{Kind: "box"}}
	proposal := &proposalv1.Proposal{
		Title: "Hear", Gain: "You hear.", Reason: "You wait.", Drawback: "It rings.", Risk: decisionv1.Level_LEVEL_LOW,
		Stages: []*decisionv1.Stage{{Label: "It rings"}}, Steps: []*proposalv1.Step{{Title: "Ring", Text: "Make it ring."}}, StepCap: 12,
	}
	// Not now asks about the same proposal again, with no model.
	if _, err := work.Submit(t.Context(), box, key, propose.FollowUp, &proposalv1.FollowUpRequest{
		Request: &proposalv1.ProposeRequest{Repository: s.at(s.hub.Base), Wish: "ringing"}, Asked: 1,
		Proposal: proposal, Response: &decisionv1.Response{Defer: true},
	}); err != nil {
		t.Fatal(err)
	}
	// It asks as before questions could lapse, and stops before it hands off.
	stop := s.run("earlier", work.Implement(propose.FollowUp, "plan", "earlier",
		func(ctx context.Context, running *work.Task, in *proposalv1.FollowUpRequest) (work.Result[*proposalv1.Decided], error) {
			p := work.NewPlan(ctx, running)
			brief := work.Step(p, "brief", propose.BriefProposal, &proposalv1.BriefProposalRequest{
				Repository: in.Request.GetRepository(), Proposal: in.Proposal, Wish: in.Request.GetWish(),
			})
			work.Step(p, "decide", decision.Decide, &decisionv1.DecideRequest{}, work.Bind("brief", brief))
			return work.Result[*proposalv1.Decided]{}, errors.Join(p.Err, &work.Postponement{Delay: time.Second, WaitingFor: "an upgrade"})
		}))
	eventually.Within(t, limit, "the earlier attempt to end", func() error {
		if got := s.read(key).Attempts; len(got) == 0 || got[0].EndedAt == nil {
			return errors.New("it still runs")
		}
		return nil
	})
	stop()

	s.run("later", propose.Implementations(writer{}, "made-up-plan", propose.Repositories{Local: s.hub.Repositories})...)
	eventually.Within(t, limit, "the request to hand off", func() error {
		if s.read(key).State != taskv1.State_STATE_HANDED_OFF {
			return errors.New("it has not handed off")
		}
		return nil
	})
	if got := s.question(); got.Id != key+"/decide" || got.ExpiresAt != nil {
		t.Errorf("%s waits, and lapses at %v", got.Id, got.ExpiresAt.AsTime())
	}
	s.answer(&decisionv1.Response{Choice: "no"})
	if got, err := await(s, work.Handle[*proposalv1.Decided]{ID: key}); err != nil || got.Approved {
		t.Errorf("got %v, %v", got, err)
	}
}

func TestOtherQuestionsWaitWithoutALimit(t *testing.T) {
	t.Parallel()
	t.Run("a question about a request that is not from the box", func(t *testing.T) {
		t.Parallel()
		s := start(t, unsure, nil)
		submit(s, propose.Propose, &proposalv1.ProposeRequest{Repository: s.at(s.hub.Base), Wish: "bell thing"})
		if got := s.question(); got.ExpiresAt != nil {
			t.Errorf("it lapses at %v", got.ExpiresAt.AsTime())
		}
	})
	t.Run("a proposal about a request from the box", func(t *testing.T) {
		t.Parallel()
		s := start(t, good, nil)
		s.boxed("ringing")
		if got := s.question(); got.ExpiresAt != nil {
			t.Errorf("it lapses at %v", got.ExpiresAt.AsTime())
		}
	})
}
