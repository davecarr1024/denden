// Package develop takes a change to a repository from a request to an open pull
// request whose head passed the check. It works in rounds: write or fix, publish,
// check, and review, and then landing. Every step is a task, so nothing has to stay alive between them.
package develop

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"path"
	"slices"
	"strconv"
	"strings"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/proto"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	"github.com/davecarr1024/denden/gen/denden/knowledge/v1/knowledgev1connect"
	reviewv1 "github.com/davecarr1024/denden/gen/denden/review/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/contract"
	"github.com/davecarr1024/denden/internal/decision"
	"github.com/davecarr1024/denden/internal/judge"
	"github.com/davecarr1024/denden/internal/project"
	"github.com/davecarr1024/denden/internal/publish"
	"github.com/davecarr1024/denden/internal/review"
	"github.com/davecarr1024/denden/internal/task"
	"github.com/davecarr1024/denden/internal/work"
	"github.com/davecarr1024/denden/internal/workspace"
)

const (
	version = "v18"

	defaultRounds = 5
	// formerRounds is what a request that names none had by default when
	// formerVersion began it.
	formerRounds  = 3
	formerVersion = "v14"
	// furtherSince is the number of the first version that may repair a head after
	// the second review, and has one judged that a repair left unchanged.
	furtherSince = 16
	// judgedSince is the number of the first version that has a change judged before the
	// owner is asked about it.
	judgedSince = 17
	// MaxRounds is how many rounds fit into a tree of tasks, which each round
	// makes two levels deeper, and each update one. The review of the last head adds
	// two more. A question to the owner is asked only if it fits as well, but repairs
	// after it may not. Then the head that passed is opened as it is.
	MaxRounds = 6
	// roomToAsk is how many levels a question to the owner and all that can follow it
	// take: the answer, the next step, two updates, and a review.
	roomToAsk = 7
	// roomToRepair is roomToAsk after a round that the owner asked for.
	roomToRepair = 2 + roomToAsk
	// maxUpdates is how often a change is brought up to a main that moved. After
	// that, it is opened as it is.
	maxUpdates = 2
	// maxDiff is the most bytes of a patch, because the last step of a round
	// holds two of them.
	maxDiff = 256 << 10
)

// The contracts of developing a change.
var (
	DevelopChange = contract.Must[*changev1.DevelopChangeRequest, *changev1.Developed]("denden.change.v1.ChangeService.DevelopChange").
			Promising(ending)
	WriteChange = contract.Must[*changev1.WriteChangeRequest, *changev1.Patch]("denden.change.v1.ChangeService.WriteChange").
			Promising(func(in *changev1.WriteChangeRequest, out *changev1.Patch) error {
			return answering(in.Request, out)
		})
	FixChange = contract.Must[*changev1.FixChangeRequest, *changev1.Patch]("denden.change.v1.ChangeService.FixChange").
			Promising(func(in *changev1.FixChangeRequest, out *changev1.Patch) error {
			return answering(in.Patch.GetRequest(), out)
		})
	NextStep = contract.Must[*changev1.NextStepRequest, *changev1.Developed]("denden.change.v1.ChangeService.NextStep").
			Promising(func(in *changev1.NextStepRequest, out *changev1.Developed) error {
			return ending(in.Develop, out)
		})
	Answered = contract.Must[*changev1.AnsweredRequest, *changev1.Developed]("denden.change.v1.ChangeService.Answered").
			Promising(func(in *changev1.AnsweredRequest, out *changev1.Developed) error {
			return ending(in.Step.GetDevelop(), out)
		})
)

// answering checks that a patch is for the request that was made, so that a
// writer cannot widen what it may change, and names only files that it may.
func answering(request *changev1.ChangeRequest, patch *changev1.Patch) error {
	switch {
	case !proto.Equal(request, patch.Request):
		return errors.New("the patch is for another request")
	case len(patch.Diff) == 0:
		return errors.New("the patch changes nothing")
	case len(patch.Diff) > maxDiff:
		return fmt.Errorf("the patch takes more than %d bytes", maxDiff)
	case patch.Title == "" || patch.Explanation == "":
		return errors.New("the patch needs a title and an explanation")
	case strings.ContainsAny(patch.Title, "\r\n"):
		return errors.New("the title of the patch is longer than a line")
	}
	return workspace.CheckPatch([]byte(patch.Diff), request.GetMayChange())
}

// ending checks that the end is about the request, and that only a head that
// passed has a pull request.
//
// The rounds of an end are those that are known to have been begun. If
// repair_failed is set, more was tried than what ended with a verdict, and there
// may have been more rounds than are counted.
func ending(in *changev1.DevelopChangeRequest, out *changev1.Developed) error {
	head := out.Checked.GetHead()
	passed := out.Checked.GetResult() == changev1.Checked_RESULT_PASSED
	switch {
	case head.GetRepository().GetName() != in.GetRequest().GetRepository().GetName() || head.GetBase() == "":
		return errors.New("the head is not for this repository, or has no base")
	case out.Rounds <= in.GetFinishedRounds() || out.Rounds > cmp.Or(in.GetMaxRounds(), defaultRounds):
		return fmt.Errorf("it cannot have taken %d rounds", out.Rounds)
	case passed != (out.GetPullRequest() != nil):
		return errors.New("a head has a pull request if, and only if, it passed the check")
	case passed && !proto.Equal(out.GetPullRequest().Head, head):
		return errors.New("the pull request is for another head")
	case passed && out.Reviewed == nil && !in.GetWithoutReview():
		return errors.New("a head that passed must be reviewed, or it must say why it was not")
	case passed != (out.Landing != nil):
		return errors.New("it must say whether a head that passed was landed")
	case passed:
		return publish.Landed(head, out.Landing)
	case out.GetStopped() == changev1.Developed_STOPPED_UNSPECIFIED:
		return errors.New("it must say why it stopped")
	}
	return nil
}

