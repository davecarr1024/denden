package codex_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/codex"
	"github.com/davecarr1024/denden/internal/model"
	"github.com/davecarr1024/denden/internal/testkit/eventually"
	"github.com/davecarr1024/denden/internal/work"
)

// room is a reply about a plan of which little is used.
const room = `{"id":2,"result":{"rateLimits":{"primary":{"usedPercent":3}}}}`

// program returns a CLI whose program is a shell script. Asked about the plan,
// it notes what it was asked in $OUT/asked and replies. Asked a question, it
// runs the script, which leaves what a test wants to see in $OUT.
func program(t *testing.T, quota, script string) (cli codex.CLI, out string) {
	t.Helper()
	out = t.TempDir()
	if err := os.WriteFile(filepath.Join(out, "quota.json"), []byte(quota+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	text := "#!/bin/sh\nOUT='" + out + `'
if [ "$1" = app-server ]; then
	for line in 1 2 3; do read -r request; echo "$request" >>"$OUT/asked"; done
	cat "$OUT/quota.json"
	exec sleep 60
fi
` + script
	path := filepath.Join(out, "codex")
	// A program that another test starts at this moment would inherit the open
	// file, and Linux refuses to run a file that anyone is still writing.
	syscall.ForkLock.RLock()
	err := os.WriteFile(path, []byte(text), 0o700)
	syscall.ForkLock.RUnlock()
	if err != nil {
		t.Fatal(err)
	}
	return codex.CLI{Program: path, Model: "made-up", Charge: 7}, out
}

func recording(t *testing.T, name string) string {
	t.Helper()
	text, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(text))
}

// replaying prints a recording and then exits with a code.
func replaying(t *testing.T, name, code string) codex.CLI {
	t.Helper()
	path, err := filepath.Abs(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	cli, _ := program(t, room, "cat >/dev/null; cat '"+path+"'; exit "+code)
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

func TestAnAnswerComesWithItsTokensAndCharge(t *testing.T) {
	t.Parallel()
	answer, err := replaying(t, "answer.jsonl", "0").Ask(t.Context(), "?", "{}")

	if err != nil || string(answer.Output) != `{"contradictions":[]}` || answer.Models != nil {
		t.Errorf("answer %s by %q, %v", answer.Output, answer.Models, err)
	}
	want := &taskv1.Usage{
		Microdollars: 7, InputTokens: 1200, OutputTokens: 40,
		CachedInputTokens: proto.Int64(200), CacheWriteInputTokens: proto.Int64(0), ReasoningTokens: proto.Int64(10),
	}
	if !proto.Equal(answer.Usage, want) {
		t.Errorf("usage = %v, want %v", answer.Usage, want)
	}
}

func TestARefusedToolDoesNotSpoilTheAnswer(t *testing.T) {
	t.Parallel()
	answer, err := replaying(t, "refused-tools.jsonl", "0").Ask(t.Context(), "?", "{}")
	if err != nil || len(answer.Output) == 0 {
		t.Errorf("answer %s, %v", answer.Output, err)
	}
}

func TestTheProgramGetsTheQuestionAndCanDoNothingElse(t *testing.T) {
	t.Setenv("DENDEN_DATABASE_URL", "postgres://secret")
	t.Setenv("DENDEN_WORKER_SECRET", "secret")
	t.Setenv("OPENAI_API_KEY", "secret")
	t.Setenv("CODEX_API_KEY", "secret")
	t.Setenv("CODEX_HOME", "/the/login")
	cli, out := program(t, room, `cat >$OUT/question; env >$OUT/env; pwd >$OUT/folder; ls -A | wc -l >$OUT/files
previous=
for a in "$@"; do
	echo "[$a]"
	[ "$previous" = --output-schema ] && cp "$a" $OUT/schema
	case $a in model_instructions_file=*) f=${a#*=\"}; cp "${f%\"}" $OUT/instructions ;; esac
	previous=$a
done >$OUT/args
cat '`+filepath.Join(must(t, os.Getwd), "testdata", "answer.jsonl")+`'`)

	if _, err := cli.Ask(t.Context(), "is it?", `{"type":"object"}`); err != nil {
		t.Fatal(err)
	}

	if got := read(t, out, "question"); got != "is it?" {
		t.Errorf("question = %q", got)
	}
	args := strings.ReplaceAll(read(t, out, "args"), "\n", "")
	for _, want := range []string{
		"[exec]", "[--json]", "[--ephemeral]", "[--ignore-user-config]", "[--sandbox][read-only]",
		"[--web-search][disabled]", "[--no-subagents]", "[--model][made-up]", `[-c][approval_policy="never"]`, `[-c][model_reasoning_effort="high"]`,
		"[--disable][shell_tool]", "[--disable][unified_exec]", "[--disable][code_mode_host]", "[--disable][view_image]",
	} {
		if !strings.Contains(args, want) {
			t.Errorf("arguments %s do not have %s", args, want)
		}
	}
	if got := read(t, out, "schema"); got != `{"type":"object"}` {
		t.Errorf("schema = %q", got)
	}
	if got := read(t, out, "instructions"); !strings.Contains(got, "Answer only") {
		t.Errorf("instructions = %q", got)
	}
	env := read(t, out, "env")
	if strings.Contains(env, "secret") || !strings.Contains(env, "CODEX_HOME=/the/login") {
		t.Errorf("environment = %s, want the login and no secret", env)
	}
	if strings.TrimSpace(read(t, out, "files")) != "0" {
		t.Error("the program started in a folder that has files")
	}
	if _, err := os.Stat(strings.TrimSpace(read(t, out, "folder"))); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the folder was left behind: %v", err)
	}
	if asked := read(t, out, "asked"); !strings.Contains(asked, `"account/rateLimits/read"`) {
		t.Errorf("about the plan, the program was asked %s", asked)
	}
}

func must[T any](t *testing.T, get func() (T, error)) T {
	t.Helper()
	value, err := get()
	if err != nil {
		t.Fatal(err)
	}
	return value
}

func TestWhatWentWrongDecidesWhatTheTaskDoes(t *testing.T) {
	t.Parallel()
	failing := func(script string) codex.CLI {
		cli, _ := program(t, room, "cat >/dev/null; "+script)
		return cli
	}
	completed := `echo '{"type":"turn.completed","usage":{}}'`
	for _, test := range []struct {
		name string
		cli  codex.CLI
		want string
		// postponed says that the task waits, and has used nothing.
		postponed bool
	}{
		{"usage limit", replaying(t, "usage-limit.jsonl", "1"), "usage limit to reset", true},
		{"bad login", replaying(t, "bad-login.jsonl", "1"), "login works", true},
		{"no login", failing("cat '" + filepath.Join(must(t, os.Getwd), "testdata", "no-login.stderr") + "' >&2; exit 1"), "login works", true},
		{"high demand", replaying(t, "high-demand.jsonl", "1"), "high demand", false},
		{"a tool that ran", failing(`echo '{"type":"item.completed","item":{"type":"command_execution"}}'; ` + completed), "not to have: command_execution", false},
		{"a new kind of item", failing(`echo '{"type":"item.started","item":{"type":"something_new"}}'; ` + completed), "not to have: something_new", false},
		{"a kind that looks like a credential", failing(`echo '{"type":"item.completed","item":{"type":"sk-made-up-1"}}'; ` + completed), "not to have: [removed]", false},
		{"an item without a kind", failing(`echo '{"type":"item.completed","item":{}}'; ` + completed), "not to have: an item without a kind", false},
		{"no kind after a tool", failing(`echo '{"type":"item.started","item":{"type":"command_execution"}}'; echo '{"type":"item.completed"}'; ` + completed), "not to have: command_execution", false},
		{"no answer", failing(completed), "no answer in the requested form", false},
		{"not JSON", failing(`echo '{"type":"item.completed","item":{"type":"agent_message","text":"hello"}}'; ` + completed), "no answer in the requested form", false},
		{"an unfinished turn", failing("exit 0"), "stopped before it answered", false},
		{"broken program", failing("echo first >&2; echo 'no such option' >&2; exit 2"), "exit status 2: no such option", false},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			answer, err := test.cli.Ask(t.Context(), "?", "{}")

			if err == nil || !strings.Contains(err.Error(), test.want) || answer.Output != nil {
				t.Fatalf("answer %s, error = %v, want %q", answer.Output, err, test.want)
			}
			var postponement *work.Postponement
			if errors.As(err, &postponement) != test.postponed {
				t.Fatalf("error is a %T", err)
			}
			// Another plan need not wait for this one's limit or login.
			if test.postponed && !postponement.Unavailable {
				t.Error("the other plan would wait for this one")
			}
			charged := int64(7)
			if test.postponed {
				charged = 0
			}
			if answer.Usage.GetMicrodollars() != charged {
				t.Errorf("usage = %v, want a charge of %d", answer.Usage, charged)
			}
		})
	}
}

