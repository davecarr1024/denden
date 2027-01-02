package ask

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/anypb"
	"google.golang.org/protobuf/types/known/timestamppb"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/gen/denden/task/v1/taskv1connect"
	"github.com/davecarr1024/denden/internal/develop"
	"github.com/davecarr1024/denden/internal/publish"
	"github.com/davecarr1024/denden/internal/task"
	"github.com/davecarr1024/denden/internal/testkit/githubtest"
)

const (
	shownContract = "denden.change.v1.ChangeService.KeepLessons"
	otherContract = "denden.change.v1.ChangeService.Other"
	shownSucceeds = "Shows: " + shownContract + " succeeds"
	shownEnds     = `Shows: "the bell is stuck" ends`
)

// showing is a server with the tasks that it is given, at a time of its own, before
// a fake GitHub whose main holds a change that the build "old" does not.
type showing struct {
	taskv1connect.TaskServiceClient
	t           *testing.T
	hub         *githubtest.GitHub
	old, change string
	now         time.Time
	tasks       []*taskv1.Task
	ended       map[string]time.Time
	// down is the reading that fails.
	down string
	// lose makes the next comparison fail, and GitHub does not know ghost.
	lose  bool
	ghost string
	// ghosts counts how often GitHub was asked about it.
	ghosts int
	// histories counts how often the history of ask-1 was read.
	histories int
	// trees holds the requests whose tasks were listed, and "" for each list of requests.
	trees []string
	// clock is the desk's own.
	clock time.Time
	next  http.RoundTripper
}

func newShowing(t *testing.T) *showing {
	t.Helper()
	s := &showing{t: t, hub: githubtest.New(t, map[string]string{"docs/a.md": "a\n"}), now: time.Unix(10_000_000, 0), clock: time.Unix(0, 0),
		ended: map[string]time.Time{}, ghost: strings.Repeat("a", 40)}
	s.old = s.hub.Base
	s.hub.Commit("docs/a.md", "b\n")
	s.change = s.hub.Base
	return s
}

func (s *showing) RoundTrip(r *http.Request) (*http.Response, error) {
	if strings.Contains(r.URL.Path, "/compare/") {
		if s.lose {
			s.lose = false
			return nil, errors.New("the answer of GitHub was lost")
		}
		if strings.Contains(r.URL.Path, s.ghost) {
			s.ghosts++
			return &http.Response{StatusCode: http.StatusNotFound, Body: io.NopCloser(strings.NewReader("{}")), Request: r}, nil
		}
	}
	return s.next.RoundTrip(r)
}

// desk returns a desk that has just started, and so remembers nothing.
func (s *showing) desk() Desk {
	hub, app := s.hub.Client(), s.hub.App()
	s.next = hub.HTTP.Transport
	hub.HTTP = &http.Client{Transport: s}
	return Desk{Hub: hub, Login: app.Login, Tasks: s, Now: func() time.Time { return s.clock },
		landed: map[string]bool{}, looked: map[string]looked{}, built: map[[2]string]bool{}, planned: &planState{},
		shown: &showState{ended: map[string]time.Time{}}}
}

// said has the desk look once, and returns all that it has ever said.
func (s *showing) said(desk Desk) string {
	s.t.Helper()
	if err := desk.look(s.t.Context()); err != nil {
		s.t.Fatal(err)
	}
	return strings.Join(s.hub.Said(), "")
}

func (s *showing) List(_ context.Context, q *connect.Request[taskv1.ListRequest]) (*connect.Response[taskv1.ListResponse], error) {
	if q.Msg.Roots == (q.Msg.Root != "") {
		s.t.Errorf("listed the tasks of many requests at once: %v", q.Msg)
	}
	s.trees = append(s.trees, q.Msg.Root)
	if s.down == map[bool]string{true: "roots", false: "tasks"}[q.Msg.Roots] {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("no list"))
	}
	found := slices.Clone(s.tasks)
	if q.Msg.Roots {
		found = slices.DeleteFunc(found, func(t *taskv1.Task) bool { return strings.Contains(t.Id, "/") })
	} else {
		found = slices.DeleteFunc(found, func(t *taskv1.Task) bool { return task.Root(t.Id) != q.Msg.Root })
	}
	if limit := int(q.Msg.Limit); limit > 0 {
		found = found[:min(limit, len(found))]
	}
	return connect.NewResponse(&taskv1.ListResponse{Tasks: found, ReadAt: timestamppb.New(s.now)}), nil
}

