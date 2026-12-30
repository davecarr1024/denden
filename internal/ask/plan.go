package ask

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"connectrpc.com/connect"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	planningv1 "github.com/davecarr1024/denden/gen/denden/planning/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/approval"
	"github.com/davecarr1024/denden/internal/develop"
	"github.com/davecarr1024/denden/internal/planning"
	"github.com/davecarr1024/denden/internal/propose"
	"github.com/davecarr1024/denden/internal/publish"
	"github.com/davecarr1024/denden/internal/task"
	"github.com/davecarr1024/denden/internal/work"
	"github.com/davecarr1024/denden/internal/workspace"
)

const (
	// What a choice and a change may each count, in dollars.
	choiceCap, changeCap = 4, 12
	// maxOpen is how many changes that Denden chose may wait for a person before it
	// starts nothing more.
	maxOpen = 3
	// remembered is how many earlier requests a choice is shown.
	remembered = 25
	// maxRemembered is the most bytes of each text of one.
	maxRemembered = 1500
	day           = 24 * time.Hour
	unread        = -1
	settingFile   = ".denden/project.json"
	// What the names of a choice begin with, and those of its change end with.
	choiceStart, changeEnd = "next-", "-change"
)

// planNext starts what was chosen last, or has the next piece of the plan chosen, if no
// change goes on and the project allows one more today. What to choose is a task's to
// say, and which provider answers, and when, is the scheduler's.
//
// Like the rest of the desk it keeps nothing. A choice is named after its hour, so
// however often this is called, and by however many desks, there is one in an hour.
func (d Desk) planNext(ctx context.Context) error {
	if !commit.MatchString(d.Commit) {
		return nil // It was built from no commit, so it could not know when it is current.
	}
	if err := d.readDaily(ctx); err != nil || *d.daily == 0 {
		return err
	}
	if *d.looks++; *d.looks%repairEvery == 0 {
		if _, err := d.repair(ctx, ""); err != nil {
			return err
		}
	}
	// Only when Den runs what is on main. So a release is never held up by what starts
	// just before it, and a plan is read together with the program that it speaks of.
	base, _, err := d.Hub.Branch(ctx, mainBranch)
	if err != nil || base != d.Commit {
		return err
	}
	// A proposal is not among these, because it may wait for the owner for days.
	unfinished, unfinishedErr := d.roots(ctx, &taskv1.ListRequest{Progress: taskv1.Progress_PROGRESS_UNFINISHED})
	tasks, err := d.roots(ctx, &taskv1.ListRequest{LastChangedFirst: true, Limit: recent})
	if err := errors.Join(unfinishedErr, err); err != nil || len(unfinished) > 0 {
		return err
	}
	slices.SortStableFunc(tasks, func(a, b *taskv1.Task) int { return b.SubmittedAt.AsTime().Compare(a.SubmittedAt.AsTime()) })
	now, today := d.Now(), 0
	for _, t := range tasks {
		if chosen(t) && now.Sub(t.SubmittedAt.AsTime()) < day {
			today++
		}
	}
	if today >= *d.daily {
		return nil
	}
	// A fault that goes on costing work comes before the plan.
	if started, err := d.repair(ctx, base); err != nil || started {
		return err
	}
	if last := slices.IndexFunc(tasks, isChoice); last >= 0 {
		old, choice, asked := tasks[last], &planningv1.Choice{}, &planningv1.ChooseNextRequest{}
		// An older main may have decided otherwise by now, so its choice is not started.
		if old.Input.UnmarshalTo(asked) == nil && asked.Repository.GetCommit() == base {
			id := old.Id + changeEnd
			switch {
			case !returned(old, choice) || choice.Change == nil:
				// The same plan is not weighed again and again.
				if now.Sub(old.SubmittedAt.AsTime()) < day {
					return nil
				}
			case !slices.ContainsFunc(tasks, func(t *taskv1.Task) bool { return t.Id == id }):
				return d.startChange(ctx, id, base, choice)
			}
		}
	}
	record, err := d.record(ctx, tasks)
	if err != nil || record == nil {
		return err
	}
	key := choiceStart + now.UTC().Format("2006010215")
	if found, err := d.find(ctx, key); err != nil || found != nil {
		return err
	}
	_, err = work.Submit(ctx, work.Client{Tasks: d.Tasks, CapMicrodollars: choiceCap * 1e6}, key, planning.ChooseNext,
		&planningv1.ChooseNextRequest{Repository: &changev1.Repository{Name: d.Hub.Repository, Commit: base}, Record: record})
	return err
}

