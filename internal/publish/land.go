package publish

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"net/http"
	"path"
	"slices"
	"strings"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/proto"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	reviewv1 "github.com/davecarr1024/denden/gen/denden/review/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/gen/denden/task/v1/taskv1connect"
	"github.com/davecarr1024/denden/internal/approval"
	"github.com/davecarr1024/denden/internal/github"
	"github.com/davecarr1024/denden/internal/project"
	"github.com/davecarr1024/denden/internal/review"
	"github.com/davecarr1024/denden/internal/work"
	"github.com/davecarr1024/denden/internal/workspace"
)

func landedOrNot(in *changev1.LandChangeRequest, out *changev1.Landing) error {
	return Landed(in.GetPullRequest().GetHead(), out)
}

// Landed checks what is said to have come of asking to land a head.
func Landed(head *changev1.Head, out *changev1.Landing) error {
	switch {
	case (out.GetCommit() == "") != (len(out.GetReasons()) > 0):
		return errors.New("a change is landed, or there are reasons why not")
	case out.Commit != "" && out.Commit != head.GetRepository().GetCommit():
		return errors.New("another commit than the head was landed")
	}
	return nil
}

// land moves main to the head of a pull request, or says what is in the way. Until it
// moves main it only reads.
func (p Publisher) land(ctx context.Context, t *work.Task, in *changev1.LandChangeRequest) (result work.Result[*changev1.Landing], err error) {
	made, err := p.make(ctx, in.GetPatch())
	if err != nil {
		return result, err
	}
	defer func() { err = errors.Join(err, made.files.Close()) }()
	if !proto.Equal(in.GetPullRequest().GetHead(), p.head(made)) {
		return result, failure(taskv1.Reason_REASON_INVALID_INPUT, "the pull request is not for this patch's head")
	}
	main, _, err := p.Hub.Branch(ctx, mainBranch)
	if err != nil {
		return result, err
	}
	var reasons []string
	if main != made.source.Base {
		// The answer to an earlier try may have been lost.
		common, err := p.Hub.MergeBase(ctx, main, made.id)
		if err != nil {
			return result, err
		}
		if common == made.id {
			return p.landed(ctx, t, made, in)
		}
		reasons = append(reasons, "main is no longer at the base of the change")
	}
	// The pull request comes last, so that closing it helps for as long as it can.
	for _, look := range []func(context.Context, *work.Task, commit, *changev1.LandChangeRequest) ([]string, error){
		p.unapproved, p.undeveloped, p.unreviewed, p.unchecked, p.unready,
	} {
		more, err := look(ctx, t, made, in)
		if err != nil {
			return result, err
		}
		reasons = append(reasons, more...)
	}
	if len(reasons) > 0 {
		return work.Return(&changev1.Landing{Reasons: reasons})
	}
	// Asked last, so that a hold or a stop holds for a landing that was claimed before it.
	if p.Held == nil {
		return result, errors.New("there is no way to ask whether the request is held, so nothing lands")
	}
	root, _, _ := strings.Cut(t.ID, "/")
	held, err := p.Held(ctx, root)
	if err != nil {
		// Nothing lands without an answer, and waiting for one costs no try.
		return result, &work.Postponement{Delay: p.Wait, WaitingFor: "the server to say whether the request is held"}
	}
	if held {
		// It lands after the request goes on, if everything still holds then. A server from
		// before holds also makes it wait, so the words name both.
		return result, &work.Postponement{Delay: p.Wait, WaitingFor: "the request to go on, or for a server that knows holds"}
	}
	if p.Stopped == nil {
		return result, errors.New("there is no way to ask whether Denden is stopped, so nothing lands")
	}
	stopped, err := p.Stopped(ctx)
	if err != nil {
		return result, &work.Postponement{Delay: p.Wait, WaitingFor: "the server to say whether Denden is stopped"}
	}
	if stopped {
		// It lands after a start, if everything still holds then.
		return result, &work.Postponement{Delay: p.Wait, WaitingFor: "Denden to be started again"}
	}
	err = p.Hub.Advance(ctx, mainBranch, made.id)
	var refused *github.StatusError
	if errors.As(err, &refused) && !github.Away(err) && (refused.Status == http.StatusForbidden || refused.Status == http.StatusUnprocessableEntity) {
		return work.Return(&changev1.Landing{Reasons: []string{refused.Error()}})
	}
	if err != nil {
		return result, err
	}
	return p.landed(ctx, t, made, in)
}

