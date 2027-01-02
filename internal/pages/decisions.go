package pages

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"connectrpc.com/connect"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	decisionv1 "github.com/davecarr1024/denden/gen/denden/decision/v1"
	proposalv1 "github.com/davecarr1024/denden/gen/denden/proposal/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/authority"
	"github.com/davecarr1024/denden/internal/build"
	"github.com/davecarr1024/denden/internal/decision"
	"github.com/davecarr1024/denden/internal/develop"
	"github.com/davecarr1024/denden/internal/propose"
	"github.com/davecarr1024/denden/internal/task"
)

// question is a decision that a person is asked for, as its brief says.
type question struct {
	Task    *taskv1.Task
	Request string
	Brief   *decisionv1.Brief
	// Statement is what a yes signs, if only the owner may say it.
	Statement string
	// Said is what the person answered, or nothing yet.
	Said string
	// Proposal says that the page warns about a note as for a proposal, because one asks
	// this, or because who asks could not be read.
	Proposal bool
}

// proposal is what came of a request for one.
type proposal struct {
	Request string
	*proposalv1.Decided
	Steps []step
}

// step is a change that a proposal needs.
type step struct {
	Title string
	// Task is the request for it, once there is one.
	Task string
	Sign sign
}

// undecided is a request for a proposal that has come to no decision.
type undecided struct {
	ID string
	// Start is how its wish begins, or "" if it has none.
	Start string
	// Sign says how it ended, if it did.
	Sign sign
	// Again is the key under which it can be sent again, or "" if it is not offered.
	Again string
	// Warning is what to say beside the button that sends it again.
	Warning string
}

// wishStart is how many characters of what a request asked for a page shows.
const wishStart = 80

// startOf is how the text of a request for a proposal or a change begins, or ""
// for any other task.
func startOf(t *taskv1.Task) string {
	text := textOf(t)
	if start := []rune(text); len(start) > wishStart {
		return string(start[:wishStart]) + "…"
	}
	return text
}

// textOf is the text of a request for a proposal or a change, or "" for any
// other task.
func textOf(t *taskv1.Task) string {
	proposed, change := &proposalv1.ProposeRequest{}, &changev1.DevelopChangeRequest{}
	input := cmp.Or(t.GetCompleteInput(), t.GetInput())
	switch {
	case input.UnmarshalTo(proposed) == nil:
		return proposed.Wish
	case input.UnmarshalTo(change) == nil:
		return change.Request.GetText()
	}
	return ""
}

type forYou struct {
	Open []question
	// Others are questions of other kinds, which are answered at a terminal.
	Others []*taskv1.Task
	// Held are the requests that have been held for long.
	Held    []heldRequest
	Pending []undecided
	// Unprepared are the requests from the box that failed or were cancelled.
	Unprepared []undecided
	Decided    []proposal
	// Sent is the request that was just taken from the box, or "".
	Sent string
	// Outside is what waits outside Den. It counts as no decision.
	Outside titledReading
	// Wrong is what is wrong.
	Wrong troubles
}

