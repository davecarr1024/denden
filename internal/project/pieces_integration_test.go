//go:build integration

package project

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/anypb"
	"google.golang.org/protobuf/types/known/structpb"

	knowledgev1 "github.com/davecarr1024/denden/gen/denden/knowledge/v1"
	"github.com/davecarr1024/denden/gen/denden/knowledge/v1/knowledgev1connect"
	reviewv1 "github.com/davecarr1024/denden/gen/denden/review/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/knowledge"
	"github.com/davecarr1024/denden/internal/testkit/dbtest"
	"github.com/davecarr1024/denden/internal/testkit/knowledgetest"
	"github.com/davecarr1024/denden/internal/work"
)

// broken answers like the service behind it, until a call about one item fails.
type broken struct {
	knowledgev1connect.KnowledgeServiceClient
	read, write string
}

var errLost = connect.NewError(connect.CodeUnavailable, errors.New("a private response"))

func (b broken) GetVersion(ctx context.Context, req *connect.Request[knowledgev1.GetVersionRequest]) (*connect.Response[knowledgev1.GetVersionResponse], error) {
	if b.read != "" && strings.HasSuffix(req.Msg.Item, b.read) {
		return nil, errLost
	}
	return b.KnowledgeServiceClient.GetVersion(ctx, req)
}

func (b broken) PutVersion(ctx context.Context, req *connect.Request[knowledgev1.PutVersionRequest]) (*connect.Response[knowledgev1.PutVersionResponse], error) {
	if b.write != "" && strings.HasSuffix(req.Msg.Item, b.write) {
		return nil, errLost
	}
	return b.KnowledgeServiceClient.PutVersion(ctx, req)
}

// shelf is a Knowledge that holds editions of two documents.
type shelf struct {
	t        *testing.T
	items    knowledgev1connect.KnowledgeServiceClient
	store    knowledgetest.Store
	editions int32
}

func newShelf(t *testing.T) *shelf {
	items := knowledge.NewService(dbtest.New(t), slog.New(slog.DiscardHandler))
	return &shelf{t: t, items: items, store: knowledgetest.In(t, items)}
}

// edition records the documents with these invariants, and returns its ref.
func (s *shelf) edition(invariants string) *knowledgev1.Ref {
	s.t.Helper()
	texts, err := structpb.NewStruct(map[string]any{
		"AGENTS.md": "# Guide\n\n## Invariants\n\n" + invariants, "docs/design.md": "# Design\n\nSee [rules](../AGENTS.md#invariants).\n",
	})
	if err != nil {
		s.t.Fatal(err)
	}
	value, err := anypb.New(texts)
	if err != nil {
		s.t.Fatal(err)
	}
	s.editions++
	s.store.Put(&knowledgev1.PutVersionRequest{
		Item: documents, Replaces: s.editions - 1, Value: value, Source: &knowledgev1.Source{Uri: origin, Revision: "commit"},
	})
	return &knowledgev1.Ref{Item: documents, Version: s.editions}
}

func (s *shelf) record(items knowledgev1connect.KnowledgeServiceClient, edition *knowledgev1.Ref) (*reviewv1.Outline, error) {
	return pieceRecorder{items, slog.New(slog.DiscardHandler)}.record(s.t.Context(), edition)
}

func TestOnlyThePieceThatChangedGetsANewVersion(t *testing.T) {
	t.Parallel()
	s := newShelf(t)
	first := s.edition("- **One job.** Once.\n- **Layers.** Down.\n")
	// The attempt breaks before the outline, and the next one goes on.
	if _, err := s.record(broken{s.items, "", "outline"}, first); !errors.Is(err, errUnavailable) {
		t.Fatalf("lost outline: %v", err)
	}
	one, err := s.record(s.items, first)
	if err != nil || len(one.Pieces) != 5 {
		t.Fatalf("outline = %v, %v", one, err)
	}
	if again, err := s.record(s.items, first); err != nil || !proto.Equal(one, again) {
		t.Errorf("repeated = %v, %v", again, err)
	}
	two, err := s.record(s.items, s.edition("- **One job.** Always.\n- **Layers.** Down.\n"))
	if err != nil {
		t.Fatal(err)
	}
	s.store.ExpectVersions(ruleSection+"/one-job", 2)
	s.store.ExpectVersions(ruleSection+"/layers", 1)
	s.store.ExpectVersions(Outline, 2)
	for i, ref := range two.Pieces {
		if changed := !proto.Equal(ref, one.Pieces[i]); changed != strings.HasSuffix(ref.Item, "one-job") {
			t.Errorf("%v follows %v", ref, one.Pieces[i])
		}
	}
	if links := s.store.Get(pieces+"docs/design.md", 0).Links; len(links) != 1 || links[0].Item != ruleSection {
		t.Errorf("links = %v", links)
	}
	if _, err := s.record(s.items, first); !errors.Is(err, errStale) {
		t.Errorf("an older edition: %v", err)
	}
}

func TestAnEditFromElsewhereStays(t *testing.T) {
	t.Parallel()
	for name, item := range map[string]string{"piece": ruleSection, "outline": Outline} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := newShelf(t)
			s.store.Put(knowledgetest.Request(item, 0, "by hand"))
			if _, err := s.record(s.items, s.edition("- **One job.** Once.\n")); !errors.Is(err, errConflict) {
				t.Errorf("error = %v", err)
			}
			s.store.Expect(item, knowledgetest.Latest, "by hand")
		})
	}
}

func TestPiecesNeedAnEditionFromMain(t *testing.T) {
	t.Parallel()
	s := newShelf(t)
	s.store.Put(knowledgetest.Request(documents, 0, "by hand"))
	for _, ref := range []*knowledgev1.Ref{nil, {Item: Outline, Version: 1}, {Item: documents, Version: 1}, {Item: documents, Version: 9}} {
		if _, err := s.record(s.items, ref); !errors.Is(err, errConflict) {
			t.Errorf("%v: %v", ref, err)
		}
	}
}

func TestLostKnowledgeIsTriedAgain(t *testing.T) {
	t.Parallel()
	s := newShelf(t)
	edition := s.edition("- **One job.** Once.\n")
	for _, item := range []string{"documents", "outline", "one-job"} {
		if _, err := s.record(broken{s.items, item, ""}, edition); !errors.Is(err, errUnavailable) {
			t.Errorf("%s: %v", item, err)
		}
	}
	r := pieceRecorder{broken{s.items, "outline", ""}, slog.New(slog.DiscardHandler)}
	var failure *work.Failure
	if _, err := r.perform(t.Context(), nil, &reviewv1.RecordPiecesRequest{Documents: edition}); err == nil || errors.As(err, &failure) {
		t.Errorf("lost: %v", err)
	}
	if _, err := r.perform(t.Context(), nil, &reviewv1.RecordPiecesRequest{}); !errors.As(err, &failure) || failure.Reason != taskv1.Reason_REASON_NOT_PERMITTED {
		t.Errorf("no edition: %v", err)
	}
	if _, err := r.keep(t.Context(), "a", &reviewv1.Piece{Text: "\xff"}, nil, nil); err == nil {
		t.Error("text that is not UTF-8 was kept")
	}
}