// rounds is how many rounds a step decides by. A request that names none has the
// default written into it by withRounds before its second round, so a step that
// still names none is of a request that began with formerRounds.
func rounds(in *changev1.DevelopChangeRequest) int32 {
	return cmp.Or(in.GetMaxRounds(), formerRounds)
}

// withRounds writes the default into a first round that names no number, so that
// every later step reads it there. It leaves alone one that formerVersion first
// attempted, which keeps what it began with, and may have submitted steps that
// an attempt has to repeat unchanged.
func withRounds(ctx context.Context, t *work.Task, in *changev1.DevelopChangeRequest) (*changev1.DevelopChangeRequest, error) {
	if in.MaxRounds != 0 {
		return in, nil
	}
	own, err := t.Get(ctx, t.ID)
	if err != nil || own.Attempts[0].ImplementationVersion == formerVersion {
		return in, err
	}
	in = proto.CloneOf(in)
	in.MaxRounds = defaultRounds
	return in, nil
}

// begunBefore reports whether a version older than the numbered one has attempted
// the task. It may have submitted steps that an attempt has to repeat unchanged.
func begunBefore(ctx context.Context, t *work.Task, number int) (bool, error) {
	own, err := t.Get(ctx, t.ID)
	return slices.ContainsFunc(own.GetAttempts(), func(a *taskv1.Attempt) bool {
		n, _ := strconv.Atoi(strings.TrimPrefix(a.ImplementationVersion, "v"))
		return n < number
	}), err
}

// Lessons is where the rounds find what earlier repairs teach. Without it
// writers are given none.
type Lessons struct {
	Items knowledgev1connect.KnowledgeServiceClient
	// LocalRepositories is for tests only, as in workspace.Source.
	LocalRepositories string
}

// forWriter returns the lessons for the step of a round that is about to be
// submitted under key. An attempt that starts over takes those that the step was
// submitted with, so that it submits the same again.
func (l Lessons) forWriter(ctx context.Context, t *work.Task, key string, request *changev1.ChangeRequest, diff string) ([]*changev1.GivenLesson, error) {
	if l.Items == nil {
		return nil, nil
	}
	child, err := t.Get(ctx, t.ID+"/"+key)
	switch {
	case err == nil:
		write, fix := &changev1.WriteChangeRequest{}, &changev1.FixChangeRequest{}
		if key == "write" {
			err = child.Input.UnmarshalTo(write)
			return write.Lessons, err
		}
		err = child.Input.UnmarshalTo(fix)
		return fix.Lessons, err
	case connect.CodeOf(err) != connect.CodeNotFound:
		return nil, err
	}
	// A lesson concerns a file that the request names, or that the patch changes.
	named := slices.Concat(request.GetMayChange(), workspace.Paths([]byte(diff)))
	for _, word := range fileWord.FindAllString(request.GetText(), -1) {
		named = append(named, strings.TrimSuffix(word, "."))
	}
	repository := request.GetRepository()
	return publish.GatherLessons(ctx, l.Items, repository.GetName(), named, func(ctx context.Context) (paths []string, err error) {
		files, err := workspace.Open(ctx, workspace.Source{
			Repository: repository.GetName(), Base: repository.GetCommit(), Head: repository.GetCommit(),
			LocalRepositories: l.LocalRepositories,
		})
		if err != nil {
			return nil, err
		}
		defer func() { err = errors.Join(err, files.Close()) }()
		return files.Files(ctx, repository.GetCommit())
	}), nil
}

// Implementations returns the programs that drive the rounds. They cost nothing
// and change nothing outside Denden.
func Implementations(lessons Lessons) []work.Implementation {
	return []work.Implementation{
		work.Implement(DevelopChange, "plan", version, lessons.developChange),
		work.Implement(NextStep, "plan", version, nextStep),
		work.Implement(Answered, "plan", version, answered),
	}
}