// landed records a commit that is on main, and what cleared it if that was a model. If that
// cannot be looked up, the next try finds the commit on main and looks again.
func (p Publisher) landed(ctx context.Context, t *work.Task, made commit, in *changev1.LandChangeRequest) (result work.Result[*changev1.Landing], err error) {
	cleared := ""
	if in.Approved == "" {
		cleared, err = p.cleared(ctx, t, made, in)
	}
	if err != nil {
		return result, err
	}
	return work.Return(&changev1.Landing{Commit: made.id, Cleared: cleared})
}

// unready asks GitHub whether the pull request still proposes this commit for main.
func (p Publisher) unready(ctx context.Context, _ *work.Task, made commit, in *changev1.LandChangeRequest) (reasons []string, err error) {
	pull, err := p.Hub.Pull(ctx, int(in.GetPullRequest().GetNumber()))
	if pull.State != "open" || pull.Draft || pull.Base.Ref != mainBranch || pull.Head.SHA != made.id {
		reasons = append(reasons, "the pull request is not open and ready to bring this commit to main")
	}
	return reasons, err
}

// unchecked asks GitHub whether the check passed each time that it ran, and whether
// main still has the rule that only those pass whom the owner lets in.
func (p Publisher) unchecked(ctx context.Context, _ *work.Task, made commit, _ *changev1.LandChangeRequest) (reasons []string, err error) {
	runs, runsErr := checkRuns(ctx, p.Hub, made.id)
	if len(runs) == 0 || slices.ContainsFunc(runs, func(run github.Run) bool { return run.Status != "completed" || run.Conclusion != "success" }) {
		reasons = append(reasons, "GitHub's check has not passed every time that it ran on this commit")
	}
	rules, rulesErr := p.Hub.Rules(ctx, mainBranch)
	if !slices.Contains(rules, "update") {
		reasons = append(reasons, "no ruleset restricts updates of main")
	}
	return reasons, errors.Join(runsErr, rulesErr)
}

// undeveloped looks up what all of this began with. Only a request for a change will do,
// from its first round on. Then nobody can have the same patch reviewed again until two
// reviewers find nothing.
//
// The patch has to answer that request, or the steps in between could have widened what
// it may change. Only its base may be newer. And the writer has to have made it, or the
// steps in between could have handed in another.
func (p Publisher) undeveloped(ctx context.Context, t *work.Task, _ commit, in *changev1.LandChangeRequest) (reasons []string, err error) {
	root, _, _ := strings.Cut(t.ID, "/")
	look := lookup{ctx: ctx, tasks: p.Tasks}
	begun, asked := look.task(root, developChange), &changev1.DevelopChangeRequest{}
	if begun.GetInput().UnmarshalTo(asked) != nil || asked.LastPatch != nil {
		return append(reasons, "it did not begin with a request to develop a change"), look.err
	}
	answered := proto.CloneOf(in.GetPatch().GetRequest())
	answered.Repository.Commit = asked.GetRequest().GetRepository().GetCommit()
	if !proto.Equal(answered, asked.GetRequest()) {
		reasons = append(reasons, "the patch does not answer the request that it began with")
	}
	tasks, err := p.tree(ctx, t)
	if !(made{tasks: tasks, seen: map[*taskv1.Task]bool{}}).written(in.GetPatch()) {
		reasons = append(reasons, "no writer in the work that asks made this patch")
	}
	return reasons, err
}

// The contracts of internal/develop, which imports this package.
const (
	developChange = "denden.change.v1.ChangeService.DevelopChange"
	writeChange   = "denden.change.v1.ChangeService.WriteChange"
	fixChange     = "denden.change.v1.ChangeService.FixChange"
)

