package planning

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/proto"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	planningv1 "github.com/davecarr1024/denden/gen/denden/planning/v1"
	proposalv1 "github.com/davecarr1024/denden/gen/denden/proposal/v1"
	reviewv1 "github.com/davecarr1024/denden/gen/denden/review/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/gen/denden/task/v1/taskv1connect"
	"github.com/davecarr1024/denden/internal/develop"
	"github.com/davecarr1024/denden/internal/github"
	"github.com/davecarr1024/denden/internal/propose"
	"github.com/davecarr1024/denden/internal/publish"
	"github.com/davecarr1024/denden/internal/task"
	"github.com/davecarr1024/denden/internal/work"
)

const (
	// looked is how many requests, those that changed last, are looked through.
	looked = 200
	// maxShown is the most bytes of each text of an earlier request.
	maxShown = 1500
	// What the names of the requests that a choice starts end with.
	changeEnd, wishEnd = "-change", "-propose"
)

// ChangeKey names the request for the change that a choice came to, and WishKey the one
// for a proposal. So whoever knows the one finds the other.
func ChangeKey(choice string) string { return choice + changeEnd }

// WishKey is described with ChangeKey.
func WishKey(choice string) string { return choice + wishEnd }

// Recorder reads what became of earlier work from the tasks and from GitHub.
type Recorder struct {
	Hub   github.Client
	Tasks taskv1connect.TaskServiceClient
}

// Implementation returns how it gathers a record. It asks no model.
func (r Recorder) Implementation() work.Implementation {
	return work.Implement(GatherRecord, "github", version, r.gather)
}

// Roots returns the requests that develop a repository, the latest first, and the
// choices of what comes next. Only those that changed last are looked through.
func Roots(ctx context.Context, tasks taskv1connect.TaskServiceClient, repository string) (*taskv1.ListResponse, error) {
	listed, err := tasks.List(ctx, connect.NewRequest(&taskv1.ListRequest{Roots: true, LastChangedFirst: true, Limit: looked}))
	if err != nil {
		return nil, err
	}
	found := listed.Msg
	found.Tasks = slices.DeleteFunc(found.Tasks, func(t *taskv1.Task) bool { return about(t) != repository })
	slices.SortStableFunc(found.Tasks, func(a, b *taskv1.Task) int { return b.SubmittedAt.AsTime().Compare(a.SubmittedAt.AsTime()) })
	return found, nil
}

// about returns the repository that a task develops, or nothing.
func about(t *taskv1.Task) string {
	switch t.Contract {
	case develop.DevelopChange.Name:
		return input[changev1.DevelopChangeRequest](t).GetRequest().GetRepository().GetName()
	case propose.Propose.Name:
		return input[proposalv1.ProposeRequest](t).GetRepository().GetName()
	case ChooseNext.Name:
		return input[planningv1.ChooseNextRequest](t).GetRepository().GetName()
	}
	return ""
}

// input reads what a task was asked with. The server has checked it.
func input[M any, P interface {
	*M
	proto.Message
}](t *taskv1.Task) P {
	in := P(new(M))
	_ = t.Input.UnmarshalTo(in)
	return in
}

// Returned reads what a task returned, if it did.
func Returned(t *taskv1.Task, value proto.Message) bool {
	return t.State == taskv1.State_STATE_SUCCEEDED && t.Outcome.GetValue().UnmarshalTo(value) == nil
}

func (r Recorder) gather(ctx context.Context, _ *work.Task, in *planningv1.GatherRecordRequest) (work.Result[*planningv1.Record], error) {
	record, err := r.read(ctx, in)
	if err != nil {
		return work.Result[*planningv1.Record]{}, err
	}
	return work.Return(record)
}

func (r Recorder) read(ctx context.Context, in *planningv1.GatherRecordRequest) (*planningv1.Record, error) {
	if name := in.Repository.GetName(); name != r.Hub.Repository {
		return nil, &work.Failure{Reason: taskv1.Reason_REASON_NOT_PERMITTED, Explanation: fmt.Sprintf("this publisher serves %s alone, not %q", r.Hub.Repository, name)}
	}
	roots, err := Roots(ctx, r.Tasks, r.Hub.Repository)
	if err != nil {
		return nil, err
	}
	pulls, err := r.Hub.OpenPulls(ctx)
	if err != nil {
		return nil, err
	}
	record := &planningv1.Record{ReadAt: roots.ReadAt}
	for _, pull := range pulls {
		files, err := r.Hub.PullFiles(ctx, pull.Number)
		if err != nil {
			return nil, err
		}
		record.Open = append(record.Open, &planningv1.OpenPull{Number: int32(pull.Number), Title: short(pull.Title), Files: files})
	}
	byDenden, decidedBy, givenUp := map[string]bool{}, map[string]*planningv1.Basis{}, map[string]string{}
	for _, t := range roots.Tasks {
		if decided := (&proposalv1.Decided{}); t.Contract == propose.Propose.Name && Returned(t, decided) {
			for i := range decided.Proposal.GetSteps() {
				byDenden[propose.StepKey(t.Id, i+1)] = true
			}
		}
		if choice := (&planningv1.Choice{}); t.Contract == ChooseNext.Name && Returned(t, choice) {
			byDenden[ChangeKey(t.Id)], byDenden[WishKey(t.Id)] = true, true
			decidedBy[ChangeKey(t.Id)] = choice.Pick.GetPiece().GetDecidedBy()
			for _, up := range choice.Pick.GetGivenUp() {
				givenUp[up.Id] = up.Reason
			}
		}
	}
	counted := int32(0)
	for _, t := range roots.Tasks {
		undecided := t.Contract == propose.Propose.Name && !task.Final(t.State)
		if t.Contract == ChooseNext.Name || counted >= in.Most && !undecided || t.SubmittedAt.AsTime().Before(in.Since.AsTime()) {
			continue
		}
		w := &planningv1.Work{Id: t.Id, SubmittedAt: t.SubmittedAt, DecidedBy: decidedBy[t.Id], AskedByDenden: byDenden[t.Id]}
		if err := r.measure(ctx, w); err != nil {
			return nil, err
		}
		if t.Contract == propose.Propose.Name {
			proposed(t, w)
		} else if err := r.developed(ctx, t, w, record.Open); err != nil {
			return nil, err
		}
		if reason, up := givenUp[t.Id]; up && w.State == planningv1.Work_STATE_FAILED {
			w.State, w.Ending = planningv1.Work_STATE_GIVEN_UP, w.Ending+"\nGiven up: "+reason
		}
		if !undecided {
			counted++
		}
		record.Recent = append(record.Recent, w)
	}
	return record, nil
}