// developChange plans one round and hands off to its last step.
func (l Lessons) developChange(ctx context.Context, t *work.Task, in *changev1.DevelopChangeRequest) (work.Result[*changev1.Developed], error) {
	p := work.NewPlan(ctx, t)
	if err := valid(in); err != nil {
		p.Err = &work.Failure{Reason: taskv1.Reason_REASON_INVALID_INPUT, Explanation: err.Error()}
	}
	var patch work.Handle[*changev1.Patch]
	if in.FinishedRounds == 0 {
		var err error
		if in, err = withRounds(ctx, t, in); err != nil {
			return work.Result[*changev1.Developed]{}, err
		}
		lessons, err := l.forWriter(ctx, t, "write", in.Request, "")
		if err != nil {
			return work.Result[*changev1.Developed]{}, err
		}
		patch = work.Step(p, "write", WriteChange, &changev1.WriteChangeRequest{Request: in.Request, Lessons: lessons})
	} else {
		lessons, err := l.forWriter(ctx, t, "fix", in.LastPatch.GetRequest(), in.LastPatch.GetDiff())
		if err != nil {
			return work.Result[*changev1.Developed]{}, err
		}
		patch = work.Step(p, "fix", FixChange, &changev1.FixChangeRequest{
			Patch: in.LastPatch, Checked: in.LastChecked, Findings: atLeast(reviewv1.Rank_RANK_SHOULD_FIX, in.LastReviewed),
			Lessons: lessons,
		})
		// A repair that left conflict markers is neither checked nor brought up to main.
		if HoldsConflict(in.LastPatch, in.LastChecked) {
			repair, err := work.Outcome(p, patch)
			if err != nil {
				return work.Result[*changev1.Developed]{}, err
			}
			if len(conflicted(repair.Diff)) > 0 {
				return work.HandOff(unmerged(p, &changev1.NextStepRequest{Develop: in, Patch: repair}))
			}
		}
		// A check of a repair that main has left behind would be wasted.
		if in, patch, err = onNewest(p, in, patch); err != nil {
			return work.Result[*changev1.Developed]{}, err
		}
	}
	head := work.Step(p, "publish", publish.PublishChange, &changev1.PublishChangeRequest{}, work.Bind("patch", patch))
	checked := work.Step(p, "check", publish.CheckChange, &changev1.CheckChangeRequest{}, work.Bind("head", head))
	next := work.Step(p, "next", NextStep, &changev1.NextStepRequest{Develop: in},
		work.Bind("patch", patch), work.Bind("checked", checked))
	return work.HandOff(next, p.Err)
}

// onNewest brings a repair up to main, if that has moved and the repair fits onto
// it. It returns the patch to publish, and what is asked for with its base. This
// costs no check, so it is not counted as an update.
func onNewest(p *work.Plan, in *changev1.DevelopChangeRequest, fixed work.Handle[*changev1.Patch]) (
	*changev1.DevelopChangeRequest, work.Handle[*changev1.Patch], error,
) {
	repair, err := work.Outcome(p, fixed)
	// If nothing was repaired, it has to stay the head that was judged.
	if err != nil || repair.Diff == in.LastPatch.Diff {
		return in, fixed, err
	}
	updated := work.Step(p, "update", publish.UpdateChange, &changev1.UpdateChangeRequest{Patch: repair})
	newer, err := work.Outcome(p, updated)
	if err != nil {
		if failed(err) {
			err = nil
		}
		return in, fixed, err
	}
	in = proto.CloneOf(in)
	in.Request = newer.Request
	return in, updated, nil
}

// conflicted returns the files of a patch that add a line with a conflict marker, as
// UpdateChange writes it.
func conflicted(diff string) []string {
	var files []string
	for _, file := range strings.Split("\n"+diff, "\ndiff --git ")[1:] {
		if strings.Contains(file, "\n+<<<<<<< main") || strings.Contains(file, "\n+>>>>>>> change") {
			files = append(files, workspace.Paths([]byte("diff --git "+file))...)
		}
	}
	return files
}

// conflictLog is what the fixer is told about a head that holds conflict markers.
func conflictLog(files []string) string {
	return fmt.Sprintf("Main changed the same lines as this change, in %s. Keep both changes, and remove every conflict marker.",
		strings.Join(files, ", "))
}

// HoldsConflict reports whether a verdict is the one that unmerged makes, about a
// patch that holds conflict markers. Only the two together tell, because a change may
// add such lines on purpose.
func HoldsConflict(patch *changev1.Patch, checked *changev1.Checked) bool {
	files := conflicted(patch.GetDiff())
	return len(files) > 0 && checked.GetResult() == changev1.Checked_RESULT_FAILED && checked.GetLog() == conflictLog(files)
}

// unmerged publishes a patch that holds conflict markers, because a repair starts from
// the files of a published head. The next step goes on from a failed verdict that is
// made here, so no check is waited for and the head cannot pass.
func unmerged(p *work.Plan, next *changev1.NextStepRequest) (work.Handle[*changev1.Developed], error) {
	head, err := work.Outcome(p, work.Step(p, "publish", publish.PublishChange, &changev1.PublishChangeRequest{Patch: next.Patch}))
	if err != nil {
		return work.Handle[*changev1.Developed]{}, err
	}
	next.Checked = &changev1.Checked{Head: head, Result: changev1.Checked_RESULT_FAILED, Log: conflictLog(conflicted(next.Patch.Diff))}
	return work.Step(p, "next", NextStep, next), p.Err
}

// worthARound reports whether what should be fixed is to be repaired although
// nothing blocks. It is only after the first review and the second, and only in
// a file of the change: a review rarely finds nothing at all.
//
// The input does not count the reviews. But after each one the change went on by
// a finished round or an update, so with only one of those there was only one
// review before this one. An answer of the owner sets the updates back, so none
// is counted after it. A step that an older version began stays with the one
// round after the first review.
func worthARound(in *changev1.NextStepRequest, reviewed *changev1.Reviewed, older bool) bool {
	develop := in.Develop
	if develop.GetLastReviewed() != nil && (older || develop.GetApproved() != "" || develop.GetFinishedRounds()+develop.GetUpdates() > 1) {
		return false
	}
	paths := workspace.Paths([]byte(in.Patch.GetDiff()))
	return slices.ContainsFunc(atLeast(reviewv1.Rank_RANK_SHOULD_FIX, reviewed), func(f *reviewv1.Finding) bool {
		return slices.Contains(paths, f.File)
	})
}