func (s *showing) History(_ context.Context, q *connect.Request[taskv1.HistoryRequest]) (*connect.Response[taskv1.HistoryResponse], error) {
	if s.down == "History "+q.Msg.Root {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("no history"))
	}
	if q.Msg.Root == "ask-1" {
		s.histories++
	}
	answer := &taskv1.HistoryResponse{}
	if at, ok := s.ended[q.Msg.Root]; ok {
		answer.Transitions = []*taskv1.Transition{{Task: q.Msg.Root, To: taskv1.State_STATE_SUCCEEDED, At: timestamppb.New(at)}}
	}
	return connect.NewResponse(answer), nil
}

func (s *showing) pack(value proto.Message) *anypb.Any {
	s.t.Helper()
	packed, err := anypb.New(value)
	if err != nil {
		s.t.Fatal(err)
	}
	return packed
}

// asked adds the change ask-1, asked for on GitHub two days ago and on main an hour
// later.
func (s *showing) asked(lines ...string) {
	head := &changev1.Head{Repository: &changev1.Repository{Name: githubtest.Name, Commit: s.change}}
	s.tasks = append(s.tasks, &taskv1.Task{
		Id: "ask-1", Contract: develop.DevelopChange.Name, State: taskv1.State_STATE_SUCCEEDED,
		Origin: &taskv1.Origin{Kind: "github"}, SubmittedAt: timestamppb.New(s.now.Add(-48 * time.Hour)),
		Input: s.pack(&changev1.DevelopChangeRequest{Request: &changev1.ChangeRequest{
			Text: "Ring.\n\n" + strings.Repeat("Softly. ", 300) + "\n" + strings.Join(lines, "\n"), Repository: &changev1.Repository{Name: githubtest.Name},
		}}),
		Outcome: &taskv1.Outcome{Kind: &taskv1.Outcome_Value{Value: s.pack(&changev1.Developed{
			Checked: &changev1.Checked{Head: head, Result: changev1.Checked_RESULT_PASSED},
			End:     &changev1.Developed_PullRequest{PullRequest: &changev1.PullRequest{Number: 1, Url: "https://github.test/pull/1", Head: head}},
			Landing: &changev1.Landing{Commit: s.change},
		})}},
	})
	s.ended["ask-1"] = s.now.Add(-47 * time.Hour)
}

// many adds a request with so many tasks that none is read after it.
func (s *showing) many(id string) {
	s.tasks = append(s.tasks, &taskv1.Task{Id: id})
	for i := range showsRead {
		s.tasks = append(s.tasks, &taskv1.Task{Id: fmt.Sprintf("%s/%d", id, i)})
	}
}

// ran adds a task with one attempt, which failed if it has an explanation.
func (s *showing) ran(id, contract, build string, ago time.Duration, explanation string) *taskv1.Task {
	state, attempt := taskv1.State_STATE_SUCCEEDED, taskv1.AttemptState_ATTEMPT_STATE_SUCCEEDED
	if explanation != "" {
		state, attempt = taskv1.State_STATE_FAILED, taskv1.AttemptState_ATTEMPT_STATE_FAILED
	}
	made := &taskv1.Task{Id: id, Contract: contract, State: state, Origin: &taskv1.Origin{Kind: "github"}, Attempts: []*taskv1.Attempt{
		{Build: build, State: attempt, StartedAt: timestamppb.New(s.now.Add(-ago)),
			EndedAt: timestamppb.New(s.now.Add(time.Minute - ago)), Explanation: explanation},
	}}
	s.tasks = append(s.tasks, made)
	return made
}

