package ask

import (
	"context"
	"errors"
	"fmt"
	"regexp"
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
	// spareChoices is how many choices of a day may come to nothing. Each costs, and main
	// can move all day.
	spareChoices = 3
	// remembered is how many earlier requests a choice is shown.
	remembered = 25
	// maxRemembered is the most bytes of each text of one.
	maxRemembered = 1500
	unread        = -1
	settingFile   = ".denden/project.json"
	// What the names of a choice begin with, and those of its change end with.
	choiceStart, changeEnd = "next-", "-change"
)

// planState is what the desk knows about planning until its program ends. Without it, the
// desk would only ask more often.
type planState struct {
	// daily is how many changes the project lets Denden start in a day, or unread.
	daily int
	// full is the last hour in which too much waited for a person.
	full string
	// holds says for two commits whether the first has the second in it.
	holds map[string]bool
	// looks counts the looks, because the repairs are not checked at each.
	looks int
}

// planNext starts what was chosen last, or has the next piece of the plan chosen, if no
// change goes on and the project allows one more today. What to choose is a task's to
// say, and which provider answers, and when, is the scheduler's.
//
// A choice is named after its hour, so however often this is called, and by however many
// desks, there is one in an hour, and those of a day can be looked up.
func (d Desk) planNext(ctx context.Context) error {
	if !commit.MatchString(d.Commit) {
		return nil // It was built from no commit, so it could not know when it is current.
	}
	if err := d.readDaily(ctx); err != nil || d.planned.daily == 0 {
		return err
	}
	d.planned.looks++
	repairDue := d.planned.looks%repairEvery == 0
	if repairDue {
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
	unfinished, err := d.roots(ctx, &taskv1.ListRequest{Progress: taskv1.Progress_PROGRESS_UNFINISHED})
	if err != nil || len(unfinished) > 0 {
		return err
	}
	now, today, choices := d.Now(), 0, 0
	var last, change *taskv1.Task
	// A choice can wait for a plan, so its change may be from today when it is not.
	for hour := range 48 {
		id := choiceName(now.Add(-time.Duration(hour) * time.Hour))
		choice, err := d.find(ctx, id)
		started, startedErr := d.find(ctx, id+changeEnd)
		if err := errors.Join(err, startedErr); err != nil {
			return err
		}
		if started != nil && now.Sub(started.SubmittedAt.AsTime()) < 24*time.Hour {
			today++
		}
		if choice != nil && hour < 24 {
			choices++
		}
		if choice != nil && hour < 24 && last == nil {
			last, change = choice, started
		}
	}
	repairs, err := d.repairsSince(ctx, now.Add(-24*time.Hour))
	if err != nil || today+repairs >= d.planned.daily {
		return err
	}
	// An older main may have decided otherwise by now, so its choice is not started.
	key := choiceName(now)
	asked, choice := &planningv1.ChooseNextRequest{}, &planningv1.Choice{}
	open := last != nil && change == nil && last.Input.UnmarshalTo(asked) == nil && asked.Repository.GetCommit() == base
	starts := open && returned(last, choice) && choice.Change != nil
	// The same plan is not weighed again and again.
	rests := !starts && (open || last.GetId() == key || d.planned.full == key || choices >= d.planned.daily+spareChoices)
	// A fault that goes on costing work comes before the plan.
	if !rests || repairDue {
		if started, err := d.repair(ctx, base); err != nil || started {
			return err
		}
	}
	switch {
	case starts:
		return d.startChange(ctx, last.Id+changeEnd, base, choice)
	case rests:
		return nil
	}
	record, waiting, err := d.record(ctx)
	if err != nil {
		return err
	}
	if waiting >= maxOpen {
		d.planned.full = key
		d.Log.InfoContext(ctx, "starts nothing by itself, because its changes wait for a person", "waiting", waiting)
		return nil
	}
	_, err = work.Submit(ctx, work.Client{Tasks: d.Tasks, CapMicrodollars: choiceCap * 1e6}, key, planning.ChooseNext,
		&planningv1.ChooseNextRequest{Repository: &changev1.Repository{Name: d.Hub.Repository, Commit: base}, Record: record})
	return err
}

func choiceName(at time.Time) string { return choiceStart + at.UTC().Format("2006010215") }

// readDaily reads what the project allows, once, because it is the same at one commit.
func (d Desk) readDaily(ctx context.Context) error {
	if d.planned.daily != unread {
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
	// What is not valid allows nothing.
	standards, valid := approval.Parse(text)
	d.planned.daily = 0
	if valid {
		d.planned.daily = standards.Planning.Daily
	}
	d.Log.InfoContext(ctx, "read how many changes the project lets Denden start in a day", "daily", d.planned.daily, "valid", valid)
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

// record says what became of earlier changes and what is open, and how many changes that
// Denden chose wait for a person.
func (d Desk) record(ctx context.Context) (record *planningv1.Record, waiting int, err error) {
	tasks, err := d.roots(ctx, &taskv1.ListRequest{LastChangedFirst: true, Limit: recent})
	pulls, pullsErr := d.Hub.OpenPulls(ctx)
	if err := errors.Join(err, pullsErr); err != nil {
		return nil, 0, err
	}
	slices.SortStableFunc(tasks, func(a, b *taskv1.Task) int { return b.SubmittedAt.AsTime().Compare(a.SubmittedAt.AsTime()) })
	record = &planningv1.Record{}
	for _, pull := range pulls {
		// Anybody can propose a change from a copy, and its title could steer the choice.
		if strings.EqualFold(pull.Head.Repo.Name, d.Hub.Repository) {
			record.Open = append(record.Open, fmt.Sprintf("#%d, %s", pull.Number, pull.Title))
		}
	}
	words := map[string]string{}
	for _, t := range tasks {
		if choice := (&planningv1.Choice{}); isChoice(t) && returned(t, choice) {
			words[t.Id+changeEnd] = choice.Pick.GetPiece().GetWords()
		}
	}
	for _, t := range tasks {
		room := len(record.Recent) < remembered
		if isChoice(t) || !task.Final(t.State) || !room && !chosen(t) {
			continue
		}
		how, onMain, err := d.became(ctx, t)
		if err != nil {
			return nil, 0, err
		}
		if chosen(t) && how == "" {
			waiting++
		}
		if room {
			w := remember(t, how, onMain)
			w.DecidedBy = words[t.Id]
			record.Recent = append(record.Recent, w)
		}
	}
	return record, waiting, nil
}

// published is a request whose text was public when it was made. Any other, such as one
// from the box or a step with a note of the owner, may hold what was said in private, and
// what is chosen becomes public. So may a further try of a repair, which has the owner's
// words from a card.
var published = regexp.MustCompile(`^(ask-[0-9]+|next-[0-9]{10}-change|repair-refused-files-1)$`)

// remember says what a choice may know of an earlier change.
func remember(t *taskv1.Task, how string, onMain bool) *planningv1.Work {
	// mine has read it already.
	asked, end := &changev1.DevelopChangeRequest{}, &changev1.Developed{}
	_ = t.Input.UnmarshalTo(asked)
	w := &planningv1.Work{Id: shownName(t.Id), State: planningv1.Work_STATE_LANDED, Text: short(asked.Request.Text)}
	public := published.MatchString(t.Id)
	if !public {
		w.Text, _, _ = strings.Cut(w.Text, "\n")
	}
	switch {
	case onMain:
	case how == "":
		w.State = planningv1.Work_STATE_OPEN
	case public:
		returned(t, end)
		w.State = planningv1.Work_STATE_FAILED
		w.Ending = short(strings.TrimSpace(how + "\n" + t.Outcome.GetFailure().GetExplanation() + "\n" + end.Checked.GetLog()))
	default: // Without a pull request, not even the title was public.
		w.State, w.Text = planningv1.Work_STATE_FAILED, "A private request."
	}
	return w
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
