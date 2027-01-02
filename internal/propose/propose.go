// Package propose has Denden propose a feature that nobody has decided on yet. A
// model writes the proposal, and a person says yes or no.
package propose

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"google.golang.org/protobuf/proto"

	decisionv1 "github.com/davecarr1024/denden/gen/denden/decision/v1"
	proposalv1 "github.com/davecarr1024/denden/gen/denden/proposal/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/contract"
	"github.com/davecarr1024/denden/internal/decision"
	"github.com/davecarr1024/denden/internal/model"
	"github.com/davecarr1024/denden/internal/work"
	"github.com/davecarr1024/denden/internal/workspace"
)

const (
	version = "v1"

	// stepCap is the most that each step may count, in dollars. The proposal says it, so
	// a yes is to that and nothing newer.
	stepCap = 12

	// maxSteps bounds what one yes can start.
	maxSteps = 5
	// maxStages and maxSources are how many still fit on a phone.
	maxStages, maxSources = 7, 6
	// maxAsked is how often a person is asked about one request. Each time is a level of
	// its tree, which has 16.
	maxAsked = 12
	yes, no  = "yes", "no" // The keys of the options.
	// maxPart is the most bytes of a part that a person has to read.
	maxPart = 700
	// MaxText is the most bytes of what a step tells its writer.
	MaxText = 6000
	// maxProject is the most bytes of all documents of a project. A stored value is at
	// most 1 MiB as JSON.
	maxProject = 600 << 10
)

// The contracts of a proposal.
var (
	Propose = contract.Must[*proposalv1.ProposeRequest, *proposalv1.Decided]("denden.proposal.v1.ProposalService.Propose").
		Promising(func(_ *proposalv1.ProposeRequest, out *proposalv1.Decided) error { return neverAQuestion(out) })
	GatherProject = contract.Must[*proposalv1.GatherProjectRequest, *proposalv1.Project]("denden.proposal.v1.ProposalService.GatherProject")
	DraftProposal = contract.Must[*proposalv1.DraftProposalRequest, *proposalv1.Proposal]("denden.proposal.v1.ProposalService.DraftProposal").
			Promising(func(in *proposalv1.DraftProposalRequest, out *proposalv1.Proposal) error {
			for _, path := range out.Sources {
				if !slices.Contains(in.Project.GetFiles(), path) {
					return fmt.Errorf("the project has no file %q", path)
				}
			}
			return answers(in, out)
		})
	ChooseParts = contract.Must[*proposalv1.ChoosePartsRequest, *proposalv1.Parts]("denden.proposal.v1.ProposalService.ChooseParts").
			Promising(there)
	CutProject = contract.Must[*proposalv1.CutProjectRequest, *proposalv1.Project]("denden.proposal.v1.ProposalService.CutProject").
			Promising(fits)
	BriefProposal = contract.Must[*proposalv1.BriefProposalRequest, *decisionv1.Brief]("denden.proposal.v1.ProposalService.BriefProposal").
			Promising(func(in *proposalv1.BriefProposalRequest, out *decisionv1.Brief) error {
			// FollowUp knows only these.
			switch {
			case in.Proposal.GetQuestion() != "":
				if len(out.Options) != 1 || out.Options[0].Key != no {
					return fmt.Errorf("a question has the one option %q", no)
				}
			case len(out.Options) != 2 || out.Options[0].Key != yes || out.Options[1].Key != no:
				return fmt.Errorf("a proposal is answered with %q or %q", yes, no)
			}
			return decision.Complete(out)
		})
	FollowUp = contract.Must[*proposalv1.FollowUpRequest, *proposalv1.Decided]("denden.proposal.v1.ProposalService.FollowUp").
			Promising(func(_ *proposalv1.FollowUpRequest, out *proposalv1.Decided) error { return neverAQuestion(out) })
)

// neverAQuestion refuses a yes to a question, which proposes nothing.
func neverAQuestion(d *proposalv1.Decided) error {
	if d.Approved && d.Proposal.GetQuestion() != "" {
		return errors.New("a question is never approved")
	}
	return nil
}