// made is what the tasks of one work made.
type made struct {
	tasks []*taskv1.Task
	// seen are the tasks that were followed already.
	seen map[*taskv1.Task]bool
}

// written reports whether a patch goes back to one that WriteChange returned. A repair or
// an update of a patch counts only if that one does, because either may return what it
// was given.
func (m made) written(patch *changev1.Patch) bool {
	follow := func(one *taskv1.Task) bool {
		returned := &changev1.Patch{}
		if m.seen[one] || !succeeded(one, returned) || !proto.Equal(returned, patch) {
			return false
		}
		m.seen[one] = true
		switch one.Contract {
		case writeChange:
			return true
		case fixChange:
			from := &changev1.FixChangeRequest{}
			// The repair started from the files of that head, whatever the patch said.
			return one.CompleteInput.UnmarshalTo(from) == nil && m.published(from.Patch, from.Checked.GetHead()) && m.written(from.Patch)
		case UpdateChange.Name:
			from := &changev1.UpdateChangeRequest{}
			return one.CompleteInput.UnmarshalTo(from) == nil && m.written(from.Patch)
		}
		return false
	}
	found := false
	for _, one := range m.tasks { // All of them, so that seen holds everyone who wrote this patch.
		found = follow(one) || found
	}
	return found
}

// published reports whether PublishChange made a head from a patch.
func (m made) published(patch *changev1.Patch, head *changev1.Head) bool {
	return slices.ContainsFunc(m.tasks, func(one *taskv1.Task) bool {
		from, returned := &changev1.PublishChangeRequest{}, &changev1.Head{}
		return one.Contract == PublishChange.Name && succeeded(one, returned) && proto.Equal(returned, head) &&
			one.CompleteInput.UnmarshalTo(from) == nil && proto.Equal(from.Patch, patch)
	})
}

// succeeded reads what a task returned, if it did.
func succeeded(one *taskv1.Task, value proto.Message) bool {
	return one.State == taskv1.State_STATE_SUCCEEDED && one.Outcome.GetValue().UnmarshalTo(value) == nil
}

// tree returns all tasks of the work that a task belongs to.
func (p Publisher) tree(ctx context.Context, t *work.Task) ([]*taskv1.Task, error) {
	root, _, _ := strings.Cut(t.ID, "/")
	listed, err := p.Tasks.List(ctx, connect.NewRequest(&taskv1.ListRequest{Root: root}))
	if err != nil {
		return nil, fmt.Errorf("look up the work: %w", err)
	}
	return listed.Msg.Tasks, nil
}

// unreviewed looks up what the reviewers found.
func (p Publisher) unreviewed(ctx context.Context, t *work.Task, made commit, in *changev1.LandChangeRequest) (reasons []string, err error) {
	first, second, err := p.opinions(ctx, t, made, in)
	if project.Composition(p.Hub.Repository) != nil && !first.passed {
		reasons = append(reasons, "no passing assessment of the pinned project invariant for this commit")
	}
	_, needed := project.Reviews(p.Hub.Repository)
	if counted(first, second) < needed {
		missing := "no review of this commit is recorded for the work that asks"
		if needed > 1 {
			missing = "no reviews of this commit by two providers are recorded for the work that asks"
		}
		reasons = append(reasons, missing)
	}
	if slices.ContainsFunc(append(first.findings, second.findings...), func(f *reviewv1.Finding) bool {
		return f.Rank <= reviewv1.Rank_RANK_BLOCKING // The most serious rank is the lowest number.
	}) {
		reasons = append(reasons, "a reviewer found something that is blocking")
	}
	tasks, tasksErr := p.tree(ctx, t)
	of := reviewsOf(made.id, tasks)
	if len(of) > 2 {
		reasons = append(reasons, fmt.Sprintf("this commit was reviewed %d times, and not twice", len(of)))
	}
	// One review may be enough, but what a second one found is not left out.
	if slices.ContainsFunc(of, func(one *taskv1.Task) bool {
		return one.Contract != review.ReviewChange.Name && one.State == taskv1.State_STATE_SUCCEEDED &&
			one.Id != in.GetSecondOpinion() && path.Dir(one.Id) == path.Dir(in.GetReview())
	}) {
		reasons = append(reasons, "a second opinion was given, and is not named")
	}
	return reasons, errors.Join(err, tasksErr)
}

