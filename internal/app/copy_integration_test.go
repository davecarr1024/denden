//go:build integration

package app_test

import (
	"strings"
	"testing"

	"google.golang.org/protobuf/proto"

	"github.com/davecarr1024/denden/internal/config"
	"github.com/davecarr1024/denden/internal/testkit/dbtest"
	"github.com/davecarr1024/denden/internal/testkit/knowledgetest"
	"github.com/davecarr1024/denden/internal/testkit/servertest"
)

// This loses one machine and goes on with another: all that is left is the copy.
func TestAnEmptyDenKnowsAgainWhatWasCopied(t *testing.T) {
	t.Parallel()
	lost, dir := dbtest.URL(dbtest.New(t)), t.TempDir()
	before := knowledgetest.In(t, servertest.Start(t, lost).Knowledge)
	before.Put(knowledgetest.Request("made-up/rule", 0, "first"))
	before.Put(knowledgetest.Request("made-up/rule", 1, "second", knowledgetest.Link("about", "made-up/project")))
	if code, logs := run(t, env{config.DatabaseURL: lost}, "knowledge-copy", dir); code != 0 {
		t.Fatalf("the copy exited with %d:\n%s", code, logs)
	}
	url := dbtest.URL(dbtest.New(t))
	server := servertest.Start(t, url)

	code, logs := run(t, env{config.DatabaseURL: url}, "knowledge-restore", dir)

	if code != 0 || len(logs.Find("done", servertest.Fields{"command": "knowledge-restore", "versions": 2.0})) != 1 {
		t.Fatalf("the restore exited with %d:\n%s", code, logs)
	}
	after := knowledgetest.In(t, server.Knowledge)
	after.ExpectVersions("made-up/rule", 2)
	for version := range int32(3) {
		if got, want := after.Get("made-up/rule", version), before.Get("made-up/rule", version); !proto.Equal(got, want) {
			t.Errorf("version %d is\n%v\nwant\n%v", version, got, want)
		}
	}
}

func TestACopyThatFailsSaysWhy(t *testing.T) {
	t.Parallel()
	url := dbtest.URL(dbtest.New(t))
	const token = "ghp_abcdefghijklmnopqrstuvwx"
	knowledgetest.In(t, servertest.Start(t, url).Knowledge).Put(knowledgetest.Request("made-up/leak", 0, token))
	for _, test := range []struct {
		name, command string
		env           env
		want          string
	}{
		{"no settings", "knowledge-copy", nil, "set DENDEN_DATABASE_URL"},
		{"malformed database URL", "knowledge-restore", env{config.DatabaseURL: "postgres://%zz"}, "database URL is not valid"},
		{"a token", "knowledge-copy", env{config.DatabaseURL: url}, "version 1 of made-up/leak holds what looks like a key or token"},
		{"no copy", "knowledge-restore", env{config.DatabaseURL: url}, "this is no finished copy"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			code, logs := run(t, test.env, test.command, t.TempDir())
			if code != 1 || !strings.Contains(logs.String(), test.want) || strings.Contains(logs.String(), token) {
				t.Errorf("exit code %d, logs %s; want 1, %q and no token", code, logs, test.want)
			}
		})
	}
}
