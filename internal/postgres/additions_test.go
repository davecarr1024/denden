package postgres_test

import (
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/davecarr1024/denden/internal/postgres"
)

// settled is the last migration that was written before the rule below.
const settled = 14

// needsAStop names the migrations since then that an older server cannot live with.
// Den has to be stopped for the release that brings one.
var needsAStop []string

var (
	comment  = regexp.MustCompile(`(?m)--.*$`)
	newTable = regexp.MustCompile(`^CREATE TABLE (?:IF NOT EXISTS )?(\w+) `)
	index    = regexp.MustCompile(`^CREATE (UNIQUE )?INDEX (?:IF NOT EXISTS )?\w+ ON (\w+) `)
	insert   = regexp.MustCompile(`^INSERT INTO (\w+) `)
	alter    = regexp.MustCompile(`^ALTER TABLE (\w+) (.*)$`)
)

// refused returns the statements that an older server could not live with, on a
// database that a newer one has migrated. It reads less SQL than PostgreSQL does,
// and refuses what it does not know.
func refused(sql string) []string {
	var statements, wrong []string
	for statement := range strings.SplitSeq(comment.ReplaceAllString(sql, ""), ";") {
		if words := strings.Fields(statement); len(words) > 0 {
			statements = append(statements, strings.Join(words, " "))
		}
	}
	var created []string
	for _, statement := range statements {
		upper := strings.ToUpper(statement)
		// Keywords are matched in capitals, and names as written.
		as := func(pattern *regexp.Regexp) []string {
			if at := pattern.FindStringSubmatchIndex(upper); at != nil {
				var parts []string
				for i := 0; i < len(at); i += 2 {
					part := ""
					if at[i] >= 0 {
						part = statement[at[i]:at[i+1]]
					}
					parts = append(parts, part)
				}
				return parts
			}
			return nil
		}
		ok := false
		if m := as(newTable); m != nil {
			// A reference would stop an older server from removing what is referred to.
			ok = !strings.Contains(upper, "REFERENCES")
			created = append(created, m[1])
		} else if m := as(index); m != nil {
			ok = m[1] == "" || slices.Contains(created, m[2])
		} else if m := as(insert); m != nil {
			ok = slices.Contains(created, m[1])
		} else if m := as(alter); m != nil {
			ok = slices.Contains(created, m[1]) || onlyAddsColumns(strings.ToUpper(m[2]))
		}
		if !ok {
			wrong = append(wrong, statement)
		}
	}
	return wrong
}

// onlyAddsColumns says whether each part adds a column that an older server may
// leave out when it writes a row.
func onlyAddsColumns(parts string) bool {
	depth, start := 0, 0
	var clauses []string
	for i, c := range parts {
		switch {
		case c == '(':
			depth++
		case c == ')':
			depth--
		case c == ',' && depth == 0:
			clauses = append(clauses, parts[start:i])
			start = i + 1
		}
	}
	for _, clause := range append(clauses, parts[start:]) {
		clause = strings.TrimSpace(clause)
		if !strings.HasPrefix(clause, "ADD COLUMN ") ||
			strings.Contains(clause, "NOT NULL") && !strings.Contains(clause, " DEFAULT ") {
			return false
		}
		for _, limit := range []string{"UNIQUE", "PRIMARY KEY", "REFERENCES", "CHECK"} {
			if strings.Contains(clause, limit) {
				return false
			}
		}
	}
	return true
}

// Den goes on serving with the older server on the same data, so a migration only
// adds. One that must do otherwise needs an upgrade that stops Den: see
// docs/design.md.
func TestMigrationsOnlyAdd(t *testing.T) {
	t.Parallel()
	for _, m := range postgres.Migrations() {
		if m.Version <= settled || slices.Contains(needsAStop, m.Name) {
			continue
		}
		for _, statement := range refused(m.SQL) {
			t.Errorf("%s: an older server could not live with %q", m.Name, statement)
		}
	}
}

func TestWhatAMigrationMayDo(t *testing.T) {
	t.Parallel()
	for sql, want := range map[string]int{
		"-- DROP TABLE a;\nCREATE TABLE a (b int NOT NULL);\nCREATE UNIQUE INDEX i ON a (b); INSERT INTO a VALUES (1);":  0,
		"ALTER TABLE tasks ADD COLUMN a text, ADD COLUMN b numeric(9,2) NOT NULL DEFAULT 0; CREATE INDEX i ON tasks (a)": 0,
		"alter table tasks add column a text not null default ''":                                                        0,
		"DROP TABLE tasks":                                                 1,
		"ALTER TABLE tasks DROP COLUMN human":                              1,
		"ALTER TABLE tasks RENAME COLUMN human TO person":                  1,
		"ALTER TABLE tasks ADD COLUMN a text NOT NULL":                     1,
		"ALTER TABLE tasks ADD COLUMN a text, ALTER COLUMN b SET NOT NULL": 1,
		"ALTER TABLE tasks ADD COLUMN a text UNIQUE":                       1,
		"CREATE UNIQUE INDEX i ON tasks (human)":                           1,
		"CREATE TABLE a (task text REFERENCES tasks)":                      1,
		"INSERT INTO tasks VALUES (1); UPDATE tasks SET human = false":     2,
	} {
		if got := refused(sql); len(got) != want {
			t.Errorf("%q: refused %q, want %d", sql, got, want)
		}
	}
}
