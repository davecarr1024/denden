//go:build integration

package app_test

import (
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/davecarr1024/denden/internal/authority"
	"github.com/davecarr1024/denden/internal/config"
	"github.com/davecarr1024/denden/internal/stop"
	"github.com/davecarr1024/denden/internal/testkit/dbtest"
	"github.com/davecarr1024/denden/internal/testkit/eventually"
	"github.com/davecarr1024/denden/internal/testkit/servertest"
	"github.com/davecarr1024/denden/internal/trouble"
)

// While an update holds the database still, as scripts/den.sh has it, Den is read,
// takes nothing that a person sends but a stop, and says so.
func TestDenIsReadAndStoppedDuringAnUpdate(t *testing.T) {
	t.Parallel()
	pool := dbtest.New(t)
	server := servertest.Start(t, dbtest.URL(pool), map[string]string{config.PublicName: "den.example.ts.net", config.PeopleAddr: "localhost:0", config.People: "ann@example.com"})
	server.WaitReady()
	freeze := func(since time.Time) {
		t.Helper()
		name := pool.Config().ConnConfig.Database
		conn, err := pgx.ConnectConfig(t.Context(), pool.Config().ConnConfig)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = conn.Close(t.Context()) }()
		if _, err := conn.Exec(t.Context(), "SET default_transaction_read_only = off"); err != nil {
			t.Fatal(err)
		}
		for _, statement := range []string{
			`ALTER DATABASE "` + name + `" SET denden.frozen_at = '` + since.UTC().Format(time.RFC3339) + `'`,
			`ALTER DATABASE "` + name + `" SET default_transaction_read_only = on`,
			// This ends every connection but its own, and the pools make new ones.
			`SELECT pg_terminate_backend(pid) FROM pg_stat_activity WHERE datname = current_database() AND pid <> pg_backend_pid()`,
		} {
			if _, err := conn.Exec(t.Context(), statement); err != nil {
				t.Fatal(err)
			}
		}
		// The server meets each ended connection once, and then has new ones.
		eventually.Within(t, 10*time.Second, "the server reads again", func() error {
			if code, _ := servertest.Get(t, server.Entrance+"/overview"); code != http.StatusOK {
				return fmt.Errorf("the overview gave %d", code)
			}
			return nil
		})
	}
	who := "ann@example.com"
	post := func(path, form string) (int, string) {
		t.Helper()
		request, err := http.NewRequestWithContext(t.Context(), http.MethodPost, server.Entrance+path, strings.NewReader(form))
		if err != nil {
			t.Fatal(err)
		}
		request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		request.Header.Set("Sec-Fetch-Site", "same-origin")
		request.Header.Set("Tailscale-User-Login", who)
		response, err := (&http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}).Do(request)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = response.Body.Close() }()
		page, err := io.ReadAll(response.Body)
		if err != nil {
			t.Fatal(err)
		}
		return response.StatusCode, string(page)
	}

	freeze(time.Now())
	for _, path := range []string{"/", "/overview", "/for-you", "/changes", "/trouble", "/tasks", authority.ActsPath, stop.Path} {
		if code, page := servertest.Get(t, server.Entrance+path); code != http.StatusOK || !strings.Contains(page, "Den is updating") {
			t.Errorf("%s gave %d, or does not say that Den is updating", path, code)
		}
	}
	if code, page := post("/wish", "key=wish-x&wish=Keep+this"); code != http.StatusServiceUnavailable || !strings.Contains(page, ">Keep this</textarea>") {
		t.Errorf("a request during an update gave %d: %s", code, page)
	}
	who = "eve@example.com"
	if code, page := post("/wish", "key=wish-y&wish=Mine"); code != http.StatusForbidden || strings.Contains(page, "Mine") {
		t.Errorf("a request of somebody who may not act gave %d: %s", code, page)
	}
	who = "ann@example.com"
	if code, _ := post(trouble.CardPath, "key=card-x"); code != http.StatusServiceUnavailable {
		t.Errorf("a press for a card during an update gave %d", code)
	}
	if code, page := post(stop.Path, "to=stop"); code != http.StatusSeeOther {
		t.Errorf("a stop during an update gave %d: %s", code, page)
	}
	if _, stopped := servertest.Get(t, server.Entrance+stop.StatePath); stopped != "true" {
		t.Errorf("Den is stopped = %q", stopped)
	}

	// Den is stopped now, and offers no start while nothing can be written.
	if _, page := servertest.Get(t, server.Entrance+stop.Path); strings.Contains(page, "Start again") || strings.Contains(page, "answer and cancel") {
		t.Errorf("a stopped Den that updates offers what it cannot take: %s", page)
	}

	freeze(time.Now().Add(-time.Hour))
	if _, page := servertest.Get(t, server.Entrance+"/overview"); !strings.Contains(page, "longer than an update should") {
		t.Error("an update that never ended is not said")
	}
}
