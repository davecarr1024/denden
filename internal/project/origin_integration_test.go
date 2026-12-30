//go:build integration

package project

import (
	"log/slog"
	"testing"
	"time"

	"connectrpc.com/connect"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/knowledge"
	"github.com/davecarr1024/denden/internal/scheduler"
	"github.com/davecarr1024/denden/internal/testkit/dbtest"
	"github.com/davecarr1024/denden/internal/testkit/githubtest"
)

func TestWhatDendenStartsForItsProjectSaysSo(t *testing.T) {
	t.Parallel()
	log := slog.New(slog.DiscardHandler)
	pool := dbtest.New(t)
	items := knowledge.NewService(pool, log)
	tasks := scheduler.NewService(pool, log, scheduler.Options{Lease: time.Minute, Human: func(string) bool { return false }})
	hub := githubtest.New(t, publicFiles())

	if err := requestDocuments(t.Context(), items, tasks, hub.Base); err != nil {
		t.Fatal(err)
	}
	if err := requestHelp(t.Context(), items, tasks, hub.Client()); err != nil {
		t.Fatal(err)
	}

	listed, err := tasks.List(t.Context(), connect.NewRequest(&taskv1.ListRequest{Roots: true}))
	if err != nil {
		t.Fatal(err)
	}
	if len(listed.Msg.Tasks) != 2 {
		t.Fatalf("started %v, want a check of the documents and a record of help", listed.Msg.Tasks)
	}
	for _, started := range listed.Msg.Tasks {
		if origin := started.Origin; origin.GetKind() != "denden" || origin.GetLink() != "" {
			t.Errorf("%s has the origin {%v}", started.Id, origin)
		}
	}
}