// measure adds what the tasks of a request say about it as a whole.
func (r Recorder) measure(ctx context.Context, w *planningv1.Work) error {
	listed, err := r.Tasks.List(ctx, connect.NewRequest(&taskv1.ListRequest{Root: w.Id}))
	if err != nil {
		return err
	}
	for _, t := range listed.Msg.Tasks {
		for _, a := range t.Attempts {
			w.Microdollars += a.Usage.GetMicrodollars()
			if a.EndedAt != nil && (w.EndedAt == nil || a.EndedAt.AsTime().After(w.EndedAt.AsTime())) {
				w.EndedAt = a.EndedAt
			}
		}
		checked := &changev1.Checked{}
		if t.Contract == publish.CheckChange.Name && Returned(t, checked) && checked.Result == changev1.Checked_RESULT_FAILED {
			w.FailedChecks++
		}
	}
	return nil
}

// proposed says what became of a proposal. A record can become public, so what the owner
// said to a no is left out.
func proposed(t *taskv1.Task, w *planningv1.Work) {
	decided := &proposalv1.Decided{}
	w.Text, w.State = short(input[proposalv1.ProposeRequest](t).Wish), planningv1.Work_STATE_DECLINED
	switch {
	case !task.Final(t.State):
		w.State = planningv1.Work_STATE_UNDECIDED
	case Returned(t, decided) && decided.Approved:
		w.State = planningv1.Work_STATE_APPROVED
	}
	if title := decided.Proposal.GetTitle(); title != "" {
		w.Ending = "It proposed: " + title
	}
}

// developed says what became of a request for a change.
func (r Recorder) developed(ctx context.Context, t *taskv1.Task, w *planningv1.Work, open []*planningv1.OpenPull) error {
	end := &changev1.Developed{}
	w.Text, w.State = short(input[changev1.DevelopChangeRequest](t).Request.Text), planningv1.Work_STATE_FAILED
	switch {
	case !task.Final(t.State):
		w.State = planningv1.Work_STATE_RUNNING
		return nil
	case !Returned(t, end):
		w.Ending = short(t.Outcome.GetFailure().GetExplanation())
		return nil
	}
	w.Rounds, w.PullRequest = end.Rounds, end.GetPullRequest().GetNumber()
	for _, f := range end.Reviewed.GetFindings() {
		switch f.Rank {
		case reviewv1.Rank_RANK_BLOCKING:
			w.Blocking++
		case reviewv1.Rank_RANK_SHOULD_FIX:
			w.ShouldFix++
		default:
			w.Minor++
		}
	}
	if w.PullRequest == 0 {
		w.Ending = "It did not pass the check.\n" + short(end.Checked.GetLog())
		return nil
	}
	if end.Landing.GetCommit() != "" {
		w.State = planningv1.Work_STATE_LANDED
		return nil
	}
	head := end.GetPullRequest().Head.GetRepository().GetCommit()
	common, err := r.Hub.MergeBase(ctx, "main", head)
	why := "It was left to a person because: " + strings.Join(end.Landing.GetReasons(), "; ")
	switch {
	case err != nil:
		return err
	case common == head:
		w.State, w.LandedByPerson, w.Ending = planningv1.Work_STATE_LANDED, true, short(why)
	case slices.ContainsFunc(open, func(p *planningv1.OpenPull) bool { return p.Number == w.PullRequest }):
		w.State, w.Ending = planningv1.Work_STATE_OPEN, short(why)
	default:
		w.Ending = "Its pull request was closed without landing."
	}
	return nil
}

// short cuts a text, at the end.
func short(text string) string {
	if len(text) <= maxShown {
		return text
	}
	return strings.ToValidUTF8(text[:maxShown], "") + " [...]"
}