// answers checks that a draft can answer what was asked for. Without a request
// there is nothing to misunderstand.
func answers(in *proposalv1.DraftProposalRequest, out *proposalv1.Proposal) error {
	if out.Question != "" && strings.TrimSpace(in.Wish) == "" {
		return errors.New("there is no request to ask a question about")
	}
	return Complete(out)
}

// Complete checks that a person can decide on a proposal, and that every step can be
// asked for. One with a question is just that.
func Complete(p *proposalv1.Proposal) error {
	switch {
	case p == nil:
		return errors.New("there is no proposal")
	case p.Question != "":
		if !proto.Equal(p, &proposalv1.Proposal{Question: p.Question}) {
			return errors.New("a question comes with nothing of a proposal")
		}
		if strings.TrimSpace(p.Question) == "" || len(p.Question) > maxPart {
			return fmt.Errorf("a question is empty or has more than %d bytes", maxPart)
		}
		return nil
	case len(p.Steps) == 0 || len(p.Steps) > maxSteps:
		return fmt.Errorf("a proposal has from 1 to %d steps, not %d", maxSteps, len(p.Steps))
	case len(p.Stages) > maxStages || len(p.Sources) > maxSources:
		return fmt.Errorf("a proposal has at most %d stages and %d sources", maxStages, maxSources)
	case p.StepCap <= 0 || p.StepCap > stepCap:
		return fmt.Errorf("a step may count more than nothing and at most %d dollars", stepCap)
	case p.Risk == decisionv1.Level_LEVEL_UNSPECIFIED:
		return errors.New("a proposal says how high its risk is")
	case len(p.Reply) > maxPart || len(p.ByHand) > maxPart:
		return fmt.Errorf("a part has more than %d bytes", maxPart)
	}
	parts, titles := []string{p.Gain, p.Reason, p.Drawback}, []string{p.Title}
	for _, stage := range p.Stages {
		titles = append(titles, stage.Label)
	}
	for i, step := range p.Steps {
		titles = append(titles, step.Title)
		if strings.TrimSpace(step.Text) == "" || len(step.Text) > MaxText {
			return fmt.Errorf("the text of step %d must have from 1 to %d bytes", i+1, MaxText)
		}
	}
	for _, title := range titles {
		if strings.ContainsAny(title, "\r\n") {
			return fmt.Errorf("the title %q is longer than a line", title)
		}
	}
	for _, part := range append(parts, titles...) {
		if strings.TrimSpace(part) == "" || len(part) > maxPart {
			return fmt.Errorf("a part is empty or has more than %d bytes", maxPart)
		}
	}
	return nil
}

func invalid(err error) error {
	return &work.Failure{Reason: taskv1.Reason_REASON_INVALID_INPUT, Explanation: err.Error()}
}

// StepKey names the request for a step, counted from 1, of what was proposed for a
// request. So whoever knows the one finds the other.
func StepKey(request string, step int) string { return fmt.Sprintf("%s-step-%d", request, step) }

// Repositories says where the projects are read from.
type Repositories struct {
	// Local is for tests only, as in workspace.Source.
	Local string
}

// Implementations returns a way to fulfil every contract of a proposal but the
// decision itself. The plan is the one that the model draws on, or "" if it bills money.
func Implementations(m model.Model, plan string, repositories Repositories) []work.Implementation {
	return []work.Implementation{
		work.Implement(Propose, "plan", version, propose),
		work.Implement(FollowUp, "plan", version, followUp),
		work.Implement(BriefProposal, "layout", version, brief),
		work.Implement(GatherProject, "git", version, repositories.gather),
		work.Implement(CutProject, "headings", version, cut),
		ChooseBy(m, plan),
		DraftBy(m, plan),
	}
}

// DraftBy registers just the model's offer to draft a proposal.
func DraftBy(m model.Model, plan string) work.Implementation {
	return work.Implement(DraftProposal, m.Name(), version,
		func(ctx context.Context, t *work.Task, in *proposalv1.DraftProposalRequest) (work.Result[*proposalv1.Proposal], error) {
			return draft(ctx, t, m, in)
		}).Costing(m.MaxMicrodollars()).OnQuota(plan).Registered()
}