func TestShowsSaysWhatWasSeenOfEachLine(t *testing.T) {
	t.Parallel()
	const stuck = "it says the bell\nis stuck again"
	for name, test := range map[string]struct {
		line string
		run  func(s *showing)
		want string // Empty if nothing is said yet.
	}{
		"succeeded": {shownSucceeds, func(s *showing) {
			s.ran("ask-5", shownContract, s.change, time.Hour, "")
			s.ran("ask-6", shownContract, s.change, time.Hour, "")
		},
			"Seen to work: a task of this contract succeeded on a build with the change, such as ask-5."},
		"no such task": {shownSucceeds, func(s *showing) { s.ran("ask-5", otherContract, s.change, 25*time.Hour, "") },
			"Not seen to work: no such task ran"},
		"failed": {shownSucceeds, func(s *showing) { s.ran("ask-5", shownContract, s.change, 25*time.Hour, "no") },
			"ran on a build with the change: 1. None succeeded in such an attempt, and failed in one: 1, such as ask-5."},
		"failed only on an older build": {shownSucceeds, func(s *showing) {
			made := s.ran("ask-5", shownContract, s.change, 25*time.Hour, "not now")
			made.Attempts[0].State = taskv1.AttemptState_ATTEMPT_STATE_POSTPONED
			made.Attempts = append(made.Attempts, &taskv1.Attempt{Build: s.old, State: taskv1.AttemptState_ATTEMPT_STATE_FAILED,
				StartedAt: timestamppb.New(s.now.Add(-time.Hour))})
		}, "None succeeded in such an attempt, and failed in one: 0."},
		"failed only after the change ran": {shownEnds, func(s *showing) {
			made := s.ran("ask-4", shownContract, s.old, 50*time.Hour, stuck)
			made.Attempts[0].EndedAt = timestamppb.New(s.now.Add(-time.Hour))
			s.ran("ask-5", shownContract, s.change, 25*time.Hour, "")
		}, leftOpen},
		"not yet succeeded": {shownSucceeds, func(s *showing) { s.ran("ask-5", otherContract, s.change, 23*time.Hour, "") }, ""},
		"older build": {shownSucceeds, func(s *showing) {
			s.ran("ask-5", shownContract, s.old, time.Hour, "")
			s.ran("ask-6", otherContract, s.change, 25*time.Hour, "")
		}, "no such task ran"},
		"no build that counts": {shownSucceeds, func(s *showing) {
			for i, build := range []string{"", "unknown", s.ghost, s.old} {
				s.ran(fmt.Sprintf("ask-%d", i+5), shownContract, build, 25*time.Hour, "")
			}
		}, ""},
		"ended": {shownEnds, func(s *showing) {
			s.ran("ask-4", shownContract, s.old, 50*time.Hour, stuck)
			s.ran("ask-5", shownContract, s.change, 25*time.Hour, "")
		}, "succeeded, such as ask-5."},
		"goes on": {shownEnds, func(s *showing) { s.ran("ask-5", shownContract, s.change, time.Hour, stuck) },
			"Not seen to work: it goes on. An attempt on a build with the change failed with these words, such as ask-5."},
		"never failed before": {shownEnds, func(s *showing) { s.ran("ask-5", shownContract, s.change, 25*time.Hour, "") },
			leftOpen},
		"failed since, in private": {shownEnds, func(s *showing) {
			s.ran("ask-4", shownContract, s.old, 50*time.Hour, stuck)
			s.ran("wish-x", shownContract, s.change, 2*time.Hour, stuck).Origin.Kind = "box"
			s.ran("ask-5", shownContract, s.change, 25*time.Hour, "")
		}, leftOpen},
		"failed before, in private": {shownEnds, func(s *showing) {
			s.ran("wish-x", shownContract, s.old, 50*time.Hour, stuck).Origin.Kind = "box"
			s.ran("ask-5", shownContract, s.change, 25*time.Hour, "")
		}, leftOpen},
		"failed since, on a build that GitHub does not know": {shownEnds, func(s *showing) {
			s.ran("ask-4", shownContract, s.old, 50*time.Hour, stuck)
			s.ran("ask-5", shownContract, s.change, 25*time.Hour, "")
			s.ran("ask-6", shownContract, s.ghost, 2*time.Hour, stuck)
		}, leftOpen},
		"failed since, without a build": {shownEnds, func(s *showing) {
			s.ran("ask-4", shownContract, s.old, 50*time.Hour, stuck)
			s.ran("ask-5", shownContract, s.change, 25*time.Hour, "")
			s.ran("ask-6", shownContract, "", 2*time.Hour, stuck)
		}, leftOpen},
		"failed at a time that is missing": {shownEnds, func(s *showing) {
			s.ran("ask-4", shownContract, s.old, 50*time.Hour, stuck).Attempts[0].EndedAt = nil
			s.ran("ask-5", shownContract, s.change, 25*time.Hour, "")
		}, leftOpen},
		"nothing succeeded": {shownEnds, func(s *showing) {
			s.ran("ask-4", shownContract, s.old, 50*time.Hour, stuck)
			s.ran("ask-5", otherContract, s.change, 25*time.Hour, "")
		}, "none of a contract that failed with them before succeeded"},
		"not yet ended":       {shownEnds, func(s *showing) { s.ran("ask-5", shownContract, s.change, 23*time.Hour, "") }, ""},
		"one line still open": {shownSucceeds + "\n" + shownEnds, func(s *showing) { s.ran("ask-5", shownContract, s.change, time.Hour, "") }, ""},
		"handed off": {shownSucceeds, func(s *showing) {
			made := s.ran("ask-5", shownContract, s.change, time.Hour, "")
			made.HandedOffTo, made.Attempts[0].State = "ask-5/next", taskv1.AttemptState_ATTEMPT_STATE_HANDED_OFF
		}, "Seen to work: a task of this contract succeeded on a build with the change, such as ask-5."},
		"postponed is no failure": {shownEnds, func(s *showing) {
			s.ran("ask-4", shownContract, s.old, 50*time.Hour, stuck)
			made := s.ran("ask-5", shownContract, s.change, 25*time.Hour, stuck)
			made.State, made.Attempts[0].State = taskv1.State_STATE_READY, taskv1.AttemptState_ATTEMPT_STATE_POSTPONED
			s.ran("ask-6", shownContract, s.change, 25*time.Hour, "")
		}, "succeeded, such as ask-6."},
		"never ran until the end": {shownSucceeds, func(s *showing) { s.ended["ask-1"] = s.now.Add(-71*time.Hour - time.Minute) },
			"Cannot be told: no attempt that was read ran"},
		"ran too late": {shownEnds, func(s *showing) {
			s.ended["ask-1"] = s.now.Add(-71*time.Hour - time.Minute)
			s.ran("ask-5", shownContract, s.change, time.Hour, "")
		}, "Cannot be told: Den first ran the change less than a day ago"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := newShowing(t)
			s.asked(test.line)
			test.run(s)
			got := s.said(s.desk())
			if test.want == "" && got != "" {
				t.Errorf("said %q", got)
			}
			if test.want != "" && (!strings.HasPrefix(got, "<!-- denden shows ask-1 -->\n") || !strings.Contains(got, test.line+"\n") || !strings.Contains(got, test.want)) {
				t.Errorf("%q is not in %q", test.want, got)
			}
		})
	}
}

