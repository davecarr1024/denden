//go:build integration

package app_test

import (
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/davecarr1024/denden/internal/config"
	"github.com/davecarr1024/denden/internal/testkit/dbtest"
	"github.com/davecarr1024/denden/internal/testkit/eventually"
	"github.com/davecarr1024/denden/internal/testkit/servertest"
)

// An upgrade goes back by itself only if nothing that scripts/den.sh counts has
// changed, and it starts a server on the data before it knows whether to. So what a
// server writes without being asked must be left out of what is counted.
func TestAServerLeftAloneChangesNothingThatAnUpgradeCounts(t *testing.T) {
	t.Parallel()
	pool := dbtest.New(t)
	script, err := os.ReadFile("../../scripts/den.sh")
	if err != nil {
		t.Fatal(err)
	}
	left := regexp.MustCompile(`table_name NOT IN \(([^)]*)\)`).FindStringSubmatch(string(script))
	if left == nil {
		t.Fatal("scripts/den.sh does not say which tables it leaves out")
	}
	contents := func() map[string]string {
		t.Helper()
		var tables []string
		if err := pool.QueryRow(t.Context(), `SELECT array_agg(quote_ident(table_name)::text) FROM information_schema.tables
			WHERE table_schema = 'public' AND table_type = 'BASE TABLE'`).Scan(&tables); err != nil {
			t.Fatal(err)
		}
		found := map[string]string{}
		for _, table := range tables {
			if strings.Contains(left[1], "'"+table+"'") {
				continue
			}
			var rows string
			query := fmt.Sprintf("SELECT coalesce(string_agg(r::text, ',' ORDER BY r::text), '') FROM %s AS r", table)
			if err := pool.QueryRow(t.Context(), query).Scan(&rows); err != nil {
				t.Fatal(err)
			}
			found[table] = rows
		}
		return found
	}
	before := contents()
	server := servertest.Start(t, dbtest.URL(pool), map[string]string{config.PublicName: "den.example.ts.net", config.PeopleAddr: "localhost:0"})
	server.WaitReady()
	// The watchers look as soon as they start.
	eventually.Within(t, time.Minute, "a look for trouble", func() error {
		var looked bool
		err := pool.QueryRow(t.Context(), "SELECT EXISTS (SELECT FROM trouble_looks)").Scan(&looked)
		if err == nil && !looked {
			err = fmt.Errorf("none yet")
		}
		return err
	})
	for table, rows := range contents() {
		if rows != before[table] {
			t.Errorf("a server alone changed %s: leave it out in scripts/den.sh, if it holds nothing to keep", table)
		}
	}
}
