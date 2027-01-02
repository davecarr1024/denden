package publish

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"

	"google.golang.org/protobuf/proto"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/gen/denden/task/v1/taskv1connect"
	"github.com/davecarr1024/denden/internal/contract"
	"github.com/davecarr1024/denden/internal/github"
	"github.com/davecarr1024/denden/internal/work"
	"github.com/davecarr1024/denden/internal/workspace"
)

var (
	// PublishChange makes a commit of a patch and has it checked.
	PublishChange = contract.Must[*changev1.PublishChangeRequest, *changev1.Head]("denden.change.v1.ChangeService.PublishChange").
			Promising(madeFromItsPatch)
	// CheckChange says what the check found about a head.
	CheckChange = contract.Must[*changev1.CheckChangeRequest, *changev1.Checked]("denden.change.v1.ChangeService.CheckChange").
			Promising(aboutItsHead)
	// CheckQuickly says what the quick check found about a head.
	CheckQuickly = contract.Must[*changev1.CheckQuicklyRequest, *changev1.QuickChecked]("denden.change.v1.ChangeService.CheckQuickly").
			Promising(quicklyAboutItsHead)
	// OpenChange opens the pull request of a head that passed.
	OpenChange = contract.Must[*changev1.OpenChangeRequest, *changev1.PullRequest]("denden.change.v1.ChangeService.OpenChange").
			Promising(forTheCheckedHead)
	// UpdateChange gives a change that fits onto the newest main.
	UpdateChange = contract.Must[*changev1.UpdateChangeRequest, *changev1.Patch]("denden.change.v1.ChangeService.UpdateChange").
			Promising(sameChange)
	// AskOwner makes the question whether a change may land.
	AskOwner = contract.Must[*changev1.AskOwnerRequest, *changev1.Asked]("denden.change.v1.ChangeService.AskOwner").
			Promising(aboutThatChange)
	// AssessChange says whether a change is ordinary.
	AssessChange = contract.Must[*changev1.AssessChangeRequest, *changev1.Assessment]("denden.change.v1.ChangeService.AssessChange").
			Promising(ordinaryOrNot)
	// LandChange moves main to a change that needs no person for that.
	LandChange = contract.Must[*changev1.LandChangeRequest, *changev1.Landing]("denden.change.v1.ChangeService.LandChange").
			Promising(landedOrNot)
)

var commitID = regexp.MustCompile(`^[0-9a-f]{40}$`)

func madeFromItsPatch(in *changev1.PublishChangeRequest, out *changev1.Head) error {
	asked := in.GetPatch().GetRequest().GetRepository()
	if !commitID.MatchString(out.GetRepository().GetCommit()) {
		return errors.New("the head is not a full commit ID")
	}
	if out.Repository.Name != asked.GetName() || out.Base != asked.GetCommit() {
		return errors.New("the head is not on the patch's repository and base")
	}
	return nil
}

func sameChange(in *changev1.UpdateChangeRequest, out *changev1.Patch) error {
	if in.GetPatch().GetRequest().GetRepository() == nil {
		return errors.New("there was no patch to bring up to main")
	}
	if proto.Equal(in.Patch, out) {
		return nil
	}
	asked := proto.CloneOf(in.Patch)
	if out.GetRequest().GetRepository().GetCommit() == asked.Request.Repository.Commit {
		return errors.New("main has not moved, and yet the patch has changed")
	}
	if !commitID.MatchString(out.GetRequest().GetRepository().GetCommit()) || out.Diff == "" {
		return errors.New("the patch is empty, or not against a full commit ID")
	}
	asked.Request.Repository.Commit, asked.Diff = out.Request.Repository.Commit, out.Diff
	if !proto.Equal(asked, out) {
		return errors.New("more than the base and the diff of the patch has changed")
	}
	return nil
}

func forTheCheckedHead(in *changev1.OpenChangeRequest, out *changev1.PullRequest) error {
	if !proto.Equal(out.Head, in.GetChecked().GetHead()) {
		return errors.New("the pull request is not for the checked head")
	}
	return nil
}

