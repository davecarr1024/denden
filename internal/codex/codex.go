// Package codex asks questions of the Codex program. The program runs
// unmodified, with the ChatGPT plan login of whoever runs this worker.
package codex

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/config"
	"github.com/davecarr1024/denden/internal/model"
	"github.com/davecarr1024/denden/internal/program"
	"github.com/davecarr1024/denden/internal/work"
)

// PlanName names the plan that the program draws on, for the record of an
// attempt that asks this model.
const PlanName = "codex-plan"

const (
	instructions = "Answer only from the text you are given."
	// limitDelay is how long a task waits after a usage limit was reached or
	// the login was refused.
	limitDelay = 30 * time.Minute
	// answerLimit is how long an answer may take.
	answerLimit = 10 * time.Minute
	// exitDelay is how long the output of the program is still read once the
	// program has ended.
	exitDelay = 5 * time.Second
	// effort is set because reviews and judgments are worth more thought than
	// the program gives them by its own choice.
	effort = `model_reasoning_effort="high"`
)

// disabled are the features of the program that would let it do more than
// answer.
var disabled = []string{
	"apps", "browser_use", "code_mode_host", "computer_use", "goals", "hooks", "image_generation",
	"multi_agent", "plugins", "shell_tool", "sleep_tool", "tool_suggest", "unified_exec", "view_image",
}

// CLI is a model reached through the Codex program.
type CLI struct {
	// Program is the path of the program.
	Program string
	// Model is the name of the model to use.
	Model string
	// Charge is what one answer counts against the cap of a task, in millionths
	// of a dollar. It is not money: the program reports no price, and the plan
	// bills nothing extra.
	Charge int64
	// Ceiling is how much of the plan may be used before the model is no longer
	// asked, in percent. Zero means config.DefaultPlanCeiling, and nothing above
	// config.MaxPlanCeiling is allowed.
	Ceiling int
	// KeptOfWeek is how many points below Ceiling the model is no longer asked
	// in a window of a week, or of a length that the program does not say, which
	// keeps them for what else asks it. A ceiling of that many points or fewer
	// stays as it is.
	KeptOfWeek int
	// Report, if set, gets how full the plan is whenever that is read.
	Report func(context.Context, []model.Window)
	// Turn, if set, lets one run at a time use the login, which the program
	// renews where it keeps it.
	Turn *sync.Mutex
	// Unstored, if set, says whether Report could not store the last reading for a
	// reason that may pass, so that Watch reads again soon.
	Unstored func() bool
}

// Name returns the name under which answers are recorded.
func (c CLI) Name() string { return "codex/" + c.Model }

// MaxMicrodollars returns what one answer counts against a cap.
func (c CLI) MaxMicrodollars() int64 { return c.Charge }