// forYou shows what waits for a person, what Denden prepares for one, and what became
// of what was decided.
func (p pages) forYou(ctx context.Context, r *http.Request) (page, error) {
	// One decision that the address names is shown whole, as on its own page.
	if r.URL.Query().Has("id") {
		return p.decision(ctx, r)
	}
	// In this order, so that a question answered in between is not shown as open and decided.
	roots, err := p.list(ctx, &taskv1.ListRequest{Roots: true, LastChangedFirst: true, Limit: tableRows})
	if err != nil {
		return page{}, err
	}
	waiting, err := p.list(ctx, &taskv1.ListRequest{WaitingForPerson: true})
	if err != nil {
		return page{}, err
	}
	var content forYou
	asked := map[string]bool{}
	for _, t := range waiting.Tasks {
		asked[task.Root(t.Id)] = true
		if q, ok := questionOf(t); ok {
			content.Open = append(content.Open, q)
		} else {
			content.Others = append(content.Others, t)
		}
	}
	started := map[string]*taskv1.Task{}
	for _, t := range roots.Tasks {
		started[t.Id] = t
	}
	// The address can name anything, so only a proposal that is there is said to be taken.
	if sent := started[r.URL.Query().Get("sent")]; sent.GetContract() == propose.Propose.Name {
		content.Sent = sent.Id
	}
	// Only somebody who may act can send a request, to a server that knows its commit.
	sends := build.Commit() != build.Unknown && !authority.Reader(ctx)
	for _, t := range roots.Tasks {
		end := &proposalv1.Decided{}
		switch {
		case t.Contract != propose.Propose.Name:
		case !task.Final(t.State) && !asked[t.Id]:
			content.Pending = append(content.Pending, undecided{ID: t.Id, Start: startOf(t)})
		case t.Outcome.GetValue().UnmarshalTo(end) == nil:
			made := proposal{Request: t.Id, Decided: end}
			for i, s := range end.Proposal.GetSteps() {
				one := step{Title: s.Title}
				if change := started[propose.StepKey(t.Id, i+1)]; change.GetContract() == develop.DevelopChange.Name {
					one.Task, one.Sign = change.Id, signOf(task.NewTree(change), change, roots.ReadAt.AsTime())
				}
				made.Steps = append(made.Steps, one)
			}
			content.Decided = append(content.Decided, made)
		case (t.State == taskv1.State_STATE_FAILED || t.State == taskv1.State_STATE_CANCELLED) && propose.FromBox(t.Id):
			one := undecided{ID: t.Id, Start: startOf(t), Sign: signOf(task.NewTree(t), t, roots.ReadAt.AsTime())}
			// One whose question lapsed stays only while it can be sent again, and was not.
			if question := p.lapsed(ctx, t); question != nil {
				asked, _ := propose.Resendable(t, question) // One that cannot be decoded is not offered.
				one.Again, one.Warning = propose.AgainKey(t.Id), propose.BoxWarning
				// Something else under that name stays offered, and sending says so.
				made := started[one.Again]
				if !sends || asked == nil || made.GetOrigin().GetKind() == "box" && textOf(made) == asked.Wish {
					continue
				}
			}
			content.Unprepared = append(content.Unprepared, one)
		}
	}
	title := "For you"
	if content.Held, err = longHolds(ctx, p.Tasks, p.Holdings); err != nil {
		return page{}, err
	}
	if n := len(waiting.Tasks) + len(content.Held); n > 0 {
		title = fmt.Sprintf("(%d) %s", n, title)
	}
	content.Outside = p.outside(ctx)
	// The rest of the page is shown also if this cannot be read, or not soon.
	limited, cancel := context.WithTimeout(ctx, needLimit)
	defer cancel()
	if content.Wrong, err = p.noticed(limited); err != nil {
		p.log.WarnContext(ctx, "for you: what is wrong could not be read", "error", err)
		content.Wrong = troubles{Unread: true}
	}
	return page{Title: title, ReadAt: roots.ReadAt, Name: "for-you", Content: content}, nil
}

// lapsed returns the question whose lapse ended a request, or nil. A task that cannot
// be read does not count, so that its request stays listed.
func (p pages) lapsed(ctx context.Context, root *taskv1.Task) *taskv1.Task {
	cause := root.Outcome.GetFailure().GetCause()
	if root.State != taskv1.State_STATE_CANCELLED || cause == "" {
		return nil
	}
	got, err := p.Tasks.Get(ctx, connect.NewRequest(&taskv1.GetRequest{Id: cause}))
	if err != nil || !propose.LapsedQuestion(got.Msg.Task) {
		return nil
	}
	return got.Msg.Task
}

