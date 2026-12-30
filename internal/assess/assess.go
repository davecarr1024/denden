// Package assess reviews a whole project after changes have landed: whether they keep
// its invariants, its goal, and what its design says. Each statement is judged on its own.
package assess

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"connectrpc.com/connect"

	knowledgev1 "github.com/davecarr1024/denden/gen/denden/knowledge/v1"
	"github.com/davecarr1024/denden/gen/denden/knowledge/v1/knowledgev1connect"
	reviewv1 "github.com/davecarr1024/denden/gen/denden/review/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/contract"
	"github.com/davecarr1024/denden/internal/model"
	"github.com/davecarr1024/denden/internal/review"
	"github.com/davecarr1024/denden/internal/work"
)

const version = "v1"

// The contracts of a review of a project.
var (
	ReviewProject    = contract.Must[*reviewv1.ReviewProjectRequest, *reviewv1.ProjectReview]("denden.review.v1.AssessmentService.ReviewProject")
	PrepareEvidence  = contract.Must[*reviewv1.PrepareEvidenceRequest, *reviewv1.Evidence]("denden.review.v1.AssessmentService.PrepareEvidence")
	SelectClaims     = contract.Must[*reviewv1.SelectClaimsRequest, *reviewv1.StatedClaims]("denden.review.v1.AssessmentService.SelectClaims")
	AssessClaim      = contract.Must[*reviewv1.AssessClaimRequest, *reviewv1.Assessment]("denden.review.v1.AssessmentService.AssessClaim").Promising(supported)
	RecordAssessment = contract.Must[*reviewv1.RecordAssessmentRequest, *reviewv1.RecordAssessmentResponse]("denden.review.v1.AssessmentService.RecordAssessment")
	RecordReview     = contract.Must[*reviewv1.RecordReviewRequest, *reviewv1.RecordReviewResponse]("denden.review.v1.AssessmentService.RecordReview")
)

// Implementations returns a way to fulfil every contract of a review of a project, with
// a model as the judge. The plan is the one that the model draws on.
func Implementations(m model.Model, plan string, items knowledgev1connect.KnowledgeServiceClient) []work.Implementation {
	s := shelf{items}
	return []work.Implementation{
		work.Implement(ReviewProject, "plan", version, reviewProject),
		work.Implement(PrepareEvidence, "difference", version, prepare),
		work.Implement(SelectClaims, "names", version, s.selectClaims),
		work.Implement(RecordAssessment, "knowledge", version, s.recordAssessment),
		work.Implement(RecordReview, "knowledge", version, s.recordReview),
		work.Implement(AssessClaim, m.Name(), version,
			func(ctx context.Context, t *work.Task, in *reviewv1.AssessClaimRequest) (work.Result[*reviewv1.Assessment], error) {
				a, err := model.Ask[answer](ctx, t, m, question(in), answerSchema)
				if err != nil {
					return work.Result[*reviewv1.Assessment]{}, err
				}
				return work.Return(a.assessment(in))
			}).Costing(m.MaxMicrodollars()).OnQuota(plan),
	}
}

// judged is one statement on its way: its judgment, and the record of that.
type judged struct {
	claim    *knowledgev1.Ref
	judgment work.Handle[*reviewv1.Assessment]
	record   work.Handle[*reviewv1.RecordAssessmentResponse]
}

// reviewProject has every statement judged side by side. One that fails is named, and
// holds up no other.
func reviewProject(ctx context.Context, t *work.Task, in *reviewv1.ReviewProjectRequest) (work.Result[*reviewv1.ProjectReview], error) {
	none := work.Result[*reviewv1.ProjectReview]{}
	p := work.NewPlan(ctx, t)
	material := work.Step(p, "gather", review.Prepare, &reviewv1.PrepareReviewRequest{Change: in.Change})
	prepared := work.Step(p, "evidence", PrepareEvidence, &reviewv1.PrepareEvidenceRequest{}, work.Bind("material", material))
	selected := work.Step(p, "claims", SelectClaims, &reviewv1.SelectClaimsRequest{Outline: in.Outline}, work.Bind("evidence", prepared))
	claims, err := work.Outcome(p, selected)
	if err != nil {
		return none, err
	}
	var all []judged
	for i, claim := range claims.Claims {
		j := judged{claim: claim.Ref}
		j.judgment = work.Step(p, fmt.Sprintf("assess-%d", i+1), AssessClaim, &reviewv1.AssessClaimRequest{Claim: claim}, work.Bind("evidence", prepared))
		j.record = work.Step(p, fmt.Sprintf("record-%d", i+1), RecordAssessment, &reviewv1.RecordAssessmentRequest{}, work.Bind("assessment", j.judgment))
		all = append(all, j)
	}
	made := &reviewv1.ProjectReview{Change: in.Change, Outline: in.Outline, LeftOut: claims.LeftOut}
	for _, j := range all {
		recorded, err := work.Outcome(p, j.record)
		var failed *work.Failure
		if errors.As(err, &failed) {
			made.Unjudged = append(made.Unjudged, j.claim)
			continue
		}
		if err != nil {
			return none, err
		}
		if recorded.Ref == nil {
			continue
		}
		judgment, err := work.Outcome(p, j.judgment)
		if err != nil {
			return none, err
		}
		made.Assessments = append(made.Assessments, recorded.Ref)
		if judgment.Standing == reviewv1.Standing_STANDING_VIOLATED {
			made.Violated = append(made.Violated, recorded.Ref)
		}
	}
	if _, err := work.Outcome(p, work.Step(p, "record", RecordReview, &reviewv1.RecordReviewRequest{Review: made})); err != nil {
		return none, err
	}
	return work.Return(made)
}

// prepare leaves out what programs wrote, which shows nothing that its source does not.
func prepare(_ context.Context, _ *work.Task, in *reviewv1.PrepareEvidenceRequest) (work.Result[*reviewv1.Evidence], error) {
	const start = "diff --git a/"
	out := &reviewv1.Evidence{Change: in.Material.GetChange()}
	keep := true
	var b strings.Builder
	for line := range strings.Lines(in.Material.GetDifference()) {
		if name, found := strings.CutPrefix(line, start); found {
			keep = !strings.HasPrefix(name, "gen/")
		}
		if keep {
			b.WriteString(line)
		}
	}
	out.Difference = b.String()
	for _, c := range in.Material.GetCommits() {
		out.Messages = append(out.Messages, c.Message)
	}
	return work.Return(out)
}

func invalid(explanation string) error {
	return &work.Failure{Reason: taskv1.Reason_REASON_INVALID_INPUT, Explanation: explanation}
}

type shelf struct {
	items knowledgev1connect.KnowledgeServiceClient
}

// read returns one version of an item, or nil if there is none.
func (s shelf) read(ctx context.Context, ref *knowledgev1.Ref) (*knowledgev1.Version, error) {
	got, err := s.items.GetVersion(ctx, connect.NewRequest(&knowledgev1.GetVersionRequest{Item: ref.GetItem(), Version: ref.GetVersion()}))
	switch {
	case connect.CodeOf(err) == connect.CodeNotFound:
		return nil, nil
	case err != nil:
		return nil, errors.New("cannot read project knowledge")
	}
	return got.Msg.Version, nil
}