func aboutItsHead(in *changev1.CheckChangeRequest, out *changev1.Checked) error {
	if !proto.Equal(out.Head, in.GetHead()) {
		return errors.New("the verdict is about another head")
	}
	if out.Result == changev1.Checked_RESULT_UNSPECIFIED {
		return errors.New("the verdict has no result")
	}
	return nil
}

func quicklyAboutItsHead(in *changev1.CheckQuicklyRequest, out *changev1.QuickChecked) error {
	repository := out.GetHead().GetRepository()
	switch {
	case !proto.Equal(out.Head, in.GetHead()):
		return errors.New("the quick verdict is about another head")
	case repository.GetName() == "" || !commitID.MatchString(repository.GetCommit()):
		return errors.New("the quick verdict names no repository and commit")
	case out.Result < changev1.QuickChecked_RESULT_PASSED || out.Result > changev1.QuickChecked_RESULT_NO_VERDICT:
		return errors.New("the quick verdict has no known result")
	case (out.Result == changev1.QuickChecked_RESULT_FAILED) != (out.Log != ""):
		return errors.New("a quick check has a log if, and only if, it failed")
	case (out.Result == changev1.QuickChecked_RESULT_NO_VERDICT) != (out.NoVerdict != ""):
		return errors.New("it must say why there is no verdict, and only then")
	}
	return nil
}

const (
	version = "1"
	// mainBranch is what pull requests propose to change.
	mainBranch = "main"
	maxTitle   = 200      // bytes
	maxText    = 16 << 10 // bytes, of each part of a description
)

// Publisher fulfils the contracts that need to write to GitHub. It serves one
// repository.
type Publisher struct {
	Hub github.Client
	// Tasks is where the reviews of a head are looked up.
	Tasks taskv1connect.TaskServiceClient
	// Wait is how long to leave a running check before looking again.
	Wait time.Duration
	// Now is the time, which says how long a run has not started.
	Now func() time.Time
	// Stopped reports whether the owner has stopped Denden. Without it, nothing lands.
	Stopped func(context.Context) (bool, error)
	// Held reports whether the request with this root task is held. Without it,
	// nothing lands.
	Held func(ctx context.Context, root string) (bool, error)
	// LocalRepositories is for tests only, as in workspace.Source.
	LocalRepositories string
}

// Implementations returns a way to fulfil the eight contracts. Each of them waits
// while GitHub cannot answer.
func (p Publisher) Implementations() []work.Implementation {
	return []work.Implementation{
		work.Implement(UpdateChange, "github", version, outlasting(p, p.update)),
		work.Implement(PublishChange, "github", version, outlasting(p, p.publish)),
		work.Implement(CheckChange, "github", version, outlasting(p, p.check)),
		work.Implement(CheckQuickly, "github", version, outlasting(p, p.checkQuickly)),
		work.Implement(OpenChange, "github", version, outlasting(p, p.open)),
		work.Implement(AskOwner, "github", version, outlasting(p, p.askOwner)),
		work.Implement(AssessChange, "github", version, outlasting(p, p.assess)),
		work.Implement(LandChange, "github", version, outlasting(p, p.land)),
	}
}

func failure(reason taskv1.Reason, format string, args ...any) error {
	return &work.Failure{Reason: reason, Explanation: fmt.Sprintf(format, args...)}
}

// serves refuses a repository that is not the publisher's.
func (p Publisher) serves(name string) error {
	if name != p.Hub.Repository {
		return failure(taskv1.Reason_REASON_NOT_PERMITTED, "this publisher serves %s alone, not %q", p.Hub.Repository, name)
	}
	return nil
}

// commit is a patch made into a commit, in a workspace that can push it.
type commit struct {
	id     string
	source workspace.Source
	files  *workspace.Workspace
	// changes are the files that the patch changes, as they were and are.
	changes []workspace.Changed
}