func TestShowsNamesNoTaskOfAPrivateRequestAsEvidence(t *testing.T) {
	t.Parallel()
	s := newShowing(t)
	s.asked(shownSucceeds)
	s.ran("wish-x", shownContract, s.change, time.Hour, "").Origin.Kind = "box"
	if got := s.said(s.desk()); !strings.Contains(got, "Seen to work") || strings.Contains(got, "wish-x") {
		t.Errorf("said %q", got)
	}
}

func TestShowsSaysNothingOfAPrivateOrOldRequest(t *testing.T) {
	t.Parallel()
	for name, change := range map[string]func(s *showing){
		"private":   func(s *showing) { s.tasks[0].Origin.Kind = "box" },
		"old":       func(s *showing) { s.ended["ask-1"] = s.now.Add(-73 * time.Hour) },
		"not ended": func(s *showing) { delete(s.ended, "ask-1") },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := newShowing(t)
			s.asked(shownSucceeds)
			s.ran("ask-5", shownContract, s.change, time.Hour, "")
			change(s)
			if got := s.said(s.desk()); got != "" {
				t.Errorf("said %q", got)
			}
		})
	}
}

func TestShowsWaitsUntilTheChangeIsOnMain(t *testing.T) {
	t.Parallel()
	s := newShowing(t)
	s.asked(shownSucceeds)
	// The change is left to a person, and its pull request is open.
	head, hub := s.hub.Aside(), s.hub.Client()
	if err := hub.CreateBranch(githubtest.As(t.Context(), publish.PublishChange.Name, publish.PublishChange.Version), "topic", head); err != nil {
		t.Fatal(err)
	}
	if _, err := hub.CreatePull(t.Context(), "topic", "main", "Ring", ""); err != nil {
		t.Fatal(err)
	}
	made := &changev1.Developed{}
	if err := s.tasks[0].Outcome.GetValue().UnmarshalTo(made); err != nil {
		t.Fatal(err)
	}
	made.Checked.Head.Repository.Commit, made.GetPullRequest().Head.Repository.Commit, made.Landing = head, head, nil
	s.tasks[0].Outcome = &taskv1.Outcome{Kind: &taskv1.Outcome_Value{Value: s.pack(made)}}
	s.ran("ask-5", shownContract, head, time.Hour, "")
	if got := s.said(s.desk()); got != "" {
		t.Errorf("said %q before the change was on main", got)
	}
	made.Landing = &changev1.Landing{Commit: head}
	s.tasks[0].Outcome = &taskv1.Outcome{Kind: &taskv1.Outcome_Value{Value: s.pack(made)}}
	if got := s.said(s.desk()); !strings.Contains(got, "Seen to work") {
		t.Errorf("said %q", got)
	}
}

