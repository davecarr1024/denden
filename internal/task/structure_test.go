package task_test

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/anypb"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	testingv1 "github.com/davecarr1024/denden/gen/denden/testing/v1"
	"github.com/davecarr1024/denden/internal/contract"
	"github.com/davecarr1024/denden/internal/task"
	tt "github.com/davecarr1024/denden/internal/testkit/tasktest"
)

func TestTwoChildrenRunAndHandOffToTheTaskThatJoinsThem(t *testing.T) {
	t.Parallel()
	s := tt.New(t)
	job := startJob(s)
	job.Submit("left", tt.Look("left"))
	job.Submit("right", tt.Look("right"))
	job.Submit("join", tt.Draft("plain").Fill("sources", "left").Fill("sources", "right"))
	job.HandOff("join")
	s.ExpectState(tt.HandedOff, "job")
	s.ExpectState(tt.Ready, "job/left", "job/right")

	complete(s, "job/right", "R")
	s.ExpectState(tt.Blocked, "job/join")
	complete(s, "job/left", "L")
	s.ExpectInput("job/join", plain("L", "R"))
	complete(s, "job/join", "L and R")

	s.ExpectValue("job", tt.Note("L and R"))
	s.ExpectAttempts("job", tt.AttemptHandedOff)
}

// The caller here is a job that analyzes something and reports on the result.
// It must see the same thing however the analysis is done.
func TestACallerCannotTellAHandoffFromASingleStep(t *testing.T) {
	t.Parallel()
	for name, analyze := range map[string]func(*tt.Scheduler){
		"single step": func(s *tt.Scheduler) { complete(s, "job/analyze", "L and R") },
		"composition": func(s *tt.Scheduler) {
			analyze := s.Claim("job/analyze")
			analyze.Submit("left", tt.Look("left"))
			analyze.Submit("right", tt.Look("right"))
			analyze.Submit("join", tt.Draft("plain").Fill("sources", "left").Fill("sources", "right"))
			analyze.HandOff("join")
			complete(s, "job/analyze/left", "L")
			complete(s, "job/analyze/right", "R")
			s.ExpectState(tt.HandedOff, "job/analyze")
			s.ExpectState(tt.Blocked, "job/report")
			complete(s, "job/analyze/join", "L and R")
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := tt.New(t)
			job := startJob(s)
			job.Submit("analyze", tt.Study("rail"))
			job.Submit("report", tt.Draft("plain").Fill("sources", "analyze"))
			s.ExpectState(tt.Blocked, "job/report")
			analyze(s)
			s.ExpectValue("job/analyze", tt.Note("L and R"))
			s.ExpectState(tt.Ready, "job/report")
			s.ExpectInput("job/report", plain("L and R"))
		})
	}
}

func TestABindingFillsASingularField(t *testing.T) {
	t.Parallel()
	s := tt.New(t)
	job := startJob(s)
	job.Submit("look", tt.Look("rail"))
	job.Submit("draft", tt.DraftOf(plain("given")).Fill("subject", "look").Fill("sources", "look").Fill("criticism", "look"))
	complete(s, "job/look", "seen")
	want := plain("given", "seen")
	want.Subject = tt.Note("seen")
	want.Opinion = &testingv1.DraftRequest_Criticism{Criticism: tt.Note("seen")}
	s.ExpectInput("job/draft", want)
}

func TestAFailedDependencyFailsItsDependentsNamingTheCause(t *testing.T) {
	t.Parallel()
	s := tt.New(t)
	job := startJob(s)
	job.Submit("look", tt.Look("rail"))
	job.Submit("draft", tt.Draft("plain").Fill("subject", "look"))
	job.Submit("again", tt.Draft("fancy").Fill("subject", "draft"))
	job.HandOff("again")
	fail(s, "job/look")
	s.ExpectFailure("job/look", notPossible, "", "no map")
	s.ExpectFailure("job/draft", dependencyFailed, "job/look", "no map")
	s.ExpectFailure("job/again", dependencyFailed, "job/draft", "no map")
	s.ExpectFailure("job", dependencyFailed, "job/draft", "no map")
}

func TestACancelledDependencyFailsItsDependents(t *testing.T) {
	t.Parallel()
	s := tt.New(t)
	job := startJob(s)
	job.Submit("look", tt.Look("rail"))
	job.Submit("draft", tt.Draft("plain").Fill("subject", "look"))
	s.Cancel("job/look", "changed my mind")
	s.ExpectFailure("job/look", cancelled, "", "changed my mind")
	s.ExpectFailure("job/draft", dependencyFailed, "job/look", "changed my mind")
	s.ExpectState(tt.Running, "job")
}

// The order in which a task names its dependencies must not matter, or a task
// could wait for a person whose answer is of no use any more.
func TestAFailureIsNoticedWhileAnotherDependencyIsUnfinished(t *testing.T) {
	t.Parallel()
	for name, order := range map[string][]string{"failed one first": {"bad", "slow"}, "failed one last": {"slow", "bad"}} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := tt.New(t)
			job := startJob(s)
			job.Submit("bad", tt.Look("bad"))
			job.Submit("slow", tt.Look("slow"))
			job.Submit("join", tt.Draft("plain").Fill("sources", order[0]).Fill("sources", order[1]))
			fail(s, "job/bad")
			s.ExpectFailure("job/join", dependencyFailed, "job/bad", "no map")
			s.ExpectState(tt.Ready, "job/slow")
		})
	}
}

