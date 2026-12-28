package claude_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/claude"
	"github.com/davecarr1024/denden/internal/testkit/eventually"
	"github.com/davecarr1024/denden/internal/work"
)

// program returns a CLI whose program is a shell script. The script runs in a
// folder of its own, so it leaves what a test wants to see in $OUT.
func program(t *testing.T, script string) (cli claude.CLI, out string) {
	t.Helper()
	out = t.TempDir()
	path := filepath.Join(out, "claude")
	// A program that another test starts at this moment would inherit the open
	// file, and Linux refuses to run a file that anyone is still writing.
	syscall.ForkLock.RLock()
	err := os.WriteFile(path, []byte("#!/bin/sh\nOUT='"+out+"'\n"+script), 0o700)
	syscall.ForkLock.RUnlock()
	if err != nil {
		t.Fatal(err)
	}
	return claude.CLI{Program: path, Model: "haiku", Budget: 500_000}, out
}

// replaying answers with a recording and then exits with a code.
func replaying(t *testing.T, recording, code string) claude.CLI {
	t.Helper()
	path, err := filepath.Abs(filepath.Join("testdata", recording))
	if err != nil {
		t.Fatal(err)
	}
	cli, _ := program(t, "cat >/dev/null; cat '"+path+"'; exit "+code)
	return cli
}

func read(t *testing.T, parts ...string) string {
	t.Helper()
	text, err := os.ReadFile(filepath.Join(parts...))
	if err != nil {
		t.Fatal(err)
	}
	return string(text)
}

func TestAnAnswerComesWithItsCost(t *testing.T) {
	cli := replaying(t, "answer.json", "0")

	got, err := cli.Ask(t.Context(), "anything?", "{}")
	answer, usage := got.Output, got.Usage

	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(strings.Fields(string(answer)), ""); got != `{"contradictions":[]}` {
		t.Errorf("answer = %s", got)
	}
	// The recording cost $0.0003604, which is rounded up.
	want := &taskv1.Usage{Microdollars: 361, InputTokens: 1253, OutputTokens: 220}
	if !proto.Equal(usage, want) {
		t.Errorf("usage = %v, want %v", usage, want)
	}
}

// UNCONFIRMED: the recordings have no modelUsage, so these answers and the model
// names in them are written here. No live answer that has it was recorded.
func TestUsageNamesTheModelsThatAnswered(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		modelUsage        string
		exact, unresolved []string
	}{
		"dated, sorted":            {`{"claude-sonnet-9-20990102":{"costUSD":1},"claude-haiku-9-20990101":{}}`, []string{"claude-haiku-9-20990101", "claude-sonnet-9-20990102"}, nil},
		"undated, no canonical":    {`{"claude-haiku-4-5":{}}`, nil, []string{"claude-haiku-4-5"}},
		"undated, with canonical":  {`{"claude-haiku-4-5":{"canonicalModel":"claude-haiku-4-5-20251001"}}`, []string{"claude-haiku-4-5-20251001"}, nil},
		"another undated":          {`{"claude-sonnet-4-6":{}}`, nil, []string{"claude-sonnet-4-6"}},
		"canonical without a date": {`{"claude-sonnet-4-6":{"canonicalModel":"claude-sonnet-4-6"}}`, []string{"claude-sonnet-4-6"}, nil},
		"an alias with canonical":  {`{"haiku":{"canonicalModel":"claude-haiku-9"}}`, []string{"claude-haiku-9"}, nil},
		"a dated name is kept":     {`{"claude-haiku-9-20990101":{"canonicalModel":"claude-haiku-9"}}`, []string{"claude-haiku-9-20990101"}, nil},
		"aliases and nothing":      {`{"sonnet":{},"claude-haiku-latest":{}}`, nil, []string{"claude-haiku-latest", "sonnet"}},
		"the same model twice":     {`{"haiku":{"canonicalModel":"claude-haiku-9-20990101"},"claude-haiku-9-20990101":{}}`, []string{"claude-haiku-9-20990101"}, nil},
		"odd entries":              {`{"opus":7,"haiku":{"canonicalModel":5},"":{}}`, nil, []string{"haiku", "opus"}},
		"missing":                  {``, nil, nil},
		"null":                     {`null`, nil, nil},
		"not an object":            {`["claude-haiku-9"]`, nil, nil},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			field := ""
			if test.modelUsage != "" {
				field = `,"modelUsage":` + test.modelUsage
			}
			cli, _ := program(t, `cat >/dev/null; echo '{"structured_output":{},"total_cost_usd":0`+field+`}'`)

			answer, err := cli.Ask(t.Context(), "?", "{}")
			usage := answer.Usage

			if err != nil || !slices.Equal(usage.GetModels(), test.exact) || !slices.Equal(usage.GetUnresolvedModels(), test.unresolved) {
				t.Errorf("models = %q and %q, %v; want %q and %q",
					usage.GetModels(), usage.GetUnresolvedModels(), err, test.exact, test.unresolved)
			}
		})
	}
}

