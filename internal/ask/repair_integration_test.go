//go:build integration

package ask_test

import (
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/anypb"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	decisionv1 "github.com/davecarr1024/denden/gen/denden/decision/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/build"
	"github.com/davecarr1024/denden/internal/decision"
	"github.com/davecarr1024/denden/internal/develop"
	"github.com/davecarr1024/denden/internal/github"
	"github.com/davecarr1024/denden/internal/testkit/eventually"
	"github.com/davecarr1024/denden/internal/testkit/githubtest"
	"github.com/davecarr1024/denden/internal/testkit/worktest"
	"github.com/davecarr1024/denden/internal/work"
	"github.com/davecarr1024/denden/internal/workspace"
)

const firstRepair = "repair-refused-files-1"

// refusal is what the rules say of a patch that touches a file, as a writer reports it.
func refusal(t *testing.T, path string) string {
	t.Helper()
	err := workspace.Allowed(nil)(workspace.Changed{Path: path})
	if err == nil {
		t.Fatalf("%s is allowed", path)
	}
	return err.Error()
}

// loses has a writer, or a fixer if the name begins with fix, built from a commit fail with an explanation, after a cost.
func (o office) loses(name, commit, explanation string, cost int64) {
	o.t.Helper()
	o.losesAt(githubtest.Name, name, commit, explanation, cost)
}

// losesAt does it for some repository.
func (o office) losesAt(repository, name, commit, explanation string, cost int64) {
	o.t.Helper()
	ctx := o.t.Context()
	request := &changev1.ChangeRequest{Text: "x", Repository: &changev1.Repository{Name: repository, Commit: o.hub.Base}}
	client := work.Client{Tasks: o.real.Tasks, CapMicrodollars: 1000}
	contract, version := develop.WriteChange.Name, develop.WriteChange.Version
	var err error
	if strings.HasPrefix(name, "fix") {
		contract, version = develop.FixChange.Name, develop.FixChange.Version
		_, err = work.Submit(ctx, client, name, develop.FixChange, &changev1.FixChangeRequest{Patch: &changev1.Patch{Request: request}})
	} else {
		_, err = work.Submit(ctx, client, name, develop.WriteChange, &changev1.WriteChangeRequest{Request: request})
	}
	if err != nil {
		o.t.Fatal(err)
	}
	claim, err := o.real.Tasks.Claim(ctx, connect.NewRequest(&taskv1.ClaimRequest{Worker: "writer", Offers: []*taskv1.Offer{{
		Contract: contract, ContractVersion: version, Implementation: "fake", ImplementationVersion: "1",
		MaxMicrodollars: 10, Quota: "claude-plan", Build: commit,
	}}}))
	if err != nil {
		o.t.Fatal(err)
	}
	if _, err := o.real.Tasks.ReportUsage(ctx, connect.NewRequest(&taskv1.ReportUsageRequest{
		Lease: claim.Msg.Lease, Usage: &taskv1.Usage{Microdollars: cost},
	})); err != nil {
		o.t.Fatal(err)
	}
	_, err = o.real.Tasks.Finish(ctx, connect.NewRequest(&taskv1.FinishRequest{
		Lease:  claim.Msg.Lease,
		Result: &taskv1.FinishRequest_Failure{Failure: &taskv1.Failure{Reason: taskv1.Reason_REASON_NOT_PERMITTED, Explanation: explanation}},
	}))
	if err != nil {
		o.t.Fatal(err)
	}
}

// has waits for a task.
func (o office) has(id string) *taskv1.Task {
	o.t.Helper()
	var found *taskv1.Task
	eventually.Within(o.t, 30*time.Second, id, func() error {
		got, err := o.real.Tasks.Get(o.t.Context(), connect.NewRequest(&taskv1.GetRequest{Id: id}))
		if err == nil {
			found = got.Msg.Task
		}
		return err
	})
	return found
}

// never fails the test if there is a task after some more looks.
func (o *planner) never(id string) {
	o.t.Helper()
	looked := o.looks.Load()
	eventually.Within(o.t, 30*time.Second, "the desk to look again", func() error {
		if o.looks.Load() < looked+10 {
			return errors.New("not yet")
		}
		return nil
	})
	if _, err := o.real.Tasks.Get(o.t.Context(), connect.NewRequest(&taskv1.GetRequest{Id: id})); connect.CodeOf(err) != connect.CodeNotFound {
		o.t.Errorf("there is a %s: %v", id, err)
	}
}

