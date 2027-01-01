package ask

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"time"

	"connectrpc.com/connect"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	planv1 "github.com/davecarr1024/denden/gen/denden/plan/v1"
	planningv1 "github.com/davecarr1024/denden/gen/denden/planning/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/gen/denden/task/v1/taskv1connect"
	"github.com/davecarr1024/denden/internal/develop"
	"github.com/davecarr1024/denden/internal/github"
	"github.com/davecarr1024/denden/internal/planning"
	"github.com/davecarr1024/denden/internal/plans"
	"github.com/davecarr1024/denden/internal/plans/readingage"
	"github.com/davecarr1024/denden/internal/propose"
	"github.com/davecarr1024/denden/internal/publish"
	"github.com/davecarr1024/denden/internal/task"
	"github.com/davecarr1024/denden/internal/work"
	"github.com/davecarr1024/denden/internal/workspace"
)

const (
	// What a choice and a change may each count, in dollars. The owner agreed to 16 for a
	// day with one change, and all choices of the day are in that.
	choiceCap, changeCap = 3, 10
	// proposalCap is the same for a proposal on what its repairs did not end.
	proposalCap = 5
	// maxOpen is how many changes that Denden chose may wait for a person before it
	// starts nothing more.
	maxOpen = 3
	// spareChoices is how many choices of a day may come to nothing. Each costs, and main
	// can move all day.
	spareChoices = 1
	// remembered is how many earlier requests a choice is shown.
	remembered = 25
	// maxRemembered is the most bytes of each text of one.
	maxRemembered = 1500
	// maxPlan is the most bytes of a document of the plan.
	maxPlan = 1 << 20
	// beside is how many other changes may go on while Denden starts one. There are two
	// writers, and a request should find one of them free.
	beside = 1
	// What the names of a choice begin with, and those of its change end with.
	choiceStart, changeEnd = "next-", "-change"
)

// planState is what the desk knows about planning until its program ends. Without it, the
// desk would only look more often.
type planState struct {
	// full is the last hour in which too much waited for a person.
	full string
	// refused is the last choice that does not quote the plan.
	refused string
	// tasks are those of finished requests, as tasksOf keeps them.
	tasks map[string][]*taskv1.Task
	// short says that the last look at the plans found none with room.
	short bool
	// gaveUp is the hour in which findings were last given up during such a wait, as the name
	// of a choice.
	gaveUp string
}

// waitsForRoom reports whether Denden is to ask for no choice and start no chosen change,
// because every plan with a reading is heading to run out or used up. It logs when it
// begins to wait. Without any reading, also if none can be read, it does not.
//
// A reading is made only when its plan is used. So an old one holds nothing back, or the
// wait could keep it old, unless it says that the plan is used up until a later reset.
func (d Desk) waitsForRoom(ctx context.Context) bool {
	ctx, cancel := context.WithTimeout(ctx, plansWait)
	defer cancel()
	short := false
	listed, err := d.Plans.ListReadings(ctx, connect.NewRequest(&planv1.ListReadingsRequest{}))
	if err == nil {
		now := listed.Msg.ReadAt.AsTime()
		hasRoom := func(r *planv1.Reading) bool {
			recent := now.Sub(r.ReadAt.AsTime()) < readingage.Limit
			return !slices.ContainsFunc(r.Windows, func(w *planv1.Window) bool {
				usedUp := w.UsedPercent >= r.StopPercent
				if !recent {
					return usedUp && w.ResetsAt.AsTime().After(now)
				}
				left, _ := plans.AtReset(w, r.StopPercent, r.ReadAt.AsTime(), now)
				// A window that is used up can have exactly nothing left.
				return left < 0 || left == 0 && usedUp
			})
		}
		short = len(listed.Msg.Readings) > 0 && !slices.ContainsFunc(listed.Msg.Readings, hasRoom)
	}
	if short && !d.planned.short {
		d.Log.InfoContext(ctx, "asks for no choice and starts no chosen change, because the model plans are heading to run out")
	}
	d.planned.short = short
	return short
}

// tasksOf lists the tasks of a finished request, which no longer change, or remembers
// them. It keeps of each only what tells what it cost and how long it took.
func (d Desk) tasksOf(ctx context.Context, request string) ([]*taskv1.Task, error) {
	if tasks, ok := d.planned.tasks[request]; ok {
		return tasks, nil
	}
	listed, err := d.Tasks.List(ctx, connect.NewRequest(&taskv1.ListRequest{Root: request}))
	var tasks []*taskv1.Task
	if err == nil {
		for _, t := range listed.Msg.Tasks {
			tasks = append(tasks, &taskv1.Task{Contract: t.Contract, State: t.State, Attempts: t.Attempts})
		}
		if d.planned.tasks == nil {
			d.planned.tasks = map[string][]*taskv1.Task{}
		}
		d.planned.tasks[request] = tasks
	}
	return tasks, err
}