// make turns a patch into its commit. The same patch always gives the same one.
// Every refusal is final, because no other attempt could accept the patch.
func (p Publisher) make(ctx context.Context, patch *changev1.Patch) (commit, error) {
	request := patch.GetRequest()
	name, base := request.GetRepository().GetName(), request.GetRepository().GetCommit()
	if err := p.serves(name); err != nil {
		return commit{}, err
	}
	if len(patch.GetDiff()) == 0 {
		return commit{}, failure(taskv1.Reason_REASON_INVALID_INPUT, "the patch changes nothing")
	}
	// The repository is public, so what is published cannot be taken back.
	// What quiet removes can hide a key that is whole once published. The mark that
	// it puts after each @ must not stand in the way of a match.
	unmarked := func(text string) string { return strings.ReplaceAll(text, "@\u200b", "@") }
	// The published title is cut before quiet, so it has its own look.
	texts := []string{added(patch.Diff), unmarked(title(patch))}
	for _, text := range []string{patch.Title, patch.Explanation, request.Text} {
		texts = append(texts, text, unmarked(quiet(text)))
	}
	for _, text := range texts {
		if secrets.MatchString(text) {
			return commit{}, failure(taskv1.Reason_REASON_NOT_PERMITTED, "the change holds what looks like a key or token")
		}
	}
	source := workspace.Source{Repository: name, Base: base, Head: base, LocalRepositories: p.LocalRepositories}
	files, err := workspace.Open(ctx, source)
	if err != nil {
		return commit{}, err
	}
	made := commit{source: source, files: files}
	allowed := workspace.Allowed(request.GetMayChange())
	_, err = files.Apply(ctx, []byte(patch.Diff), workspace.Rules{Allow: func(c workspace.Changed) error {
		made.changes = append(made.changes, c)
		return allowed(c)
	}})
	if err == nil {
		made.id, err = files.Commit(ctx, title(patch)+"\n\n"+quiet(patch.Explanation))
	}
	if err == nil {
		return made, nil
	}
	return commit{}, errors.Join(refused(err), files.Close())
}

// update brings a patch up to main. Every refusal is final: main may move on, but
// whoever asks again has another reason to.
func (p Publisher) update(ctx context.Context, _ *work.Task, in *changev1.UpdateChangeRequest) (result work.Result[*changev1.Patch], err error) {
	from := in.GetPatch().GetRequest().GetRepository()
	if err := p.serves(from.GetName()); err != nil {
		return result, err
	}
	main, _, err := p.Hub.Branch(ctx, mainBranch)
	if err != nil {
		return result, err
	}
	if main == from.Commit {
		return work.Return(in.Patch)
	}
	files, err := workspace.Open(ctx, workspace.Source{
		Repository: from.Name, Base: from.Commit, Head: main, LocalRepositories: p.LocalRepositories,
	})
	if err != nil {
		return result, err
	}
	defer func() { err = errors.Join(err, files.Close()) }()
	rebase := files.Rebase
	if in.KeepConflict {
		rebase = files.RebaseKeeping
	}
	diff, err := rebase(ctx, []byte(in.Patch.Diff), workspace.Rules{Allow: workspace.Allowed(in.Patch.Request.MayChange)})
	if err != nil {
		return result, refused(err)
	}
	moved := proto.CloneOf(in.Patch)
	moved.Request.Repository.Commit, moved.Diff = main, string(diff)
	return work.Return(moved)
}

// refused makes what a workspace refuses the end of a task.
func refused(err error) error {
	var refusal *workspace.Refusal
	if errors.As(err, &refusal) {
		return failure(taskv1.Reason_REASON_NOT_POSSIBLE, "%v", refusal)
	}
	return err
}

func (p Publisher) push(ctx context.Context, made commit, branch string) error {
	token, err := p.Hub.Tokens.Token(ctx)
	if err == nil {
		err = made.files.Push(ctx, made.source, made.id, branch, token)
	}
	return err
}

// head is what publishing a commit gives.
func (p Publisher) head(made commit) *changev1.Head {
	return &changev1.Head{
		Repository: &changev1.Repository{Name: p.Hub.Repository, Commit: made.id},
		Base:       made.source.Base,
		Branch:     checkRef(made.id, 1),
	}
}