func TestADependencyThatHasAlreadyEndedCounts(t *testing.T) {
	t.Parallel()
	s := tt.New(t)
	job := startJob(s)
	job.Submit("good", tt.Look("good"))
	job.Submit("bad", tt.Look("bad"))
	complete(s, "job/good", "G")
	fail(s, "job/bad")
	job.Submit("after-good", tt.Draft("plain").Fill("subject", "good"))
	job.Submit("after-bad", tt.Draft("plain").Fill("subject", "bad"))
	s.ExpectState(tt.Ready, "job/after-good")
	s.ExpectFailure("job/after-bad", dependencyFailed, "job/bad", "no map")
}

func TestAHandoffChainForwardsTheOutcome(t *testing.T) {
	t.Parallel()
	chain := func(t *testing.T) *tt.Scheduler {
		s := tt.New(t)
		job := startJob(s)
		job.Submit("a", tt.Study("a"))
		job.HandOff("a")
		a := s.Claim("job/a")
		a.Submit("b", tt.Look("b"))
		a.HandOff("b")
		s.ExpectState(tt.HandedOff, "job", "job/a")
		return s
	}
	t.Run("success", func(t *testing.T) {
		t.Parallel()
		s := chain(t)
		complete(s, "job/a/b", "deep")
		s.ExpectValue("job/a", tt.Note("deep"))
		s.ExpectValue("job", tt.Note("deep"))
		s.ExpectAttempts("job", tt.AttemptHandedOff)
	})
	t.Run("failure", func(t *testing.T) {
		t.Parallel()
		s := chain(t)
		fail(s, "job/a/b")
		s.ExpectFailure("job/a", notPossible, "job/a/b", "no map")
		s.ExpectFailure("job", notPossible, "job/a/b", "no map")
	})
	t.Run("cancellation", func(t *testing.T) {
		t.Parallel()
		s := chain(t)
		s.Cancel("job/a/b", "not needed")
		s.ExpectFailure("job/a", cancelled, "job/a/b", "not needed")
		s.ExpectFailure("job", cancelled, "job/a/b", "not needed")
	})
	t.Run("cancelled from above", func(t *testing.T) {
		t.Parallel()
		s := chain(t)
		s.Cancel("job", "not needed")
		s.ExpectFailure("job", cancelled, "", "not needed")
		s.ExpectFailure("job/a", cancelled, "job", "owner")
		s.ExpectFailure("job/a/b", cancelled, "job/a", "owner")
	})
}

func TestHandingOffToAChildThatHasEndedEndsTheTask(t *testing.T) {
	t.Parallel()
	s := tt.New(t)
	job := startJob(s)
	job.Submit("look", tt.Look("rail"))
	complete(s, "job/look", "seen")
	job.HandOff("look")
	s.ExpectValue("job", tt.Note("seen"))
}

func TestHandoffsAreChecked(t *testing.T) {
	t.Parallel()
	s := tt.New(t)
	job := startJob(s)
	job.Submit("roll", tt.Any(roll, &testingv1.RollRequest{Sides: 6}))
	job.Submit("child", tt.Study("child"))
	s.Claim("job/child").Submit("grandchild", tt.Look("deep"))
	job.Refused(task.Invalid, "no child").HandOff("missing")
	job.Refused(task.Invalid, "no child").HandOff("")
	job.Refused(task.Invalid, "no child").HandOff("child/grandchild")
	job.Refused(task.Invalid, "must return denden.testing.v1.Note").HandOff("roll")
	s.ExpectState(tt.Running, "job")
	job.HandOff("child")
	s.ExpectState(tt.HandedOff, "job")
}

func TestAParentThatAwaitsMayHandleAChildsFailure(t *testing.T) {
	t.Parallel()
	s := tt.New(t)
	job := startJob(s)
	job.Submit("first", tt.Look("rail"))
	fail(s, "job/first")
	s.ExpectState(tt.Running, "job")
	job.Submit("second", tt.Look("road"))
	complete(s, "job/second", "a road")
	job.Return(tt.Note("found a road"))
	s.ExpectValue("job", tt.Note("found a road"))
}

func TestTheEndOfATaskCancelsItsUnfinishedDescendants(t *testing.T) {
	t.Parallel()
	for name, end := range map[string]func(*tt.Scheduler, *tt.Attempt){
		"success":      func(_ *tt.Scheduler, job *tt.Attempt) { job.Return(tt.Note("enough")) },
		"failure":      func(_ *tt.Scheduler, job *tt.Attempt) { job.Fail(notPossible, "no") },
		"cancellation": func(s *tt.Scheduler, _ *tt.Attempt) { s.Cancel("job", "stop") },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := tt.New(t)
			job := startJob(s)
			job.Submit("done", tt.Look("done"))
			complete(s, "job/done", "D")
			job.Submit("m", tt.Study("m"))
			m := s.Claim("job/m")
			m.Submit("deep", tt.Look("deep"))
			// Their names sort on both sides of the task they depend on.
			job.Submit("a", tt.Draft("plain").Fill("subject", "m"))
			job.Submit("z", tt.Draft("plain").Fill("subject", "m"))
			job.Submit("person", tt.Review("ok?"))
			end(s, job)
			for _, id := range []string{"job/m", "job/a", "job/z", "job/person"} {
				s.ExpectFailure(id, cancelled, "job", "owner")
			}
			s.ExpectFailure("job/m/deep", cancelled, "job/m", "owner")
			s.ExpectAttempts("job/m", tt.AttemptCancelled)
			s.ExpectValue("job/done", tt.Note("D"))
		})
	}
}