// Ask sends a question and returns an answer that has the given JSON schema. The
// schema must be one that OpenAI takes: every object names all its properties as
// required and allows no others.
//
// The model is asked only while the plan is under its ceiling. The program does
// not report which model answered, so the answer names none.
func (c CLI) Ask(ctx context.Context, question, schema string) (model.Answer, error) {
	// Nothing has been used if the model is not asked.
	unused := model.Answer{Usage: &taskv1.Usage{}}
	ceiling := c.Ceiling
	switch {
	case ceiling == 0:
		ceiling = config.DefaultPlanCeiling
	case ceiling < 0 || ceiling > config.MaxPlanCeiling:
		return unused, fmt.Errorf("the plan ceiling must be from 1 to %d percent, not %d", config.MaxPlanCeiling, ceiling)
	}
	defer c.turn()()
	ctx, cancel := context.WithTimeout(ctx, answerLimit)
	defer cancel()

	windows, err := c.Quota(ctx)
	if err == nil {
		err = c.room(windows, ceiling)
	}
	if err != nil {
		return unused, err
	}

	// The program starts in an empty folder, beside the files that it is given.
	dir, err := os.MkdirTemp("", "denden-codex-")
	empty, form, system := filepath.Join(dir, "empty"), filepath.Join(dir, "schema.json"), filepath.Join(dir, "instructions.md")
	if err == nil {
		defer func() { _ = os.RemoveAll(dir) }()
		err = errors.Join(
			os.Mkdir(empty, 0o700),
			os.WriteFile(form, []byte(schema), 0o600),
			os.WriteFile(system, []byte(instructions), 0o600),
		)
	}
	if err != nil {
		return unused, fmt.Errorf("prepare to run Codex: %w", err)
	}

	arguments := []string{
		"exec", "--json", "--ephemeral", "--skip-git-repo-check", "--ignore-user-config", "--ignore-rules",
		"--sandbox", "read-only", "--web-search", "disabled", "--no-subagents",
		"--model", c.Model, "--output-schema", form,
	}
	for _, setting := range []string{
		`approval_policy="never"`, "project_doc_max_bytes=0", "include_environment_context=false",
		"include_permissions_instructions=false", "skills.include_instructions=false",
		"model_instructions_file=" + strconv.Quote(system), effort,
	} {
		arguments = append(arguments, "-c", setting)
	}
	for _, feature := range disabled {
		arguments = append(arguments, "--disable", feature)
	}
	command := c.command(ctx, empty, append(arguments, "-")...)
	var stdout, stderr program.Output
	command.Stdin, command.Stdout, command.Stderr = strings.NewReader(question), &stdout, &stderr
	runErr := command.Run()
	if command.ProcessState == nil {
		return unused, fmt.Errorf("start Codex: %w", runErr)
	}

	said := read(stdout.Bytes())
	said.usage.Microdollars = c.Charge
	answer := model.Answer{Usage: said.usage}
	switch {
	case said.completed && said.acted != "":
		return answer, fmt.Errorf("the program used a tool that it was not to have: %s", clean(said.acted))
	case said.completed && json.Valid([]byte(said.message)):
		answer.Output = json.RawMessage(said.message)
		return answer, nil
	case said.completed:
		return answer, errors.New("the program gave no answer in the requested form")
	case ctx.Err() != nil:
		return answer, context.Cause(ctx)
	}
	// Outside a turn, the program says what is wrong in plain text.
	why := said.failure
	if why == "" {
		why = program.LastLine(string(stderr.Bytes()))
	}
	if refusal := refused(why); refusal != nil {
		return unused, refusal
	}
	if runErr == nil {
		runErr = errors.New("it stopped before it answered")
	}
	return answer, fmt.Errorf("run Codex: %w: %s", runErr, clean(why))
}

// room returns nil if the plan may be asked: every window is under the ceiling,
// and every window that is or may be a week long also leaves what is kept of it.
func (c CLI) room(windows []model.Window, ceiling int) error {
	const plan = "ChatGPT plan"
	err := model.Room(plan, windows, ceiling, time.Now())
	weeks := slices.DeleteFunc(slices.Clone(windows), func(w model.Window) bool {
		return !strings.HasSuffix(w.Name, weeklyName) && !strings.HasSuffix(w.Name, unknownName)
	})
	if err == nil && len(weeks) > 0 && ceiling > c.KeptOfWeek {
		err = model.Room(plan, weeks, ceiling-c.KeptOfWeek, time.Now())
	}
	return err
}

// turn waits until the login is free, and returns what frees it again.
func (c CLI) turn() func() {
	if c.Turn == nil {
		return func() {}
	}
	c.Turn.Lock()
	return c.Turn.Unlock
}

// Watch reads how full the plan is now and after each pause, until ctx ends, so
// that what is reported stays fresh while nothing is asked. It asks no model.
// failed is told of each reading that fails, and nil of the first that works
// again. After a failure, also to store a reading, it reads again sooner.
func (c CLI) Watch(ctx context.Context, pause time.Duration, failed func(error)) {
	var retry time.Duration
	failing := false
	for ctx.Err() == nil {
		free := c.turn()
		_, err := c.Quota(ctx)
		free()
		if (err != nil || failing) && ctx.Err() == nil {
			failed(err)
		}
		failing = err != nil
		next := pause
		if failing || c.Unstored != nil && c.Unstored() {
			retry = sooner(retry, pause)
			next = retry
		} else {
			retry = 0
		}
		select {
		case <-ctx.Done():
		case <-time.After(next):
		}
	}
}

// sooner returns how long to wait after a failure, given the wait after the one
// right before it, or zero. It grows up to 5 minutes, and never past pause.
func sooner(before, pause time.Duration) time.Duration {
	return min(max(2*before, 15*time.Second), 5*time.Minute, pause)
}