func (p Publisher) publish(ctx context.Context, _ *work.Task, in *changev1.PublishChangeRequest) (result work.Result[*changev1.Head], err error) {
	if err := p.guarded(ctx); err != nil {
		return result, err
	}
	made, err := p.make(ctx, in.GetPatch())
	if err != nil {
		return result, err
	}
	defer func() { err = errors.Join(err, made.files.Close()) }()
	branch := checkRef(made.id, 1)
	// The answer to an earlier push may have been lost, so look first.
	at, found, err := p.Hub.Branch(ctx, branch)
	if err == nil && (!found || at != made.id) {
		// GitHub may not show a branch that an earlier attempt pushed. Git asks the
		// repository itself, and sends nothing if the branch is there already.
		if err = p.push(ctx, made, branch); err == nil {
			at, found, err = p.Hub.Branch(ctx, branch)
		}
	}
	if err != nil {
		return result, err
	}
	// The check of the head fails for good if it does not find the branch.
	if !found || at != made.id {
		return result, &work.Postponement{Delay: p.Wait, WaitingFor: "GitHub to show the pushed branch"}
	}
	return work.Return(p.head(made))
}

func (p Publisher) check(ctx context.Context, _ *work.Task, in *changev1.CheckChangeRequest) (result work.Result[*changev1.Checked], err error) {
	head := in.GetHead()
	id, err := p.published(ctx, head)
	if err != nil {
		return result, err
	}
	verdict, err := p.verdict(ctx, id, in.GetFailedRunUrl())
	if err != nil {
		return result, err
	}
	if verdict == nil {
		return result, &work.Postponement{Delay: p.Wait, WaitingFor: "GitHub's check"}
	}
	checked := &changev1.Checked{
		Head: head, Result: changev1.Checked_RESULT_FAILED, Log: verdict.Log, RunUrl: verdict.URL, FailedBeforeUrl: verdict.FailedBefore,
	}
	if verdict.Passed {
		checked.Result = changev1.Checked_RESULT_PASSED
	}
	return work.Return(checked)
}

// published returns the commit of a head that is on its first check branch.
func (p Publisher) published(ctx context.Context, head *changev1.Head) (string, error) {
	if err := p.serves(head.GetRepository().GetName()); err != nil {
		return "", err
	}
	id := head.GetRepository().GetCommit()
	at, found, err := p.Hub.Branch(ctx, checkRef(id, 1))
	// Without its branch no run can start, and waiting would never end.
	if err == nil && (!found || at != id) {
		err = failure(taskv1.Reason_REASON_NOT_POSSIBLE, "the head %q is not published for its check", id)
	}
	return id, err
}

// checkQuickly starts the quick check of a published head, and waits for it.
func (p Publisher) checkQuickly(ctx context.Context, t *work.Task, in *changev1.CheckQuicklyRequest) (result work.Result[*changev1.QuickChecked], err error) {
	head := in.GetHead()
	id, err := p.published(ctx, head)
	if err != nil {
		return result, err
	}
	at, found, err := p.Hub.Branch(ctx, quickRef(id))
	var quick *Quick
	switch {
	case err != nil:
	case !found:
		quick, err = p.askQuick(ctx, t, id)
	case at != id:
		// It is not moved, and no run of it would be about this head.
		quick = &Quick{NoVerdict: "the quick branch of the head is at another commit"}
	}
	if err == nil && quick == nil {
		quick, err = CheckQuick(ctx, p.Hub, id, p.Now())
	}
	if err != nil {
		return result, err
	}
	if quick == nil {
		over, err := p.quickOver(ctx, t)
		if err == nil && !over {
			err = &work.Postponement{Delay: p.Wait, WaitingFor: "GitHub's quick check"}
		}
		if err != nil {
			return result, err
		}
		quick = &Quick{NoVerdict: "the task had no verdict of the quick check within 30 minutes"}
	}
	checked := &changev1.QuickChecked{
		Head: head, Result: changev1.QuickChecked_RESULT_FAILED, Log: quick.Log, RunUrl: quick.URL, NoVerdict: quick.NoVerdict,
	}
	switch {
	case quick.Passed:
		checked.Result = changev1.QuickChecked_RESULT_PASSED
	case quick.NoVerdict != "":
		checked.Result = changev1.QuickChecked_RESULT_NO_VERDICT
	}
	return work.Return(checked)
}

// quickOver reports whether the task has waited as long as it may. The start of
// its first attempt is recorded, so the bound holds over all of them.
func (p Publisher) quickOver(ctx context.Context, t *work.Task) (bool, error) {
	own, err := t.Get(ctx, t.ID)
	if err != nil {
		return false, err
	}
	return p.Now().Sub(own.Attempts[0].StartedAt.AsTime()) >= quickLasts, nil
}

