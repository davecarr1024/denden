package ask

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"connectrpc.com/connect"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	decisionv1 "github.com/davecarr1024/denden/gen/denden/decision/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/build"
	"github.com/davecarr1024/denden/internal/decision"
	"github.com/davecarr1024/denden/internal/develop"
	"github.com/davecarr1024/denden/internal/task"
	"github.com/davecarr1024/denden/internal/work"
)

// Denden repairs one kind of fault by itself: finished patches that are thrown away
// because they touch a file that their request does not let them change.
const (
	// repairKey starts the names of the tries. Whoever knows the number finds the task.
	repairKey = "repair-refused-files-"
	// repairCap is the most that a try may count, in dollars.
	repairCap = 10
	// repairAt is how often it has to happen within faultWindow.
	repairAt    = 2
	faultWindow = 24 * time.Hour
	// repairEvery is how many looks pass between two at whether a repair helped.
	repairEvery = 4
	// faultTasks bounds the tasks that are read, the latest changed first.
	faultTasks = 2000

	tryAgain, leaveIt = "again", "no" // The keys of the options.
)

// LossesFrom is LossesFrom of Den's desk. Before it, a writer was not told that
// internal/testkit is closed, and what was lost to that needs no repair any more.
var LossesFrom = time.Date(2027, time.January, 1, 0, 0, 0, 0, time.UTC)

// refusedFile is what workspace.Allowed says of such a file. Nothing else that a model
// wrote gets from here into a request, which is public.
var refusedFile = regexp.MustCompile(`^refused: "([A-Za-z0-9_./-]+)" (?:may only be changed if the request names it|is part of the test harness)$`)

// repairTests are the existing tests that a repair may change: those of what a writer is
// told. The tests that hold a patch to the files of its request are never among them, so a
// repair that lets more through fails the check.
var repairTests = []string{"internal/develop/look_rule_test.go", "internal/develop/test_setup_prompt_test.go"}

// thrown is one patch that was thrown away.
type thrown struct {
	path string
	// build is the commit of the worker that made it.
	build string
}

// thrownAway returns the paid patches for this repository that were lost like this in
// the last day.
func (d Desk) thrownAway(tasks []*taskv1.Task, now time.Time) []thrown {
	var all []thrown
	for _, t := range tasks {
		write, fix := &changev1.WriteChangeRequest{}, &changev1.FixChangeRequest{}
		var request *changev1.ChangeRequest
		switch {
		case t.Contract == develop.WriteChange.Name && t.Input.UnmarshalTo(write) == nil:
			request = write.Request
		case t.Contract == develop.FixChange.Name && t.Input.UnmarshalTo(fix) == nil:
			request = fix.Patch.GetRequest()
		}
		if request.GetRepository().GetName() != d.Hub.Repository {
			continue
		}
		for _, a := range t.Attempts {
			said := refusedFile.FindStringSubmatch(a.Explanation)
			// Without a cost, the request itself named such a file, and no patch was lost.
			if said != nil && a.State == taskv1.AttemptState_ATTEMPT_STATE_FAILED && a.Usage.GetMicrodollars() > 0 &&
				now.Sub(a.EndedAt.AsTime()) < faultWindow && !a.StartedAt.AsTime().Before(d.LossesFrom) {
				all = append(all, thrown{path: said[1], build: a.Build})
			}
		}
	}
	return all
}

// repair looks whether a repair helped, and asks the owner if it did not. Given
// the commit of main to start from, it asks for a repair once the fault has come up often
// enough, and reports whether it did.
//
// It keeps nothing: the tries and the questions about them have fixed names. There is
// one try at a time, and a further one only if the owner asks for it.
func (d Desk) repair(ctx context.Context, base string) (bool, error) {
	listed, err := d.Tasks.List(ctx, connect.NewRequest(&taskv1.ListRequest{LastChangedFirst: true, Limit: faultTasks}))
	if err != nil {
		return false, err
	}
	lost := d.thrownAway(listed.Msg.Tasks, listed.Msg.ReadAt.AsTime())
	said := ""
	for try := 1; ; try++ {
		key := fmt.Sprint(repairKey, try)
		asked, err := d.find(ctx, key)
		if err != nil {
			return false, err
		}
		if asked == nil {
			if base == "" || try == 1 && len(lost) < repairAt {
				return false, nil
			}
			return true, d.startRepair(ctx, key, base, lost, said)
		}
		tried, err := d.tried(ctx, asked, lost)
		if err != nil || tried == nil {
			return false, err
		}
		response, err := d.askAbout(ctx, key, tried)
		if err != nil || response.GetChoice() != tryAgain {
			return false, err
		}
		said = response.Text
	}
}

// repairsSince counts the tries that were asked for after a time. It finds each by its
// name, so that none is lost from a list.
func (d Desk) repairsSince(ctx context.Context, after time.Time) (int, error) {
	count := 0
	for try := 1; ; try++ {
		asked, err := d.find(ctx, fmt.Sprint(repairKey, try))
		if err != nil || asked == nil {
			return count, err
		}
		if asked.SubmittedAt.AsTime().After(after) {
			count++
		}
	}
}