// Once a handoff has delivered, the other children have no purpose. None of
// them may start, fail, or be fulfilled by a view in the same moment.
func TestAFinishedHandoffCancelsWhatWasWaitingForIt(t *testing.T) {
	t.Parallel()
	s := tt.New(t)
	s.StoreView(tt.DraftOf(&testingv1.DraftRequest{Style: "plain", Subject: tt.Note("seen")}), tt.Note("reused"))
	s.StoreView(tt.DraftOf(&testingv1.DraftRequest{Style: "fancy", Subject: tt.Note("reused")}), tt.Note("not needed"))
	job := startJob(s)
	job.Submit("look", tt.Look("rail"))
	job.Submit("main", tt.Draft("plain").Fill("subject", "look"))
	job.Submit("next", tt.Draft("fancy").Fill("subject", "main"))
	job.HandOff("main")
	complete(s, "job/look", "seen")
	s.ExpectValue("job", tt.Note("reused"))
	s.ExpectFailure("job/next", cancelled, "job", "owner")
}

func TestCancellingAnEndedTaskChangesNothing(t *testing.T) {
	t.Parallel()
	s := tt.New(t)
	startJob(s).Return(tt.Note("done"))
	s.Cancel("job", "too late")
	s.ExpectValue("job", tt.Note("done"))
	s.Refused(task.NotFound, "no task").Cancel("other", "typo")
}

func TestARetriedParentFindsItsChildrenByKey(t *testing.T) {
	t.Parallel()
	s := tt.New(t)
	plan := func(a *tt.Attempt) {
		a.Submit("look", tt.Look("rail"))
		a.Submit("draft", tt.Draft("plain").Fill("subject", "look"))
	}
	job := startJob(s)
	plan(job)
	complete(s, "job/look", "seen")
	s.Advance(tt.Lease) // The worker has crashed.
	s.ExpectState(tt.Ready, "job")
	s.Advance(time.Minute)

	again := s.Claim("job")
	plan(again)
	if n := len(s.Tasks()); n != 3 {
		t.Errorf("there are %d tasks, want 3", n)
	}
	s.ExpectValue("job/look", tt.Note("seen"))
	again.HandOff("draft")
	complete(s, "job/draft", "drafted")
	s.ExpectValue("job", tt.Note("drafted"))
	s.ExpectAttempts("job", tt.AttemptExpired, tt.AttemptHandedOff)
}

func TestAKeyNamesOneRequestOnly(t *testing.T) {
	t.Parallel()
	s := tt.New(t)
	job := startJob(s)
	s.Submit("job", tt.Study("rail").Cap(100))
	s.Refused(task.Conflict, "something else").Submit("job", tt.Study("rail").Cap(99))
	job.Submit("a", tt.Look("a"))
	job.Submit("b", tt.Look("b"))
	work := tt.Draft("plain").Fill("subject", "a")
	job.Submit("draft", work)
	job.Submit("draft", work)
	refused := job.Refused(task.Conflict, "something else")
	refused.Submit("draft", tt.Draft("fancy").Fill("subject", "a"))
	refused.Submit("draft", tt.Draft("plain").Fill("subject", "b"))
	refused.Submit("draft", tt.Draft("plain").Fill("sources", "a"))
	refused.Submit("draft", work.Fill("sources", "b"))
	refused.Submit("a", tt.Study("a"))
	s.Rewrite("job/a", otherVersion)
	refused.Submit("a", tt.Look("a"))
}

func TestMiswiredBindingsAreRefusedAtOnce(t *testing.T) {
	t.Parallel()
	s := tt.New(t)
	s.Refused(task.Invalid, "root task has no siblings").Submit("job", tt.Draft("plain").Fill("subject", "a"))
	job := startJob(s)
	job.Submit("note", tt.Look("note"))
	job.Submit("roll", tt.Any(roll, &testingv1.RollRequest{Sides: 6}))
	job.Submit("parent", tt.Study("parent"))
	s.Claim("job/parent").Submit("child", tt.Look("child"))
	subject := plain()
	subject.Subject = tt.Note("given")
	praised := plain()
	praised.Opinion = &testingv1.DraftRequest_Praise{Praise: tt.Note("given")}
	for _, c := range map[string]struct {
		work tt.Work
		why  string
	}{
		"unknown sibling":      {tt.Draft("plain").Fill("subject", "missing"), "has not submitted"},
		"itself":               {tt.Draft("plain").Fill("subject", "bad"), "has not submitted"},
		"no sibling":           {tt.Draft("plain").Fill("subject", ""), "has not submitted"},
		"a sibling's child":    {tt.Draft("plain").Fill("subject", "parent/child"), "has not submitted"},
		"unknown field":        {tt.Draft("plain").Fill("missing", "note"), "cannot hold"},
		"text field":           {tt.Draft("plain").Fill("style", "note"), "cannot hold"},
		"map field":            {tt.Draft("plain").Fill("named", "note"), "cannot hold"},
		"other type":           {tt.Draft("plain").Fill("subject", "roll"), "cannot hold"},
		"bound twice":          {tt.Draft("plain").Fill("subject", "note").Fill("subject", "note"), "filled in twice"},
		"given and bound":      {tt.DraftOf(subject).Fill("subject", "note"), "filled in twice"},
		"two of a oneof":       {tt.Draft("plain").Fill("praise", "note").Fill("criticism", "note"), "filled in twice"},
		"oneof already chosen": {tt.DraftOf(praised).Fill("criticism", "note"), "filled in twice"},
	} {
		job.Refused(task.Invalid, c.why).Submit("bad", c.work)
	}
}