// askQuick makes the quick branch of a head. Once the task has waited as long as
// it may, it makes none, and says why there will be no verdict.
func (p Publisher) askQuick(ctx context.Context, t *work.Task, id string) (*Quick, error) {
	over, err := p.quickOver(ctx, t)
	if err != nil {
		return nil, err
	}
	// As for publishing, no branch is made while main is open to the App.
	err = p.guarded(ctx)
	if !over {
		if err == nil {
			err = p.Hub.CreateBranch(ctx, quickRef(id), id)
		}
		return nil, err
	}
	var waiting *work.Postponement
	switch {
	case errors.As(err, &waiting):
		return &Quick{NoVerdict: "the task's 30 minutes ended while it waited for " + waiting.WaitingFor}, nil
	case err != nil:
		return nil, err
	}
	return &Quick{NoVerdict: "the task's 30 minutes ended before it saw a quick branch of the head, so it asked for no quick check"}, nil
}

func (p Publisher) open(ctx context.Context, t *work.Task, in *changev1.OpenChangeRequest) (result work.Result[*changev1.PullRequest], err error) {
	if err := p.guarded(ctx); err != nil {
		return result, err
	}
	made, err := p.make(ctx, in.GetPatch())
	if err != nil {
		return result, err
	}
	defer func() { err = errors.Join(err, made.files.Close()) }()
	head := p.head(made)
	if claimed := in.GetChecked(); claimed.GetResult() != changev1.Checked_RESULT_PASSED || !proto.Equal(claimed.GetHead(), head) {
		return result, failure(taskv1.Reason_REASON_INVALID_INPUT, "the verdict is not a pass of this patch's head")
	}
	// The input could say anything, so GitHub is asked.
	verdict, err := p.verdict(ctx, made.id, "")
	if err != nil {
		return result, err
	}
	if verdict == nil || !verdict.Passed {
		return result, failure(taskv1.Reason_REASON_NOT_PERMITTED, "the head %s has not passed GitHub's check", made.id)
	}
	branch := "denden/" + made.id[:12]
	pull, found, err := p.Hub.OpenPull(ctx, branch, mainBranch)
	if err == nil && !found {
		var first, second opinion
		if first, second, err = p.opinions(ctx, t, made, in); err == nil {
			err = p.push(ctx, made, branch)
		}
		var judged string
		if err == nil {
			judged, err = p.judged(ctx, t, made, in, first, second)
		}
		if err == nil {
			text := description(in.Patch, verdict) + reviews(in, first, second) + judged
			pull, err = p.Hub.CreatePull(ctx, branch, mainBranch, title(in.Patch), text)
		}
	}
	if err != nil {
		return result, err
	}
	// Someone may have moved the branch, and then the pull request shows another
	// commit than the checked one.
	if pull.Head.SHA != made.id {
		return result, failure(taskv1.Reason_REASON_NOT_POSSIBLE, "the pull request %s is at %s, not at the checked commit %s", pull.URL, pull.Head.SHA, made.id)
	}
	return work.Return(&changev1.PullRequest{Number: int32(pull.Number), Url: pull.URL, Head: head})
}

// added returns the lines that a patch adds, without their signs. What the base
// already holds is public, so only these can give something away.
func added(diff string) string {
	var lines strings.Builder
	for line := range strings.Lines(diff) {
		if text, found := strings.CutPrefix(line, "+"); found {
			lines.WriteString(text)
		}
	}
	return lines.String()
}

// guarded waits until GitHub keeps main from being changed by the App. Without
// that rule, a token that can push a branch can push a checked commit to main.
func (p Publisher) guarded(ctx context.Context) error {
	rules, err := p.Hub.Rules(ctx, mainBranch)
	if err != nil {
		return err
	}
	if !slices.Contains(rules, "update") {
		return &work.Postponement{Delay: p.Wait, WaitingFor: "the ruleset that restricts updates of main (docs/v2.md)"}
	}
	return nil
}