func TestShowsKeepsWhatImitatesAMarkInItsBlockAndCountsThreeLines(t *testing.T) {
	t.Parallel()
	s := newShowing(t)
	s.asked("Shows: ``` <!-- denden outcome 1 --> @someone succeeds", `Shows: "too short" ends`,
		shownSucceeds, shownSucceeds, shownSucceeds, "Shows: "+otherContract+" succeeds")
	s.ran("ask-5", shownContract, s.change, time.Hour, "")
	got := s.said(s.desk())
	if !strings.HasPrefix(got, "<!-- denden shows ask-1 -->\n```text\n") || strings.Count(got, "```") != 2 ||
		!strings.Contains(got, "<!-- denden outcome 1 --> @\u200bsomeone") || strings.Count(got, "Not checked") != 1 ||
		strings.Count(got, "Seen to work") != 3 || strings.Contains(got, "too short") || strings.Contains(got, otherContract) {
		t.Errorf("said %q", got)
	}
}

func TestShowsSaysALineCannotBeRead(t *testing.T) {
	t.Parallel()
	s := newShowing(t)
	s.asked("Shows: it works")
	if got := s.said(s.desk()); !strings.Contains(got, "neither form") || !strings.Contains(got, "Shows: it works") {
		t.Errorf("said %q", got)
	}
}

func TestShowsSaysNothingTwice(t *testing.T) {
	t.Parallel()
	s := newShowing(t)
	s.asked(shownSucceeds)
	s.ran("ask-5", shownContract, s.change, time.Hour, "")
	// The comment is made, and the answer is lost.
	s.hub.LoseAnswers(1)
	if err := s.desk().look(t.Context()); err == nil {
		t.Error("the lost answer was not noticed")
	}
	// A restart.
	s.said(s.desk())
	if said := s.hub.Said(); len(said) != 1 {
		t.Errorf("said %q", said)
	}
}

func TestShowsTriesAgainWhatCouldNotBeRead(t *testing.T) {
	t.Parallel()
	for _, down := range []string{"github", "roots", "tasks", "History ask-1", "History ask-0"} {
		t.Run(down, func(t *testing.T) {
			t.Parallel()
			s := newShowing(t)
			s.asked(shownSucceeds)
			s.ran("ask-5", shownContract, s.change, time.Hour, "")
			// More tasks than are read, of which the last one read is old.
			s.many("ask-0")
			s.ended["ask-0"] = s.now.Add(-100 * time.Hour)
			desk := s.desk()
			s.down, s.lose = down, down == "github"
			if err := desk.look(t.Context()); err == nil {
				t.Error("the failure was not noticed")
			}
			if said := s.hub.Said(); len(said) != 0 {
				t.Errorf("said %q", said)
			}
			s.down = ""
			if got := s.said(desk); got != "" {
				t.Errorf("looked again at once, and said %q", got)
			}
			s.clock = s.clock.Add(showsEvery)
			if got := s.said(desk); !strings.Contains(got, "Seen to work") {
				t.Errorf("said %q", got)
			}
		})
	}
}

