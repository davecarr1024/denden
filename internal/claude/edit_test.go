package claude_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/davecarr1024/denden/internal/work"
)

// in runs the program in a directory.
func in(dir string) func(context.Context, func(string) *exec.Cmd) error {
	return func(_ context.Context, prepare func(string) *exec.Cmd) error { return prepare(dir).Run() }
}

func TestAnEditorChangesFilesAndCanRunNothing(t *testing.T) {
	t.Parallel()
	cli, out := program(t, `cat >$OUT/question; echo changed >file
for a in "$@"; do echo "[$a]"; done >$OUT/args; echo '{"structured_output":{"title":"x"},"total_cost_usd":0.5}'`)
	dir := t.TempDir()

	answer, err := cli.Edit(t.Context(), "change it", "{}", in(dir))

	if err != nil || string(answer.Output) != `{"title":"x"}` || answer.Usage.GetMicrodollars() != 500_000 {
		t.Errorf("answer = %s, usage = %v, %v", answer.Output, answer.Usage, err)
	}
	if read(t, dir, "file") != "changed\n" || read(t, out, "question") != "change it" {
		t.Error("the program did not get the question or the directory")
	}
	args := strings.ReplaceAll(read(t, out, "args"), "\n", "")
	for _, want := range []string{"[--tools][Read,Edit,Write,Glob,Grep]", "[--restricted]", "[--setting-sources][]", "[--strict-mcp-config]"} {
		if !strings.Contains(args, want) {
			t.Errorf("arguments %s do not have %s", args, want)
		}
	}
	if strings.Contains(args, "--disallowedTools") {
		t.Errorf("arguments %s forbid something, and nothing was denied", args)
	}
}

// forbidden returns what the program is told to refuse when an editor is denied
// something.
func forbidden(t *testing.T, denied ...string) string {
	t.Helper()
	cli, out := program(t, `cat >/dev/null; printf '%s\n' "$@" >$OUT/args; echo '{"structured_output":{},"total_cost_usd":0.5}'`)
	if _, err := cli.Edit(t.Context(), "?", "{}", in(t.TempDir()), denied...); err != nil {
		t.Fatal(err)
	}
	args := strings.Split(read(t, out, "args"), "\n")
	at := slices.Index(args, "--disallowedTools")
	if at < 0 {
		t.Fatalf("arguments %q forbid nothing", args)
	}
	return args[at+1]
}

func TestAnEditorIsRefusedWhatIsDenied(t *testing.T) {
	t.Parallel()
	got := forbidden(t, "docs/a.md", "internal/testkit/", "Makefile")
	if want := "Edit(/internal/testkit/**),Edit(/docs/a.md),Edit(/Makefile)"; got != want {
		t.Errorf("the rules are %s, want %s", got, want)
	}
}

func TestTooManyRulesAreCutFromTheEnd(t *testing.T) {
	t.Parallel()
	var denied []string
	for i := range 10_000 {
		denied = append(denied, fmt.Sprintf("docs/%05d.md", i))
	}

	got := forbidden(t, append(denied, "f/")...)

	// One more rule would be one byte more than an argument can hold.
	rules := strings.Split(got, ",")
	if len(got) != 131_051 || rules[0] != "Edit(/f/**)" || rules[len(rules)-1] != "Edit(/docs/06239.md)" {
		t.Errorf("%d bytes of rules, from %s to %s", len(got), rules[0], rules[len(rules)-1])
	}
}

func TestAnEditSaysWhyItFailed(t *testing.T) {
	t.Parallel()
	refused := errors.New("the patch was refused")
	good, _ := program(t, `cat >/dev/null; echo '{"structured_output":{},"total_cost_usd":0.5}'`)
	limited, _ := program(t, `cat >/dev/null; echo '{"is_error":true,"api_error_status":429,"total_cost_usd":0}'; exit 1`)

	// The program did its work, but the caller does not take it.
	answer, err := good.Edit(t.Context(), "?", "{}", func(ctx context.Context, prepare func(string) *exec.Cmd) error {
		return errors.Join(in(t.TempDir())(ctx, prepare), refused)
	})
	if !errors.Is(err, refused) || answer.Usage.GetMicrodollars() != 500_000 {
		t.Errorf("usage = %v, %v; want the refusal, and what was spent", answer.Usage, err)
	}

	// The caller failed before there was anything to pay for.
	answer, err = good.Edit(t.Context(), "?", "{}", func(context.Context, func(string) *exec.Cmd) error { return refused })
	if !errors.Is(err, refused) || answer.Usage == nil || answer.Usage.Microdollars != 0 {
		t.Errorf("usage = %v, %v; want the refusal, and no cost", answer.Usage, err)
	}

	// The program knows better than its exit code.
	_, err = limited.Edit(t.Context(), "?", "{}", in(t.TempDir()))
	var postponement *work.Postponement
	if !errors.As(err, &postponement) {
		t.Errorf("error = %v, want a postponement", err)
	}
}

func TestWhatTheProgramSaysIsShortAndHoldsNoLogin(t *testing.T) {
	t.Setenv("CLAUDE_CODE_OAUTH_TOKEN", "my-login")
	long := strings.Repeat("x", 600)
	for name, script := range map[string]string{
		"an answer": `echo '{"is_error":true,"result":"my-login sk-ant-oat01-A_b ` + long + `"}'`,
		"no answer": `echo 'my-login sk-ant-oat01-A_b ` + long + `' >&2`,
	} {
		t.Run(name, func(t *testing.T) {
			cli, _ := program(t, "cat >/dev/null; "+script+"; exit 1")
			_, err := cli.Ask(t.Context(), "?", "{}")
			if err == nil {
				t.Fatal("expected an error")
			}
			got := err.Error()
			if strings.Contains(got, "my-login") || strings.Contains(got, "sk-ant") || !strings.Contains(got, "[login] [login] xxx") || len(got) > 650 {
				t.Errorf("error = %s", got)
			}
		})
	}
}

func TestEndlessOutputIsCutOff(t *testing.T) {
	t.Parallel()
	cli, out := program(t, `cat >/dev/null; head -c 5000000 /dev/zero; touch $OUT/finished`)
	if _, err := cli.Ask(t.Context(), "?", "{}"); err == nil {
		t.Error("expected an error")
	}
	if _, err := os.Stat(filepath.Join(out, "finished")); err != nil {
		t.Errorf("the program was not read to its end: %v", err)
	}
}