// command returns a run of the program in a directory. The program and what it
// starts are stopped together.
func (c CLI) command(ctx context.Context, dir string, arguments ...string) *exec.Cmd {
	command := exec.CommandContext(ctx, c.Program, arguments...)
	command.Dir, command.Env, command.WaitDelay = dir, environment(), exitDelay
	command.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	command.Cancel = func() error { return syscall.Kill(-command.Process.Pid, syscall.SIGKILL) }
	return command
}

// said is what Denden uses of the events that the program prints.
type said struct {
	completed               bool
	message, failure, acted string
	// usage holds no tokens unless a turn completed.
	usage *taskv1.Usage
}

// harmless are the kinds of items that show nothing done: what was said or
// thought, a warning, and a call of a tool that was refused. Any other kind, also
// one that is not known yet, counts as a tool that was used. A "tool_call" item
// carries nothing that tells a refused call from one that ran, so the real guard
// is that the tools are disabled.
var harmless = map[string]bool{"agent_message": true, "reasoning": true, "error": true, "tool_call": true}

// noKind names an item that has no kind, which is not known to be harmless.
const noKind = "an item without a kind"

// read reads the events, one JSON object on each line. Lines that are something
// else are passed over.
func read(events []byte) said {
	s := said{usage: &taskv1.Usage{}}
	for line := range strings.Lines(string(events)) {
		var event struct {
			Type    string `json:"type"`
			Message string `json:"message"`
			Error   struct {
				Message string `json:"message"`
			} `json:"error"`
			Item struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"item"`
			// OpenAI counts the cached and written input within the input, and
			// the reasoning within the output.
			Usage struct {
				InputTokens           int64           `json:"input_tokens"`
				CachedInputTokens     json.RawMessage `json:"cached_input_tokens"`
				CacheWriteInputTokens json.RawMessage `json:"cache_write_input_tokens"`
				OutputTokens          int64           `json:"output_tokens"`
				ReasoningOutputTokens json.RawMessage `json:"reasoning_output_tokens"`
			} `json:"usage"`
		}
		if json.Unmarshal([]byte(line), &event) != nil {
			continue
		}
		switch event.Type {
		case "item.started", "item.updated", "item.completed":
			switch kind := event.Item.Type; {
			case harmless[kind]:
			case kind != "":
				s.acted = kind
			case s.acted == "":
				s.acted = noKind
			}
			if event.Type == "item.completed" && event.Item.Type == "agent_message" {
				s.message = event.Item.Text
			}
		case "turn.completed":
			s.completed = true
			s.usage = &taskv1.Usage{
				InputTokens: event.Usage.InputTokens, OutputTokens: event.Usage.OutputTokens,
				CachedInputTokens:     model.Count(event.Usage.CachedInputTokens),
				CacheWriteInputTokens: model.Count(event.Usage.CacheWriteInputTokens),
				ReasoningTokens:       model.Count(event.Usage.ReasoningOutputTokens),
			}
		case "turn.failed":
			s.failure = event.Error.Message
		case "error":
			s.failure = event.Message
		}
	}
	return s
}

var noLogin = regexp.MustCompile(`(?i)not logged in|authentication required|sign in again|\b(401 Unauthorized|403 Forbidden)\b`)

var usageLimit = regexp.MustCompile(`(?i)usage limit|\b429 Too Many Requests\b`)

// refused returns the postponement that a message of the program calls for, or
// nil if it calls for none.
func refused(why string) error {
	switch {
	case noLogin.MatchString(why):
		// Trying again cannot help, but another worker may be logged in, and
		// another plan need not wait.
		return &work.Postponement{Delay: limitDelay, WaitingFor: "a worker whose Codex login works", Unavailable: true}
	case usageLimit.MatchString(why):
		return &work.Postponement{Delay: limitDelay, WaitingFor: "the Codex usage limit to reset", Unavailable: true}
	}
	return nil
}

// environment returns the variables that the program needs, and no others, so
// that it never sees Denden's own secrets. No API key is among them, because
// what a key pays for is not part of the plan.
func environment() []string {
	var kept []string
	for _, name := range []string{"HOME", "PATH", "CODEX_HOME"} {
		if value, ok := os.LookupEnv(name); ok {
			kept = append(kept, name+"="+value)
		}
	}
	return kept
}

var credential = regexp.MustCompile(`sk-[\w-]+|eyJ[\w-]+(\.[\w-]+)*`)

// clean cuts short what the program says went wrong, and strips what looks like
// a credential, before it is stored or logged.
func clean(text string) string {
	return program.Short(credential.ReplaceAllString(text, "[removed]"))
}