func TestWhatTheProgramSaysIsCutShortAndCarriesNoCredential(t *testing.T) {
	t.Parallel()
	cli, _ := program(t, room, `cat >/dev/null; printf 'bad key sk-made-up-1 and eyJh.eyJi.c2ln %02000d' 0 >&2; exit 1`)

	_, err := cli.Ask(t.Context(), "?", "{}")

	if got := err.Error(); strings.Contains(got, "made-up-1") || strings.Contains(got, "eyJ") || len(got) > 600 {
		t.Errorf("error = %d bytes: %s", len(got), got)
	}
}

func TestOnlyTheBeginningOfALongOutputIsKept(t *testing.T) {
	t.Parallel()
	cli, _ := program(t, room, `cat >/dev/null; head -c 5000000 /dev/zero; echo '{"type":"turn.completed"}'`)
	if _, err := cli.Ask(t.Context(), "?", "{}"); err == nil {
		t.Error("an answer was read past the limit")
	}
}

func TestAnUnwantedQuestionStopsTheProgramAndWhatItStarted(t *testing.T) {
	t.Parallel()
	cli, out := program(t, room, "sleep 60 & echo $! >$OUT/child.new; mv $OUT/child.new $OUT/child; wait")
	ctx, cancel := context.WithCancelCause(t.Context())
	unwanted := errors.New("nobody needs this")
	result := make(chan error, 1)
	go func() {
		_, err := cli.Ask(ctx, "?", "{}")
		result <- err
	}()
	eventually.Within(t, 10*time.Second, "the program to start", func() error {
		_, err := os.Stat(filepath.Join(out, "child"))
		return err
	})

	cancel(unwanted)

	if err := eventually.Receive(t, 10*time.Second, "the program to stop", result); !errors.Is(err, unwanted) {
		t.Errorf("error = %v, want %v", err, unwanted)
	}
	child, err := strconv.Atoi(strings.TrimSpace(read(t, out, "child")))
	if err != nil {
		t.Fatal(err)
	}
	eventually.Within(t, 10*time.Second, "what the program started to stop", func() error {
		// A stopped process may stay until its new parent collects it.
		status, err := os.ReadFile("/proc/" + strconv.Itoa(child) + "/stat")
		if err == nil && !strings.Contains(string(status), ") Z ") {
			return errors.New("it still runs")
		}
		return nil
	})
}