// questionOf reports whether a task asks for a decision, and which.
func questionOf(t *taskv1.Task) (question, bool) {
	q := question{Task: t, Request: task.Root(t.Id)}
	asked, ofOwner := &decisionv1.DecideRequest{}, &decisionv1.ApproveRequest{}
	response, approval := &decisionv1.Response{}, &decisionv1.Approval{}
	switch {
	case t.CompleteInput.UnmarshalTo(asked) == nil:
		q.Brief = asked.Brief
	case t.CompleteInput.UnmarshalTo(ofOwner) == nil:
		q.Brief, q.Statement = ofOwner.Brief, decision.Statement(t.Id, ofOwner)
	default:
		return question{}, false
	}
	if q.Brief == nil {
		return question{}, false
	}
	if t.Outcome.GetValue().UnmarshalTo(approval) == nil {
		response = approval.Response
	} else if t.Outcome.GetValue().UnmarshalTo(response) != nil {
		return q, true
	}
	q.Said = saidIn(q.Brief, response)
	return q, true
}

// saidIn puts a response into words.
func saidIn(brief *decisionv1.Brief, r *decisionv1.Response) string {
	var said []string
	for _, option := range brief.GetOptions() {
		if option.Key == r.Choice {
			said = append(said, option.Label)
		}
	}
	if r.Defer {
		said = append(said, "Not now")
	}
	if r.TellMore {
		said = append(said, "Tell me more")
	}
	if r.Text != "" {
		said = append(said, r.Text)
	}
	return strings.Join(said, ". ")
}

// decision shows one question, and the form that answers it, which internal/decision
// takes. All that it says about the matter is in the brief, and it reads who asked only
// to say who can read a note. Nothing on it changes by itself, because a page that is
// replaced loses what was typed.
func (p pages) decision(ctx context.Context, r *http.Request) (page, error) {
	found, err := p.Tasks.Get(ctx, connect.NewRequest(&taskv1.GetRequest{Id: r.URL.Query().Get("id")}))
	if err != nil {
		return page{}, err
	}
	q, ok := questionOf(found.Msg.Task)
	if !ok {
		return page{}, connect.NewError(connect.CodeNotFound, errors.New("the task asks for no decision"))
	}
	// A proposal asks through a task that it submits, at first and in what follows. Only
	// a form that can take a note needs to know it, so an answer shows without that read.
	open := q.Task.Human && q.Task.Outcome == nil
	if owner := task.Owner(q.Task.Id); owner != "" && open && q.Statement == "" {
		asker, err := p.Tasks.Get(ctx, connect.NewRequest(&taskv1.GetRequest{Id: owner}))
		if err != nil {
			// The question stays answerable, and a note may become public, so warn.
			p.log.ErrorContext(ctx, "an asking task could not be read", "code", connect.CodeOf(err))
			q.Proposal = true
		} else {
			contract := asker.Msg.Task.GetContract()
			q.Proposal = contract == propose.Propose.Name || contract == propose.FollowUp.Name
		}
	}
	return page{Title: q.Brief.GetTitle(), Name: "decision", Content: q}, nil
}

// passkey is where the owner makes a passkey. Its public key goes into the project's
// standards by hand, so that whoever reaches this page gains nothing by it.
func (p pages) passkey(context.Context, *http.Request) (page, error) {
	return page{Title: "Your passkey", Name: "passkey"}, nil
}

func decisionLink(id string) string { return "/decision?id=" + url.QueryEscape(id) }

// gauge says how a level is drawn.
func gauge(level decisionv1.Level) string {
	return strings.ToLower(strings.TrimPrefix(level.String(), "LEVEL_"))
}

// target returns where a link of a brief leads.
func target(l *decisionv1.Link) string {
	switch at := l.Target.(type) {
	case *decisionv1.Link_Task:
		return link(at.Task)
	case *decisionv1.Link_Item:
		return itemLink(at.Item)
	}
	return l.GetUrl()
}
