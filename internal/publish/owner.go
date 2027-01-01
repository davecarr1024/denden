package publish

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"

	"google.golang.org/protobuf/proto"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	decisionv1 "github.com/davecarr1024/denden/gen/denden/decision/v1"
	"github.com/davecarr1024/denden/internal/approval"
	"github.com/davecarr1024/denden/internal/decision"
	"github.com/davecarr1024/denden/internal/judge"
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

// hasTo joins who has to approve a change and why, in the reasons of an assessment.
const hasTo = " has to approve it: "

// ForModel returns why a model has to approve a change, if that is what a reason of an
// assessment says.
func ForModel(reason string) (why string, ok bool) {
	for _, step := range []approval.Step{approval.Model, approval.StrongerModel} {
		if why, ok = strings.CutPrefix(reason, who(step)+hasTo); ok {
			return why, true
		}
	}
	return "", false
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
	asking, err := p.question(ctx, t, in, p.stuck)
	if err == nil && asking.explain != nil && in.Approved != "" {
		var refusal string
		land := &changev1.LandChangeRequest{Patch: in.Patch, Approved: in.Approved}
		if refusal, err = p.disapproved(ctx, t, asking.owner, asking.permits, land); err == nil && refusal == "" {
			return work.Return(&changev1.Asked{})
		}
	}
	if err != nil {
		return work.Result[*changev1.Asked]{}, err
	}
	if in.Explained == "" {
		return work.Return(&changev1.Asked{Unexplained: asking.explain})
	}
	return work.Return(&changev1.Asked{Question: asking.question})
}

// asking is what there is to ask the owner about a change, or nothing.
type asking struct {
	owner   *decisionv1.Owner
	permits *decisionv1.Section
	// explain is what a model has to explain first.
	explain *changev1.ExplainChangeRequest
	// question is there once that was explained.
	question *decisionv1.ApproveRequest
}

// question makes the question of a change that needs a person's yes, if the project lists its
// files for that. Nothing is asked about what could not land after a yes. Apart from what
// stuck finds, which changes with time, it is made from records alone, so whoever lands the
// change can make it again.
func (p Publisher) question(ctx context.Context, t *work.Task, in *changev1.AskOwnerRequest, stuck func(context.Context, *work.Task, commit) ([]string, error)) (ask asking, err error) {
	made, err := p.make(ctx, in.GetPatch())
	if err != nil {
		return ask, err
	}
	defer func() { err = errors.Join(err, made.files.Close()) }()
	standards, needs, reasons, standardsErr := p.standards(ctx, made, in.Patch)
	land := &changev1.LandChangeRequest{Patch: in.Patch, Review: in.Review, SecondOpinion: in.SecondOpinion}
	if standardsErr != nil || len(reasons) > 0 || !signable(standards, made) {
		return ask, standardsErr
	}
	undeveloped, developedErr := p.undeveloped(ctx, t, made, land)
	unreviewed, reviewedErr := p.unreviewed(ctx, t, made, land)
	first, second, opinionsErr := p.opinions(ctx, t, made, land)
	judged, judgedErr := p.judgment(ctx, t, in.Patch, needs, first, second)
	if err := errors.Join(developedErr, reviewedErr, opinionsErr, judgedErr); err != nil {
		return ask, err
	}
	// What a model may approve comes to the owner only if one found a reason for that.
	forPerson := slices.ContainsFunc(needs, func(need approval.Need) bool { return need.Step >= approval.Person })
	if !forPerson && (judged == nil || judged.said.Answer == changev1.Judgment_ANSWER_YES) {
		return ask, nil
	}
	missing := slices.Concat(undeveloped, unreviewed)
	if len(missing) == 0 && stuck != nil {
		missing, err = stuck(ctx, t, made)
	}
	if err != nil || len(missing) > 0 {
		return ask, err
	}
	ask = asking{owner: ownerOf(standards), permits: permits(needs), explain: &changev1.ExplainChangeRequest{
		Patch: in.Patch, Findings: append(slices.Clone(first.findings), second.findings...),
	}}
	for _, need := range ask.permits.Details {
		ask.explain.Reasons = append(ask.explain.Reasons, need.Title)
	}
	if in.Explained == "" {
		return ask, nil
	}
	said, by, err := p.explanation(ctx, t, in.Explained, ask.explain)
	if err != nil || said == nil {
		return ask, err
	}
	brief := p.briefOf(in, made, said, by, first, second)
	brief.Sections = append(brief.Sections, ask.permits)
	if judged != nil {
		why := &decisionv1.Section{Heading: "Why you are asked", Text: provider(judged.task) + " read it for this: " + judged.said.Reason}
		brief.Sections = slices.Insert(brief.Sections, 0, why)
	}
	ask.question = &decisionv1.ApproveRequest{
		Brief:      brief,
		Subject:    Subject(task.Root(t.ID), in.Patch),
		Owner:      ask.owner,
		Repository: strings.ToLower(p.Hub.Repository),
		Head:       made.id,
	}
	return ask, nil
}