func TestRequestsAreChecked(t *testing.T) {
	t.Parallel()
	s := tt.New(t)
	invalid := s.Refused(task.Invalid, "")
	for _, key := range []string{"", "Job", "a/b", "-a", "a b", "a\n", strings.Repeat("a", 61)} {
		s.Refused(task.Invalid, "is not a key").Submit(key, tt.Look("x"))
	}
	invalid.Submit("job", tt.Any("no.such.Contract", tt.Note("x")))
	invalid.Submit("job", tt.Any(writing+"Look", tt.Note("x")))
	invalid.Submit("job", tt.Look("x").Cap(-1))
	s.Submit(strings.Repeat("a", 60), tt.Look("x"))
}

// cameFrom submits a request that says where it came from.
func cameFrom(request *taskv1.SubmitRequest, kind, link string) task.Submit {
	request.Origin = &taskv1.Origin{Kind: kind, Link: link}
	return task.Submit{Request: request}
}

func TestARootKeepsItsOrigin(t *testing.T) {
	t.Parallel()
	const prefix = "https://example.invalid/"
	longest := prefix + strings.Repeat("a", 500-len(prefix))
	for name, origin := range map[string]struct{ kind, link string }{
		"github":           {"github", prefix + "pull/7#issuecomment-1"},
		"box":              {"box", ""},
		"cli":              {"cli", ""},
		"denden":           {"denden", ""},
		"proposal":         {"proposal", ""},
		"the longest kind": {strings.Repeat("k", 20), ""},
		"the longest link": {"github", longest},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := tt.New(t)
			s.Do(cameFrom(tt.Look("rail").Request("job", nil), origin.kind, origin.link))
			want := &taskv1.Origin{Kind: origin.kind, Link: origin.link}
			if got := s.Task("job").Origin; !proto.Equal(got, want) {
				t.Errorf("the origin is {%v}, want {%v}", got, want)
			}
		})
	}
}

func TestAWrongOriginIsRefused(t *testing.T) {
	t.Parallel()
	const prefix = "https://example.invalid/"
	const kind, link = "the kind of an origin", "the link of an origin"
	for name, origin := range map[string]struct{ kind, link, why string }{
		"no kind":         {"", "", kind},
		"a long kind":     {strings.Repeat("k", 21), "", kind},
		"an upper case":   {"GitHub", "", kind},
		"a digit":         {"box2", "", kind},
		"two words":       {"the box", "", kind},
		"a line break":    {"box\n", "", kind},
		"not https":       {"github", "http://example.invalid/", link},
		"no scheme":       {"github", "example.invalid/pull/7", link},
		"no host":         {"github", "https:///pull/7", link},
		"not an address":  {"github", "https://exa mple.invalid/%", link},
		"too long a link": {"github", prefix + strings.Repeat("a", 501-len(prefix)), link},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := tt.New(t)
			s.Refused(task.Invalid, origin.why).Do(cameFrom(tt.Look("rail").Request("job", nil), origin.kind, origin.link))
		})
	}
}

func TestAChildMaySetNoOrigin(t *testing.T) {
	t.Parallel()
	s := tt.New(t)
	s.Do(cameFrom(tt.Study("rail").Request("job", nil), "cli", ""))
	job := s.Claim("job")
	s.Refused(task.Invalid, "only a root task has an origin").Do(cameFrom(tt.Look("x").Request("child", job.Lease), "cli", ""))
	job.Submit("child", tt.Look("x"))
	if got := s.Task("job/child").Origin; got != nil {
		t.Errorf("the child has the origin {%v}", got)
	}
}

func TestTheOriginIsNoPartOfTheRequest(t *testing.T) {
	t.Parallel()
	s := tt.New(t)
	s.Do(cameFrom(tt.Look("rail").Request("job", nil), "box", ""))
	s.Do(cameFrom(tt.Look("rail").Request("job", nil), "cli", ""))
	s.Submit("job", tt.Look("rail"))
	if got := s.Task("job").Origin.GetKind(); got != "box" {
		t.Errorf("the origin became %q", got)
	}

	// An older caller has none, and a later one cannot add it.
	s = tt.New(t)
	s.Submit("job", tt.Look("rail"))
	s.Do(cameFrom(tt.Look("rail").Request("job", nil), "cli", ""))
	if got := s.Task("job").Origin; got != nil {
		t.Errorf("a task without an origin got {%v}", got)
	}
}

func TestOnlyARootHasACap(t *testing.T) {
	t.Parallel()
	s := tt.New(t)
	startJob(s).Refused(task.Invalid, "only a root").Submit("child", tt.Look("x").Cap(1))
}