// startRepair asks for a repair as a comment would ask for a change, so that it passes
// the same checks, reviews and rules for landing.
func (d Desk) startRepair(ctx context.Context, key, base string, lost []thrown, said string) error {
	var paths []string
	for _, l := range lost {
		paths = append(paths, l.path)
	}
	slices.Sort(paths)
	text := fmt.Sprintf(`Lose fewer finished patches to files that a request does not let them change.

Denden noticed this fault in its own records. In the last day, finished and paid patches of its writer were refused %s, each because it touched one file that its request does not let it change. All of the patch was lost each time. The files: %s.

Find out from the code why a writer still touches such files, for example because it is not told of a rule, or not clearly. The rules are in internal/workspace/policy.go, and what a writer is told is in internal/develop/prompts.go. Repair the cause with the smallest change.

- What a patch may change stays exactly as strict as it is, and so do every cap, limit, check and approval. Retry nothing. A request may never touch more files than it was allowed, and no guarded file becomes less guarded.
- Test it as the tests beside internal/develop/prompts.go do.
- If the code shows no cause that such a change can repair, change nothing and say what you found.
`, times(len(lost)), strings.Join(slices.Compact(paths), ", "))
	if said != "" {
		text += "\nAn earlier try did not help. On asking for this one, the owner said:\n" + said + "\n"
	}
	args := []string{"change", "-key", key, "-cap", fmt.Sprint(repairCap)}
	for _, path := range repairTests {
		args = append(args, "-may-change", path)
	}
	_, err := d.run(ctx, append(args, d.Hub.Repository+"@"+base, text))
	return err
}

// tried returns what to ask the owner about a try, or nil if there is nothing to ask:
// it goes on or waits to be landed, somebody stopped it, or the fault is gone.
func (d Desk) tried(ctx context.Context, asked *taskv1.Task, lost []thrown) (*decisionv1.Brief, error) {
	if !task.Final(asked.State) || asked.State == taskv1.State_STATE_CANCELLED {
		return nil, nil
	}
	about := &decisionv1.Brief{
		Title: "Denden could not repair a fault of its own",
		Summary: "Finished changes are thrown away because they touch a file that they may not change. " +
			fmt.Sprintf("Another try may count up to %d dollars of what the plans allow.", repairCap),
		Options: []*decisionv1.Option{{Key: tryAgain, Label: "Try once more"}, {Key: leaveIt, Label: "Leave it"}},
		Links:   []*decisionv1.Link{{Label: "The try", Target: &decisionv1.Link_Task{Task: asked.Id}}},
	}
	what := "Denden asked itself for a repair, and that ended without a change."
	end := &changev1.Developed{}
	if returned(asked, end) && end.GetPullRequest() != nil {
		pull := end.GetPullRequest()
		_, onMain, err := d.became(ctx, asked)
		if err != nil || !onMain {
			return nil, err // It waits for a person, or one turned it down.
		}
		again, err := d.sinceRepair(ctx, lost, pull.Head.GetRepository().GetCommit())
		if err != nil || again == 0 {
			return nil, err
		}
		about.Title = "A repair by Denden did not help"
		about.Links = append(about.Links, &decisionv1.Link{Label: "The change", Target: &decisionv1.Link_Url{Url: pull.Url}})
		what = fmt.Sprintf("Denden made a repair, and it is in use. Since then this happened again, %s in the last day.", times(again))
	}
	about.Sections = []*decisionv1.Section{{Heading: "What was tried", Text: what}}
	// What a writer found may be why no try can help. It is a model's text, so it is shown
	// to the owner and never put into a request.
	if found := strings.TrimSpace(asked.Outcome.GetFailure().GetExplanation() + "\n" + end.Checked.GetLog()); found != "" && end.GetPullRequest() == nil {
		about.Sections = append(about.Sections, &decisionv1.Section{Heading: "How it ended", Text: short(found)})
	}
	return about, nil
}

// sinceRepair counts the patches that were lost although the worker had the repair.
func (d Desk) sinceRepair(ctx context.Context, lost []thrown, repair string) (int, error) {
	count := 0
	for _, l := range lost {
		if l.build == "" || l.build == build.Unknown {
			continue
		}
		// Neither commit changes, so the answer stays.
		key := l.build + " " + repair
		has, known := d.planned.holds[key]
		if !known {
			common, err := d.Hub.MergeBase(ctx, l.build, repair)
			if err != nil {
				return 0, err
			}
			has = common == repair
			d.planned.holds[key] = has
		}
		if has {
			count++
		}
	}
	return count, nil
}

// askAbout asks the owner about a try, and again as long as they choose nothing. It
// returns nil until they have chosen.
func (d Desk) askAbout(ctx context.Context, key string, about *decisionv1.Brief) (*decisionv1.Response, error) {
	for round := 1; ; round++ {
		id := fmt.Sprintf("%s-card-%d", key, round)
		card, err := d.find(ctx, id)
		if err != nil {
			return nil, err
		}
		if card == nil {
			if round > 1 {
				about.Reply = "This is all that Denden knows about it. It acts only on a button, and words beside one go with it."
			}
			_, err := work.Submit(ctx, work.Client{Tasks: d.Tasks}, id, decision.Decide, &decisionv1.DecideRequest{Brief: about})
			return nil, err
		}
		response := &decisionv1.Response{}
		if !returned(card, response) || response.Choice != "" {
			return response, nil // Without a choice, it waits or was cancelled.
		}
	}
}

func times(n int) string {
	if n == 1 {
		return "1 time"
	}
	return fmt.Sprint(n, " times")
}