func TestShowsGuessesNothingFromTasksThatWereNotRead(t *testing.T) {
	t.Parallel()
	const more = "Cannot be told: more has run"
	for name, test := range map[string]struct {
		line        string
		ago         time.Duration
		explanation string
		want        string // Empty if nothing is said yet.
		ended       time.Duration
	}{
		"a success holds":   {shownSucceeds, time.Hour, "", "Seen to work", 47 * time.Hour},
		"a failure holds":   {shownEnds, time.Hour, "the bell is stuck", "it goes on", 47 * time.Hour},
		"no success":        {shownSucceeds, 25 * time.Hour, "no", more, 47 * time.Hour},
		"no failure":        {shownEnds, 25 * time.Hour, "", more, 47 * time.Hour},
		"not yet a day ago": {shownSucceeds, 23 * time.Hour, "no", "", 47 * time.Hour},
		"until the end":     {shownSucceeds, 23 * time.Hour, "no", more, 71*time.Hour + time.Minute},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := newShowing(t)
			s.asked(test.line)
			s.ended["ask-1"] = s.now.Add(-test.ended)
			s.ran("ask-5", shownContract, s.change, test.ago, test.explanation)
			s.many("ask-0")
			// A request that was left out may have changed since the change was asked for.
			s.ended["ask-0"] = s.now.Add(-time.Hour)
			got := s.said(s.desk())
			if test.want == "" && got != "" || !strings.Contains(got, test.want) || strings.Contains(got, "Not seen to work: no") {
				t.Errorf("%q is not in %q", test.want, got)
			}
		})
	}
}

func TestShowsAsksOnceALookAboutABuildThatGitHubDoesNotKnow(t *testing.T) {
	t.Parallel()
	s := newShowing(t)
	s.asked(shownSucceeds)
	s.ran("ask-5", shownContract, s.ghost, time.Hour, "")
	s.ran("ask-6", shownContract, s.ghost, time.Hour, "")
	desk := s.desk()
	for look := 1; look <= 2; look++ {
		s.clock = s.clock.Add(showsEvery)
		s.said(desk)
		if s.ghosts != look {
			t.Errorf("asked %d times in %d looks", s.ghosts, look)
		}
	}
}

func TestShowsLooksAgainOnlyAfterAWhileAndRemembersWhenARequestEnded(t *testing.T) {
	t.Parallel()
	s := newShowing(t)
	s.asked(shownSucceeds)
	desk := s.desk()
	s.said(desk)
	s.ran("ask-5", shownContract, s.change, time.Hour, "")
	s.clock = s.clock.Add(showsEvery - time.Second)
	if got := s.said(desk); got != "" {
		t.Errorf("said %q too early", got)
	}
	s.clock = s.clock.Add(time.Second)
	if got := s.said(desk); !strings.Contains(got, "Seen to work") {
		t.Errorf("said %q", got)
	}
	if s.histories != 1 {
		t.Errorf("read the history %d times", s.histories)
	}
}

func TestShowsReadsWhatIsOverOnce(t *testing.T) {
	t.Parallel()
	s := newShowing(t)
	s.asked(shownSucceeds)
	s.ran("ask-5", otherContract, s.change, time.Hour, "")
	s.ran("ask-5/late", otherContract, s.change, time.Hour, "").Attempts[0].State = taskv1.AttemptState_ATTEMPT_STATE_ACTIVE
	s.ran("ask-6", otherContract, s.change, time.Hour, "")
	going := s.ran("ask-7", otherContract, s.change, time.Hour, "")
	going.State = taskv1.State_STATE_RUNNING
	desk := s.desk()
	if got := s.said(desk); got != "" {
		t.Errorf("said %q", got)
	}
	s.ran("ask-7/step", shownContract, s.change, time.Hour, "")
	s.clock, s.trees = s.clock.Add(showsEvery), nil
	if got := s.said(desk); !strings.Contains(got, "Seen to work") {
		t.Errorf("said %q", got)
	}
	s.trees = slices.DeleteFunc(s.trees, func(root string) bool { return root == "" })
	if !slices.Equal(s.trees, []string{"ask-5", "ask-7"}) {
		t.Errorf("read %v again", s.trees)
	}
}

func TestShowsStopsWhenTheDeskWouldNotKnowItsComment(t *testing.T) {
	t.Parallel()
	s := newShowing(t)
	s.asked(shownSucceeds)
	second, ok := proto.Clone(s.tasks[0]).(*taskv1.Task)
	if !ok {
		t.Fatal("not a task")
	}
	second.Id = "ask-2"
	s.tasks, s.ended["ask-2"] = append(s.tasks, second), s.ended["ask-1"]
	s.ran("ask-5", shownContract, s.change, time.Hour, "")
	desk := s.desk()
	desk.Login = func(context.Context) (string, error) { return "another[bot]", nil }
	if err := desk.look(t.Context()); !errors.Is(err, errStranger) {
		t.Errorf("got %v", err)
	}
	if said := s.hub.Said(); len(said) != 1 {
		t.Errorf("said %q", said)
	}
}
