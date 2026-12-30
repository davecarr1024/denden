package assess

import (
	"context"
	"errors"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/anypb"

	knowledgev1 "github.com/davecarr1024/denden/gen/denden/knowledge/v1"
	reviewv1 "github.com/davecarr1024/denden/gen/denden/review/v1"
	"github.com/davecarr1024/denden/internal/project"
	"github.com/davecarr1024/denden/internal/work"
)

// unpack reads a version into a message.
func (s shelf) unpack(ctx context.Context, ref *knowledgev1.Ref, into proto.Message) (*knowledgev1.Version, error) {
	v, err := s.read(ctx, ref)
	if err != nil {
		return nil, err
	}
	if v == nil || v.Value.UnmarshalTo(into) != nil {
		return nil, missing(ref)
	}
	return v, nil
}

func (s shelf) recordAssessment(ctx context.Context, _ *work.Task, in *reviewv1.RecordAssessmentRequest) (work.Result[*reviewv1.RecordAssessmentResponse], error) {
	a := in.Assessment
	if a.GetStanding() == reviewv1.Standing_STANDING_UNAFFECTED {
		return work.Return(&reviewv1.RecordAssessmentResponse{})
	}
	item, ok := project.AssessmentOf(a.GetClaim().GetItem())
	if !ok {
		return work.Result[*reviewv1.RecordAssessmentResponse]{}, invalid("the judgment is not about a piece of this project")
	}
	ref, err := s.keep(ctx, item, a, a.Change, &knowledgev1.Link{Relation: "about", Item: a.Claim.Item})
	if err != nil {
		return work.Result[*reviewv1.RecordAssessmentResponse]{}, err
	}
	return work.Return(&reviewv1.RecordAssessmentResponse{Ref: ref})
}

func (s shelf) recordReview(ctx context.Context, _ *work.Task, in *reviewv1.RecordReviewRequest) (work.Result[*reviewv1.RecordReviewResponse], error) {
	var links []*knowledgev1.Link
	for _, ref := range in.Review.GetViolated() {
		links = append(links, &knowledgev1.Link{Relation: "found", Item: ref.Item})
	}
	ref, err := s.keep(ctx, project.Review, in.Review, in.Review.GetChange(), links...)
	if err != nil {
		return work.Result[*reviewv1.RecordReviewResponse]{}, err
	}
	return work.Return(&reviewv1.RecordReviewResponse{Ref: ref})
}

// keep adds a version, unless the latest already says the same, as after a lost answer.
func (s shelf) keep(ctx context.Context, item string, value proto.Message, from *reviewv1.Change, links ...*knowledgev1.Link) (*knowledgev1.Ref, error) {
	latest, err := s.read(ctx, &knowledgev1.Ref{Item: item})
	if err != nil {
		return nil, err
	}
	stored := &anypb.Any{}
	if err := anypb.MarshalFrom(stored, value, proto.MarshalOptions{Deterministic: true}); err != nil {
		return nil, err
	}
	if latest != nil && proto.Equal(latest.Value, stored) {
		return latest.Ref, nil
	}
	put, err := s.items.PutVersion(ctx, connect.NewRequest(&knowledgev1.PutVersionRequest{
		Item: item, Replaces: latest.GetRef().GetVersion(), Value: stored, Links: links,
		Source: &knowledgev1.Source{Uri: "https://github.com/" + from.GetRepository(), Revision: from.GetHead()},
	}))
	if err != nil {
		return nil, errors.New("cannot write project knowledge")
	}
	return put.Msg.Ref, nil
}