func TestTheModelIsNotAskedWithoutRoomInThePlan(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		quota   string
		ceiling int
		want    string
	}{
		"over the default":        {recording(t, "rate-limits.json"), 0, "stops at 80%"},
		"over a chosen one":       {recording(t, "rate-limits.json"), 42, "stops at 42%"},
		"no login":                {recording(t, "no-login.json"), 0, "login works"},
		"an API key":              {recording(t, "api-key.json"), 0, "login works"},
		"no usage":                {`{"id":2,"error":{"message":"failed to fetch codex rate limits: 500"}}`, 0, "how full the ChatGPT plan is"},
		"no numbers":              {`{"id":2,"result":{"rateLimits":{"primary":{},"secondary":null}}}`, 0, "how full it is"},
		"one window unknown":      {`{"id":2,"result":{"rateLimits":{"primary":{"usedPercent":3},"secondary":{}}}}`, 0, "how full it is"},
		"no windows":              {`{"id":2,"result":{}}`, 0, "how full it is"},
		"not allowed":             {`{"id":2,"result":{"ordinaryUsageAllowed":false}}`, 0, "stops at 80%"},
		"a limit was reached":     {`{"id":2,"result":{"rateLimits":{"rateLimitReachedType":"rate_limit_reached"}}}`, 0, "stops at 80%"},
		"spending stopped":        {`{"id":2,"result":{"rateLimits":{"spendControlReached":true,"primary":{"usedPercent":1}}}}`, 0, "stops at 80%"},
		"reached beside the list": {`{"id":2,"result":{"rateLimits":{"rateLimitReachedType":"rate_limit_reached"},"rateLimitsByLimitId":{"codex":{"primary":{"usedPercent":3}}}}}`, 0, "stops at 80%"},
		"stopped beside the list": {`{"id":2,"result":{"rateLimits":{"spendControlReached":true},"rateLimitsByLimitId":{"codex":{"primary":{"usedPercent":3}}}}}`, 0, "stops at 80%"},
		"ceiling too high":        {room, 91, "from 1 to 90 percent"},
		"ceiling below zero":      {room, -1, "from 1 to 90 percent"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			cli, out := program(t, test.quota, "touch $OUT/asked-a-model")
			cli.Ceiling = test.ceiling

			answer, err := cli.Ask(t.Context(), "?", "{}")

			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Errorf("error = %v, want %q", err, test.want)
			}
			// A login refused before the program starts holds only this plan too.
			var postponement *work.Postponement
			if test.want == "login works" && (!errors.As(err, &postponement) || !postponement.Unavailable) {
				t.Errorf("error = %#v, want one that holds only this plan", err)
			}
			if !proto.Equal(answer.Usage, &taskv1.Usage{}) {
				t.Errorf("usage = %v, want none", answer.Usage)
			}
			if _, err := os.Stat(filepath.Join(out, "asked-a-model")); err == nil {
				t.Error("the model was asked")
			}
		})
	}
}

