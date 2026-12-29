package ask

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"slices"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	planningv1 "github.com/davecarr1024/denden/gen/denden/planning/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/planning"
	"github.com/davecarr1024/denden/internal/propose"
	"github.com/davecarr1024/denden/internal/publish"
	"github.com/davecarr1024/denden/internal/task"
	"github.com/davecarr1024/denden/internal/work"
	"github.com/davecarr1024/denden/internal/workspace"
)

const (
	// planEvery is how many looks pass between two at what comes next.
	planEvery = 4
	// What a choice, a change, and a proposal may each count, in dollars. The first
	// has room for both of its questions, whichever provider answers them.
	choiceCap, changeCap, wishCap = 10, 12, 2
	// maxSetting bounds the file that says whether Denden plans.
	maxSetting = 64 << 10
)

// planNext starts what was chosen last, or has the next piece of work chosen, if
// nothing else goes on. What to choose, and whether to try again what failed, is a
// task's to say, and which provider answers and when is the scheduler's.
//
// Like the rest of the desk it keeps nothing. A choice is named after the facts that call
// for it, so the same facts are weighed once a day at most.
func (d Desk) planNext(ctx context.Context) error {
	listed, err := planning.Roots(ctx, d.Tasks, d.Hub.Repository)
	if err != nil {
		return err
	}
	facts := sha256.New()
	for _, t := range listed.Tasks {
		// A proposal waits for the owner, and holds up nothing.
		if t.Contract != propose.Propose.Name && !task.Final(t.State) {
			return nil
		}
		if t.Contract != planning.ChooseNext.Name {
			_, _ = fmt.Fprintln(facts, t.Id, t.State)
		}
	}
	base, _, err := d.Hub.Branch(ctx, mainBranch)
	if err != nil {
		return err
	}
	if may, err := d.mayPlan(ctx, base); err != nil || !may {
		return err
	}
	if started, err := d.startChosen(ctx, listed.Tasks, base); err != nil || started {
		return err
	}
	_, _ = fmt.Fprintln(facts, base)
	key := fmt.Sprintf("next-%s-%x", listed.ReadAt.AsTime().Format("20060102"), facts.Sum(nil)[:6])
	_, err = work.Submit(ctx, work.Client{Tasks: d.Tasks, CapMicrodollars: choiceCap * 1e6}, key, planning.ChooseNext,
		&planningv1.ChooseNextRequest{Repository: &changev1.Repository{Name: d.Hub.Repository, Commit: base}})
	return err
}

// mayPlan reports whether the project lets Denden start work by itself. The answer
// for a commit never changes, so it is read once.
func (d Desk) mayPlan(ctx context.Context, commit string) (bool, error) {
	if may, known := d.settings[commit]; known {
		return may, nil
	}
	w, err := workspace.Open(ctx, workspace.Source{Repository: d.Hub.Repository, Base: commit, Head: commit, LocalRepositories: d.Local})
	if err != nil {
		return false, err
	}
	text, _, err := w.File(ctx, commit, publish.SettingFile, maxSetting)
	if err := errors.Join(err, w.Close()); err != nil {
		return false, err
	}
	clear(d.settings)
	d.settings[commit] = publish.MayPlan(text)
	return d.settings[commit], nil
}

// startChosen starts what was chosen last, unless that was done already.
func (d Desk) startChosen(ctx context.Context, tasks []*taskv1.Task, base string) (bool, error) {
	last := slices.IndexFunc(tasks, func(t *taskv1.Task) bool { return t.Contract == planning.ChooseNext.Name })
	choice := &planningv1.Choice{}
	if last < 0 || !returned(tasks[last], choice) {
		return false, nil
	}
	repository := d.Hub.Repository + "@" + base
	var id string
	var args []string
	switch wish := choice.Pick.GetWish(); {
	case choice.Change != nil:
		id = planning.ChangeKey(tasks[last].Id)
		args = []string{"change", "-key", id, "-cap", fmt.Sprint(changeCap)}
		for _, path := range choice.Change.MayChange {
			args = append(args, "-may-change", path)
		}
		basis := choice.Pick.GetPiece().DecidedBy
		args = append(args, repository, fmt.Sprintf("%s\n\n%s\n\n%s decides on this, at %s, with these words:\n%s",
			choice.Change.Title, choice.Change.Text, basis.Path, basis.Commit, basis.Words))
	case wish != "":
		id = planning.WishKey(tasks[last].Id)
		args = []string{"propose", "-key", id, "-cap", fmt.Sprint(wishCap), repository, wish}
	default:
		return false, nil
	}
	if found, err := d.find(ctx, id); err != nil || found != nil {
		return false, err
	}
	_, err := d.run(ctx, args)
	return err == nil, err
}
