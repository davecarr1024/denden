package publish

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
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
	"github.com/davecarr1024/denden/internal/github"
	"github.com/davecarr1024/denden/internal/project"
	"github.com/davecarr1024/denden/internal/review"
	"github.com/davecarr1024/denden/internal/work"
	"github.com/davecarr1024/denden/internal/workspace"
)

// SettingFile is where a project says what Denden may do in it. Denden cannot
// write a name that starts with a dot.
const SettingFile = ".denden/project.json"

// setting is a project's answer to who lands a change. The settings of an
// organization and of a person can join it, and then the strictest one counts.
type setting struct {
	Landing struct {
		// By is "denden" if it may land ordinary changes, or "person" if every
		// change waits for one.
		By string `json:"by"`
		// Ordinary lists the files, and the folders with a slash at the end, that
		// an ordinary change stays in.
		Ordinary []string `json:"ordinary"`
	} `json:"landing"`
	Planning struct {
		// By is "denden" if it may choose and start what the project's plan has
		// decided on, or "person" or nothing if only a person starts work.
		By string `json:"by"`
	} `json:"planning"`
}

// parseSetting reports whether the text is a setting. It does not say what is wrong,
// because whatever it is would be repeated in a task.
func parseSetting(text string) (s setting, valid bool) {
	decoder := json.NewDecoder(strings.NewReader(text))
	decoder.DisallowUnknownFields()
	err := decoder.Decode(&s)
	_, after := decoder.Token()
	return s, err == nil && errors.Is(after, io.EOF) && (s.Landing.By == "denden" || s.Landing.By == "person") &&
		slices.Contains([]string{"", "denden", "person"}, s.Planning.By)
}

// MayPlan reports whether a project lets Denden choose and start its next piece of work.
// text is what its file SettingFile holds.
func MayPlan(text string) bool {
	s, valid := parseSetting(text)
	return valid && s.Planning.By == "denden"
}

// neverOrdinary is what decides, guards, or tells reviewers what is right. A line
// too many in the setting does not open it.
var neverOrdinary = append(workspace.Guarded(),
	".denden/", ".github/", "AGENTS.md", "CLAUDE.md", "cmd/", "gen/", "proto/", "scripts/",
	"docs/design.md", "docs/roadmap.md", "docs/v2.md",
	"internal/app/", "internal/authority/", "internal/claude/", "internal/cli/", "internal/codex/", "internal/config/",
	"internal/contract/", "internal/decision/", "internal/develop/write.go", "internal/httpserver/", "internal/model/", "internal/pages/decisions.go", "internal/pages/decisions.html",
	"internal/planning/", "internal/plans/", "internal/postgres/", "internal/program/", "internal/project/", "internal/propose/", "internal/push/", "internal/review/",
	"internal/runas/", "internal/scheduler/", "internal/task/", "internal/testkit/", "internal/work/")

// ordinary reports whether a change to a file needs no person.
func (s setting) ordinary(name string) bool {
	under := func(listed string) bool {
		return name == listed || strings.HasSuffix(listed, "/") && strings.HasPrefix(name, listed)
	}
	return slices.ContainsFunc(s.Landing.Ordinary, under) && !slices.ContainsFunc(neverOrdinary, under)
}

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
	landed := &changev1.Landing{Commit: made.id}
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
			return work.Return(landed)
		}
		reasons = append(reasons, "main is no longer at the base of the change")
	}
	// The pull request comes last, so that closing it helps for as long as it can.
	for _, look := range []func(context.Context, *work.Task, commit, *changev1.LandChangeRequest) ([]string, error){
		p.unordinary, p.tooMuch, p.undeveloped, p.unreviewed, p.unchecked, p.unready,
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
	err = p.Hub.Advance(ctx, mainBranch, made.id)
	var refused *github.StatusError
	if errors.As(err, &refused) && (refused.Status == http.StatusForbidden || refused.Status == http.StatusUnprocessableEntity) {
		return work.Return(&changev1.Landing{Reasons: []string{refused.Error()}})
	}
	if err != nil {
		return result, err
	}
	return work.Return(landed)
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
	return slices.ContainsFunc(m.tasks, func(one *taskv1.Task) bool {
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
	})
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
	if first.provider == "" || second.provider == "" || first.provider == second.provider {
		reasons = append(reasons, "no reviews of this commit by two providers are recorded for the work that asks")
	}
	if slices.ContainsFunc(append(first.findings, second.findings...), func(f *reviewv1.Finding) bool {
		return f.Rank <= reviewv1.Rank_RANK_BLOCKING // The most serious rank is the lowest number.
	}) {
		reasons = append(reasons, "a reviewer found something that is blocking")
	}
	tasks, tasksErr := p.tree(ctx, t)
	if again := reviewsOf(made.id, tasks); again > 2 {
		reasons = append(reasons, fmt.Sprintf("this commit was reviewed %d times, and not twice", again))
	}
	return reasons, errors.Join(err, tasksErr)
}