// Without a cost there is no usage to report, but the answer still says who gave it.
func TestAnAnswerWithoutACostNamesItsModels(t *testing.T) {
	t.Parallel()
	cli, _ := program(t, `cat >/dev/null; echo '{"structured_output":{},"modelUsage":{"claude-haiku-9-20990101":{},"haiku":{}}}'`)

	answer, err := cli.Ask(t.Context(), "?", "{}")

	if err != nil || answer.Usage != nil || !slices.Equal(answer.Models, []string{"claude-haiku-9-20990101", "haiku"}) {
		t.Errorf("usage = %v, models = %q, %v", answer.Usage, answer.Models, err)
	}
}

func TestTheProgramGetsTheQuestionAndNothingElse(t *testing.T) {
	t.Setenv("DENDEN_DATABASE_URL", "postgres://secret")
	t.Setenv("CLAUDE_CODE_OAUTH_TOKEN", "login")
	cli, out := program(t, `cat >$OUT/question; env >$OUT/env; pwd >$OUT/folder; ls -A | wc -l >$OUT/files
for a in "$@"; do echo "[$a]"; done >$OUT/args; echo '{"structured_output":{}}'`)

	if _, err := cli.Ask(t.Context(), "is it?", `{"type":"object"}`); err != nil {
		t.Fatal(err)
	}

	if got := read(t, out, "question"); got != "is it?" {
		t.Errorf("question = %q", got)
	}
	args := strings.ReplaceAll(read(t, out, "args"), "\n", "")
	for _, want := range []string{
		"[--print]", "[--tools][]", "[--setting-sources][]", "[--strict-mcp-config]", "[--no-session-persistence]",
		"[--model][haiku]", `[--json-schema][{"type":"object"}]`,
		"[--max-budget-usd][0.250000]", // Half, because the program can overrun.
	} {
		if !strings.Contains(args, want) {
			t.Errorf("arguments %s do not have %s", args, want)
		}
	}
	env := read(t, out, "env")
	if strings.Contains(env, "secret") || !strings.Contains(env, "CLAUDE_CODE_OAUTH_TOKEN=login") {
		t.Errorf("environment = %s, want the login and no other secret", env)
	}
	if strings.TrimSpace(read(t, out, "files")) != "0" {
		t.Error("the program started in a folder that has files")
	}
	if _, err := os.Stat(strings.TrimSpace(read(t, out, "folder"))); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the folder was left behind: %v", err)
	}
}

func TestWhatWentWrongDecidesWhatTheTaskDoes(t *testing.T) {
	t.Parallel()
	limited, _ := program(t, `cat >/dev/null; echo '{"is_error":true,"total_cost_usd":0,"subtype":"success","result":"You have hit your session limit"}'; exit 1`)
	silent, _ := program(t, `cat >/dev/null; echo '{"subtype":"success","result":"hello"}'`)
	overloaded, _ := program(t, `cat >/dev/null; echo '{"is_error":true,"api_error_status":529,"result":"Overloaded"}'; exit 1`)
	loggedOut, _ := program(t, `cat >/dev/null; echo '{"is_error":true,"total_cost_usd":0,"result":"Not logged in \u00b7 Please run /login"}'; exit 1`)
	limitedByStatus, _ := program(t, `cat >/dev/null; echo '{"is_error":true,"total_cost_usd":0,"api_error_status":429,"result":"Slow down"}'; exit 1`)
	broken, _ := program(t, `cat >/dev/null; echo 'first line' >&2; echo 'no such option' >&2; exit 2`)

	for _, test := range []struct {
		name string
		cli  claude.CLI
		want string
		kind any
	}{
		{"usage limit", limited, "usage limit to reset", new(*work.Postponement)},
		{"too many requests", limitedByStatus, "usage limit to reset", new(*work.Postponement)},
		{"no login", loggedOut, "login works", new(*work.Postponement)},
		{"bad login", replaying(t, "bad-login.json", "1"), "login works", new(*work.Postponement)},
		{"over budget", replaying(t, "over-budget.json", "1"), "more than one attempt may spend", new(*work.Failure)},
		{"no structured answer", silent, "no answer in the requested form", nil},
		{"overloaded", overloaded, "Overloaded", nil},
		{"broken program", broken, "exit status 2", nil},
		{"missing program", claude.CLI{Program: "/no/such/program"}, "no such file", nil},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			answer, err := test.cli.Ask(t.Context(), "?", "{}")
			usage := answer.Usage
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("error = %v, want %q", err, test.want)
			}
			var postponement *work.Postponement
			var failure *work.Failure
			_, wantPostponement := test.kind.(**work.Postponement)
			_, wantFailure := test.kind.(**work.Failure)
			if wantPostponement && (usage == nil || usage.Microdollars != 0) {
				t.Errorf("usage = %v, want zero, or the task would still hold its budget when it is tried again", usage)
			}
			if errors.As(err, &postponement) != wantPostponement || errors.As(err, &failure) != wantFailure {
				t.Errorf("error is a %T, want %T", err, test.kind)
			}
		})
	}
}