func TestEveryWindowOfThePlanIsReported(t *testing.T) {
	t.Parallel()
	// Lines that are not the reply are passed over.
	cli, _ := program(t, "warning\n{\"method\":\"configWarning\"}\n"+recording(t, "rate-limits.json"), "")

	windows, err := cli.Quota(t.Context())

	var used []int
	var resets []int64
	for _, window := range windows {
		used, resets = append(used, window.UsedPercent), append(resets, window.Resets.Unix())
	}
	if err != nil || !slices.Equal(used, []int{42, 83}) || !slices.Equal(resets, []int64{1798430000, 1798800000}) {
		t.Errorf("windows = %v, %v", windows, err)
	}
}

func TestWindowsAreNamedByHowLongTheyAre(t *testing.T) {
	t.Parallel()
	cli, _ := program(t, `{"id":2,"result":{"rateLimitsByLimitId":{"codex":{"primary":{"usedPercent":1,"windowDurationMins":300},"secondary":{"usedPercent":2,"windowDurationMins":10080}},"other":{"primary":{"usedPercent":3,"windowDurationMins":60},"secondary":{"usedPercent":4}}}}}`, "")

	windows, err := cli.Quota(t.Context())

	var names []string
	for _, window := range windows {
		names = append(names, window.Name)
	}
	want := []string{"5-hour", "weekly", "other 60-minute", "other window"}
	if err != nil || !slices.Equal(names, want) {
		t.Errorf("names = %q, %v; want %q", names, err, want)
	}
}