func TestChildrenMayNotExceedTheirOwnersEffects(t *testing.T) {
	t.Parallel()
	s := tt.New(t)
	s.Submit("look", tt.Look("rail"))
	look := s.Claim("look")
	look.Refused(task.Invalid, "EFFECT_SPEND_MONEY").Submit("study", tt.Study("rail"))
	look.Submit("draft", tt.Draft("plain"))
	s.Claim("look/draft").Refused(task.Invalid, "EFFECT_READ_NETWORK").Submit("look", tt.Look("rail"))
}

func TestATreeHasALimitedDepth(t *testing.T) {
	t.Parallel()
	s := tt.New(t)
	id := s.Submit("a", tt.Look("0"))
	for range 15 {
		id = s.Claim(id).Submit("a", tt.Look("deeper"))
	}
	s.Claim(id).Refused(task.Invalid, "16 deep").Submit("a", tt.Look("too deep"))
}

func TestATreeHasALimitedSize(t *testing.T) {
	t.Parallel()
	s := tt.New(t)
	job := startJob(s)
	job.Submit("first", tt.Look("x"))
	// Storing the others directly is much faster than submitting them.
	tasks := s.Tasks()
	for i := range 997 {
		extra := proto.CloneOf(s.Task("job/first"))
		extra.Id = fmt.Sprintf("job/n%03d", i)
		tasks = append(tasks, extra)
	}
	s.Restore(tasks...)
	job.Submit("last", tt.Look("x"))
	job.Refused(task.Invalid, "1000 tasks").Submit("one-too-many", tt.Look("x"))
	job.Submit("last", tt.Look("x"))
}

func TestReusedViewsReplaceWork(t *testing.T) {
	t.Parallel()
	s := tt.New(t)
	root := s.StoreView(tt.Look("rail"), tt.Note("known"))
	s.Submit("job", tt.Look("rail"))
	s.ExpectValue("job", tt.Note("known"))
	s.ExpectAttempts("job")
	if got := s.Task("job").ReusedView; got != root {
		t.Errorf("job reused view %d, want %d", got, root)
	}

	s = tt.New(t)
	s.StoreView(tt.Look("other"), tt.Note("other"))
	joined := s.StoreView(tt.DraftOf(plain("seen")), tt.Note("joined"))
	job := startJob(s)
	job.Submit("look", tt.Look("road"))
	job.Submit("draft", tt.Draft("plain").Fill("sources", "look"))
	job.HandOff("draft")
	s.ExpectState(tt.Blocked, "job/draft")
	complete(s, "job/look", "seen")
	s.ExpectValue("job", tt.Note("joined"))
	if got := s.Task("job/draft").ReusedView; got != joined {
		t.Errorf("draft reused view %d, want %d", got, joined)
	}
}

func TestAJoinedInputThatIsTooLargeFailsTheTask(t *testing.T) {
	t.Parallel()
	s := tt.New(t)
	job := startJob(s)
	job.Submit("look", tt.Look("rail"))
	job.Submit("draft", tt.Draft("plain").Fill("sources", "look").Fill("sources", "look"))
	many := tt.Draft("plain")
	for range 1000 {
		many = many.Fill("sources", "look")
	}
	job.Submit("many", many)
	complete(s, "job/look", strings.Repeat("x", 600_000))
	// This is the refusal that comes before the parts are joined. Joining a
	// thousand copies first would take more than 600 MB.
	const why = "the complete input must encode to at most"
	s.ExpectFailure("job/draft", invalidInput, "", why)
	s.ExpectFailure("job/many", invalidInput, "", why)
}

// While a program is being replaced, tasks may be stored under contracts that
// it does not have yet, or no longer has.
func TestStoredTasksUnderAnotherContractVersion(t *testing.T) {
	t.Parallel()
	const why = "needs version 7 of " + writing
	s := tt.New(t)
	job := startJob(s)
	job.Submit("look", tt.Look("rail"))
	job.Submit("person", tt.Review("ok?"))

	s.Rewrite("job/look", otherVersion)
	job.Refused(task.Conflict, why).Submit("draft", tt.Draft("plain").Fill("subject", "look"))
	job.Refused(task.Elsewhere, why).HandOff("look")
	s.Rewrite("job/person", otherVersion)
	s.Refused(task.Conflict, why).Answer("job/person", "dave", tt.Yes)
	s.Rewrite("job", otherVersion)
	job.Refused(task.Conflict, why).Submit("other", tt.Look("road"))
	job.Refused(task.Elsewhere, why).HandOff("look")

	// The value cannot be checked here, but another server may know how.
	job.Refused(task.Elsewhere, why).Return(tt.Note("unchecked"))
	s.ExpectState(tt.Running, "job")
	if task.NewTree(s.Tasks()...).Stalled(s.Task("job")) {
		t.Error("a running task counts as stalled, but its worker can still finish it")
	}
	s.Refused(task.Conflict, why).Claim("job/look")
	s.Cancel("job", "give up")
	s.ExpectState(tt.Cancelled, "job/look", "job/person")
}

// A server that is older or newer than the task cannot tell what its input
// means, so it must not fail the task or give it a value of its own version.
func TestATaskOfAnotherVersionWaitsForAServerThatHasIt(t *testing.T) {
	t.Parallel()
	s := tt.New(t)
	s.StoreView(tt.DraftOf(plain("seen")), tt.Note("reused"))
	job := startJob(s)
	job.Submit("look", tt.Look("rail"))
	job.Submit("draft", tt.Draft("plain").Fill("sources", "look"))
	s.Rewrite("job/draft", otherVersion)
	complete(s, "job/look", "seen")
	s.ExpectState(tt.Blocked, "job/draft")

	s.Rewrite("job/draft", func(t *taskv1.Task) { t.ContractVersion = 1 })
	s.Advance(time.Second)
	s.ExpectValue("job/draft", tt.Note("reused"))
}

