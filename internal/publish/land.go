package publish

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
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
	"github.com/davecarr1024/denden/internal/review"
	"github.com/davecarr1024/denden/internal/work"
	"github.com/davecarr1024/denden/internal/workspace"
)

// settingFile is where a project says what Denden may do in it. Denden cannot
// write a name that starts with a dot.
const settingFile = ".denden/project.json"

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
}

func parseSetting(text string) (setting, error) {
	var s setting
	decoder := json.NewDecoder(strings.NewReader(text))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&s); err != nil {
		return setting{}, err
	}
	if _, err := decoder.Token(); !errors.Is(err, io.EOF) {
		return setting{}, errors.New("something follows the setting")
	}
	if s.Landing.By != "denden" && s.Landing.By != "person" {
		return setting{}, fmt.Errorf("%q cannot land a change", s.Landing.By)
	}
	return s, nil
}

// neverOrdinary is what decides, guards, or tells reviewers what is right. A line
// too many in the setting does not open it.
var neverOrdinary = append(workspace.Guarded(),
	".denden/", ".github/", "AGENTS.md", "CLAUDE.md", "cmd/", "gen/", "proto/", "scripts/",
	"docs/design.md", "docs/roadmap.md", "docs/v2.md",
	"internal/app/", "internal/authority/", "internal/claude/", "internal/cli/", "internal/codex/", "internal/config/",
	"internal/contract/", "internal/develop/", "internal/httpserver/", "internal/model/",
	"internal/plans/", "internal/postgres/", "internal/program/", "internal/review/",
	"internal/scheduler/", "internal/task/", "internal/testkit/", "internal/work/")

// ordinary reports whether a change to a file needs no person.
func (s setting) ordinary(name string) bool {
	under := func(listed string) bool {
		return name == listed || strings.HasSuffix(listed, "/") && strings.HasPrefix(name, listed)
	}
	return slices.ContainsFunc(s.Landing.Ordinary, under) && !slices.ContainsFunc(neverOrdinary, under)
}

func landedOrNot(in *changev1.LandChangeRequest, out *changev1.Landing) error {
	switch {
	case (out.Commit == "") != (len(out.Reasons) > 0):
		return errors.New("a change is landed, or there are reasons why not")
	case out.Commit != "" && out.Commit != in.GetChecked().GetHead().GetRepository().GetCommit():
		return errors.New("another commit than the checked head was landed")
	}
	return nil
}

// land moves main to a head that passed, or says what is in the way.
func (p Publisher) land(ctx context.Context, _ *work.Task, in *changev1.LandChangeRequest) (result work.Result[*changev1.Landing], err error) {
	made, _, err := p.passed(ctx, in.GetPatch(), in.GetChecked())
	if err != nil {
		return result, err
	}
	defer func() { err = errors.Join(err, made.files.Close()) }()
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
	for _, look := range []func(context.Context, commit, *changev1.LandChangeRequest) ([]string, error){p.unready, p.unreviewed, p.unordinary} {
		more, err := look(ctx, made, in)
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

// unready asks GitHub whether the pull request is open at the commit, and every run
// of the check passed.
func (p Publisher) unready(ctx context.Context, made commit, in *changev1.LandChangeRequest) (reasons []string, err error) {
	pull, err := p.Hub.Pull(ctx, int(in.GetPullRequest().GetNumber()))
	if err != nil {
		return nil, err
	}
	if pull.State != "open" || pull.Draft || pull.Head.SHA != made.id {
		reasons = append(reasons, "the pull request is not open and ready at this commit")
	}
	runs, err := p.Hub.Runs(ctx, made.id)
	if slices.ContainsFunc(runs, func(run github.Run) bool { return run.Status != "completed" || run.Conclusion != "success" }) {
		reasons = append(reasons, "a run on GitHub for this commit did not succeed")
	}
	return reasons, err
}

// unreviewed looks up the reviews, because anyone can ask for a landing and say
// that there were some.
func (p Publisher) unreviewed(ctx context.Context, made commit, in *changev1.LandChangeRequest) (reasons []string, err error) {
	change := &reviewv1.Change{Repository: p.Hub.Repository, Base: made.source.Base, Head: made.id}
	look := lookup{ctx: ctx, tasks: p.Tasks}
	first := look.succeeded(in.GetReview(), review.ReviewChange.Name, &reviewv1.ReviewChangeRequest{Change: change})
	defects := look.succeeded(in.GetReview()+"/defects", review.FindDefects.Name, nil)
	second := look.succeeded(in.GetSecondOpinion(), review.SecondOpinion.Name, nil)
	// It was given material and no commit, so whoever gathered that says which.
	material := look.succeeded(boundTo(second), review.Prepare.Name, &reviewv1.PrepareReviewRequest{Change: change})
	if look.err != nil {
		return nil, look.err
	}
	if first == nil || material == nil || provider(defects) == provider(second) {
		reasons = append(reasons, "no reviews of this commit by two providers are recorded")
	}
	if blocks(first) || blocks(second) {
		reasons = append(reasons, "a reviewer found something that is blocking")
	}
	return reasons, nil
}

// blocks reports whether a review found something that is blocking, or cannot be
// read. A review that is missing says nothing.
func blocks(task *taskv1.Task) bool {
	found := &reviewv1.Findings{}
	err := task.GetOutcome().GetValue().UnmarshalTo(found)
	return task != nil && (err != nil || slices.ContainsFunc(found.Findings, func(f *reviewv1.Finding) bool {
		return f.Rank <= reviewv1.Rank_RANK_BLOCKING // The most serious rank is the lowest number.
	}))
}

// lookup reads tasks until one cannot be read.
type lookup struct {
	ctx   context.Context
	tasks taskv1connect.TaskServiceClient
	err   error
}

// succeeded returns a task that succeeded, for the given contract and input. No
// input stands for any.
func (l *lookup) succeeded(id, contract string, input proto.Message) *taskv1.Task {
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
	task := response.Msg.Task
	if task.Contract != contract || task.State != taskv1.State_STATE_SUCCEEDED {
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
func (p Publisher) unordinary(ctx context.Context, made commit, _ *changev1.LandChangeRequest) (reasons []string, err error) {
	text, found, err := made.files.File(ctx, made.source.Base, settingFile, 64<<10)
	if err != nil {
		return nil, err
	}
	if !found {
		return []string{"the project has no " + settingFile}, nil
	}
	s, err := parseSetting(text)
	if err != nil {
		return []string{fmt.Sprintf("%s cannot be read: %v", settingFile, err)}, nil
	}
	if s.Landing.By != "denden" {
		reasons = append(reasons, "the project has a person land every change")
	}
	for _, name := range made.paths {
		if !s.ordinary(name) {
			reasons = append(reasons, "a change to "+name+" is not ordinary")
		}
	}
	return reasons, nil
}