// counted is how many reviews there are. The first one has to be there, and a further one
// counts only if it is of another provider.
func counted(first, second opinion) int {
	switch {
	case first.provider == "":
		return 0
	case second.provider == "" || second.provider == first.provider:
		return 1
	}
	return 2
}

// reviewsOf returns the tasks that were to review a commit, whatever became of them.
// Whoever has one reviewed until nobody finds anything leaves more than two.
func reviewsOf(commit string, tasks []*taskv1.Task) (of []*taskv1.Task) {
	for _, one := range tasks {
		var change *reviewv1.Change
		var err error
		input := cmp.Or(one.CompleteInput, one.Input)
		switch one.Contract {
		case review.ReviewChange.Name:
			asked := &reviewv1.ReviewChangeRequest{}
			err, change = input.UnmarshalTo(asked), asked.GetChange()
		case review.SecondOpinion.Name:
			asked := &reviewv1.SecondOpinionRequest{}
			err, change = input.UnmarshalTo(asked), asked.GetMaterial().GetChange()
		case review.AvailableOpinion.Name:
			asked := &reviewv1.AvailableOpinionRequest{}
			err, change = input.UnmarshalTo(asked), asked.GetMaterial().GetChange()
		default:
			continue
		}
		// One that cannot be read may be of this commit.
		if err != nil || change.GetHead() == commit {
			of = append(of, one)
		}
	}
	return of
}

// opinion is what a reviewer found. Without a provider there is no review.
type opinion struct {
	passed   bool // The project invariant, if required.
	provider string
	findings []*reviewv1.Finding
	// standsFor is the plan whose place this one took, and spared says that this plan did
	// not refuse the task, but was being spared.
	standsFor string
	spared    bool
	// out is why a review that was asked for was not given.
	out string
}

// opinions looks up the reviews of a commit. Only the work that asked for both
// can use them, so nobody can pick the best ones.
func (p Publisher) opinions(ctx context.Context, t *work.Task, made commit, in interface {
	GetReview() string
	GetSecondOpinion() string
},
) (first, second opinion, err error) {
	round := path.Dir(in.GetReview())
	if asked := in.GetSecondOpinion(); asked != "" && path.Dir(asked) != round || !strings.HasPrefix(t.ID, round+"/") {
		return first, second, nil
	}
	change := &reviewv1.Change{Repository: p.Hub.Repository, Base: made.source.Base, Head: made.id}
	look := lookup{ctx: ctx, tasks: p.Tasks}
	review1 := look.succeeded(in.GetReview(), review.ReviewChange.Name, nil)
	// Whether it was asked for as ordinary does not say which commit it read.
	if asked := (&reviewv1.ReviewChangeRequest{}); review1.GetInput().UnmarshalTo(asked) != nil || !proto.Equal(asked.Change, change) {
		review1 = nil
	}
	defects, passed := look.defects(in.GetReview()+"/defects", change)
	review2 := look.task(in.GetSecondOpinion(), review.SecondOpinion.Name, review.AvailableOpinion.Name)
	if review2.GetState() != taskv1.State_STATE_SUCCEEDED {
		second.out = review2.GetOutcome().GetFailure().GetExplanation()
		review2 = nil
	}
	// It was given material and no commit, so whoever gathered that says which.
	material := look.succeeded(boundTo(review2), review.Prepare.Name, &reviewv1.PrepareReviewRequest{Change: change})
	if review1 != nil {
		first = opinionOf(defects, review1)
		first.standsFor, first.spared = replaced(defects), Spared(defects)
		first.passed = passed && review.ReviewChange.Takes(review1.ContractVersion)
	}
	if material != nil {
		second = opinionOf(review2, review2)
		second.standsFor, second.spared = replaced(review2), Spared(review2)
	}
	return first, second, look.err
}