// HeldTasks is the Tasks of a desk that can also say which requests are held. A desk with
// any other takes none for held.
type HeldTasks struct {
	taskv1connect.TaskServiceClient
	// Held reports whether the request with this root task is held.
	Held func(ctx context.Context, root string) (bool, error)
}

// onHold says which of these requests are held. One of which that cannot be read is not.
func (d Desk) onHold(ctx context.Context, requests []*taskv1.Task) (map[string]bool, error) {
	held := map[string]bool{}
	tasks, asks := d.Tasks.(HeldTasks)
	if !asks {
		return held, nil
	}
	var failed []error
	for _, t := range requests {
		is, err := tasks.Held(ctx, t.Id)
		held[t.Id] = is && err == nil
		failed = append(failed, err)
	}
	return held, errors.Join(failed...)
}

// planNext starts what was chosen last, or has the next piece of work chosen, if a writer
// is free, nothing that Denden chose goes on, the project allows one more today, and a model
// plan has room. A held request does not go on here. What to choose is a task's to say, and
// which provider answers, and when, is the scheduler's.
//
// A choice is named after its hour, so however often this is called, and by however many
// desks, there is one in an hour, and those of a day can be looked up. A choice that found
// nothing to start may lead to a proposal.
func (d Desk) planNext(ctx context.Context) (failed error) {
	// A program that was built from no commit cannot know when it is current.
	if d.Daily == 0 || !commit.MatchString(d.Commit) {
		return nil
	}
	// Den may be some changes behind main, so all that follows starts from main itself.
	base, _, err := d.Hub.Branch(ctx, mainBranch)
	if err != nil {
		return err
	}
	// A proposal is not among these, because it may wait for the owner for days.
	unfinished, proposals, err := d.unfinished(ctx)
	made, now, madeErr := d.made(ctx)
	held, heldErr := d.onHold(ctx, unfinished)
	going := slices.DeleteFunc(slices.Clone(unfinished), func(t *taskv1.Task) bool { return held[t.Id] })
	if err := errors.Join(err, madeErr, heldErr); err != nil {
		return err
	}
	var last *taskv1.Task
	today, choices, changes := 0, 0, map[string]bool{}
	for _, t := range made {
		isToday := now.Sub(t.SubmittedAt.AsTime()) < 24*time.Hour
		switch {
		case !isChoice(t):
			changes[t.Id] = true
			if isToday {
				today++
			}
			continue
		case isToday:
			choices++
		}
		if t.Id > last.GetId() { // The names are in the order of their hours.
			last = t
		}
	}
	// A proposal holds up nothing, so it follows all else, also while no writer is free.
	defer func() { failed = errors.Join(failed, d.askUndecided(ctx, base, now, made, last, proposals > 0)) }()
	if len(going) > beside || slices.ContainsFunc(going, func(t *taskv1.Task) bool { return isChoice(t) || chosen(t) }) {
		return nil
	}
	if today >= d.Daily {
		return nil
	}
	asked, choice := &planningv1.ChooseNextRequest{}, &planningv1.Choice{}
	if last != nil && !changes[last.Id+changeEnd] && last.Input.UnmarshalTo(asked) == nil {
		same := asked.Repository.GetCommit() == base
		fresh := now.Sub(last.SubmittedAt.AsTime()) < 24*time.Hour
		// Main can move between a choice and its change, so a choice for an older main is
		// started for a day. startChange looks up what it quotes in the newest one.
		if (same || fresh) && returned(last, choice) && choice.Change != nil && d.planned.refused != last.Id {
			if d.waitsForRoom(ctx) {
				return nil // The choice is kept.
			}
			return d.startChange(ctx, last.Id, base, asked.Record, choice)
		}
		// A held choice has weighed nothing yet, and may not for long.
		if same && fresh && !held[last.Id] {
			return nil // The same plan is not weighed again and again.
		}
	}
	key := choiceName(now)
	if last.GetId() == key || choices >= d.Daily+spareChoices {
		return nil
	}
	if full, err := d.full(ctx, made, key); err != nil || full {
		return err
	}
	waits := d.waitsForRoom(ctx)
	if waits && d.planned.gaveUp == key {
		return nil
	}
	if !waits {
		last = nil // A new choice weighs the plan, so nothing is proposed after the one before it.
	}
	record, err := d.record(ctx, base, unfinished, held)
	if err != nil {
		return err
	}
	if err := d.giveUp(ctx, base, record, proposals > 0); err != nil {
		return err
	}
	if waits { // The owner still hears of what repairs did not end, looked up once an hour.
		d.planned.gaveUp = key
		return nil
	}
	_, err = work.Submit(ctx, work.Client{Tasks: d.Tasks, CapMicrodollars: choiceCap * 1e6, Origin: byDenden}, key, planning.ChooseNext,
		&planningv1.ChooseNextRequest{Repository: &changev1.Repository{Name: d.Hub.Repository, Commit: base}, Record: record})
	return err
}