// reviewsOf counts the tasks that were to review a commit, whatever became of them.
// Whoever has one reviewed until nobody finds anything leaves more than two.
func reviewsOf(commit string, tasks []*taskv1.Task) (count int) {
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
		default:
			continue
		}
		// One that cannot be read may be of this commit.
		if err != nil || change.GetHead() == commit {
			count++
		}
	}
	return count
}

// opinion is what a reviewer found. Without a provider there is no review.
type opinion struct {
	passed   bool // The project invariant, if required.
	provider string
	findings []*reviewv1.Finding
}

// opinions looks up the two reviews of a commit. Only the work that asked for both
// can use them, so nobody can pick the best ones.
func (p Publisher) opinions(ctx context.Context, t *work.Task, made commit, in interface {
	GetReview() string
	GetSecondOpinion() string
},
) (first, second opinion, err error) {
	round := path.Dir(in.GetReview())
	if path.Dir(in.GetSecondOpinion()) != round || !strings.HasPrefix(t.ID, round+"/") {
		return first, second, nil
	}
	change := &reviewv1.Change{Repository: p.Hub.Repository, Base: made.source.Base, Head: made.id}
	look := lookup{ctx: ctx, tasks: p.Tasks}
	review1 := look.succeeded(in.GetReview(), review.ReviewChange.Name, &reviewv1.ReviewChangeRequest{Change: change})
	defects, passed := look.defects(in.GetReview()+"/defects", change)
	review2 := look.succeeded(in.GetSecondOpinion(), review.SecondOpinion.Name, nil)
	// It was given material and no commit, so whoever gathered that says which.
	material := look.succeeded(boundTo(review2), review.Prepare.Name, &reviewv1.PrepareReviewRequest{Change: change})
	if review1 != nil {
		first = opinionOf(defects, review1)
		first.passed = passed && review1.ContractVersion == review.ReviewChange.Version
	}
	if material != nil {
		second = opinionOf(review2, review2)
	}
	return first, second, look.err
}

// defects keeps the actual provider of the paid review, never the program
// that turned its judgment into findings. An older review has no assessment.
func (l *lookup) defects(id string, change *reviewv1.Change) (*taskv1.Task, bool) {
	ref := project.Composition(change.Repository)
	if ref == nil {
		return l.succeeded(id, review.FindDefects.Name, nil), false
	}
	task := l.task(id, review.FindProjectDefects.Name, review.FindDefects.Name)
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

// provider returns whose model answered a task, such as "codex" for "codex/NAME".
func provider(task *taskv1.Task) (name string) {
	for _, attempt := range task.GetAttempts() {
		name, _, _ = strings.Cut(attempt.Implementation, "/")
	}
	return name
}

// unordinary reads the setting where the change began, so that no change brings its
// own.
func (p Publisher) unordinary(ctx context.Context, _ *work.Task, made commit, _ *changev1.LandChangeRequest) (reasons []string, err error) {
	text, found, err := made.files.File(ctx, made.source.Base, SettingFile, 64<<10)
	if err != nil {
		return nil, err
	}
	if !found {
		return []string{"the project has no " + SettingFile}, nil
	}
	s, valid := parseSetting(text)
	if !valid {
		return []string{SettingFile + " is not a valid setting"}, nil
	}
	if s.Landing.By != "denden" {
		reasons = append(reasons, "the project has a person land every change")
	}
	for _, c := range made.changes {
		if !s.ordinary(c.Path) {
			reasons = append(reasons, "a change to "+c.Path+" is not ordinary")
		}
	}
	return reasons, nil
}

// maxLines is how many lines an ordinary change adds and deletes at most. Reviewers
// miss more in a large one.
const maxLines = 400

// tooMuch finds what reviewers and a check easily miss: a change that is large, or that
// takes away a file or a test. A test may move to another file of its folder.
func (p Publisher) tooMuch(_ context.Context, _ *work.Task, made commit, in *changev1.LandChangeRequest) (reasons []string, err error) {
	lines, inside := 0, false
	for line := range strings.Lines(in.GetPatch().GetDiff()) {
		switch {
		case strings.HasPrefix(line, "diff "):
			inside = false
		case strings.HasPrefix(line, "@@ "):
			inside = true
		case inside && (line[0] == '+' || line[0] == '-'):
			lines++
		}
	}
	if lines > maxLines {
		reasons = append(reasons, fmt.Sprintf("it changes %d lines, which is more than %d", lines, maxLines))
	}
	left := map[string]bool{}
	for _, c := range made.changes {
		for _, test := range tests(c.Path, c.After) {
			left[path.Join(path.Dir(c.Path), test)] = true
		}
	}
	for _, c := range made.changes {
		if c.Deleted {
			reasons = append(reasons, "it deletes "+c.Path)
		}
		for _, test := range tests(c.Path, c.Before) {
			if !left[path.Join(path.Dir(c.Path), test)] {
				reasons = append(reasons, "it takes "+test+" out of "+c.Path)
			}
		}
	}
	return reasons, nil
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