// atLeast returns the findings of a rank or a more serious one.
func atLeast(rank reviewv1.Rank, reviewed *changev1.Reviewed) []*reviewv1.Finding {
	var found []*reviewv1.Finding
	for _, f := range reviewed.GetFindings() {
		if f.Rank <= rank { // The most serious rank is the lowest number.
			found = append(found, f)
		}
	}
	return found
}

func valid(in *changev1.DevelopChangeRequest) error {
	switch {
	case in.Request.GetRepository().GetName() == "" || in.Request.GetRepository().GetCommit() == "" || in.Request.GetText() == "":
		return errors.New("a request needs a repository, a commit, and a text")
	case in.MaxRounds < 0 || in.MaxRounds > MaxRounds:
		return fmt.Errorf("a change can have at most %d rounds", MaxRounds)
	case in.FinishedRounds < 0 || in.FinishedRounds >= rounds(in):
		return errors.New("no round is left")
	case (in.FinishedRounds > 0) != (in.LastPatch != nil && in.LastChecked != nil):
		return errors.New("only a finished round has a patch and a verdict")
	case in.Updates < 0 || in.Updates > maxUpdates:
		return fmt.Errorf("a change can be brought up to main at most %d times", maxUpdates)
	}
	return nil
}

// nextSteps holds the keys under which nextStep submits up to its last look at
// main, in that order. By them overCap tells how far an earlier attempt got.
var nextSteps = []string{
	"update", "update-conflict", "check-again", "update-passed", "update-passed-conflict",
	"prepare", "assess", "review", "second-opinion", "round", "update-reviewed",
}

