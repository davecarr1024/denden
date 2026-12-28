package develop

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	reviewv1 "github.com/davecarr1024/denden/gen/denden/review/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/model"
	"github.com/davecarr1024/denden/internal/work"
	"github.com/davecarr1024/denden/internal/workspace"
)

// Writer writes and fixes changes with a model that edits the files of a
// workspace. Nothing of the repository is run.
type Writer struct {
	Editor model.Editor
	// Login is what the model signs in with. A patch that holds it is refused.
	Login string
	// Quota names the plan that the model draws on, if it bills no money.
	Quota string
	// Generator is the program that makes gen/ from contract files, which is buf. It
	// finds its plugins beside the other programs. Without one, a request that names
	// a contract file is refused before anything is paid.
	Generator string
	// LocalRepositories is for tests only, as in workspace.Source.
	LocalRepositories string
}

// Implementations returns what a worker with this writer can do.
func (w Writer) Implementations() []work.Implementation {
	return []work.Implementation{
		work.Implement(WriteChange, w.Editor.Name(), version, w.writeChange).Costing(w.Editor.MaxMicrodollars()).OnQuota(w.Quota),
		work.Implement(FixChange, w.Editor.Name(), version, w.fixChange).Costing(w.Editor.MaxMicrodollars()).OnQuota(w.Quota),
	}
}

// said is what the model says about its edit.
type said struct {
	Title       string `json:"title"`
	Explanation string `json:"explanation"`
	// CannotBeDone is only asked of a fixer. A writer says it by changing nothing.
	CannotBeDone bool `json:"cannot_be_done"`
}

const saidProperties = `
		"title": {"type": "string", "minLength": 1, "maxLength": 72,
			"description": "What the whole change does, in the imperative, as the first line of its commit"},
		"explanation": {"type": "string", "minLength": 1, "maxLength": 4000,
			"description": "Why the whole change is made, how it works, and what is left open"}`

const saidSchema = `{
	"type": "object",
	"properties": {` + saidProperties + `
	},
	"required": ["title", "explanation"],
	"additionalProperties": false
}`

const fixSchema = `{
	"type": "object",
	"properties": {` + saidProperties + `,
		"cannot_be_done": {"type": "boolean",
			"description": "True only if nothing within the limits of the request does what it is for. The explanation then says why"}
	},
	"required": ["title", "explanation"],
	"additionalProperties": false
}`

// gaveUp tells a person why a repair failed if the fixer says that the request
// cannot be done. Nothing reads it: the reason of the failure is what counts.
const gaveUp = "the fixer says that nothing within the limits of the request does what it is for"

// gaveUpReason is that reason. A repair that fails for another cause, such as a
// worker that lacks a program, does not have it.
const gaveUpReason = taskv1.Reason_REASON_INSUFFICIENT_INFORMATION

func (w Writer) writeChange(ctx context.Context, t *work.Task, in *changev1.WriteChangeRequest) (work.Result[*changev1.Patch], error) {
	patch, err := w.edit(ctx, t, in.Request, in.Request.GetRepository().GetCommit(), writePrompt, saidSchema, asked(in.Request))
	if err != nil {
		return work.Result[*changev1.Patch]{}, err
	}
	return work.Return(patch)
}

func (w Writer) fixChange(ctx context.Context, t *work.Task, in *changev1.FixChangeRequest) (work.Result[*changev1.Patch], error) {
	facts := asked(in.Patch.GetRequest())
	facts["title"], facts["explanation"], facts["log"] = in.Patch.GetTitle(), in.Patch.GetExplanation(), in.Checked.GetLog()
	facts["findings"] = findings(in.Findings)
	patch, err := w.edit(ctx, t, in.Patch.GetRequest(), in.Checked.GetHead().GetRepository().GetCommit(), fixPrompt, fixSchema, facts)
	if err != nil {
		return work.Result[*changev1.Patch]{}, err
	}
	if patch.Diff == in.Patch.GetDiff() {
		return work.Return(in.Patch)
	}
	return work.Return(patch)
}

// finding is a finding as the fixer is shown it.
type finding struct {
	Rank    string `json:"rank"`
	File    string `json:"file"`
	Problem string `json:"problem"`
}

func findings(all []*reviewv1.Finding) []finding {
	shown := []finding{}
	for _, f := range all {
		rank := "should fix"
		if f.Rank == reviewv1.Rank_RANK_BLOCKING {
			rank = "blocking"
		}
		shown = append(shown, finding{Rank: rank, File: f.File, Problem: f.Problem})
	}
	return shown
}

func asked(request *changev1.ChangeRequest) map[string]any {
	return map[string]any{"request": request.GetText(), "may_change": request.GetMayChange()}
}

