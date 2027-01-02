//go:build integration

package app_test

import (
	"net/http"
	"strings"
	"testing"

	"connectrpc.com/connect"
	knowledgev1 "github.com/davecarr1024/denden/gen/denden/knowledge/v1"
	"github.com/davecarr1024/denden/gen/denden/knowledge/v1/knowledgev1connect"
	"github.com/davecarr1024/denden/internal/config"
	"github.com/davecarr1024/denden/internal/httpserver"
	"github.com/davecarr1024/denden/internal/postgres"
	"github.com/davecarr1024/denden/internal/propose"
	schedulers "github.com/davecarr1024/denden/internal/scheduler"
	"github.com/davecarr1024/denden/internal/stop"
	"github.com/davecarr1024/denden/internal/testkit/dbtest"
	"github.com/davecarr1024/denden/internal/testkit/knowledgetest"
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

func TestSizesSayWhatTasksHold(t *testing.T) {
	t.Parallel()
	url := dbtest.URL(dbtest.Empty(t))
	migrate(t, url)
	code, said := run(t, env{config.DatabaseURL: url}, "sizes")
	if want := "tasks 0MB, 0MB in a day; once: whole 0MB, cut 0MB; most: \n"; code != 0 || said.String() != want {
		t.Errorf("sizes exited with %d and said %q, want %q", code, said, want)
	}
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

func TestItemsOutliveTheServerThatWroteThem(t *testing.T) {
	t.Parallel()
	url := dbtest.URL(dbtest.New(t))
	writer := servertest.Start(t, url)
	knowledgetest.In(t, writer.Knowledge).Put(knowledgetest.Request("greeting", 0, "hello"))
	if code := writer.Stop(); code != 0 {
		t.Fatalf("exit code = %d, want 0", code)
	}

	reader := servertest.Start(t, url)

	knowledgetest.In(t, reader.Knowledge).Expect("greeting", knowledgetest.Latest, "hello")
}

func TestServersShareOneDatabase(t *testing.T) {
	t.Parallel()
	url := dbtest.URL(dbtest.New(t))
	left := knowledgetest.In(t, servertest.Start(t, url).Knowledge)
	right := knowledgetest.In(t, servertest.Start(t, url).Knowledge)

	left.Put(knowledgetest.Request("greeting", 0, "from the left"))
	right.Put(knowledgetest.Request("greeting", 1, "from the right"))

	left.Expect("greeting", knowledgetest.Latest, "from the right")
	right.Expect("greeting", 1, "from the left")
}

func TestGRPCClientsCanConnect(t *testing.T) {
	t.Parallel()
	server := servertest.Start(t, dbtest.URL(dbtest.New(t)))
	protocols := &http.Protocols{}
	protocols.SetUnencryptedHTTP2(true)
	client := &http.Client{Transport: &http.Transport{Protocols: protocols}}

	store := knowledgev1connect.NewKnowledgeServiceClient(client, server.URL, connect.WithGRPC())
	_, err := store.GetVersion(t.Context(), connect.NewRequest(&knowledgev1.GetVersionRequest{Item: "absent"}))

	if connect.CodeOf(err) != connect.CodeNotFound {
		t.Errorf("get over gRPC = %v, want not found", err)
	}
}

// Whoever runs the server can start work without a passkey, and a page cannot.
func TestAStartOnTheMachineNeedsNoPasskey(t *testing.T) {
	t.Parallel()
	pool := dbtest.New(t)
	url := dbtest.URL(pool)
	settings := env{config.DatabaseURL: url, config.Person: "ann"}
	tasks := schedulers.NewService(pool, (&servertest.Logs{}).Logger(), schedulers.Options{})
	code, logs := run(t, settings, "start")
	if code != 0 {
		t.Fatalf("a start while nothing is stopped exited with %d:\n%s", code, logs)
	}
	logs.Wait(t, "Denden is not stopped", nil)
	if err := tasks.Stop(t.Context(), "bob"); err != nil {
		t.Fatal(err)
	}
	server := servertest.Start(t, url)
	server.WaitReady()
	den := servertest.Start(t, url, map[string]string{config.Instance: "Den", config.WorkerSecret: strings.Repeat("s", 32)})
	den.WaitReady()
	for from, want := range map[string]string{server.URL: "denden start</code>", den.URL: "scripts/den.sh start-again</code>"} {
		if _, body := servertest.Get(t, from+stop.Path); !strings.Contains(body, want) || !strings.Contains(body, "Stopped by bob") || !strings.Contains(body, `value="start"`) {
			t.Errorf("the page lacks %q, who stopped it, or a start with the owner's passkey:\n%s", want, body)
		}
	}
	for to, want := range map[string]int{"start": http.StatusForbidden, "stop": http.StatusOK} {
		request, err := http.NewRequestWithContext(t.Context(), http.MethodPost, server.URL+stop.Path, strings.NewReader("to="+to))
		if err != nil {
			t.Fatal(err)
		}
		request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		request.Header.Set("Sec-Fetch-Site", "same-origin")
		response, err := http.DefaultClient.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		_ = response.Body.Close()
		if response.StatusCode != want {
			t.Errorf("%s on the page = %d, want %d", to, response.StatusCode, want)
		}
	}

	// Nor does a stop there need the pages.
	if code, logs := run(t, settings, "stop"); code != 0 {
		t.Fatalf("the stop exited with %d:\n%s", code, logs)
	}
	if now, err := tasks.Stopping(t.Context()); err != nil || !now.Stopped || now.By != "ann, on Den's machine" {
		t.Errorf("after the stop: %+v, %v", now, err)
	}
	if code, logs := run(t, settings, "start"); code != 0 {
		t.Fatalf("the start exited with %d:\n%s", code, logs)
	}

	now, err := tasks.Stopping(t.Context())
	if err != nil || now.Stopped || now.By != "ann, on Den's machine" {
		t.Errorf("after the start: %+v, %v", now, err)
	}
	if _, err := pool.Exec(t.Context(), "DELETE FROM stop"); err != nil {
		t.Fatal(err)
	}
	if code, _ := run(t, settings, "start"); code != 1 {
		t.Errorf("a start without the record exited with %d, want 1", code)
	}
}

// Workers come in by another door, where nobody is a person, whatever they say.
func TestOnlyTheEntranceForPeopleTakesWhatPeopleDecide(t *testing.T) {
	t.Parallel()
	url := dbtest.URL(dbtest.New(t))
	server := servertest.Start(t, url, map[string]string{config.PeopleAddr: "localhost:0", config.PublicName: "den.example", config.People: "ann"})
	server.WaitReady()
	// Its form is empty, so whoever gets through is told that the form is wrong.
	for _, test := range []struct {
		door, login string
		want        int
	}{
		{server.URL, "ann", http.StatusForbidden},
		{server.Entrance, "", http.StatusForbidden},
		{server.Entrance, "eve", http.StatusForbidden},
		{server.Entrance, "ann", http.StatusBadRequest},
	} {
		request, err := http.NewRequestWithContext(t.Context(), http.MethodPost, test.door+propose.WishPath, http.NoBody)
		if err != nil {
			t.Fatal(err)
		}
		request.Header.Set("Sec-Fetch-Site", "same-origin")
		request.Header.Set("Tailscale-User-Login", test.login)
		response, err := http.DefaultClient.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		_ = response.Body.Close()
		if response.StatusCode != test.want {
			t.Errorf("a request from %q at %s = %d, want %d", test.login, test.door, response.StatusCode, test.want)
		}
	}
}