// nextStep decides from recorded facts only, so an attempt that starts over
// decides the same.
func nextStep(ctx context.Context, t *work.Task, in *changev1.NextStepRequest) (work.Result[*changev1.Developed], error) {
	none := work.Result[*changev1.Developed]{}
	// older keeps a step to what it may have submitted before an upgrade. Only one
	// that follows a review can differ.
	older := false
	if in.Develop.GetLastReviewed() != nil {
		var err error
		if older, err = begunBefore(ctx, t, furtherSince); err != nil {
			return none, err
		}
	}
	end := &changev1.Developed{Checked: in.Checked, Rounds: in.Develop.GetFinishedRounds() + 1, RepairFailed: in.GetRepairFailed()}
	passed := in.Checked.GetResult() == changev1.Checked_RESULT_PASSED
	// A head can pass after it failed, such as if its check was run again. Then
	// nobody has reviewed it, although the fixer changed nothing.
	last := in.Develop.GetLastChecked()
	unchanged := last.GetResult() == in.Checked.GetResult() && proto.Equal(last.GetHead(), in.Checked.GetHead())
	reviewed := in.Develop.GetLastReviewed()
	var assessed *changev1.Assessment
	p := work.NewPlan(ctx, t)
	// behind is how the head did after it was brought up to main, if it was.
	var behind *changev1.Developed
	// A repair is brought up to main anyway, by onNewest, so a failed head is
	// repaired first. It is brought up as it is only if the fixer changed nothing,
	// as then the fault may not be the change's, or if no round is left or the cap
	// cannot pay for one.
	// A head that holds conflict markers stays as it is: a newer main or another check
	// would not repair it.
	holds := HoldsConflict(in.Patch, in.Checked)
	// short is why the cap cannot pay for a repair that would otherwise be started.
	short := ""
	if !passed && !holds {
		spent := unchanged || end.Rounds >= rounds(in.Develop)
		var next work.Handle[*changev1.Developed]
		var err error
		if !spent {
			short, err = overCap(ctx, t, "round")
			spent = short != ""
		}
		// A failed head has nothing to fall back on, so nothing waits for the new one.
		if err == nil && spent {
			next, err = bringUp(ctx, t, p, "update", in, reviewed, end)
		}
		if err != nil || next.ID != "" {
			return work.HandOff(next, err)
		}
	}
	// look is the key under which main is looked at for a head that passed. After a
	// second check it has to be looked at anew.
	look := "update"
	// A check can fail by chance. If neither the fixer nor a newer main changes the
	// head, it is checked once more, and this step goes on from that verdict. A step
	// of its own for that would make the deepest tree too deep.
	if !passed && !holds && unchanged && last != nil && !in.Develop.GetCheckedAgain() {
		look = "update-passed"
		var err error
		if in, err = checkAgain(p, in); err != nil {
			return none, err
		}
		end.Checked, passed = in.Checked, in.Checked.GetResult() == changev1.Checked_RESULT_PASSED
		unchanged = !passed
	}
	if passed && !unchanged && !in.Develop.GetWithoutReview() {
		// A review of a head that main has left behind would be wasted.
		var err error
		if behind, err = keepUp(ctx, t, p, look, in, reviewed, end); err != nil {
			return none, err
		}
		if behind.GetPullRequest() != nil {
			return work.Return(behind)
		}
		if reviewed, assessed, err = reviewHead(ctx, t, in); err != nil {
			return none, err
		}
	}
	good := passed && len(atLeast(reviewv1.Rank_RANK_BLOCKING, reviewed)) == 0

	repair := (!good || worthARound(in, reviewed, older)) && !unchanged && behind == nil && end.Rounds < rounds(in.Develop)
	// A failed head was asked about above. A second answer could differ from the
	// first, by which it was or was not brought up to main.
	if repair && (passed || holds) {
		// After an error nothing more is submitted.
		short, p.Err = overCap(ctx, t, "round", nextSteps[:slices.Index(nextSteps, "round")]...)
	}
	if repair && short == "" {
		round := work.Step(p, "round", DevelopChange, &changev1.DevelopChangeRequest{
			Request: in.Develop.GetRequest(), MaxRounds: in.Develop.GetMaxRounds(), WithoutReview: in.Develop.GetWithoutReview(),
			FinishedRounds: end.Rounds, LastPatch: in.Patch, LastChecked: in.Checked, LastReviewed: reviewed, Updates: in.Develop.GetUpdates(),
			CheckedAgain: in.Develop.GetCheckedAgain(),
		})
		if !passed {
			return work.HandOff(round, p.Err)
		}
		// This head passed, so it is not lost if a repair comes to nothing.
		later, err := work.Outcome(p, round)
		switch {
		case failed(err):
			// That round was begun, so it counts. Only the explanation could tell
			// whether more were begun after it, and that is not parsed.
			end.RepairFailed = err.Error()
			end.Rounds++
		case err != nil:
			return none, err
		}
		if later.GetPullRequest() != nil {
			return work.Return(later)
		}
		end.Rounds = max(end.Rounds, later.GetRounds())
	}

	judgment := ""
	switch {
	case passed:
		// What is still blocked waits for a person. A new head would only have it
		// reviewed until nobody finds the fault.
		if good && behind == nil {
			var err error
			if behind, err = keepUp(ctx, t, p, "update-reviewed", in, reviewed, end); err != nil {
				return none, err
			}
			if behind.GetPullRequest() != nil {
				return work.Return(behind)
			}
			// The answer that this step goes on from was about this very head.
			answered := unchanged && in.Develop.GetApproved() != ""
			cleared := false
			if behind == nil && in.Develop.GetApproved() == "" && !in.WithoutQuestion {
				var err error
				if judgment, cleared, err = judged(ctx, t, p, in, assessed, reviewed); err != nil {
					return none, err
				}
			}
			if behind == nil && !answered && !cleared && !in.WithoutQuestion && strings.Count(t.ID, "/")+roomToAsk <= task.MaxDepth {
				asked, err := askOwner(p, in, reviewed, end)
				if err != nil || asked.ID != "" {
					return work.HandOff(asked, err)
				}
			}
		}
		if behind != nil {
			end.RepairFailed, end.Rounds = behind.RepairFailed, max(end.Rounds, behind.Rounds)
		}
		opened := work.Step(p, "open", publish.OpenChange, &changev1.OpenChangeRequest{
			Patch: in.Patch, Checked: in.Checked, Review: reviewed.GetReview(), SecondOpinion: reviewed.GetSecondOpinion(), Judgment: judgment,
		})
		pull, err := work.Outcome(p, opened)
		if err != nil {
			return none, err
		}
		end.Reviewed, end.End = reviewed, &changev1.Developed_PullRequest{PullRequest: pull}
		land := work.Step(p, "land", publish.LandChange, &changev1.LandChangeRequest{
			Patch: in.Patch, PullRequest: pull,
			Review: reviewed.GetReview(), SecondOpinion: reviewed.GetSecondOpinion(), Approved: in.Develop.GetApproved(),
		})
		end.Landing, err = work.Outcome(p, land)
		switch {
		case failed(err): // The pull request is still there for a person.
			end.Landing = &changev1.Landing{Reasons: []string{err.Error()}}
		case err != nil:
			return none, err
		}
	case short != "":
		// The head failed, and the request ends here as it would once a round that
		// waits for the cap was given up.
		return none, &work.Failure{Reason: taskv1.Reason_REASON_BUDGET_EXHAUSTED, Explanation: fmt.Sprintf(
			"the head %s did not pass, and %s", in.Checked.GetHead().GetRepository().GetCommit(), short,
		)}
	case unchanged:
		end.End = &changev1.Developed_Stopped_{Stopped: changev1.Developed_STOPPED_NOTHING_CHANGED}
	default:
		end.End = &changev1.Developed_Stopped_{Stopped: changev1.Developed_STOPPED_ROUND_LIMIT}
	}
	return work.Return(end)
}

// checkAgain has the failed head of a step checked once more. It returns the step
// with the new verdict, which records that the change has had its second check.
func checkAgain(p *work.Plan, in *changev1.NextStepRequest) (*changev1.NextStepRequest, error) {
	checked, err := work.Outcome(p, work.Step(p, "check-again", publish.CheckChange, &changev1.CheckChangeRequest{
		Head: in.Checked.GetHead(), FailedRunUrl: in.Checked.GetRunUrl(),
	}))
	if err != nil {
		return nil, err
	}
	in = proto.CloneOf(in)
	in.Checked, in.Develop.CheckedAgain = checked, true
	return in, nil
}