// verdict looks once at the check of a head. A check that GitHub never starts
// ends the task.
func (p Publisher) verdict(ctx context.Context, commit, failed string) (*Verdict, error) {
	verdict, err := Check(ctx, p.Hub, commit, failed, p.Now())
	if errors.Is(err, ErrNoRun) {
		err = failure(taskv1.Reason_REASON_NOT_POSSIBLE, "%v of %s", err, commit)
	}
	return verdict, err
}

// quiet makes text from a model or a request safe to publish: without control
// characters, bounded, and without notifying anyone whom it names.
func quiet(text string) string {
	text = end(strings.Map(func(r rune) rune {
		if r != '\n' && r != '\t' && (unicode.IsControl(r) || unicode.Is(unicode.Cf, r)) {
			return -1
		}
		return r
	}, strings.ToValidUTF8(text, "\uFFFD")), maxText)
	return strings.ReplaceAll(text, "@", "@\u200b")
}

// title is the first line of the patch's title.
func title(patch *changev1.Patch) string {
	line, _, _ := strings.Cut(strings.TrimSpace(patch.GetTitle()), "\n")
	line = strings.ToValidUTF8(line[:min(len(line), maxTitle)], "")
	if line = strings.TrimSpace(quiet(line)); line == "" {
		return "A change by Denden"
	}
	return line
}

func description(patch *changev1.Patch, verdict *Verdict) string {
	text := fmt.Sprintf("Written and published by Denden.\n\n## Request\n\n%s\n\n## What the writer says\n\n%s\n\n## How it was checked\n\nGitHub's check passed for exactly this head: %s\n",
		quiet(patch.Request.GetText()), quiet(patch.Explanation), verdict.URL)
	if verdict.FailedBefore != "" {
		text += fmt.Sprintf("\nThe check of this version failed once before it passed: %s\n", verdict.FailedBefore)
	}
	return text
}

// ReadAgain marks a pull request that the first provider is to read once its plan is open
// again. Whoever does that looks for these words.
const ReadAgain = "To read again"

// reviews says who reviewed a head, and what they found.
func reviews(in *changev1.OpenChangeRequest, first, second opinion) string {
	if in.GetReview() == "" && in.GetSecondOpinion() == "" {
		return "\n## What the reviewers found\n\nIt was opened without a review.\n"
	}
	var text strings.Builder
	text.WriteString("\n## What the reviewers found\n")
	if first.provider != "" && counted(first, second) == 1 {
		why := Public(strings.Join(strings.Fields(second.out), " "))
		if first.standsFor != "" {
			why = "Codex was out"
			if first.spared {
				why = "Codex was being spared"
			}
		}
		fmt.Fprintf(&text, "\n%s\n", strings.TrimSpace("**One of two reviews.** "+why))
		if first.standsFor != "" {
			fmt.Fprintf(&text, "\n**%s:** only %s has seen this change, because %s was %s.\n", ReadAgain, first.provider, first.standsFor, first.because())
		}
	}
	for _, one := range []struct {
		task string
		opinion
	}{{in.GetReview(), first}, {in.GetSecondOpinion(), second}} {
		if one.task == "" { // It was not asked for.
			continue
		}
		var found strings.Builder
		for i, f := range one.findings {
			if found.Len() > maxText {
				fmt.Fprintf(&found, "- and %d more\n", len(one.findings)-i)
				break
			}
			rank := strings.ReplaceAll(strings.ToLower(strings.TrimPrefix(f.Rank.String(), "RANK_")), "_", " ")
			fmt.Fprintf(&found, "- **%s**, %s: %s\n", rank, f.File, strings.Join(strings.Fields(f.Problem), " "))
		}
		task := Public(one.task)
		if one.standsFor != "" {
			fmt.Fprintf(&text, "\nThe next one stood in for %s, which was %s.\n", one.standsFor, one.because())
		}
		switch {
		case one.provider == "":
			fmt.Fprintf(&text, "\nTask %s gave no review of this head.\n", task)
		case len(one.findings) == 0:
			fmt.Fprintf(&text, "\n%s, in task %s, found nothing.\n", one.provider, task)
		default:
			fmt.Fprintf(&text, "\n%s, in task %s, found:\n\n%s", one.provider, task, Public(found.String()))
		}
	}
	return text.String()
}