func TestASubmitNeedsTheServersVersionOfItsContract(t *testing.T) {
	t.Parallel()
	s := tt.New(t)
	for _, version := range []int32{0, 2} {
		request := tt.Look("rail").Request("job", nil)
		request.ContractVersion = version
		s.Refused(task.Conflict, "this server has version 1").Do(task.Submit{Request: request})
	}
}

func TestATreeHasOneRoot(t *testing.T) {
	t.Parallel()
	s := tt.New(t)
	startJob(s)
	s.Refused(task.Invalid, "this tree has another").Submit("other", tt.Look("x"))
	s.Submit("job", tt.Study("rail").Cap(100)) // The first answer was lost.
}

func TestARetiredViewExplainsWhyTheWorkIsDoneAgain(t *testing.T) {
	t.Parallel()
	s := tt.New(t)
	first := s.StoreView(tt.Look("rail"), tt.Note("wrong"))
	if again := s.StoreView(tt.Look("rail"), tt.Note("other")); again != first {
		t.Errorf("a second value was stored as view %d, want the first, %d", again, first)
	}
	s.RetireView(tt.Look("rail"))
	job := startJob(s)
	job.Submit("again", tt.Look("rail"))
	s.ExpectState(tt.Ready, "job/again")
	history := s.History()
	if why := history[len(history)-1].Why; why != "its input is complete, and view 1 was retired" {
		t.Errorf("job/again is ready because %q", why)
	}
	s.StoreView(tt.Look("rail"), tt.Note("right"))
	job.Submit("later", tt.Look("rail"))
	s.ExpectValue("job/later", tt.Note("right"))
}

// A person's judgement may be reused if its contract allows that. No contract
// for tests does, so this one treats Look as a question for a person.
func TestAnswerToAQuestionThatAViewAnswered(t *testing.T) {
	t.Parallel()
	tree := task.NewTree()
	env := task.Env{
		Human:    func(string) bool { return true },
		FindView: func(string, *anypb.Any) *task.View { return &task.View{ID: 1, Value: tt.Pack(tt.Note("known"))} },
	}
	if _, err := task.Apply(tree, task.Submit{Request: tt.Look("rail").Request("ask", nil)}, env); err != nil {
		t.Fatal(err)
	}

	_, err := task.Apply(tree, task.Answer{Task: "ask", By: "dave", ContractVersion: 1, Value: tt.Pack(tt.Note("known"))}, env)

	var refusal *task.Refusal
	if !errors.As(err, &refusal) || refusal.Kind != task.Conflict {
		t.Errorf("answering = %v, want a conflict", err)
	}
}

// A person's answer records the retirement it came after, as a claim does.
func TestAnAnswerRecordsTheRetiredView(t *testing.T) {
	t.Parallel()
	tree := task.NewTree()
	env := task.Env{
		Human:    func(string) bool { return true },
		FindView: func(string, *anypb.Any) *task.View { return &task.View{ID: 7, Retired: true} },
	}
	if _, err := task.Apply(tree, task.Submit{Request: tt.Look("rail").Request("ask", nil)}, env); err != nil {
		t.Fatal(err)
	}

	_, err := task.Apply(tree, task.Answer{Task: "ask", By: "dave", ContractVersion: 1, Value: tt.Pack(tt.Note("seen"))}, env)

	if err != nil {
		t.Fatal(err)
	}
	if seen := tree.Task("ask").Attempts[0].RetiredView; seen != 7 {
		t.Errorf("the answer records retired view %d, want 7", seen)
	}
}

// A command must not overtake an outcome that already exists.
func TestAnOutcomeThatHadToWaitComesBeforeACancellation(t *testing.T) {
	t.Parallel()
	s := tt.New(t)
	job := startJob(s)
	job.Submit("heir", tt.Look("rail"))
	job.HandOff("heir")
	s.Rewrite("job", otherVersion)
	complete(s, "job/heir", "seen")
	s.Rewrite("job", func(t *taskv1.Task) { t.ContractVersion = 1 })

	s.Cancel("job", "too late")

	s.ExpectValue("job", tt.Note("seen"))
}

// A failure means the same under every version of a contract.
func TestATaskOfAnotherVersionTakesItsHeirsFailureAtOnce(t *testing.T) {
	t.Parallel()
	s := tt.New(t)
	job := startJob(s)
	job.Submit("heir", tt.Look("rail"))
	job.HandOff("heir")
	s.Rewrite("job", otherVersion)
	s.Claim("job/heir").Fail(taskv1.Reason_REASON_NOT_POSSIBLE, "no map")
	s.ExpectState(tt.Failed, "job")
}

// The heir may finish on a server that lacks the version of the task that
// handed off to it.
func TestATaskOfAnotherVersionTakesItsHeirsValueLater(t *testing.T) {
	t.Parallel()
	s := tt.New(t)
	job := startJob(s)
	job.Submit("heir", tt.Look("rail"))
	job.HandOff("heir")
	s.Rewrite("job", otherVersion)
	complete(s, "job/heir", "seen")
	s.ExpectState(tt.HandedOff, "job")

	s.Rewrite("job", func(t *taskv1.Task) { t.ContractVersion = 1 })
	s.Advance(time.Second)
	s.ExpectValue("job", tt.Note("seen"))
	moves := len(s.History())
	s.Advance(time.Second)
	if len(s.History()) != moves {
		t.Error("the task moved again")
	}
}