// replaced returns the plan in whose place the scheduler asked for a review, or nothing if
// the first plan gave it.
func replaced(task *taskv1.Task) (plan string) {
	for _, attempt := range task.GetAttempts() {
		plan = attempt.StandsInFor
	}
	return plan
}

// Spared reports whether another plan took a task to spare the one that it stood in for,
// which had not refused it for its quota.
func Spared(task *taskv1.Task) bool {
	plan := replaced(task)
	return plan != "" && !slices.ContainsFunc(task.GetAttempts(), func(attempt *taskv1.Attempt) bool {
		return attempt.Quota == plan && attempt.QuotaLimited
	})
}

// because says why another stood in for the plan.
func (o opinion) because() string {
	if o.spared {
		return "heading to run out"
	}
	return "used up"
}

// assess says whether a change is ordinary, before anything is paid for its review.
func (p Publisher) assess(ctx context.Context, t *work.Task, in *changev1.AssessChangeRequest) (result work.Result[*changev1.Assessment], err error) {
	made, err := p.make(ctx, in.GetPatch())
	if err != nil {
		return result, err
	}
	defer func() { err = errors.Join(err, made.files.Close()) }()
	assessed, byModel, err := p.assessed(ctx, made, in.Patch)
	if err == nil && byModel {
		var tasks []*taskv1.Task
		tasks, err = p.tree(ctx, t)
		assessed.Writers = writers(tasks, in.Patch)
	}
	if err != nil {
		return result, err
	}
	return work.Return(assessed)
}

// writers returns the tasks that wrote a change, if one provider wrote all of it, so that
// a model of another one can judge it.
func writers(tasks []*taskv1.Task, patch *changev1.Patch) (ids []string) {
	history, byID, providers := made{tasks: tasks, seen: map[*taskv1.Task]bool{}}, map[string]*taskv1.Task{}, map[string]bool{}
	if !history.written(patch) {
		return nil
	}
	for _, one := range tasks {
		byID[one.Id] = one
	}
	for one := range history.seen {
		if one.Contract == writeChange || one.Contract == fixChange {
			for one.HandedOffTo != "" { // Whoever asked for more files wrote nothing.
				one = byID[one.HandedOffTo]
			}
			ids, providers[provider(one)] = append(ids, one.Id), true
		}
	}
	if len(providers) != 1 || providers[""] {
		return nil
	}
	slices.Sort(ids) // The same change has to give the same answer.
	return slices.Compact(ids)
}

func (p Publisher) assessed(ctx context.Context, made commit, patch *changev1.Patch) (assessed *changev1.Assessment, byModel bool, err error) {
	standards, needs, reasons, err := p.standards(ctx, made, patch)
	byModel = err == nil && len(reasons) == 0 && judgeable(standards, needs)
	reasons = append(reasons, beyond(needs, approval.Rule)...)
	return &changev1.Assessment{Ordinary: err == nil && len(reasons) == 0, Reasons: reasons}, byModel, err
}

// judgeable reports whether a rule cannot approve everything, and a model can that finds
// nothing for a person in it.
func judgeable(standards approval.Standards, needs []approval.Need) bool {
	highest := approval.Rule
	for _, need := range needs {
		highest = max(highest, need.Step)
	}
	return standards.Landing.Judged && highest > approval.Rule && highest <= approval.Person
}

// beyond says what needs a higher step than the one that approved.
func beyond(needs []approval.Need, approved approval.Step) (reasons []string) {
	for _, need := range needs {
		if need.Step > approved {
			reasons = append(reasons, who(need.Step)+hasTo+need.Why)
		}
	}
	return reasons
}

func ordinaryOrNot(_ *changev1.AssessChangeRequest, out *changev1.Assessment) error {
	if out.Ordinary != (len(out.Reasons) == 0) {
		return errors.New("a change is ordinary, or there are reasons why not")
	}
	return nil
}