// answers reads the card with this name and answers it.
func (o office) answers(id string, response *decisionv1.Response) *decisionv1.Brief {
	o.t.Helper()
	asked := &decisionv1.DecideRequest{}
	if err := o.has(id).Input.UnmarshalTo(asked); err != nil {
		o.t.Fatal(err)
	}
	if err := decision.Complete(asked.Brief); err != nil {
		o.t.Error(err)
	}
	value, err := anypb.New(response)
	if err != nil {
		o.t.Fatal(err)
	}
	if _, err := o.real.Tasks.Answer(o.t.Context(), connect.NewRequest(&taskv1.AnswerRequest{
		Id: id, By: "dave", ContractVersion: decision.Decide.Version, Value: value,
	})); err != nil {
		o.t.Fatal(err)
	}
	return asked.Brief
}

func (o office) wants(id string) string {
	o.t.Helper()
	in := &changev1.DevelopChangeRequest{}
	t := o.has(id)
	if err := t.Input.UnmarshalTo(in); err != nil {
		o.t.Fatal(err)
	}
	if t.CapMicrodollars != 10e6 || in.Request.Repository.Commit != o.hub.Base {
		o.t.Errorf("asked for %v", t)
	}
	return in.Request.Text
}

// repairs is a planner whose plan has nothing left, so that only repairs are started.
func repairs(t *testing.T) *planner {
	t.Helper()
	p := plan(t, 9)
	p.chooses(nil)
	return p
}

func TestDendenRepairsAFaultThatComesBackAndAsksOnlyIfThatDidNotHelp(t *testing.T) {
	t.Parallel()
	o := repairs(t)
	old := o.hub.Base
	o.loses("lost-1", old, refusal(t, "internal/testkit/a.go"), 5)
	stop := o.plans(old)
	o.never(firstRepair)
	o.loses("fix-2", old, refusal(t, "internal/ask/ask.go"), 5)
	expect(t, o.wants(firstRepair), "refused 2 times", "internal/ask/ask.go, internal/testkit/a.go", "exactly as strict")
	stop()

	// The repair lands. What was lost before is no sign that it did not help, and
	// neither is a worker that cannot say what it was built from.
	o.hub.Commit("docs/a.md", "repaired\n")
	o.through = &http.Client{Transport: &flaky{RoundTripper: http.DefaultTransport, parts: []string{"/compare/"}}}
	repair, tries := o.hub.Base, 0
	o.decide(nil, func(string) *changev1.Developed {
		if tries++; tries > 1 {
			return nil
		}
		return opened(repair, true)
	})
	stop = o.plans(repair)
	o.loses("lost-3", build.Unknown, refusal(t, "internal/ask/ask.go"), 5)
	o.loses("lost-4", old, refusal(t, "internal/ask/ask.go"), 5)
	o.never(firstRepair + "-card-1")
	stop()

	o.hub.Commit("docs/a.md", "later\n")
	o.plans(o.hub.Base)
	o.loses("lost-5", o.hub.Base, refusal(t, "internal/ask/ask.go"), 5)
	// A look that cannot read a task or compare two commits changes nothing.
	// Any look takes at most two of these, and one in four looks at the repair.
	for range 8 {
		o.tasks.Next("Get", nil, worktest.Unavailable)
	}
	for range 8 {
		o.tasks.Next("Get", worktest.Unavailable)
	}
	brief := o.answers(firstRepair+"-card-1", &decisionv1.Response{Defer: true})
	expect(t, brief.Title+brief.Sections[0].Text, "did not help", "again, 1 time in")
	brief = o.answers(firstRepair+"-card-2", &decisionv1.Response{Choice: "again", Text: "Look at the fixer."})
	expect(t, brief.Reply, "all that Denden knows")

	// The second try ends with nothing, and the owner leaves it at that.
	expect(t, o.wants("repair-refused-files-2"), "refused 5 times", "Look at the fixer.")
	brief = o.answers("repair-refused-files-2-card-1", &decisionv1.Response{Choice: "no"})
	expect(t, brief.Title+brief.Sections[0].Text+brief.Sections[1].Heading+": "+brief.Sections[1].Text,
		"could not repair", "ended without a change", "How it ended: no")
	o.never("repair-refused-files-3")
}

