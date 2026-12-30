package publish

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"slices"
	"strings"

	"google.golang.org/protobuf/proto"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	decisionv1 "github.com/davecarr1024/denden/gen/denden/decision/v1"
	"github.com/davecarr1024/denden/internal/approval"
	"github.com/davecarr1024/denden/internal/decision"
	"github.com/davecarr1024/denden/internal/task"
	"github.com/davecarr1024/denden/internal/work"
)

// maxShown is the most bytes of a text that the owner's page shows. The rest is behind a
// link.
const maxShown = 20 << 10

// who names a step in a sentence.
func who(step approval.Step) string {
	if step == approval.Owner {
		return "the owner"
	}
	return "a " + step.String()
}

// Subject names what a yes to a patch permits in the work of one root task, whatever commit
// the patch is on.
func Subject(root string, patch *changev1.Patch) *decisionv1.Subject {
	request := patch.GetRequest()
	all := sha256.New()
	for _, part := range append([]string{request.GetText(), patch.GetTitle(), patch.GetExplanation(), placeless(patch.GetDiff())}, request.GetMayChange()...) {
		_, _ = fmt.Fprintf(all, "%d:%s", len(part), part) // A hash takes everything.
	}
	return &decisionv1.Subject{Action: "land a change in " + request.GetRepository().GetName(), Digest: all.Sum(nil), Request: root}
}

// placeless keeps one yes valid while main moves, for as long as the change stays the same.
// It leaves out of a difference what another base changes without changing what it
// does: the names of the files' contents, and at which line each part begins. The lines
// around each part stay, so a part that lands elsewhere is another change.
func placeless(diff string) string {
	var kept strings.Builder
	inside := false
	for line := range strings.Lines(diff) {
		switch {
		case strings.HasPrefix(line, "diff "):
			inside = false
		case strings.HasPrefix(line, "@@ "):
			inside, line = true, "@@\n"
		}
		if inside || !strings.HasPrefix(line, "index ") {
			kept.WriteString(line)
		}
	}
	return kept.String()
}

func aboutThatChange(in *changev1.AskOwnerRequest, out *changev1.Asked) error {
	q := out.Question
	if q == nil {
		return nil
	}
	if !proto.Equal(q.Subject, Subject(q.Subject.GetRequest(), in.Patch)) {
		return errors.New("the question is about another change")
	}
	if q.Repository != strings.ToLower(in.GetPatch().GetRequest().GetRepository().GetName()) || q.Head != in.Head || !commitID.MatchString(q.Head) {
		return errors.New("the question must name the repository and full commit ID of the reviewed head")
	}
	return nil
}

func (p Publisher) askOwner(ctx context.Context, t *work.Task, in *changev1.AskOwnerRequest) (work.Result[*changev1.Asked], error) {
	question, err := p.question(ctx, t, in, p.stuck)
	if question != nil && in.Approved != "" {
		var refusal string
		land := &changev1.LandChangeRequest{Patch: in.Patch, Approved: in.Approved}
		if refusal, err = p.disapproved(ctx, t, question.Owner, permitsIn(question), land); refusal == "" {
			question = nil
		}
	}
	if err != nil {
		return work.Result[*changev1.Asked]{}, err
	}
	return work.Return(&changev1.Asked{Question: question})
}