// Work that another server had to leave is caught up on before leases are
// looked at, so an attempt that nobody needs any more is cancelled, not expired.
func TestCatchingUpComesBeforeExpiry(t *testing.T) {
	t.Parallel()
	s := tt.New(t)
	job := startJob(s)
	job.Submit("look", tt.Look("rail"))
	job.Submit("draft", tt.Draft("plain").Fill("sources", "look"))
	job.Submit("slow", tt.Look("road"))
	job.Submit("heir", tt.Draft("plain").Fill("subject", "draft").Fill("sources", "slow"))
	job.HandOff("heir")
	s.Rewrite("job/draft", otherVersion)
	complete(s, "job/look", "seen")
	s.Claim("job/slow")

	s.Rewrite("job/draft", func(t *taskv1.Task) {
		t.ContractVersion, t.Input.TypeUrl = 1, "type.googleapis.com/no.longer.Here"
	})
	s.Advance(tt.Lease)

	s.ExpectState(tt.Failed, "job")
	if attempt := s.Task("job/slow").Attempts[0]; attempt.State != tt.AttemptCancelled {
		t.Errorf("the attempt that was no longer needed is %s", attempt.State)
	}
}

func TestAReusedValueDoesNotShareMemoryWithItsView(t *testing.T) {
	t.Parallel()
	tree, stored := task.NewTree(), tt.Pack(tt.Note("known"))
	_, err := task.Apply(tree, task.Submit{Request: tt.Look("rail").Request("job", nil)}, task.Env{
		Human:    func(string) bool { return false },
		FindView: func(string, *anypb.Any) *task.View { return &task.View{ID: 1, Value: stored} },
	})
	if err != nil {
		t.Fatal(err)
	}

	stored.Value[len(stored.Value)-1]++

	if got := tree.Task("job").Outcome.GetValue(); !proto.Equal(got, tt.Pack(tt.Note("known"))) {
		t.Errorf("the value became {%v}", got)
	}
}

func TestAStoredTaskDoesNotShareMemoryWithItsRequest(t *testing.T) {
	t.Parallel()
	tree := task.NewTree()
	env := task.Env{Now: time.Unix(0, 0), Lease: tt.Lease,
		Human:    func(string) bool { return false },
		FindView: func(string, *anypb.Any) *task.View { return nil },
	}
	apply := func(c task.Command) {
		if _, err := task.Apply(tree, c, env); err != nil {
			t.Fatal(err)
		}
	}
	apply(task.Submit{Request: tt.Study("rail").Request("job", nil)})
	apply(task.Claim{Task: "job", Worker: "w", Offer: &taskv1.Offer{
		Contract: writing + "Study", ContractVersion: 1, Implementation: "test", ImplementationVersion: "1",
	}})
	lease := &taskv1.Lease{Task: "job", Attempt: 1}
	apply(task.Submit{Request: tt.Look("rail").Request("look", lease)})
	request := tt.Draft("plain").Fill("subject", "look").Request("draft", lease)
	apply(task.Submit{Request: request})

	request.Bindings[0].From = "missing"

	if from := tree.Task("job/draft").Bindings[0].From; from != "look" {
		t.Errorf("the stored task now depends on %q", from)
	}
}

func TestStoredTasksOfUnknownContracts(t *testing.T) {
	t.Parallel()
	s := tt.New(t)
	job := startJob(s)
	job.Submit("look", tt.Look("rail"))
	job.Submit("draft", tt.Draft("plain").Fill("subject", "look"))
	job.Submit("gone", tt.Study("x"))
	s.Rewrite("job/gone", func(t *taskv1.Task) { t.Contract = "no.longer.Here" })
	s.Refused(task.Conflict, "no contract named").Claim("job/gone")
	job.Refused(task.Elsewhere, "no contract named").HandOff("gone")
	s.Rewrite("job/draft", func(t *taskv1.Task) { t.Input.TypeUrl = "type.googleapis.com/no.longer.Here" })
	complete(s, "job/look", "seen")
	s.ExpectFailure("job/draft", invalidInput, "", "no.longer.Here")
}

func TestAFailureNamesTheChildThatCausedIt(t *testing.T) {
	t.Parallel()
	s := tt.New(t)
	job := startJob(s)
	job.Submit("look", tt.Look("rail"))
	s.Claim("job/look").Fail(notPossible, "no rails")
	blame := func(a *tt.Attempt, child string) {
		a.Finish(&taskv1.FinishRequest{Result: &taskv1.FinishRequest_Failure{Failure: &taskv1.Failure{
			Reason: dependencyFailed, Explanation: "no rails", Cause: child,
		}}})
	}
	blame(job.Refused(task.Invalid, "has no child"), "job/other")
	blame(job.Refused(task.Invalid, "has no child"), "job")
	job.Submit("fine", tt.Look("fine"))
	complete(s, "job/fine", "fine")
	blame(job.Refused(task.Invalid, "has no child"), "job/fine")
	blame(job, "job/look")
	s.ExpectFailure("job", dependencyFailed, "job/look", "no rails")
	blame(job, "job/look") // The first answer was lost.
	blame(job.Refused(task.Conflict, "is over"), "")
}