// judged has a model that wrote none of a change say whether it may land without a person,
// if the project's standards let it. It returns the task that did, and whether that is a yes.
// Without an answer the change goes on to a person.
func judged(ctx context.Context, t *work.Task, p *work.Plan, in *changev1.NextStepRequest, assessed *changev1.Assessment, reviewed *changev1.Reviewed) (id string, yes bool, err error) {
	if in.Develop.GetWithoutReview() {
		return "", false, nil
	}
	if older, err := begunBefore(ctx, t, judgedSince); err != nil || older {
		// That version asked the owner first, and named a judgment that it had in the pull request.
		before, lookErr := t.Get(ctx, t.ID+"/judge")
		if connect.CodeOf(lookErr) != connect.CodeNotFound {
			err = errors.Join(err, lookErr)
		}
		if before.GetState() == taskv1.State_STATE_SUCCEEDED {
			id = before.Id
		}
		return id, false, err
	}
	if assessed == nil {
		// A repair that changed nothing leaves a head that is not reviewed again, so it is
		// assessed here.
		assessed, err = work.Outcome(p, work.Step(p, "assess", publish.AssessChange, &changev1.AssessChangeRequest{Patch: in.Patch}))
	}
	var others []work.Binding
	for _, id := range assessed.GetWriters() {
		others = append(others, work.Unlike(id))
	}
	if err == nil && len(others) > 0 {
		asked := work.Step(p, "judge", judge.JudgeChange, &changev1.JudgeChangeRequest{
			Patch: in.Patch, Reasons: assessed.Reasons, Findings: reviewed.GetFindings(),
		}, others...)
		var said *changev1.Judgment
		if said, err = work.Outcome(p, asked); err == nil {
			return asked.ID, said.Answer == changev1.Judgment_ANSWER_YES, nil
		}
	}
	if failed(err) {
		err = nil
	}
	return "", false, err
}

// askOwner asks the project's owner whether a head may land, if that is theirs to say. It
// returns the task that goes on with the answer, or none if there is nothing to ask.
// Nothing stays alive while the owner thinks.
func askOwner(p *work.Plan, in *changev1.NextStepRequest, reviewed *changev1.Reviewed, end *changev1.Developed) (work.Handle[*changev1.Developed], error) {
	ask := &changev1.AskOwnerRequest{
		Patch: in.Patch, Head: in.GetChecked().GetHead().GetRepository().GetCommit(),
		Review: reviewed.GetReview(), SecondOpinion: reviewed.GetSecondOpinion(), Approved: in.Develop.GetApproved(),
	}
	asked, err := work.Outcome(p, work.Step(p, "ask-owner", publish.AskOwner, ask))
	if err == nil && asked.Unexplained != nil {
		// The owner decides by what a change does. A model says that in a question of its own,
		// which can be the model that wrote it.
		explained := work.Step(p, "explain", judge.ExplainChange, asked.Unexplained)
		if _, err = work.Outcome(p, explained); err == nil {
			ask = proto.CloneOf(ask)
			ask.Explained = explained.ID
			asked, err = work.Outcome(p, work.Step(p, "ask-explained", publish.AskOwner, ask))
		}
	}
	if err != nil || asked.Question == nil {
		if failed(err) { // Then the pull request waits for a person, as it does without an owner.
			err = nil
		}
		return work.Handle[*changev1.Developed]{}, err
	}
	// The next step takes this head for the one that was reviewed, so nobody reviews it again.
	step := proto.CloneOf(in)
	step.Develop.LastPatch, step.Develop.LastChecked, step.Develop.LastReviewed = in.Patch, in.Checked, reviewed
	step.Develop.FinishedRounds, step.RepairFailed = end.Rounds-1, end.RepairFailed
	step.Develop.Updates = 0 // It can take the owner days, in which main moves again.
	without := proto.CloneOf(step)
	without.Develop.Approved, without.WithoutQuestion = "", true
	return put(p, &changev1.AnsweredRequest{Step: step, Question: asked.Question}, without)
}

func openQuestionConflict(err error) bool {
	var failure *connect.Error
	if !errors.As(err, &failure) || failure.Code() != connect.CodeFailedPrecondition {
		return false
	}
	return slices.ContainsFunc(failure.Details(), func(d *connect.ErrorDetail) bool {
		value, err := d.Value()
		_, collision := value.(*taskv1.OpenQuestionConflict)
		return err == nil && collision
	})
}

// put asks the owner, and hands the answer to what follows. If another request's question
// about this head is open, it goes on without this one. That takes the place of the question
// among the children, so an attempt that starts over finds it there and does not ask after all.
func put(p *work.Plan, next *changev1.AnsweredRequest, without *changev1.NextStepRequest) (work.Handle[*changev1.Developed], error) {
	checked := next.Step.GetChecked().GetHead().GetRepository()
	if next.Question.GetRepository() != strings.ToLower(checked.GetName()) || next.Question.GetHead() != checked.GetCommit() {
		return work.Handle[*changev1.Developed]{}, &work.Failure{Reason: taskv1.Reason_REASON_INVALID_INPUT, Explanation: "the owner question is for a different head than the one checked"}
	}
	approve := work.Step(p, "approve", decision.Approve, next.Question)
	if openQuestionConflict(p.Err) {
		p.Err = nil
		without.Develop.Updates = maxUpdates // It will not land, so nothing more is paid for it.
		return work.Step(p, "approve", NextStep, without), p.Err
	}
	next.Approved = approve.ID
	return work.Step(p, "answered", Answered, next, work.Bind("approval", approve)), p.Err
}