func choiceName(at time.Time) string { return choiceStart + at.UTC().Format("2006010215") }

// made lists the latest choices and the changes that came of them, and the time by the
// clock that says when each was asked for. By their names, because a list of all requests
// could have lost some.
func (d Desk) made(ctx context.Context) ([]*taskv1.Task, time.Time, error) {
	listed, err := d.Tasks.List(ctx, connect.NewRequest(&taskv1.ListRequest{Roots: true, LastChangedFirst: true, Limit: recent, IdPrefix: choiceStart}))
	if err != nil {
		return nil, time.Time{}, err
	}
	tasks := slices.DeleteFunc(listed.Msg.Tasks, func(t *taskv1.Task) bool { return !d.mine(t) || !isChoice(t) && !chosen(t) })
	return tasks, listed.Msg.ReadAt.AsTime(), nil
}

// full reports whether so much of what Denden chose waits for a person that it starts
// nothing more by itself in this hour, of which key is the name of a choice.
func (d Desk) full(ctx context.Context, made []*taskv1.Task, key string) (bool, error) {
	if d.planned.full == key {
		return true, nil
	}
	waiting, err := d.waiting(ctx, made)
	if err != nil || waiting < maxOpen {
		return false, err
	}
	d.planned.full = key
	d.Log.InfoContext(ctx, "starts nothing by itself, because its changes wait for a person", "waiting", waiting)
	return true, nil
}

// waiting counts the changes that Denden chose and a person has to land, up to maxOpen.
func (d Desk) waiting(ctx context.Context, made []*taskv1.Task) (count int, err error) {
	for _, t := range made {
		if isChoice(t) || count == maxOpen {
			continue
		}
		how, _, err := d.became(ctx, t)
		if err != nil {
			return 0, err
		}
		if how == "" {
			count++
		}
	}
	return count, nil
}

func isChoice(t *taskv1.Task) bool { return t.Contract == planning.ChooseNext.Name }

// chosen reports whether a task is a change that Denden chose.
func chosen(t *taskv1.Task) bool {
	return t.Contract == develop.DevelopChange.Name && strings.HasPrefix(t.Id, choiceStart)
}

// mine reports whether a task is a choice or a change for this repository.
func (d Desk) mine(t *taskv1.Task) bool {
	change, choice := &changev1.DevelopChangeRequest{}, &planningv1.ChooseNextRequest{}
	return t.Contract == develop.DevelopChange.Name && t.Input.UnmarshalTo(change) == nil && change.Request.GetRepository().GetName() == d.Hub.Repository ||
		isChoice(t) && t.Input.UnmarshalTo(choice) == nil && choice.Repository.GetName() == d.Hub.Repository
}

// unfinished lists the choices and the changes for this repository that go on, and counts
// the proposals, of which each may wait for the owner.
func (d Desk) unfinished(ctx context.Context) (found []*taskv1.Task, proposals int, err error) {
	listed, err := d.Tasks.List(ctx, connect.NewRequest(&taskv1.ListRequest{Roots: true, Progress: taskv1.Progress_PROGRESS_UNFINISHED}))
	if err != nil {
		return nil, 0, err
	}
	for _, t := range listed.Msg.Tasks {
		if t.Contract == propose.Propose.Name {
			proposals++
		} else if d.mine(t) {
			found = append(found, t)
		}
	}
	return found, proposals, nil
}

