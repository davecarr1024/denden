//go:build integration

package app_test

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"testing"
	"time"

	"connectrpc.com/connect"

	driftv1 "github.com/davecarr1024/denden/gen/denden/drift/v1"
	"github.com/davecarr1024/denden/gen/denden/knowledge/v1/knowledgev1connect"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/gen/denden/task/v1/taskv1connect"
	"github.com/davecarr1024/denden/internal/authority"
	"github.com/davecarr1024/denden/internal/drift"
	"github.com/davecarr1024/denden/internal/testkit/dbtest"
	"github.com/davecarr1024/denden/internal/testkit/knowledgetest"
	"github.com/davecarr1024/denden/internal/testkit/servertest"
	"github.com/davecarr1024/denden/internal/work"
)

// An implementation that writes knowledge can do so only while it runs, and only if its
// contract says so, with the secret of its kind as on Den and with the one of development.
func TestOnlyATaskThatDeclaresItWritesKnowledge(t *testing.T) {
	t.Parallel()
	for name, secret := range map[string]string{"den": authority.SecretOf("worker", servertest.Secret), "development": servertest.Secret} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			server := servertest.Start(t, dbtest.URL(dbtest.New(t)))
			server.WaitReady()
			asWorker := authority.Show(secret)
			items := knowledgev1connect.NewKnowledgeServiceClient(http.DefaultClient, server.URL, asWorker)
			write := func(ctx context.Context, item string) error {
				_, err := items.PutVersion(ctx, connect.NewRequest(knowledgetest.Request(item, 0, "text")))
				return err
			}
			declared, undeclared, attempts := make(chan error, 1), make(chan error, 1), make(chan context.Context, 1)
			// Each fails once it has tried, so that it needs no result.
			over := &work.Failure{Reason: taskv1.Reason_REASON_NOT_PERMITTED, Explanation: "tried"}
			worker := work.NewWorker("ann", taskv1connect.NewTaskServiceClient(http.DefaultClient, server.URL, asWorker), slog.New(slog.DiscardHandler),
				work.Implement(drift.Remember, "program", "v1", func(ctx context.Context, _ *work.Task, _ *driftv1.RememberRequest) (work.Result[*driftv1.Remembered], error) {
					declared <- write(ctx, "made-up/declared")
					attempts <- context.WithoutCancel(ctx)
					return work.Result[*driftv1.Remembered]{}, over
				}),
				work.Implement(drift.ExtractFacts, "program", "v1", func(ctx context.Context, _ *work.Task, _ *driftv1.ExtractFactsRequest) (work.Result[*driftv1.Facts], error) {
					undeclared <- write(ctx, "made-up/undeclared")
					return work.Result[*driftv1.Facts]{}, over
				}))
			ctx, stop := context.WithTimeout(t.Context(), time.Minute)
			defer stop()
			go worker.Run(ctx)
			client := work.Client{Tasks: server.Tasks}
			remember, err := work.Submit(ctx, client, "remember", drift.Remember, &driftv1.RememberRequest{})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := work.Submit(ctx, client, "extract", drift.ExtractFacts, &driftv1.ExtractFactsRequest{}); err != nil {
				t.Fatal(err)
			}
			if err := next(ctx, t, declared); err != nil {
				t.Errorf("a contract that declares it could not write: %v", err)
			}
			if err := next(ctx, t, undeclared); connect.CodeOf(err) != connect.CodePermissionDenied {
				t.Errorf("a contract that does not declare it wrote: %v", err)
			}
			attempt := next(ctx, t, attempts)
			if _, err := work.Await(ctx, client, remember); !errors.As(err, new(*work.Failure)) {
				t.Errorf("the task ended with %v, want its failure", err)
			}
			if err := write(attempt, "made-up/late"); connect.CodeOf(err) != connect.CodeFailedPrecondition {
				t.Errorf("an attempt that is over wrote: %v", err)
			}
		})
	}
}

// next waits for what an attempt sends, and no longer than ctx lasts.
func next[T any](ctx context.Context, t *testing.T, sent <-chan T) (got T) {
	t.Helper()
	select {
	case got = <-sent:
	case <-ctx.Done():
		t.Fatal("no attempt got so far")
	}
	return got
}