// answered goes on once the owner has said something. What it means for landing is for
// LandChange to read.
func answered(ctx context.Context, t *work.Task, in *changev1.AnsweredRequest) (work.Result[*changev1.Developed], error) {
	// A public root must not be able to supply a deferred question for a
	// worker to put to the owner.
	if in.Step.GetDevelop() == nil || task.Owner(t.ID) == "" {
		return work.Result[*changev1.Developed]{}, &work.Failure{Reason: taskv1.Reason_REASON_INVALID_INPUT, Explanation: "an answer needs the step that asked the question as an ancestor"}
	}
	p := work.NewPlan(ctx, t)
	step := proto.CloneOf(in.Step)
	step.Develop.Approved = in.Approved
	if in.Approval.GetResponse().GetDefer() && strings.Count(t.ID, "/")+roomToAsk <= task.MaxDepth {
		return work.HandOff(put(p, &changev1.AnsweredRequest{Step: in.Step, Question: in.Question}, step))
	}
	if in.Approval.GetResponse().GetChoice() != decision.Yes {
		step.Develop.Updates = maxUpdates // It will not land, so nothing more is paid for it.
	}
	if wish := wished(in, t); wish != nil {
		short, err := overCap(ctx, t, "round")
		var repaired *changev1.Developed
		if err == nil && short == "" {
			repaired, err = work.Outcome(p, work.Step(p, "round", DevelopChange, wish))
		}
		switch {
		case failed(err): // The head that passed is not lost.
			step.RepairFailed = err.Error()
		case err != nil:
			return work.Result[*changev1.Developed]{}, err
		case short != "": // What was asked for is not done, and this says why.
			step.RepairFailed = short
		case repaired.GetPullRequest() != nil:
			return work.Return(repaired)
		}
	}
	return work.HandOff(work.Step(p, "next", NextStep, step), p.Err)
}

// ByPerson is the source of a finding that is what the owner asks to have changed.
const ByPerson = "the person who decides"

// wished returns the round that repairs what the owner asks for in an answer of words alone.
// It returns nil for any other answer, and if there is no room to ask about the repair. A round
// that the owner wants is not refused because the writer has used up its own.
func wished(in *changev1.AnsweredRequest, t *work.Task) *changev1.DevelopChangeRequest {
	said, develop := in.Approval.GetResponse(), proto.CloneOf(in.Step.Develop)
	develop.FinishedRounds = min(develop.FinishedRounds+1, rounds(develop)-1)
	if said.GetChoice() != "" || said.GetDefer() || develop.FinishedRounds == 0 || strings.Count(t.ID, "/")+roomToRepair > task.MaxDepth {
		return nil
	}
	develop.Approved = in.Approved
	wish := &changev1.Reviewed{Findings: []*reviewv1.Finding{{Rank: reviewv1.Rank_RANK_BLOCKING, Problem: said.GetText(), Source: ByPerson}}}
	proto.Merge(wish, develop.LastReviewed)
	develop.LastReviewed = wish
	return develop
}

// keepUp brings a head that passed up to main, if that has moved, and waits for
// how the new head ends. It returns nil if the head is not behind or does not fit
// onto main. The head is not lost if the new one comes to nothing: then what is
// returned has no pull request and no head.
func keepUp(ctx context.Context, t *work.Task, p *work.Plan, key string, in *changev1.NextStepRequest,
	reviewed *changev1.Reviewed, end *changev1.Developed,
) (*changev1.Developed, error) {
	next, err := bringUp(ctx, t, p, key, in, reviewed, end)
	var later *changev1.Developed
	if err == nil && next.ID != "" {
		later, err = work.Outcome(p, next)
	}
	// Publishing a conflict can fail before there is anything to wait for.
	if failed(err) {
		return &changev1.Developed{RepairFailed: err.Error()}, nil
	}
	return later, err
}

// bringUp brings a head up to main, if that has moved. The new head is checked and
// reviewed like any other, in the latest round that was begun. It returns the task
// that goes on with it, or none if the head is not behind or does not fit onto main.
// If it does not fit, and a round is left that the cap can pay for, the conflict is
// kept for the fixer: then the task goes on from a failed verdict, and its next
// round is the repair.
func bringUp(ctx context.Context, t *work.Task, p *work.Plan, key string, in *changev1.NextStepRequest,
	reviewed *changev1.Reviewed, end *changev1.Developed,
) (work.Handle[*changev1.Developed], error) {
	none := work.Handle[*changev1.Developed]{}
	if in.Develop.GetUpdates() >= maxUpdates {
		return none, nil
	}
	newer, err := work.Outcome(p, work.Step(p, key, publish.UpdateChange, &changev1.UpdateChangeRequest{Patch: in.Patch}))
	conflict := failed(err) && end.Rounds < rounds(in.Develop)
	if conflict {
		// A head that passed may have been reviewed, and even repaired in vain.
		short, unread := overCap(ctx, t, key+"-conflict", nextSteps[:slices.Index(nextSteps, key)+1]...)
		conflict, err = unread == nil && short == "", cmp.Or(unread, err)
	}
	if conflict {
		newer, err = work.Outcome(p, work.Step(p, key+"-conflict", publish.UpdateChange,
			&changev1.UpdateChangeRequest{Patch: in.Patch, KeepConflict: true}))
	}
	switch {
	case failed(err), err == nil && proto.Equal(newer, in.Patch):
		return none, nil
	case err != nil:
		return none, err
	}
	develop := proto.CloneOf(in.Develop)
	develop.Request, develop.Updates, develop.LastReviewed = newer.Request, develop.Updates+1, reviewed
	develop.FinishedRounds = end.Rounds - 1
	// Without markers it is checked like any other: main can have stopped conflicting.
	if conflict && len(conflicted(newer.Diff)) > 0 {
		return unmerged(p, &changev1.NextStepRequest{Develop: develop, Patch: newer, RepairFailed: end.RepairFailed})
	}
	head := work.Step(p, "publish", publish.PublishChange, &changev1.PublishChangeRequest{Patch: newer})
	checked := work.Step(p, "check", publish.CheckChange, &changev1.CheckChangeRequest{}, work.Bind("head", head))
	next := work.Step(p, "next", NextStep, &changev1.NextStepRequest{Develop: develop, Patch: newer, RepairFailed: end.RepairFailed}, work.Bind("checked", checked))
	return next, p.Err
}