// edit has the files of the head changed, and returns the whole difference from
// the base of the request.
func (w Writer) edit(ctx context.Context, t *work.Task, request *changev1.ChangeRequest, head, prompt, schema string, facts map[string]any) (
	patch *changev1.Patch, err error,
) {
	generator, err := w.generator(ctx, request.GetMayChange())
	if err != nil {
		return nil, err
	}
	question := bytes.NewBufferString(prompt)
	encoder := json.NewEncoder(question)
	encoder.SetEscapeHTML(false)
	_ = encoder.Encode(facts) // Texts can always be encoded.

	files, err := workspace.Open(ctx, workspace.Source{
		Repository: request.GetRepository().GetName(), Base: request.GetRepository().GetCommit(), Head: head,
		LocalRepositories: w.LocalRepositories,
	})
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, files.Close()) }()

	var diff []byte
	// refused is why the edit of an editor that ran is not taken. It is held back
	// until the answer is read.
	var refused *workspace.Refusal
	answer, err := model.Edit[said](ctx, t, w.Editor, question.String(), schema,
		func(ctx context.Context, prepare func(string) *exec.Cmd) error {
			ran := false
			var editErr error
			diff, editErr = files.EditAndGenerate(ctx, func(dir string) *exec.Cmd {
				ran = true
				return prepare(dir)
			}, generator, workspace.Rules{
				Allow: workspace.Allowed(request.GetMayChange()), Secret: w.Login,
			})
			var refusal *workspace.Refusal
			if ran && errors.As(editErr, &refusal) {
				refused = refusal
				return nil
			}
			return editErr
		})
	// Only a fixer is asked this. Its edits are then dropped anyway, so refusing
	// them must not lose what it says.
	cannot := schema == fixSchema && answer.CannotBeDone
	if err == nil && refused != nil && !cannot {
		err = refused
	}
	// The same model would most likely do the same again, for the same price.
	var refusal *workspace.Refusal
	if errors.As(err, &refusal) {
		return nil, &work.Failure{Reason: taskv1.Reason_REASON_NOT_PERMITTED, Explanation: refusal.Error()}
	}
	if err != nil {
		return nil, err
	}
	patch = &changev1.Patch{
		Request: request, Diff: string(diff),
		Title: strings.Join(strings.Fields(answer.Title), " "), Explanation: strings.TrimSpace(answer.Explanation),
	}
	// The decision of a fixer stands, also if its words cannot be repeated.
	if cannot {
		why := cmp.Or(patch.Explanation, "it gave no reason")
		if w.Login != "" && strings.Contains(why, w.Login) {
			why = "its reason holds the model's login, and is not repeated"
		}
		return nil, &work.Failure{Reason: gaveUpReason, Explanation: gaveUp + ": " + why}
	}
	if w.Login != "" && strings.Contains(patch.Title+patch.Explanation, w.Login) {
		return nil, &work.Failure{Reason: taskv1.Reason_REASON_NOT_PERMITTED, Explanation: "the explanation of the patch holds the model's login"}
	}
	if err := answering(request, patch); err != nil {
		return nil, &work.Failure{
			Reason:      taskv1.Reason_REASON_NOT_POSSIBLE,
			Explanation: fmt.Sprintf("%v; the writer says: %s", err, cmp.Or(patch.Explanation, "nothing")),
		}
	}
	return patch, nil
}

// generation says what buf makes, as buf.gen.yaml does for people. It is said here
// so that no file of a repository chooses which programs a worker runs.
const generation = `{"version": "v2", "plugins": [
	{"local": "protoc-gen-go", "out": "gen", "opt": "paths=source_relative"},
	{"local": "protoc-gen-connect-go", "out": "gen", "opt": "paths=source_relative"}
]}`

// generator returns what makes gen/ again after an edit, or nil if the request names
// no contract file. These are only read, and nothing of the repository runs.
func (w Writer) generator(ctx context.Context, named []string) (*workspace.Generator, error) {
	if !workspace.Generates(named) {
		return nil, nil
	}
	program, err := exec.LookPath(w.Generator)
	if err != nil {
		return nil, &work.Failure{
			Reason: taskv1.Reason_REASON_NOT_POSSIBLE, Explanation: "the request names a contract file, and this worker has no program that generates code",
		}
	}
	return &workspace.Generator{Makes: workspace.Generated(named), Command: func(to string) *exec.Cmd {
		command := exec.CommandContext(ctx, program, "generate", "--template", generation, "--output", to)
		// Nothing else of the worker's settings, some of which are secret.
		command.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + os.Getenv("HOME")}
		return command
	}}, nil
}
