//go:build integration

package app_test

import (
	"net/http"
	"strings"
	"testing"

	"connectrpc.com/connect"

	platformv1 "github.com/davecarr1024/denden/gen/denden/platform/v1"
	"github.com/davecarr1024/denden/gen/denden/platform/v1/platformv1connect"
	"github.com/davecarr1024/denden/internal/config"
	"github.com/davecarr1024/denden/internal/httpserver"
	"github.com/davecarr1024/denden/internal/postgres"
	"github.com/davecarr1024/denden/internal/testkit/dbtest"
	"github.com/davecarr1024/denden/internal/testkit/servertest"
)

func migrate(t *testing.T, databaseURL string) *servertest.Logs {
	t.Helper()
	code, logs := run(t, env{config.DatabaseURL: databaseURL}, "migrate")
	if code != 0 {
		t.Fatalf("migrate exited with %d:\n%s", code, logs)
	}
	return logs
}

func put(t *testing.T, server *servertest.Server, key, text string) {
	t.Helper()
	_, err := server.Notes.PutNote(t.Context(), connect.NewRequest(&platformv1.PutNoteRequest{
		Note: &platformv1.Note{Key: key, Text: text},
	}))
	if err != nil {
		t.Fatalf("put %q: %v", key, err)
	}
}

func expectNote(t *testing.T, server *servertest.Server, key, want string) {
	t.Helper()
	response, err := server.Notes.GetNote(t.Context(), connect.NewRequest(&platformv1.GetNoteRequest{Key: key}))
	if err != nil {
		t.Fatalf("get %q: %v", key, err)
	}
	if got := response.Msg.GetNote().GetText(); got != want {
		t.Errorf("note %q = %q, want %q", key, got, want)
	}
}

func TestMigrateLogsWhatItApplied(t *testing.T) {
	t.Parallel()
	url := dbtest.URL(dbtest.Empty(t))

	firstRun, secondRun := migrate(t, url), migrate(t, url)

	if applied := firstRun.Find("applied migration", nil); len(applied) != len(postgres.Migrations()) {
		t.Errorf("first run logged %v, want every migration", applied)
	}
	if applied := secondRun.Find("applied migration", nil); len(applied) != 0 {
		t.Errorf("second run logged %v, want nothing", applied)
	}
	secondRun.Wait(t, "schema is up to date", nil)
}

func TestServerBecomesReadyOnceMigrated(t *testing.T) {
	t.Parallel()
	url := dbtest.URL(dbtest.Empty(t))
	server := servertest.Start(t, url)
	if status, _ := servertest.Get(t, server.URL+httpserver.ReadyPath); status != http.StatusServiceUnavailable {
		t.Fatalf("ready before migrating = %d, want 503", status)
	}

	migrate(t, url)

	server.WaitReady()
	address := strings.TrimPrefix(server.URL, "http://")
	if code, logs := run(t, env{config.ListenAddr: address}, "healthcheck"); code != 0 {
		t.Errorf("healthcheck exited with %d:\n%s", code, logs)
	}
}

func TestNotesOutliveTheServerThatWroteThem(t *testing.T) {
	t.Parallel()
	url := dbtest.URL(dbtest.New(t))
	writer := servertest.Start(t, url)
	put(t, writer, "greeting", "hello")
	if code := writer.Stop(); code != 0 {
		t.Fatalf("exit code = %d, want 0", code)
	}

	expectNote(t, servertest.Start(t, url), "greeting", "hello")
}

func TestServersShareOneDatabase(t *testing.T) {
	t.Parallel()
	url := dbtest.URL(dbtest.New(t))
	left, right := servertest.Start(t, url), servertest.Start(t, url)
	put(t, left, "greeting", "from the left")
	expectNote(t, right, "greeting", "from the left")
}

func TestGRPCClientsCanConnect(t *testing.T) {
	t.Parallel()
	url := dbtest.URL(dbtest.New(t))
	server := servertest.Start(t, url)
	protocols := &http.Protocols{}
	protocols.SetUnencryptedHTTP2(true)
	client := &http.Client{Transport: &http.Transport{Protocols: protocols}}

	notes := platformv1connect.NewNoteServiceClient(client, server.URL, connect.WithGRPC())
	_, err := notes.GetNote(t.Context(), connect.NewRequest(&platformv1.GetNoteRequest{Key: "absent"}))

	if connect.CodeOf(err) != connect.CodeNotFound {
		t.Errorf("get over gRPC = %v, want not found", err)
	}
}