func TestCancellingNeedsAReason(t *testing.T) {
	t.Parallel()
	s := tt.New(t)
	startJob(s)
	s.Refused(task.Invalid, "needs a reason").Cancel("job", "")
	s.ExpectState(tt.Running, "job")
}

func TestAHandoffStopsTheChildrenThatItDoesNotNeed(t *testing.T) {
	t.Parallel()
	s := tt.New(t)
	job := startJob(s)
	job.Submit("deep", tt.Look("deep"))
	job.Submit("middle", tt.Draft("plain").Fill("sources", "deep"))
	job.Submit("heir", tt.Draft("plain").Fill("sources", "middle").Fill("sources", "middle"))
	job.Submit("ready", tt.Study("rail"))
	job.Submit("running", tt.Study("road"))
	job.Submit("question", tt.Review("ok?"))
	job.Submit("later", tt.Draft("plain").Fill("sources", "heir"))
	s.ClaimCosting("job/running", 60).Submit("below", tt.Look("x"))
	job.HandOff("heir")

	s.ExpectState(tt.Cancelled, "job/ready", "job/running", "job/running/below", "job/question", "job/later")
	s.ExpectFailure("job/ready", cancelled, "job", "does not need it")
	s.ExpectState(tt.Blocked, "job/heir", "job/middle")
	complete(s, "job/deep", "D")
	complete(s, "job/middle", "M")
	complete(s, "job/heir", "H")
	s.ExpectValue("job", tt.Note("H"))
}

// In these tests, the note of a Study is never gibberish.
var _ = contract.Must[*testingv1.StudyRequest, *testingv1.Note](writing + "Study").
	Promising(func(_ *testingv1.StudyRequest, out *testingv1.Note) error {
		if out.Text == "gibberish" {
			return errors.New("that is gibberish")
		}
		return nil
	})

func TestAValueMustKeepThePromiseOfItsContract(t *testing.T) {
	t.Parallel()
	s := tt.New(t)
	startJob(s).Return(tt.Note("gibberish"))
	s.ExpectState(tt.Ready, "job")
	if why := s.Task("job").Attempts[0].Explanation; !strings.Contains(why, "that is gibberish") {
		t.Errorf("the attempt broke because %q", why)
	}
}

// The child keeps its own promise, but the task that handed off to it made
// another one.
func TestAnHeirsValueMustKeepThePromiseOfTheFirstTask(t *testing.T) {
	t.Parallel()
	for text, want := range map[string]taskv1.State{"gibberish": tt.Failed, "sense": tt.Succeeded} {
		s := tt.New(t)
		job := startJob(s)
		job.Submit("heir", tt.Look("rail"))
		job.HandOff("heir")
		complete(s, "job/heir", text)
		s.ExpectState(want, "job")
		if want == tt.Failed {
			s.ExpectFailure("job", dependencyFailed, "job/heir", "that is gibberish")
		}
	}
}

func TestAQuestionThatIsNotAskedYetCannotBeAnswered(t *testing.T) {
	t.Parallel()
	s := tt.New(t)
	job := startJob(s)
	job.Submit("look", tt.Look("rail"))
	job.Submit("draft", tt.Draft("plain").Fill("sources", "look"))
	s.Rewrite("job/draft", func(t *taskv1.Task) { t.Human = true })
	s.Refused(task.Conflict, "cannot be answered now").Answer("job/draft", "dave", tt.Note("early"))
}

// An upgrade that only adds optional things carries unfinished tasks over: the
// new program hands them out, takes their answers, and lets their parents ask
// for them again.
func TestATaskOfAVersionThatIsStillTakenGoesOn(t *testing.T) {
	t.Parallel()
	takeVersion0(t, writing+"Look")
	takeVersion0(t, writing+"Review")
	s := tt.New(t)
	job := startJob(s)
	job.Submit("look", tt.Look("rail"))
	job.Submit("person", tt.Review("ok?"))
	old := func(t *taskv1.Task) { t.ContractVersion = 0 }
	s.Rewrite("job/look", old)
	s.Rewrite("job/person", old)

	job.Submit("look", tt.Look("rail"))
	job.Refused(task.Conflict, "asks for something else").Submit("look", tt.Look("road"))
	s.Do(task.Claim{Task: "job/look", Worker: "w", Offer: &taskv1.Offer{
		Contract: writing + "Look", ContractVersion: 1, Implementation: "test", ImplementationVersion: "1",
	}})
	s.ExpectState(tt.Running, "job/look")
	s.Answer("job/person", "dave", tt.Yes)
	s.ExpectState(tt.Succeeded, "job/person")
}

// takeVersion0 makes the program take a version 0 of a contract, as if it had
// since gained one optional thing.
func takeVersion0(t *testing.T, name string) {
	t.Helper()
	d, err := contract.Find(name)
	if err != nil {
		t.Fatal(err)
	}
	parts, err := contract.Shape(name)
	if err != nil {
		t.Fatal(err)
	}
	for i := range parts {
		contract.AddShape(name, 0, slices.Delete(slices.Clone(parts), i, i+1))
		if d.Takes(0) {
			return
		}
	}
	t.Fatalf("%s has nothing that may be added", name)
}