// readDaily reads what the project allows, once, because it is the same at one commit.
func (d Desk) readDaily(ctx context.Context) error {
	if *d.daily != unread {
		return nil
	}
	w, err := workspace.Open(ctx, workspace.Source{Repository: d.Hub.Repository, Base: d.Commit, Head: d.Commit, LocalRepositories: d.Local})
	if err != nil {
		return err
	}
	text, _, err := w.File(ctx, d.Commit, settingFile, 64<<10)
	if err := errors.Join(err, w.Close()); err != nil {
		return err
	}
	*d.daily = 0
	if standards, valid := approval.Parse(text); valid {
		*d.daily = standards.Planning.Daily
	}
	return nil
}

func isChoice(t *taskv1.Task) bool { return t.Contract == planning.ChooseNext.Name }

// chosen reports whether a task is a change that Denden started of its own accord.
func chosen(t *taskv1.Task) bool {
	return t.Contract == develop.DevelopChange.Name && (strings.HasPrefix(t.Id, choiceStart) || strings.HasPrefix(t.Id, repairKey))
}

// mine reports whether a task is a choice or a change for this repository.
func (d Desk) mine(t *taskv1.Task) bool {
	change, choice := &changev1.DevelopChangeRequest{}, &planningv1.ChooseNextRequest{}
	return t.Contract == develop.DevelopChange.Name && t.Input.UnmarshalTo(change) == nil && change.Request.GetRepository().GetName() == d.Hub.Repository ||
		isChoice(t) && t.Input.UnmarshalTo(choice) == nil && choice.Repository.GetName() == d.Hub.Repository
}

// roots lists the choices and the changes for this repository that were asked for.
func (d Desk) roots(ctx context.Context, which *taskv1.ListRequest) ([]*taskv1.Task, error) {
	which.Roots = true
	listed, err := d.Tasks.List(ctx, connect.NewRequest(which))
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(listed.Msg.Tasks, func(t *taskv1.Task) bool { return !d.mine(t) }), nil
}

// record says what became of earlier changes and what is open. It returns nothing if so
// much waits for a person that no more is to be started.
func (d Desk) record(ctx context.Context, tasks []*taskv1.Task) (*planningv1.Record, error) {
	pulls, err := d.Hub.OpenPulls(ctx)
	if err != nil {
		return nil, err
	}
	record := &planningv1.Record{}
	for _, pull := range pulls {
		record.Open = append(record.Open, fmt.Sprintf("#%d, %s", pull.Number, pull.Title))
	}
	words, waiting := map[string]string{}, 0
	for _, t := range tasks {
		if choice := (&planningv1.Choice{}); isChoice(t) && returned(t, choice) {
			words[t.Id+changeEnd] = choice.Pick.GetPiece().GetWords()
		}
	}
	for _, t := range tasks {
		if isChoice(t) || !task.Final(t.State) || len(record.Recent) == remembered {
			continue
		}
		how, onMain, err := d.became(ctx, t)
		if err != nil {
			return nil, err
		}
		// mine has read it already.
		asked := &changev1.DevelopChangeRequest{}
		_ = t.Input.UnmarshalTo(asked)
		w := &planningv1.Work{Id: t.Id, State: planningv1.Work_STATE_LANDED, Text: short(asked.Request.Text), DecidedBy: words[t.Id]}
		switch {
		case onMain:
		case how == "":
			w.State = planningv1.Work_STATE_OPEN
			if chosen(t) {
				waiting++
			}
		default:
			end := &changev1.Developed{}
			returned(t, end)
			w.State = planningv1.Work_STATE_FAILED
			w.Ending = short(strings.TrimSpace(how + "\n" + t.Outcome.GetFailure().GetExplanation() + "\n" + end.Checked.GetLog()))
		}
		// What the owner typed into the box is private, and what is chosen becomes public.
		if box, _, _ := strings.Cut(t.Id, "-step-"); propose.FromBox(box) {
			title, _, _ := strings.Cut(w.Text, "\n")
			w.Text, w.Ending = title, ""
		}
		record.Recent = append(record.Recent, w)
	}
	if waiting >= maxOpen {
		return nil, nil
	}
	return record, nil
}

// short cuts a text at its end, and takes out what looks like a secret.
func short(text string) string {
	text = publish.Public(text)
	if len(text) <= maxRemembered {
		return text
	}
	return strings.ToValidUTF8(text[:maxRemembered], "") + " [...]"
}

// startChange asks for a chosen change, as a person would.
func (d Desk) startChange(ctx context.Context, id, base string, choice *planningv1.Choice) error {
	args := []string{"change", "-key", id, "-cap", fmt.Sprint(changeCap)}
	for _, path := range choice.Change.MayChange {
		args = append(args, "-may-change", path)
	}
	basis := choice.Pick.GetPiece()
	_, err := d.run(ctx, append(args, d.Hub.Repository+"@"+base, fmt.Sprintf("%s\n\n%s\n\nDenden chose this from %s, which says:\n%s",
		choice.Change.Title, choice.Change.Text, basis.GetPath(), basis.GetWords())))
	return err
}