// defects keeps the actual provider of the paid review, never the program
// that turned its judgment into findings. An older review has no assessment.
func (l *lookup) defects(id string, change *reviewv1.Change) (*taskv1.Task, bool) {
	ref := project.Composition(change.Repository)
	if ref == nil {
		return l.succeeded(id, review.FindDefects.Name, nil), false
	}
	task := l.task(id, review.FindProjectDefects.Name, review.AvailableProjectDefects.Name, review.FindDefects.Name)
	if task.GetState() != taskv1.State_STATE_SUCCEEDED {
		return nil, false
	}
	if task.Contract == review.FindDefects.Name {
		return task, false
	}
	report := &reviewv1.ProjectReport{}
	return task, task.GetOutcome().GetValue().UnmarshalTo(report) == nil &&
		proto.Equal(report.Change, change) && proto.Equal(report.Ref, ref) &&
		report.Verdict == reviewv1.Verdict_VERDICT_PASS
}

// opinionOf reads what a review found. Another task may have asked the model.
func opinionOf(asked, review *taskv1.Task) opinion {
	found := &reviewv1.Findings{}
	if review.GetOutcome().GetValue().UnmarshalTo(found) != nil {
		return opinion{}
	}
	return opinion{provider: provider(asked), findings: found.Findings}
}

// lookup reads tasks until one cannot be read.
type lookup struct {
	ctx   context.Context
	tasks taskv1connect.TaskServiceClient
	err   error
}

// task returns a task for the given contract, or nothing.
func (l *lookup) task(id string, contracts ...string) *taskv1.Task {
	if l.err != nil || id == "" {
		return nil
	}
	response, err := l.tasks.Get(l.ctx, connect.NewRequest(&taskv1.GetRequest{Id: id}))
	if err != nil {
		if connect.CodeOf(err) != connect.CodeNotFound {
			l.err = fmt.Errorf("look up %s: %w", id, err)
		}
		return nil
	}
	if task := response.Msg.Task; slices.Contains(contracts, task.GetContract()) {
		return task
	}
	return nil
}

// succeeded returns a task that succeeded, for the given contract and input. No
// input stands for any.
func (l *lookup) succeeded(id, contract string, input proto.Message) *taskv1.Task {
	task := l.task(id, contract)
	if task.GetState() != taskv1.State_STATE_SUCCEEDED {
		return nil
	}
	if input != nil {
		if got, err := task.Input.UnmarshalNew(); err != nil || !proto.Equal(got, input) {
			return nil
		}
	}
	return task
}

// boundTo returns the task that gave a second opinion its material.
func boundTo(task *taskv1.Task) string {
	if len(task.GetBindings()) != 1 {
		return ""
	}
	return path.Join(path.Dir(task.Id), task.Bindings[0].From)
}

// provider returns whose model gave the answer of a task, such as "codex" for "codex/NAME".
// It is nobody's if no attempt did, such as for a value that was reused or that a person gave.
func provider(task *taskv1.Task) (name string) {
	for _, attempt := range task.GetAttempts() {
		if attempt.State == taskv1.AttemptState_ATTEMPT_STATE_SUCCEEDED {
			name, _, _ = strings.Cut(attempt.Implementation, "/")
		}
	}
	return name
}

// standards reads who has to approve the change, where it began, so that no change brings
// its own. The reasons are those that no approval removes.
func (p Publisher) standards(ctx context.Context, made commit, patch *changev1.Patch) (standards approval.Standards, needs []approval.Need, reasons []string, err error) {
	text, found, err := made.files.File(ctx, made.source.Base, approval.File, 64<<10)
	if err != nil {
		return standards, nil, nil, err
	}
	standards, valid := approval.Parse(text)
	needs = takesAway(made.changes, patch.GetDiff())
	switch {
	case !found:
		return standards, needs, []string{"the project has no " + approval.File}, nil
	case !valid:
		return standards, needs, []string{approval.File + " is not a valid setting"}, nil
	case standards.Landing.By != "denden":
		reasons = append(reasons, "the project has a person land every change")
	}
	for _, c := range made.changes {
		need := standards.ForFile(c.Path)
		needs = append(needs, approval.Need{Step: need.Step, Why: c.Path + ": " + need.Why})
	}
	forOwner := slices.ContainsFunc(needs, func(need approval.Need) bool { return need.Step == approval.Owner })
	if forOwner && len(standards.Owner.Keys) > 0 {
		reasons = append(reasons, uncovered(standards, made)...)
	}
	return standards, needs, reasons, nil
}