// record says what became of earlier changes, what is open and under way, and what was
// found in them, or failed by chance. Main is the commit that main is at. A request under
// way that is held is said to be.
func (d Desk) record(ctx context.Context, main string, unfinished []*taskv1.Task, held map[string]bool) (*planningv1.Record, error) {
	listed, err := d.Tasks.List(ctx, connect.NewRequest(&taskv1.ListRequest{Roots: true, LastChangedFirst: true, Limit: recent}))
	pulls, pullsErr := d.Hub.OpenPulls(ctx)
	if err := errors.Join(err, pullsErr); err != nil {
		return nil, err
	}
	tasks := slices.DeleteFunc(listed.Msg.Tasks, func(t *taskv1.Task) bool { return !d.mine(t) })
	slices.SortStableFunc(tasks, func(a, b *taskv1.Task) int { return b.SubmittedAt.AsTime().Compare(a.SubmittedAt.AsTime()) })
	record := &planningv1.Record{}
	for _, pull := range pulls {
		// Anybody can propose a change from a copy, and its title could steer the choice.
		if strings.EqualFold(pull.Head.Repo.Name, d.Hub.Repository) {
			record.Open = append(record.Open, fmt.Sprintf("#%d, %s", pull.Number, pull.Title))
		}
	}
	for _, t := range unfinished {
		// Its title becomes public only with its pull request.
		asked := "A private request."
		if published(t) {
			asked = textOf(t)
		}
		if held[t.Id] {
			asked = "Held, so it waits, and is still under way.\n\n" + asked
		}
		record.UnderWay = append(record.UnderWay, asked)
	}
	pieces := map[string]*planningv1.Piece{}
	for _, t := range tasks {
		if choice := (&planningv1.Choice{}); isChoice(t) && returned(t, choice) {
			pieces[t.Id+changeEnd] = choice.Pick.GetPiece()
		}
	}
	// study are the recent requests to look through, and older those before them.
	var study, older []*taskv1.Task
	repaired := map[string]string{}
	for _, t := range tasks {
		if isChoice(t) || !task.Final(t.State) {
			continue
		}
		recalled := len(record.Recent) < remembered
		// What is found becomes public, so nothing private is looked through.
		if published(t) && recalled {
			study = append(study, t)
		} else if published(t) {
			older = append(older, t)
		}
		if !recalled {
			continue
		}
		w, err := d.recall(ctx, t, pieces[t.Id])
		if err != nil {
			return nil, err
		}
		noteRepair(repaired, t, w)
		record.Recent = append(record.Recent, w)
	}
	chances, err := d.chances(ctx, slices.Concat(study, older), listed.Msg.ReadAt.AsTime())
	if err != nil {
		return nil, err
	}
	// A repair of what failed by chance counts also if it is older than the recent work.
	chanced := map[string]bool{}
	for _, c := range chances {
		chanced[findingID(c.what)] = true
	}
	var repairs []*planningv1.Work
	fixed := maps.Clone(repaired)
	for _, t := range older {
		if !chanced[pieces[t.Id].GetFinding()] {
			continue
		}
		w, recallErr := d.recall(ctx, t, pieces[t.Id])
		err = errors.Join(err, recallErr)
		noteRepair(fixed, t, w)
		repairs = append(repairs, w)
	}
	findings, certain, findingsErr := d.findings(ctx, main, study, chances, repaired, fixed)
	record.Findings = findings
	for _, w := range repairs {
		if certain[w.Finding] {
			record.Recent = append(record.Recent, w)
		}
	}
	return record, errors.Join(err, findingsErr)
}

// recall says what a choice may know of an earlier change that has ended, which the piece
// decided on if Denden chose it. It is not to be used after an error.
func (d Desk) recall(ctx context.Context, t *taskv1.Task, piece *planningv1.Piece) (*planningv1.Work, error) {
	how, onMain, err := d.fate(ctx, t)
	w := remember(t, how, onMain)
	w.DecidedBy, w.Finding = piece.GetWords(), piece.GetFinding()
	return w, err
}

// noteRepair keeps the commit of the latest repair of each finding that is on main. The
// latest comes first.
func noteRepair(repaired map[string]string, t *taskv1.Task, w *planningv1.Work) {
	if w.Finding != "" && w.State == planningv1.Work_STATE_LANDED && repaired[w.Finding] == "" {
		repaired[w.Finding] = lastHead(t)
	}
}

// fate is as became, and also tells of what a person landed.
func (d Desk) fate(ctx context.Context, t *taskv1.Task) (how string, onMain bool, err error) {
	how, onMain, err = d.became(ctx, t)
	// Without a pull request, the words of a private request never became public.
	if err == nil && how != "" && !onMain && published(t) {
		onMain, err = d.landedLater(ctx, t)
	}
	return how, onMain, err
}

