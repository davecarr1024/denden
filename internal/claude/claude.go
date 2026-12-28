// Package claude asks questions of the Claude Code program. The program runs
// unmodified, with the login of whoever runs this worker.
package claude

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/work"
)

const (
	systemPrompt = "Answer only from the text you are given."
	// limitDelay is how long a task waits after a usage limit was reached. The
	// program does not say reliably when the limit resets, so this is a guess.
	limitDelay = 30 * time.Minute
	// overrun is how far an answer may go past the limit that the program is
	// given, because it checks only between replies.
	overrun = 2
	// answerLimit is how long an answer may take.
	answerLimit = 10 * time.Minute
	// exitDelay is how long the program has to exit once it is told to stop.
	exitDelay = 5 * time.Second
)

// CLI is a model reached through the Claude Code program.
type CLI struct {
	// Program is the path of the program.
	Program string
	// Model is the name or alias of the model to use.
	Model string
	// Budget is the most that one answer may cost, in millionths of a dollar.
	Budget int64
}

// Name returns the name under which answers are recorded.
func (c CLI) Name() string { return "claude-code/" + c.Model }

// MaxMicrodollars returns the most that one answer may cost.
func (c CLI) MaxMicrodollars() int64 { return c.Budget }

// output is the part of the program's answer that Denden uses.
type output struct {
	IsError          bool            `json:"is_error"`
	Subtype          string          `json:"subtype"`
	Result           string          `json:"result"`
	APIErrorStatus   int             `json:"api_error_status"`
	StructuredOutput json.RawMessage `json:"structured_output"`
	TotalCostUSD     *float64        `json:"total_cost_usd"`
	Usage            struct {
		InputTokens              int64 `json:"input_tokens"`
		CacheCreationInputTokens int64 `json:"cache_creation_input_tokens"`
		CacheReadInputTokens     int64 `json:"cache_read_input_tokens"`
		OutputTokens             int64 `json:"output_tokens"`
	} `json:"usage"`
	// ModelUsage has one entry for each model that answered. It is read apart,
	// so that an unexpected shape loses the names and not the answer.
	ModelUsage json.RawMessage `json:"modelUsage"`
}

// models returns the names of the exact models that answered, and apart from
// them the names that could not be resolved to one, both sorted. The shape of
// modelUsage and the form of its names are unconfirmed: no real answer that
// has it was recorded.
func (o output) models() (exact, unresolved []string) {
	var used map[string]json.RawMessage
	if json.Unmarshal(o.ModelUsage, &used) != nil {
		return nil, nil
	}
	for name, entry := range used {
		var model struct {
			CanonicalModel string `json:"canonicalModel"`
		}
		// An entry may be keyed by an alias, which can move to another model.
		// Then only the canonical name says which it was.
		if !exactModel(name) && json.Unmarshal(entry, &model) == nil && exactModel(model.CanonicalModel) {
			name = model.CanonicalModel
		}
		switch {
		case exactModel(name):
			exact = append(exact, name)
		case name != "":
			unresolved = append(unresolved, name)
		}
	}
	slices.Sort(exact)
	slices.Sort(unresolved)
	return slices.Compact(exact), unresolved
}

// exactModel reports whether a name is a model's own, judged by its form: it
// begins with claude-, which an alias such as sonnet does not, and does not end
// in -latest, which names whichever model is newest. A claude- name without a
// date is taken as the provider reports it.
func exactModel(name string) bool {
	return strings.HasPrefix(name, "claude-") && !strings.HasSuffix(name, "-latest")
}