func TestARepairCannotLoosenWhatARequestMayTouch(t *testing.T) {
	t.Parallel()
	o := repairs(t)
	for i := range 2 {
		o.loses(fmt.Sprint("lost-", i), o.hub.Base, refusal(t, "internal/testkit/a.go"), 5)
	}
	o.plans(o.hub.Base)
	in := &changev1.DevelopChangeRequest{}
	if err := o.has(firstRepair).Input.UnmarshalTo(in); err != nil {
		t.Fatal(err)
	}
	allow := workspace.Allowed(in.Request.MayChange)
	for _, path := range in.Request.MayChange {
		if _, err := os.Stat("../../" + path); err != nil {
			t.Error(err)
		}
		if err := allow(workspace.Changed{Path: path}); err != nil {
			t.Error(err)
		}
	}
	// The rules, what holds a landing to its request, and the tests of both.
	for _, path := range []string{
		"internal/workspace/policy.go", "internal/workspace/policy_test.go",
		"internal/publish/land.go", "internal/publish/land_test.go", ".denden/project.json",
		"internal/ask/repair.go", "internal/ask/repair_integration_test.go",
		"internal/develop/develop_test.go", "internal/develop/answer_test.go", "internal/develop/permitted_test.go",
	} {
		if _, err := os.Stat("../../" + path); err != nil {
			t.Error(err) // It has moved, and this list has to follow it.
		}
		if allow(workspace.Changed{Path: path}) == nil {
			t.Errorf("a repair may change %s", path)
		}
	}
	if allow(workspace.Changed{Path: "internal/workspace/more.go", Added: true}) == nil {
		t.Error("a repair may add to the rules")
	}
}

func TestOnlyPaidPatchesThatTouchedARefusedFileCountAsLost(t *testing.T) {
	t.Parallel()
	o := repairs(t)
	for i := range 3 {
		o.loses(fmt.Sprint("unpaid-", i), o.hub.Base, refusal(t, "internal/testkit/a.go"), 0)
		o.losesAt("some/other", fmt.Sprint("elsewhere-", i), o.hub.Base, refusal(t, "internal/testkit/a.go"), 5)
		o.loses(fmt.Sprint("other-", i), o.hub.Base, `refused: "x y" may only be changed if the request names it`, 5)
	}
	o.plans(o.hub.Base)
	o.never(firstRepair)
}

func TestWhatWasLostBeforeTheFirstDayDoesNotCount(t *testing.T) {
	t.Parallel()
	o := repairs(t)
	for i := range 2 {
		o.loses(fmt.Sprint("early-", i), o.hub.Base, refusal(t, "internal/testkit/a.go"), 5)
	}
	o.lossesFrom = o.has("early-1").Attempts[0].EndedAt.AsTime()
	o.plans(o.hub.Base)
	o.never(firstRepair)
	for i := range 2 {
		o.loses(fmt.Sprint("late-", i), o.hub.Base, refusal(t, "internal/ask/ask.go"), 5)
	}
	expect(t, o.wants(firstRepair), "refused 2 times", "The files: internal/ask/ask.go.")
}

func TestARepairCountsAsOneOfTheDaysChanges(t *testing.T) {
	t.Parallel()
	o := plan(t, 1)
	o.chooses(func(string) *changev1.Developed { return opened(o.hub.Base, true) }, "Ring")
	for i := range 2 {
		o.loses(fmt.Sprint("lost-", i), o.hub.Base, refusal(t, "internal/testkit/a.go"), 5)
	}
	o.plans(o.hub.Base)
	o.has(firstRepair)
	o.chosen(0)
}

func TestARepairThatWaitsOrWasTurnedDownIsNotAskedAbout(t *testing.T) {
	t.Parallel()
	o := repairs(t)
	aside := o.hub.Aside()
	o.decide(nil, func(string) *changev1.Developed { return opened(aside, false) })
	for i := range 2 {
		o.loses(fmt.Sprint("lost-", i), aside, refusal(t, "internal/testkit/a.go"), 5)
	}
	o.plans(o.hub.Base)
	// GitHub does not show the pull request yet.
	o.logged("GitHub answered 404")
	o.hub.Block("topic")
	if _, err := o.hub.Client().CreatePull(t.Context(), "topic", "main", "t", "b"); err != nil {
		t.Fatal(err)
	}
	o.never(firstRepair + "-card-1")
	o.hub.ChangePull(1, func(p *github.Pull) { p.State = "closed" })
	o.never(firstRepair + "-card-1")
}

func TestARepairThatSomebodyStoppedIsNotAskedAbout(t *testing.T) {
	t.Parallel()
	o := repairs(t)
	for i := range 2 {
		o.loses(fmt.Sprint("lost-", i), o.hub.Base, refusal(t, "internal/testkit/a.go"), 5)
	}
	o.plans(o.hub.Base)
	o.has(firstRepair)
	if _, err := o.real.Tasks.Cancel(t.Context(), connect.NewRequest(&taskv1.CancelRequest{Id: firstRepair, Reason: "no"})); err != nil {
		t.Fatal(err)
	}
	o.never(firstRepair + "-card-1")
}
