//go:build integration

package project

import (
	"context"
	"errors"
	"log/slog"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/proto"

	knowledgev1 "github.com/davecarr1024/denden/gen/denden/knowledge/v1"
	reviewv1 "github.com/davecarr1024/denden/gen/denden/review/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/github"
	"github.com/davecarr1024/denden/internal/knowledge"
	"github.com/davecarr1024/denden/internal/scheduler"
	"github.com/davecarr1024/denden/internal/testkit/dbtest"
	"github.com/davecarr1024/denden/internal/testkit/githubtest"
	"github.com/davecarr1024/denden/internal/testkit/knowledgetest"
	"github.com/davecarr1024/denden/internal/work"
)

func TestProjectHistorySurvivesReplaysAndIndependentEdits(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	log := slog.New(slog.DiscardHandler)
	items := knowledge.NewService(dbtest.New(t), log)
	store := knowledgetest.In(t, items)
	for range 2 {
		err := observe(ctx, items, nil, github.Client{Repository: repository, Tokens: denied{}}, Composition(repository))
		if !errors.Is(err, errUnavailable) {
			t.Fatalf("GitHub down: %v", err)
		}
	}
	store.ExpectVersions(Composition(repository).Item, 1)
	hub := githubtest.New(t, publicFiles())
	client := hub.Client()
	run := func(want error) {
		t.Helper()
		if _, err := (reconciler{items, client, log, hub.Repositories}).reconcile(ctx, hub.Base); !errors.Is(err, want) {
			t.Fatalf("sync = %v, want %v", err, want)
		}
	}
	run(nil)
	original := store.Get(documents, 1)
	run(nil)
	hub.Commit("docs/roadmap.md", "shipped")
	run(nil)
	run(nil)
	store.ExpectVersions(documents, 2)
	if !proto.Equal(original, store.Get(documents, 1)) || store.Get(documents, 2).Source.Revision != hub.Base {
		t.Fatal("revision history lost")
	}
	store.Put(knowledgetest.Request(documents, 2, "owner's edit"))
	hub.Commit("docs/roadmap.md", "another request")
	run(errConflict)
	store.Expect(documents, knowledgetest.Latest, "owner's edit")
	store.ExpectVersions(documents, 3)
}

func TestOnlyTheSchedulerRunsReconciliationAndAnEditGetsAnotherCheck(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	log := slog.New(slog.DiscardHandler)
	pool := dbtest.New(t)
	items := knowledge.NewService(pool, log)
	store := knowledgetest.In(t, items)
	tasks := scheduler.NewService(pool, log, scheduler.Options{Lease: 10 * time.Second, Human: func(string) bool { return false }})
	files := publicFiles()
	files["code.go"] = "package example"
	hub := githubtest.New(t, files)
	client := hub.Client()
	check := func() {
		t.Helper()
		if err := observe(ctx, items, tasks, client, Composition(repository)); err != nil {
			t.Fatal(err)
		}
	}
	check()
	key := "docs-" + hub.Base + "-"
	get := func(id string) (*taskv1.Task, error) {
		got, err := tasks.Get(ctx, connect.NewRequest(&taskv1.GetRequest{Id: key + id}))
		if err != nil {
			return nil, err
		}
		return got.Msg.Task, nil
	}
	if queued, err := get("0"); err != nil || queued.State != taskv1.State_STATE_READY || len(queued.Attempts) != 0 {
		t.Fatalf("queued = %v, %v", queued, err)
	}
	offer := (reconciler{items, client, log, hub.Repositories}).offer()
	w := work.NewWorker("publisher", tasks, log, offer, PieceRecorder(items, log))
	w.Poll = 20 * time.Millisecond
	done := make(chan struct{})
	go func() { defer close(done); w.Run(ctx) }()
	defer func() { cancel(); <-done }()
	await := func(id string) (*reviewv1.ReconcileDocumentsResponse, error) {
		return work.Await(ctx, work.Client{Tasks: tasks}, work.Handle[*reviewv1.ReconcileDocumentsResponse]{ID: key + id})
	}
	out, err := await("0")
	if err != nil || out.GetRef().GetVersion() != 1 {
		t.Fatalf("initial result = %v, %v", out, err)
	}
	check()
	made, err := work.Await(ctx, work.Client{Tasks: tasks}, work.Handle[*reviewv1.Outline]{ID: "pieces-1"})
	if err != nil || made.GetDocuments().GetVersion() != 1 || len(made.Pieces) != len(publicFiles()) {
		t.Errorf("pieces = %v, %v", made, err)
	}
	if _, err := get("1"); connect.CodeOf(err) != connect.CodeNotFound {
		t.Errorf("unchanged head scheduled more work: %v", err)
	}
	if recorded, err := get("0"); err != nil || len(recorded.Attempts) != 1 {
		t.Fatalf("attempts = %v, %v", recorded, err)
	}
	original := store.Get(documents, 1)
	hub.Commit("code.go", "package changed")
	key = "docs-" + hub.Base + "-"
	check()
	if unchanged, err := await("1"); err != nil || !proto.Equal(unchanged.GetRef(), original.Ref) {
		t.Fatalf("unchanged documents: %v, %v", unchanged, err)
	}
	check()
	store.ExpectVersions(documents, 1)
	if recorded, err := get("1"); err != nil || len(recorded.Attempts) != 1 {
		t.Fatalf("repeated code-only change = %v, %v", recorded, err)
	}
	store.Put(knowledgetest.Request(documents, 1, "owner edit"))
	check()
	var failure *work.Failure
	if _, err := await("2"); !errors.As(err, &failure) || failure.Reason != taskv1.Reason_REASON_NOT_PERMITTED {
		t.Fatalf("conflict: %v", err)
	}
	store.Expect(documents, 2, "owner edit")
	store.Put(&knowledgev1.PutVersionRequest{Item: documents, Replaces: 2, Source: original.Source, Value: original.Value})
	check()
	if out, err := await("3"); err != nil || out.GetRef().GetVersion() != 3 {
		t.Fatalf("after repair = %v, %v", out, err)
	}
	check()
	store.ExpectVersions(documents, 3)
}