// question makes the question of a change that only the owner may approve, or nil. Nothing
// is asked about what could not land after a yes. Apart from what stuck finds, which changes
// with time, it is made from records alone, so whoever lands the change can make it again.
func (p Publisher) question(ctx context.Context, t *work.Task, in *changev1.AskOwnerRequest, stuck func(context.Context, *work.Task, commit) ([]string, error)) (question *decisionv1.ApproveRequest, err error) {
	made, err := p.make(ctx, in.GetPatch())
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, made.files.Close()) }()
	standards, needs, reasons, standardsErr := p.standards(ctx, made, in.Patch)
	land := &changev1.LandChangeRequest{Patch: in.Patch, Review: in.Review, SecondOpinion: in.SecondOpinion}
	forOwner := slices.ContainsFunc(needs, func(need approval.Need) bool { return need.Step == approval.Owner })
	if standardsErr != nil || len(reasons) > 0 || !forOwner || len(standards.Owner.Keys) == 0 {
		return nil, standardsErr
	}
	undeveloped, developedErr := p.undeveloped(ctx, t, made, land)
	unreviewed, reviewedErr := p.unreviewed(ctx, t, made, land)
	first, second, opinionsErr := p.opinions(ctx, t, made, land)
	if err := errors.Join(developedErr, reviewedErr, opinionsErr); err != nil {
		return nil, err
	}
	missing := slices.Concat(undeveloped, unreviewed)
	if len(missing) == 0 && stuck != nil {
		missing, err = stuck(ctx, t, made)
	}
	if err != nil || len(missing) > 0 {
		return nil, err
	}
	brief := briefOf(in, len(made.changes), needs, first, second)
	brief.Links = append(brief.Links, &decisionv1.Link{Label: "The change on GitHub", Target: &decisionv1.Link_Url{
		Url: fmt.Sprintf("https://github.com/%s/compare/%s...%s", p.Hub.Repository, made.source.Base, made.id),
	}})
	return &decisionv1.ApproveRequest{
		Brief:      brief,
		Subject:    Subject(task.Root(t.ID), in.Patch),
		Owner:      ownerOf(standards),
		Repository: strings.ToLower(p.Hub.Repository),
		Head:       made.id,
	}, nil
}

// stuck finds what keeps a commit from landing just now, whatever the owner says.
func (p Publisher) stuck(ctx context.Context, t *work.Task, made commit) ([]string, error) {
	reasons, checkErr := p.unchecked(ctx, t, made, nil)
	main, _, err := p.Hub.Branch(ctx, mainBranch)
	if main != made.source.Base { // It was brought up to main just before, if that was possible.
		reasons = append(reasons, "main is no longer at the base of the change")
	}
	return reasons, errors.Join(checkErr, err)
}

// briefOf tells the owner at a glance what a change does and what speaks for and against it,
// with the rest to open.
func briefOf(in *changev1.AskOwnerRequest, files int, needs []approval.Need, first, second opinion) *decisionv1.Brief {
	found := &decisionv1.Section{Heading: "What the reviewers found", Text: "Nothing that blocks it."}
	for _, f := range append(first.findings, second.findings...) {
		found.Details = append(found.Details, &decisionv1.Detail{Title: strings.ToLower(strings.TrimPrefix(f.Rank.String(), "RANK_")) + ": " + f.File, Text: f.Problem})
	}
	added, removed := linesIn(in.Patch.Diff)
	yes := "Yes, let it go live"
	if max(len(in.Patch.Request.GetText()), len(in.Patch.Explanation), len(in.Patch.Diff)) > maxShown {
		yes = "Yes, also to what is not on this page"
	}
	return &decisionv1.Brief{
		Title:   title(in.Patch),
		Summary: "Denden wrote this change. It passed every test and both reviews, and goes live only if you say yes.",
		Facts: []*decisionv1.Fact{
			{Label: "Files", Value: fmt.Sprint(files)},
			{Label: "Lines", Value: fmt.Sprintf("%d added, %d removed", added, removed)},
			{Label: "Reviewed by", Value: first.provider + " and " + second.provider},
			{Label: "Open findings", Value: fmt.Sprint(len(found.Details))},
		},
		Stages: []*decisionv1.Stage{{Label: "Written"}, {Label: "Tested"}, {Label: "Reviewed twice"}, {Label: "You decide"}, {Label: "Live"}},
		Sections: []*decisionv1.Section{
			{Heading: "What was asked for", Text: shown(in.Patch.Request.GetText(), withRequest)},
			{Heading: "What it does", Text: shown(in.Patch.Explanation, withRequest)},
			permits(needs), found,
			{Heading: "The change itself", Text: shown(in.Patch.Diff, "on GitHub")},
		},
		Links: []*decisionv1.Link{
			{Label: "The first review", Target: &decisionv1.Link_Task{Task: in.Review}},
			{Label: "The second review", Target: &decisionv1.Link_Task{Task: in.SecondOpinion}},
		},
		Options: []*decisionv1.Option{{Key: decision.Yes, Label: yes}, {Key: decision.No, Label: "No"}},
	}
}