// propose hands off, so that nothing has to stay alive while a person thinks.
func propose(ctx context.Context, t *work.Task, in *proposalv1.ProposeRequest) (work.Result[*proposalv1.Decided], error) {
	return discuss(ctx, t, work.NewPlan(ctx, t), &proposalv1.FollowUpRequest{Request: in})
}

// discuss has a proposal written, after what was said so far, and asks about it.
func discuss(ctx context.Context, t *work.Task, p *work.Plan, so *proposalv1.FollowUpRequest) (work.Result[*proposalv1.Decided], error) {
	project := work.Step(p, "gather", GatherProject, &proposalv1.GatherProjectRequest{Repository: so.Request.GetRepository(), Documents: documents})
	parts := work.Step(p, "choose", ChooseParts, &proposalv1.ChoosePartsRequest{Wish: so.Request.GetWish(), Earlier: so.Earlier},
		work.Bind("project", project))
	short := work.Step(p, "cut", CutProject, &proposalv1.CutProjectRequest{}, work.Bind("project", project), work.Bind("parts", parts))
	drafted := work.Step(p, "draft", DraftProposal, &proposalv1.DraftProposalRequest{Wish: so.Request.GetWish(), Earlier: so.Earlier, Page: so.Request.GetPage()},
		work.Bind("project", short))
	return askAbout(ctx, t, p, &proposalv1.FollowUpRequest{Request: so.Request, Earlier: so.Earlier, Asked: so.Asked + 1}, work.Bind("proposal", drafted))
}

// askAbout prepares a proposal for a person, asks, and hands off to what follows, which
// is about the same proposal. That is in the input, or else bound to it. A question
// about a request from the box may lapse.
func askAbout(ctx context.Context, t *work.Task, p *work.Plan, next *proposalv1.FollowUpRequest, bound ...work.Binding) (work.Result[*proposalv1.Decided], error) {
	brief := work.Step(p, "brief", BriefProposal, &proposalv1.BriefProposalRequest{
		Repository: next.Request.GetRepository(), Proposal: next.Proposal, Wish: next.Request.GetWish(),
	}, bound...)
	// An earlier attempt may have asked already, also one from before questions could
	// lapse. Asking again with another input would be refused, so that one stands.
	var response work.Handle[*decisionv1.Response]
	var asked bool
	if p.Err == nil {
		response, asked, p.Err = work.Submitted(ctx, t, "decide", decision.Decide)
	}
	if !asked {
		// Only the brief of a question has so few options that it can lapse.
		root, _, _ := strings.Cut(t.ID, "/")
		response = work.Step(p, "decide", decision.Decide, &decisionv1.DecideRequest{QuestionExpires: FromBox(root)}, work.Bind("brief", brief))
	}
	followed := work.Step(p, "follow-up", FollowUp, next, append(bound, work.Bind("response", response))...)
	return work.HandOff(followed, p.Err)
}

// tellMore is what a wish to be told more says to the model.
const tellMore = "Tell me more before I decide: explain it further, and say what you left out."

// unanswered begins the note of a proposal that was asked about too often.
const unanswered = "It was asked "

// Unanswered reports whether a proposal ended because nobody said yes or no to it, which
// is otherwise like a no.
func Unanswered(d *proposalv1.Decided) bool {
	return !d.GetApproved() && strings.HasPrefix(d.GetNote(), unanswered)
}

