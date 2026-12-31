package develop

import (
	"context"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/anypb"
	"google.golang.org/protobuf/types/known/timestamppb"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	knowledgev1 "github.com/davecarr1024/denden/gen/denden/knowledge/v1"
	"github.com/davecarr1024/denden/gen/denden/knowledge/v1/knowledgev1connect"
	"github.com/davecarr1024/denden/internal/publish"
)

// ForWriter and DevelopRound let a test be an attempt that starts over.
var (
	ForWriter    = Lessons.forWriter
	DevelopRound = Lessons.developChange
)

// LessonShelf is Knowledge that holds one lesson.
type LessonShelf struct {
	knowledgev1connect.KnowledgeServiceClient
	Lesson *changev1.Lesson
}

// ListItems lists the lesson, as learned just now.
func (s LessonShelf) ListItems(context.Context, *connect.Request[knowledgev1.ListItemsRequest]) (*connect.Response[knowledgev1.ListItemsResponse], error) {
	return connect.NewResponse(&knowledgev1.ListItemsResponse{ReadAt: timestamppb.Now(), Items: []*knowledgev1.VersionSummary{{
		Ref: &knowledgev1.Ref{Item: publish.LessonItem(s.Lesson), Version: 1}, RecordedAt: timestamppb.Now(),
	}}}), nil
}

// GetVersion returns the lesson.
func (s LessonShelf) GetVersion(context.Context, *connect.Request[knowledgev1.GetVersionRequest]) (*connect.Response[knowledgev1.GetVersionResponse], error) {
	value, err := anypb.New(s.Lesson)
	return connect.NewResponse(&knowledgev1.GetVersionResponse{Version: &knowledgev1.Version{Value: value}}), err
}