func ownerOf(standards approval.Standards) *decisionv1.Owner {
	return &decisionv1.Owner{Origin: standards.Owner.Origin, Keys: standards.Owner.Keys}
}

const permitted = "What your yes permits"

// permits lists what a rule may not approve.
func permits(needs []approval.Need) *decisionv1.Section {
	all := &decisionv1.Section{Heading: permitted, Text: "It also covers what someone else could approve."}
	for _, need := range needs {
		if need.Step > approval.Rule {
			all.Details = append(all.Details, &decisionv1.Detail{Title: need.Why, Text: "This is left to " + who(need.Step) + "."})
		}
	}
	return all
}

func permitsIn(question *decisionv1.ApproveRequest) *decisionv1.Section {
	for _, section := range question.GetBrief().GetSections() {
		if section.Heading == permitted {
			return section
		}
	}
	return nil
}

// withRequest is where the page links to what is recorded of the request.
const withRequest = "in the records of the request, which are linked below"

func shown(text, rest string) string {
	if len(text) > maxShown {
		return strings.ToValidUTF8(text[:maxShown], "") + "\n\nIt goes on. All of it is " + rest + "."
	}
	return text
}

// disapproved says why an answer of the owner does not approve a change, or nothing if it
// does. The owner and what a yes permits are as the project's standards say now, and never
// as the question said.
func (p Publisher) disapproved(ctx context.Context, t *work.Task, owner *decisionv1.Owner, permits *decisionv1.Section, in *changev1.LandChangeRequest) (string, error) {
	const none = "no answer of the owner about this change is recorded for the work that asks"
	root := task.Root(t.ID)
	look := lookup{ctx: ctx, tasks: p.Tasks}
	asking := look.task(in.Approved, decision.Approve.Name)
	question, answer := &decisionv1.ApproveRequest{}, &decisionv1.Approval{}
	asked := asking.GetCompleteInput().UnmarshalTo(question) == nil
	switch {
	case look.err != nil:
		return "", look.err
	case !asked || asking.ContractVersion != decision.Approve.Version || !strings.HasPrefix(in.Approved, root+"/") || !succeeded(asking, answer):
		return none, nil
	case answer.Response.GetChoice() != decision.Yes:
		return strings.TrimSpace("the owner did not say yes. " + quiet(strings.Join(strings.Fields(answer.Response.GetText()), " "))), nil
	case !proto.Equal(question.Subject, Subject(root, in.Patch)):
		return "the change is no longer the one that the owner approved", nil
	case !proto.Equal(question.Owner, owner):
		return "the owner's passkeys have changed since", nil
	case !proto.Equal(permitsIn(question), permits):
		return "the change needs something else than when the owner approved it", nil
	}
	if shown, err := p.wasAsked(ctx, t, question); err != nil || !shown {
		return "the owner was shown something else than this change", err
	}
	// The server has checked this too, but whoever moves main does not rely on it.
	_, unsigned := decision.Approve.CheckTaskOutput(in.Approved, asking.CompleteInput, asking.Outcome.GetValue())
	if unsigned != nil {
		return "the owner's signature does not count: " + unsigned.Error(), nil //nolint:nilerr // It is a reason not to land, and no failure to look.
	}
	return "", nil
}

// wasAsked reports whether the publisher itself would ask this question in this work. A
// signature proves what the owner saw, and only this proves that it was true.
func (p Publisher) wasAsked(ctx context.Context, t *work.Task, question *decisionv1.ApproveRequest) (bool, error) {
	tasks, err := p.tree(ctx, t)
	for _, one := range tasks {
		in := &changev1.AskOwnerRequest{}
		if one.Contract != AskOwner.Name || one.ContractVersion != AskOwner.Version || one.CompleteInput.UnmarshalTo(in) != nil || in.Head != question.Head {
			continue
		}
		again, failed := p.question(ctx, t, in, nil)
		if failed == nil && proto.Equal(again, question) {
			return true, nil
		}
		err = errors.Join(err, failed)
	}
	return false, err
}