// followUp does what a response asks for.
func followUp(ctx context.Context, t *work.Task, in *proposalv1.FollowUpRequest) (work.Result[*proposalv1.Decided], error) {
	r, p := in.Response, work.NewPlan(ctx, t)
	if err := Complete(in.Proposal); err != nil || r == nil {
		return work.Result[*proposalv1.Decided]{}, invalid(errors.Join(errors.New("nobody was asked about a proposal"), err))
	}
	if r.Choice != "" {
		// Whatever comes back, a question starts nothing.
		approved := r.Choice == yes && in.Proposal.Question == ""
		return work.Return(&proposalv1.Decided{Approved: approved, Note: r.Text, Proposal: in.Proposal})
	}
	if in.Asked >= maxAsked {
		return work.Return(&proposalv1.Decided{Proposal: in.Proposal, Note: strings.TrimSpace(fmt.Sprintf(unanswered+"%d times without a yes or no.\n%s", in.Asked, r.Text))})
	}
	if r.Defer {
		earlier := in.Earlier
		if r.Text != "" {
			// For when it is written anew.
			earlier = append(earlier, &proposalv1.Turn{Proposal: in.Proposal, Said: r.Text})
		}
		// A new question comes after all that wait already.
		return askAbout(ctx, t, p, &proposalv1.FollowUpRequest{Request: in.Request, Earlier: earlier, Asked: in.Asked + 1, Proposal: in.Proposal})
	}
	said := r.Text
	if r.TellMore {
		said = strings.TrimSpace(tellMore + "\n" + said)
	}
	return discuss(ctx, t, p, &proposalv1.FollowUpRequest{
		Request: in.Request, Asked: in.Asked,
		Earlier: append(in.Earlier, &proposalv1.Turn{Proposal: in.Proposal, Said: said}),
	})
}

func draft(ctx context.Context, t *work.Task, m model.Model, in *proposalv1.DraftProposalRequest) (work.Result[*proposalv1.Proposal], error) {
	none := work.Result[*proposalv1.Proposal]{}
	a, err := model.Ask[answer](ctx, t, m, question(in), answerSchema)
	if err != nil {
		return none, err
	}
	drafted := a.proposal()
	// A question has no steps to set it for.
	if drafted.Question == "" {
		drafted.StepCap = stepCap
	}
	// A name that it made up would be a dead link.
	drafted.Sources = slices.DeleteFunc(drafted.Sources, func(path string) bool { return !slices.Contains(in.Project.GetFiles(), path) })
	// Caught here, so that the failure says which model it was.
	if err := answers(in, drafted); err != nil {
		return none, fmt.Errorf("%s: %w", m.Name(), err)
	}
	return work.Return(drafted)
}

// documents say what a project is for, what is decided, and what Denden may land.
var documents = []string{
	"README.md", "AGENTS.md", ".denden/project.json",
	"docs/decisions.md", "docs/philosophy.md", "docs/roadmap.md", "docs/v2.md", "docs/ideas.md", "docs/design.md", "docs/developing.md", "docs/watching.md",
}

func (r Repositories) gather(ctx context.Context, _ *work.Task, in *proposalv1.GatherProjectRequest) (work.Result[*proposalv1.Project], error) {
	project, err := r.read(ctx, in)
	var refusal *workspace.Refusal
	switch {
	case errors.As(err, &refusal):
		return work.Result[*proposalv1.Project]{}, &work.Failure{
			Reason: taskv1.Reason_REASON_NOT_POSSIBLE, Explanation: "the project cannot be read: " + refusal.Error(),
		}
	case err != nil:
		return work.Result[*proposalv1.Project]{}, err
	}
	return work.Return(project)
}

func (r Repositories) read(ctx context.Context, in *proposalv1.GatherProjectRequest) (project *proposalv1.Project, err error) {
	commit := in.Repository.GetCommit()
	w, err := workspace.Open(ctx, workspace.Source{Repository: in.Repository.GetName(), Base: commit, Head: commit, LocalRepositories: r.Local})
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, w.Close()) }()
	project = &proposalv1.Project{Repository: in.Repository}
	project.Files, err = w.Files(ctx, commit)
	left := maxProject
	for _, path := range in.Documents {
		text, ok, readErr := w.File(ctx, commit, path, left)
		err = errors.Join(err, readErr)
		if ok {
			left -= len(text)
			project.Documents = append(project.Documents, &proposalv1.Document{Path: path, Text: text})
		}
	}
	return project, err
}