// landedLater reports whether a person landed the last version of a change that ended
// without a pull request, such as one that was right and met a test that was not.
func (d Desk) landedLater(ctx context.Context, t *taskv1.Task) (bool, error) {
	head := lastHead(t)
	if head == "" || d.landed[head] {
		return head != "", nil
	}
	common, err := d.Hub.MergeBase(ctx, mainBranch, head)
	var status *github.StatusError
	if errors.As(err, &status) && status.Status == http.StatusNotFound {
		return false, nil // Its branch is gone, so nobody landed it.
	}
	if err == nil && common == head {
		d.landed[head] = true
	}
	return d.landed[head], err
}

// lastHead returns the last version of a change that was checked, if there is one.
func lastHead(t *taskv1.Task) string {
	end := &changev1.Developed{}
	returned(t, end)
	return end.GetChecked().GetHead().GetRepository().GetCommit()
}

// byDenden is the origin of what Denden starts of its own accord.
var byDenden = &taskv1.Origin{Kind: "denden"}

// published reports whether the text of a request was public when it was made. Any other,
// such as one from the box, one typed on the server, or a step with a note of the owner,
// may hold what was said in private, and what is chosen becomes public.
func published(t *taskv1.Task) bool {
	kind := t.Origin.GetKind()
	return kind == "github" || kind == byDenden.Kind && chosen(t)
}

// remember says what a choice may know of an earlier change.
func remember(t *taskv1.Task, how string, onMain bool) *planningv1.Work {
	end := &changev1.Developed{}
	w := &planningv1.Work{Id: shownName(t.Id), State: planningv1.Work_STATE_LANDED, Text: textOf(t)}
	public := published(t)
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
		w.Ending = short(strings.TrimSpace(how+"\n"+t.Outcome.GetFailure().GetExplanation())) + lastOf(end.Checked.GetLog())
	default: // Without a pull request, not even the title was public.
		w.State, w.Text = planningv1.Work_STATE_FAILED, "A private request."
	}
	return w
}

// textOf returns what a request that is mine asks for.
func textOf(t *taskv1.Task) string {
	asked := &changev1.DevelopChangeRequest{}
	_ = t.Input.UnmarshalTo(asked) // mine has read it already.
	return short(asked.Request.Text)
}

// lastOf returns the end of a check's log, which says what failed. It begins with what
// every check does.
func lastOf(log string) string {
	log = strings.TrimSpace(publish.Public(log))
	if len(log) > maxRemembered {
		log = "[...] " + strings.ToValidUTF8(log[len(log)-maxRemembered:], "")
	}
	if log == "" {
		return ""
	}
	return "\n" + log
}

// short cuts a text at its end, and takes out what looks like a secret.
func short(text string) string {
	text = publish.Public(text)
	if len(text) <= maxRemembered {
		return text
	}
	return strings.ToValidUTF8(text[:maxRemembered], "") + " [...]"
}

// startChange asks for a chosen change, as a person would. The contract has checked the
// choice, but for whether the plan says what it quotes, so that is looked up here.
func (d Desk) startChange(ctx context.Context, chosen, base string, record *planningv1.Record, choice *planningv1.Choice) error {
	basis := choice.Pick.GetPiece()
	start := func(why string) error {
		return d.change(ctx, byDenden, chosen+changeEnd, base, changeCap, choice.Change, choice.Change.Title+"\n\n"+choice.Change.Text+"\n\n"+why)
	}
	if at := slices.IndexFunc(record.GetFindings(), func(f *planningv1.Finding) bool { return f.Id == basis.GetFinding() }); at >= 0 {
		f := record.Findings[at]
		return start(fmt.Sprintf("Denden chose this from its own record: %s, in %s. The last time it said:\n%s", f.What, strings.Join(f.Requests, ", "), f.Latest))
	}
	plan, err := d.document(ctx, base, basis.GetPath())
	if err != nil {
		return err
	}
	if !planning.Quoted(basis, plan) {
		d.planned.refused = chosen
		d.Log.WarnContext(ctx, "does not start what was chosen, because the plan does not say what it quotes", "choice", chosen)
		return nil
	}
	return start(fmt.Sprintf("Denden chose this from %s, which says:\n%s", basis.GetPath(), basis.GetWords()))
}

// document reads a file of the repository, which is empty if it is not there.
func (d Desk) document(ctx context.Context, base, path string) (string, error) {
	w, err := workspace.Open(ctx, workspace.Source{Repository: d.Hub.Repository, Base: base, Head: base, LocalRepositories: d.Local})
	if err != nil {
		return "", err
	}
	text, _, err := w.File(ctx, base, path, maxPlan)
	return text, errors.Join(err, w.Close())
}