// failed reports whether a child ended without a value.
func failed(err error) bool {
	var failure *work.Failure
	return errors.As(err, &failure)
}

// Sparable reports whether a review is of a change that the first provider does not have to
// search for defects: no person has to approve it, and it touches no contract. The review is
// one that NextStep asked for, after the change was assessed beside it. Task looks up a task
// of the same request.
func Sparable(task func(string) *taskv1.Task, t *taskv1.Task) bool {
	if t.Contract != review.AvailableProjectDefects.Name {
		return false
	}
	assess := task(path.Join(path.Dir(path.Dir(t.Id)), "assess"))
	assessed := &changev1.Assessment{}
	return assess.GetContract() == publish.AssessChange.Name && assess.GetState() == taskv1.State_STATE_SUCCEEDED &&
		assess.GetOutcome().GetValue().UnmarshalTo(assessed) == nil && !slices.ContainsFunc(assessed.Reasons, keepsFirst)
}

// keepsFirst reports whether a reason why a change is not ordinary keeps it with the first
// provider. Only an approval that a model gives does not, unless it is of a contract. Who
// approves what is internal/approval's to say, and a person approves the list of published
// contracts and every migration. Any
// other reason does, also one that is worded in a way not known here.
func keepsFirst(reason string) bool {
	why, byModel := publish.ForModel(reason)
	file, _, _ := strings.Cut(why, ": ")
	return !byModel || workspace.Generates([]string{file}) // A contract, which code is made from.
}

// secondProvider is whose model gives a second opinion.
const secondProvider = "claude-code"

// reviewHead has a head reviewed, and then asks for as many reviews more as the project
// wants, by another provider only. A second opinion that the project does not need is not
// waited for while its provider is out.
// If one of them fails, such as for the size of the change, what the other found
// still counts. No failure of a review is a reason to lose the change. It also returns
// what the standards ask of the change, or nil if that could not be told.
func reviewHead(ctx context.Context, t *work.Task, in *changev1.NextStepRequest) (*changev1.Reviewed, *changev1.Assessment, error) {
	p, head := work.NewPlan(ctx, t), in.GetChecked().GetHead()
	change := &reviewv1.Change{
		Repository: head.GetRepository().GetName(), Base: head.GetBase(), Head: head.GetRepository().GetCommit(),
	}
	wanted, needed := project.Reviews(change.Repository)
	material := work.Step(p, "prepare", review.Prepare, &reviewv1.PrepareReviewRequest{Change: change})
	assessed, err := work.Outcome(p, work.Step(p, "assess", publish.AssessChange, &changev1.AssessChangeRequest{Patch: in.Patch}))
	if err != nil && !failed(err) {
		return nil, nil, err
	}
	reviewed := &changev1.Reviewed{}
	var skipped []string
	// add waits for a review. What says why it gave none begins with what that means.
	add := func(one work.Handle[*reviewv1.Findings], means string) error {
		found, err := work.Outcome(p, one)
		if failed(err) {
			skipped, err = append(skipped, means+err.Error()), nil
		}
		reviewed.Findings = append(reviewed.Findings, found.GetFindings()...)
		return err
	}
	first := work.Step(p, "review", review.ReviewChange, &reviewv1.ReviewChangeRequest{Change: change})
	reviewed.Review = first.ID
	if err := add(first, ""); err != nil {
		return nil, nil, err
	}
	switch by, stoodIn := reviewer(ctx, t, first.ID+"/defects"); {
	case by == secondProvider && stoodIn != "" && wanted > 1:
		skipped = append(skipped, "one of two reviews, Codex was "+stoodIn)
	case by == secondProvider && wanted > 1:
		skipped = append(skipped, "one of two reviews, both would have been Claude's")
	case wanted > 1:
		var second work.Handle[*reviewv1.Findings]
		means := ""
		if needed < 2 {
			second, means = work.Step(p, "second-opinion", review.AvailableOpinion, &reviewv1.AvailableOpinionRequest{},
				work.Bind("material", material)), "one of two reviews: "
		} else {
			second = work.Step(p, "second-opinion", review.SecondOpinion, &reviewv1.SecondOpinionRequest{}, work.Bind("material", material))
		}
		reviewed.SecondOpinion = second.ID
		if err := add(second, means); err != nil {
			return nil, nil, err
		}
	}
	reviewed.Skipped = strings.Join(skipped, "\n")
	return reviewed, assessed, nil
}

// reviewer returns whose model did a task of a review, and whether it took the place of
// another, which was "out" or "being spared". If that cannot be told, the provider is "", and a second opinion is asked for,
// which counts only if LandChange finds it to be another's.
func reviewer(ctx context.Context, t *work.Task, id string) (provider, stoodIn string) {
	task, _ := t.Get(ctx, id) // Without the task there are no attempts to read.
	for _, attempt := range task.GetAttempts() {
		provider, _, _ = strings.Cut(attempt.Implementation, "/")
	}
	switch {
	case publish.Spared(task):
		stoodIn = "being spared"
	case slices.ContainsFunc(task.GetAttempts(), func(a *taskv1.Attempt) bool { return a.StandsInFor != "" }):
		stoodIn = "out"
	}
	return provider, stoodIn
}