func TestMoneySpentOnAFailureIsReported(t *testing.T) {
	t.Parallel()
	answer, _ := replaying(t, "over-budget.json", "1").Ask(t.Context(), "?", "{}")
	if usage := answer.Usage; usage.GetMicrodollars() != 904 {
		t.Errorf("usage = %v, want 904 microdollars", usage)
	}
}

func TestAnUnwantedQuestionStopsTheProgram(t *testing.T) {
	t.Parallel()
	cli, out := program(t, "touch $OUT/started; exec sleep 60")
	ctx, cancel := context.WithCancelCause(t.Context())
	unwanted := errors.New("nobody needs this")
	result := make(chan error, 1)
	go func() {
		_, err := cli.Ask(ctx, "?", "{}")
		result <- err
	}()
	eventually.Within(t, 10*time.Second, "the program to start", func() error {
		_, err := os.Stat(filepath.Join(out, "started"))
		return err
	})

	cancel(unwanted)

	if err := eventually.Receive(t, 10*time.Second, "the program to stop", result); !errors.Is(err, unwanted) {
		t.Errorf("error = %v, want %v", err, unwanted)
	}
}

func TestAnswersAreRecordedUnderTheModelsName(t *testing.T) {
	t.Parallel()
	cli := claude.CLI{Model: "haiku", Budget: 7}
	if cli.Name() != "claude-code/haiku" || cli.MaxMicrodollars() != 7 {
		t.Errorf("name %q, cost %d", cli.Name(), cli.MaxMicrodollars())
	}
}

func TestNothingRunsWithoutAFolderOfItsOwn(t *testing.T) {
	cli, out := program(t, "touch $OUT/started")
	t.Setenv("TMPDIR", filepath.Join(out, "absent"))
	_, err := cli.Ask(t.Context(), "?", "{}")
	if _, started := os.Stat(filepath.Join(out, "started")); err == nil || started == nil {
		t.Errorf("error = %v, started = %t; want an error before the program starts", err, started == nil)
	}
}

func TestTheCostIsZeroOnlyIfNothingRan(t *testing.T) {
	t.Parallel()
	never, err := claude.CLI{Program: "/no/such/program"}.Ask(t.Context(), "?", "{}")
	usage := never.Usage
	if err == nil || usage == nil || usage.Microdollars != 0 {
		t.Errorf("usage of a program that never started = %v, %v; want zero", usage, err)
	}
	silent, _ := program(t, `cat >/dev/null; echo '{"structured_output":{"a":1}}'`)
	unpriced, err := silent.Ask(t.Context(), "?", "{}")
	answer, usage := unpriced.Output, unpriced.Usage
	if err != nil || usage != nil || string(answer) != `{"a":1}` {
		t.Errorf("answer %s, usage %v, %v; want an answer whose cost is unknown", answer, usage, err)
	}
}

// A run can be paid for before it meets the usage limit.
func TestALimitWithoutACostIsNotFree(t *testing.T) {
	t.Parallel()
	limited, _ := program(t, `cat >/dev/null; echo '{"is_error":true,"api_error_status":429,"result":"Slow down"}'; exit 1`)
	answer, err := limited.Ask(t.Context(), "?", "{}")
	usage := answer.Usage
	var postponement *work.Postponement
	if !errors.As(err, &postponement) || usage != nil {
		t.Errorf("usage %v, %v; want a postponement whose cost is unknown", usage, err)
	}
}
