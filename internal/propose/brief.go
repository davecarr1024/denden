package propose

import (
	"context"
	"fmt"
	"net/url"

	decisionv1 "github.com/davecarr1024/denden/gen/denden/decision/v1"
	proposalv1 "github.com/davecarr1024/denden/gen/denden/proposal/v1"
	"github.com/davecarr1024/denden/internal/work"
)

// brief lays a proposal out for a person: what to know at a glance first, and the rest
// to be opened.
func brief(_ context.Context, _ *work.Task, in *proposalv1.BriefProposalRequest) (work.Result[*decisionv1.Brief], error) {
	p := in.Proposal
	if err := Complete(p); err != nil {
		return work.Result[*decisionv1.Brief]{}, invalid(err)
	}
	if p.Question != "" {
		// Words are the answer, which every brief takes.
		return work.Return(&decisionv1.Brief{
			Title: "Denden does not understand this request", Summary: p.Question,
			Sections: []*decisionv1.Section{{Heading: "Your request", Text: in.Wish}},
			Options:  []*decisionv1.Option{{Key: no, Label: "Drop the request"}},
		})
	}
	count := fmt.Sprintf("%d changes", len(p.Steps))
	if len(p.Steps) == 1 {
		count = "1 change"
	}
	size := []decisionv1.Level{decisionv1.Level_LEVEL_LOW, decisionv1.Level_LEVEL_MEDIUM, decisionv1.Level_LEVEL_HIGH}[len(p.Steps)/2]
	byHand := p.ByHand
	if byHand == "" {
		byHand = "Nothing"
	}
	how := &decisionv1.Section{
		Heading: "The changes",
		Text: "After a yes, these are written, checked, reviewed, and merged one after another, without asking again. " +
			"If one fails, those after it are not started. " +
			fmt.Sprintf("Nothing more is started for one that has counted $%d, though its last answer can go a little over. This is no money, but how much of your plans it may use.", p.StepCap),
	}
	for _, step := range p.Steps {
		text := step.Text
		if len(step.MayChange) > 0 {
			text += "\n\nIt may change these protected files:"
			for _, path := range step.MayChange {
				text += "\n" + path
			}
		}
		how.Details = append(how.Details, &decisionv1.Detail{Title: step.Title, Text: text})
	}
	b := &decisionv1.Brief{
		Title: p.Title, Summary: p.Gain, Reply: p.Reply, Stages: p.Stages,
		Facts: []*decisionv1.Fact{
			{Label: "Size", Value: count, Level: size},
			{Label: "Risk", Value: riskWords[p.Risk], Level: p.Risk},
			{Label: "Limit of plan use", Value: fmt.Sprintf("$%d counted", len(p.Steps)*int(p.StepCap))},
			{Label: "For you to do", Value: byHand},
		},
		Sections: []*decisionv1.Section{
			{Heading: "Why now", Text: p.Reason}, {Heading: "What speaks against it", Text: p.Drawback}, how,
		},
		Options: []*decisionv1.Option{{Key: yes, Label: "Yes, build it"}, {Key: no, Label: "No"}},
	}
	for _, path := range p.Sources {
		at := url.URL{Scheme: "https", Host: "github.com", Path: in.Repository.GetName() + "/blob/" + in.Repository.GetCommit() + "/" + path}
		b.Links = append(b.Links, &decisionv1.Link{Label: path, Target: &decisionv1.Link_Url{Url: at.String()}})
	}
	return work.Return(b)
}

var riskWords = map[decisionv1.Level]string{
	decisionv1.Level_LEVEL_LOW: "Low", decisionv1.Level_LEVEL_MEDIUM: "Medium", decisionv1.Level_LEVEL_HIGH: "High",
}