// Ask sends a question and returns an answer that has the given JSON schema.
// The program gets no tools, settings, or files: only the question.
func (c CLI) Ask(ctx context.Context, question, schema string) (json.RawMessage, *taskv1.Usage, error) {
	ctx, cancel := context.WithTimeout(ctx, answerLimit)
	defer cancel()
	home, err := os.MkdirTemp("", "denden-claude-")
	if err != nil {
		return nil, &taskv1.Usage{}, fmt.Errorf("prepare to run Claude Code: %w", err)
	}
	defer func() { _ = os.RemoveAll(home) }()

	dollars := strconv.FormatFloat(float64(c.Budget)/overrun/1e6, 'f', 6, 64)
	command := exec.CommandContext(ctx, c.Program, "--print", "--output-format", "json",
		"--model", c.Model, "--max-budget-usd", dollars, "--json-schema", schema, "--system-prompt", systemPrompt,
		"--tools", "", "--strict-mcp-config", "--setting-sources", "", "--no-session-persistence")
	command.Dir = home
	command.Env = environment()
	command.Stdin = strings.NewReader(question)
	command.WaitDelay = exitDelay
	var stdout, stderr bytes.Buffer
	command.Stdout, command.Stderr = &stdout, &stderr
	runErr := command.Run()
	if command.ProcessState == nil {
		return nil, &taskv1.Usage{}, fmt.Errorf("start Claude Code: %w", runErr)
	}

	var out output
	if err := json.Unmarshal(stdout.Bytes(), &out); err != nil {
		if ctx.Err() != nil {
			return nil, nil, context.Cause(ctx)
		}
		return nil, nil, fmt.Errorf("run Claude Code: %w: %s", errors.Join(runErr, err), lastLine(stderr.String()))
	}
	if out.TotalCostUSD == nil {
		// The cost is not known, even if no tokens are reported: a recorded
		// answer over its budget says that it used none, and what it cost.
		return out.StructuredOutput, nil, out.failure()
	}
	usage := &taskv1.Usage{
		Microdollars: int64(math.Ceil(*out.TotalCostUSD * 1e6)),
		InputTokens:  out.Usage.InputTokens + out.Usage.CacheCreationInputTokens + out.Usage.CacheReadInputTokens,
		OutputTokens: out.Usage.OutputTokens,
	}
	usage.Models, usage.UnresolvedModels = out.models()
	return out.StructuredOutput, usage, out.failure()
}

var noLogin = regexp.MustCompile(`(?i)not logged in|run /login`)

var usageLimit = regexp.MustCompile(`(?i)(usage|session|weekly|5-hour) limit|limit reached|hit your .*limit`)

// failure turns an unsuccessful answer into the error that a task needs.
func (o output) failure() error {
	switch {
	case !o.IsError && len(o.StructuredOutput) > 0:
		return nil
	case !o.IsError:
		return errors.New("the program gave no answer in the requested form")
	case o.APIErrorStatus == 401 || o.APIErrorStatus == 403 || noLogin.MatchString(o.Result):
		// Trying again cannot help, but another worker may be logged in.
		return &work.Postponement{Delay: limitDelay, WaitingFor: "a worker whose Claude login works"}
	case o.APIErrorStatus == 429 || usageLimit.MatchString(o.Result):
		return &work.Postponement{Delay: limitDelay, WaitingFor: "the Claude usage limit to reset"}
	case o.Subtype == "error_max_budget_usd":
		return &work.Failure{
			Reason:      taskv1.Reason_REASON_BUDGET_EXHAUSTED,
			Explanation: "the answer would cost more than one attempt may spend",
		}
	default:
		return fmt.Errorf("the program failed: %s %s", o.Subtype, o.Result)
	}
}

// environment returns the variables that the program needs, and no others, so
// that it never sees Denden's own secrets.
func environment() []string {
	kept := []string{"DISABLE_AUTOUPDATER=1", "CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1"}
	for _, name := range []string{"HOME", "PATH", "CLAUDE_CODE_OAUTH_TOKEN", "CLAUDE_CONFIG_DIR"} {
		if value, ok := os.LookupEnv(name); ok {
			kept = append(kept, name+"="+value)
		}
	}
	return kept
}

func lastLine(text string) string {
	text = strings.TrimSpace(text)
	return text[strings.LastIndex(text, "\n")+1:]
}