// unapproved finds what nobody has approved who may.
func (p Publisher) unapproved(ctx context.Context, t *work.Task, made commit, in *changev1.LandChangeRequest) (reasons []string, err error) {
	standards, needs, reasons, err := p.standards(ctx, made, in.GetPatch())
	if err != nil {
		return nil, err
	}
	approved := approval.Rule
	if in.Approved != "" {
		refusal, err := p.disapproved(ctx, t, ownerOf(standards), permits(needs), in)
		switch {
		case err != nil:
			return nil, err
		case refusal != "":
			reasons = append(reasons, refusal)
		case signable(standards, made):
			approved = approval.Owner
		default:
			for _, reason := range uncovered(standards, made) {
				if !slices.Contains(reasons, reason) {
					reasons = append(reasons, reason)
				}
			}
		}
	}
	if in.Approved == "" && len(reasons) == 0 && judgeable(standards, needs) {
		refusal, err := p.unjudged(ctx, t, made, needs, in)
		switch {
		case err != nil:
			return nil, err
		case refusal == "":
			approved = approval.Person
		default:
			reasons = append(reasons, refusal)
		}
	}
	return append(reasons, beyond(needs, approved)...), nil
}

// maxLines is how many lines a rule approves at most, added and deleted. Reviewers miss
// more in a large change.
const maxLines = 400

// takesAway finds what reviewers and a check easily miss: a change that is large, or that
// takes away a file or a test. A test may move to another file of its folder.
func takesAway(changes []workspace.Changed, diff string) (found []approval.Need) {
	add := func(format string, args ...any) {
		found = append(found, approval.Need{Step: approval.Model, Why: fmt.Sprintf(format, args...)})
	}
	added, removed := linesIn(diff)
	if lines := added + removed; lines > maxLines {
		add("it changes %d lines, which is more than %d", lines, maxLines)
	}
	left := map[string]bool{}
	for _, c := range changes {
		for _, test := range tests(c.Path, c.After) {
			left[path.Join(path.Dir(c.Path), test)] = true
		}
	}
	for _, c := range changes {
		if c.Deleted {
			add("it deletes %s", c.Path)
		}
		for _, test := range tests(c.Path, c.Before) {
			if !left[path.Join(path.Dir(c.Path), test)] {
				add("it takes %s out of %s", test, c.Path)
			}
		}
	}
	return found
}

// linesIn counts the lines that a difference adds and removes.
func linesIn(diff string) (added, removed int) {
	inside := false
	for line := range strings.Lines(diff) {
		switch {
		case strings.HasPrefix(line, "diff "):
			inside = false
		case strings.HasPrefix(line, "@@ "):
			inside = true
		case inside && line[0] == '+':
			added++
		case inside && line[0] == '-':
			removed++
		}
	}
	return added, removed
}

// tests returns the test functions of a file, as package.name. Of a file that does not
// parse it returns what comes before the fault, as the parser does.
func tests(name string, content []byte) (found []string) {
	if !strings.HasSuffix(name, "_test.go") || len(content) == 0 {
		return nil
	}
	file, _ := parser.ParseFile(token.NewFileSet(), "", content, parser.SkipObjectResolution)
	for _, declaration := range file.Decls {
		if f, ok := declaration.(*ast.FuncDecl); ok && f.Recv == nil && slices.ContainsFunc(
			[]string{"Test", "Fuzz", "Example", "Benchmark"}, func(kind string) bool { return strings.HasPrefix(f.Name.Name, kind) }) {
			found = append(found, file.Name.Name+"."+f.Name.Name)
		}
	}
	return found
}