// explanation looks up what a model said about exactly this change in this work, and whose
// model that was, or nothing.
func (p Publisher) explanation(ctx context.Context, t *work.Task, id string, asked *changev1.ExplainChangeRequest) (*changev1.Consequences, string, error) {
	look, said := lookup{ctx: ctx, tasks: p.Tasks}, &changev1.Consequences{}
	explained := look.succeeded(id, judge.ExplainChange.Name, asked)
	if !strings.HasPrefix(id, task.Root(t.ID)+"/") || !judge.ExplainChange.Takes(explained.GetContractVersion()) || !succeeded(explained, said) {
		return nil, "", look.err
	}
	return said, provider(explained), nil
}

// signable reports whether the project lets a signed yes cover every file of a change.
func signable(standards approval.Standards, made commit) bool {
	return len(standards.Owner.Keys) > 0 && len(uncovered(standards, made)) == 0
}

// uncovered names the files of a change that no signed yes may cover.
func uncovered(standards approval.Standards, made commit) (reasons []string) {
	for _, c := range made.changes {
		if !standards.Signable(c.Path) {
			reasons = append(reasons, "no signed yes may cover "+c.Path)
		}
	}
	return reasons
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

// briefOf tells the owner what a change means, in the words of a model that read it for them,
// and what speaks for and against it. The code is behind a link.
func (p Publisher) briefOf(in *changev1.AskOwnerRequest, made commit, said *changev1.Consequences, by string, first, second opinion) *decisionv1.Brief {
	brief := &decisionv1.Brief{
		Title:   title(in.Patch),
		Summary: said.Changes,
		Options: []*decisionv1.Option{{Key: decision.Yes, Label: "Yes, let it go live"}, {Key: decision.No, Label: "No"}},
	}
	section := func(heading, text string, details ...*decisionv1.Detail) {
		brief.Sections = append(brief.Sections, &decisionv1.Section{Heading: heading, Text: text, Details: details})
	}
	link := func(label, address string) {
		brief.Links = append(brief.Links, &decisionv1.Link{Label: label, Target: &decisionv1.Link_Url{Url: "https://github.com/" + p.Hub.Repository + address}})
	}
	if said.Critical != "" {
		brief.Facts = append(brief.Facts, &decisionv1.Fact{Label: "Critical", Value: "Look at the code first", Level: decisionv1.Level_LEVEL_HIGH})
		section("Why this one is critical", said.Critical)
		for _, l := range said.LookAt {
			link(fmt.Sprintf("Look at %s, lines %d to %d", l.File, l.First, l.Last),
				fmt.Sprintf("/blob/%s/%s#L%d-L%d", made.id, (&url.URL{Path: l.File}).EscapedPath(), l.First, l.Last))
		}
	}
	section("What could go wrong", said.CouldGoWrong)
	section("How to go back", said.WayBack)
	if len(said.Unsaid) > 0 {
		section("What its writer did not say", "- "+strings.Join(said.Unsaid, "\n- "))
	}
	var found []*decisionv1.Detail
	for _, f := range slices.Concat(first.findings, second.findings) {
		found = append(found, &decisionv1.Detail{Title: strings.ReplaceAll(strings.ToLower(strings.TrimPrefix(f.Rank.String(), "RANK_")), "_", " ") + ": " + f.File, Text: f.Problem})
	}
	section("What the review found", "Nothing that blocks it.", found...)
	section("Where it comes from", "Denden wrote it for a request.",
		&decisionv1.Detail{Title: "What was asked for", Text: shown(in.Patch.Request.GetText())},
		&decisionv1.Detail{Title: "What its writer says", Text: shown(in.Patch.Explanation)})
	reviewers := []string{first.provider}
	if counted(first, second) > 1 {
		reviewers = append(reviewers, second.provider)
	}
	brief.Facts = append(brief.Facts,
		&decisionv1.Fact{Label: "Tests", Value: "Passed"},
		&decisionv1.Fact{Label: "Reviewed by", Value: strings.Join(reviewers, " and ")},
		&decisionv1.Fact{Label: "Explained by", Value: by},
		&decisionv1.Fact{Label: "Small things found", Value: fmt.Sprint(len(found))},
	)
	link("The change on GitHub", fmt.Sprintf("/compare/%s...%s", made.source.Base, made.id))
	return brief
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

// shown keeps a text to what a page can hold.
func shown(text string) string {
	if len(text) > maxShown {
		return strings.ToValidUTF8(text[:maxShown], "") + "\n\nIt goes on. All of it is in the records of the request, which are linked below."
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
	case !asked || !decision.Approve.Takes(asking.ContractVersion) || !strings.HasPrefix(in.Approved, root+"/") || !succeeded(asking, answer):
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
		if one.Contract != AskOwner.Name || !AskOwner.Takes(one.ContractVersion) || one.CompleteInput.UnmarshalTo(in) != nil || in.Head != question.Head {
			continue
		}
		again, failed := p.question(ctx, t, in, nil)
		if failed == nil && proto.Equal(again.question, question) {
			return true, nil
		}
		err = errors.Join(err, failed)
	}
	return false, err
}