func TestAProgramThatCannotSayPostpones(t *testing.T) {
	t.Parallel()
	for name, path := range map[string]string{"missing": "/no/such/program", "silent": "/bin/true"} {
		_, err := codex.CLI{Program: path}.Quota(t.Context())
		var postponement *work.Postponement
		if !errors.As(err, &postponement) {
			t.Errorf("%s: error = %v", name, err)
		}
	}
}

func TestAnUnwantedQuestionIsNotAPostponement(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancelCause(t.Context())
	unwanted := errors.New("nobody needs this")
	cancel(unwanted)
	if _, err := (codex.CLI{Program: "/bin/true"}).Quota(ctx); !errors.Is(err, unwanted) {
		t.Errorf("error = %v, want %v", err, unwanted)
	}
}

func TestNothingIsAskedWithoutAFolderOfItsOwn(t *testing.T) {
	cli, out := program(t, room, "touch $OUT/asked-a-model")
	t.Setenv("TMPDIR", filepath.Join(out, "absent"))
	_, err := cli.Ask(t.Context(), "?", "{}")
	if _, started := os.Stat(filepath.Join(out, "asked-a-model")); err == nil || started == nil {
		t.Errorf("error = %v; want an error before the model is asked", err)
	}
}

func TestAProgramThatGoesBeforeItsQuestionIsNotCharged(t *testing.T) {
	t.Parallel()
	cli, out := program(t, room, "")
	// The program is gone once it has said how full the plan is.
	path := filepath.Join(out, "codex")
	text := strings.Replace(read(t, path), `cat "$OUT/quota.json"`, `rm "$0"; cat "$OUT/quota.json"`, 1)
	syscall.ForkLock.RLock()
	err := os.WriteFile(path, []byte(text), 0o700)
	syscall.ForkLock.RUnlock()
	if err != nil {
		t.Fatal(err)
	}

	answer, err := cli.Ask(t.Context(), "?", "{}")

	if err == nil || !strings.Contains(err.Error(), "start Codex") || !proto.Equal(answer.Usage, &taskv1.Usage{}) {
		t.Errorf("usage %v, %v; want nothing used", answer.Usage, err)
	}
}

func TestAnswersAreRecordedUnderTheModelsName(t *testing.T) {
	t.Parallel()
	cli := codex.CLI{Model: "made-up", Charge: 7}
	if cli.Name() != "codex/made-up" || cli.MaxMicrodollars() != 7 {
		t.Errorf("name %q, cost %d", cli.Name(), cli.MaxMicrodollars())
	}
}

func TestEveryReadingOfThePlanIsReported(t *testing.T) {
	t.Parallel()
	cli, _ := program(t, room, "exit 1")
	cli.Turn = &sync.Mutex{}
	reported := make(chan []model.Window, 10)
	cli.Report = func(_ context.Context, windows []model.Window) { reported <- windows }
	ctx, stop := context.WithCancel(t.Context())
	done := make(chan struct{})

	go func() {
		defer close(done)
		cli.Watch(ctx, time.Millisecond, func(err error) { t.Error(err) })
	}()

	first, second := <-reported, <-reported
	stop()
	<-done
	if len(first) == 0 || first[0].Name == "" || !slices.Equal(first, second) {
		t.Errorf("reported %v and %v", first, second)
	}
}

func TestAReadingThatFailsIsSaidAndTriedAgain(t *testing.T) {
	t.Parallel()
	cli := codex.CLI{Program: "/no/such/program"}
	ctx, stop := context.WithCancel(t.Context())
	failures := 0

	cli.Watch(ctx, time.Millisecond, func(error) {
		if failures++; failures == 2 {
			stop()
		}
	})

	if failures != 2 {
		t.Errorf("failed %d times", failures)
	}
}
