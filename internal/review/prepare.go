package review

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"google.golang.org/protobuf/encoding/protojson"

	"github.com/davecarr1024/denden/gen/denden/knowledge/v1/knowledgev1connect"
	reviewv1 "github.com/davecarr1024/denden/gen/denden/review/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/work"
	"github.com/davecarr1024/denden/internal/workspace"
)

// materialLimit is how many bytes the material of a review may have as JSON. A
// stored value is at most 1 MiB, and a request carries more than the material.
const materialLimit = 768 << 10

// ruleFiles are the documents that hold a project's rules and design.
var ruleFiles = []string{"AGENTS.md", "CLAUDE.md", "docs/decisions.md", "docs/design.md", "docs/developing.md", "docs/watching.md"}

var generated = regexp.MustCompile(`(?m)^// Code generated .* DO NOT EDIT\.$`)

// Repositories says where the repositories under review are read from.
type Repositories struct {
	// Knowledge supplies only the immutable versions chosen by the project.
	Knowledge knowledgev1connect.KnowledgeServiceClient
	// Local is for tests only, as in workspace.Source.
	Local string
}

// prepare gathers what the reviewers see. A change that is too large, or cannot
// be read completely, fails before a paid attempt.
func (r Repositories) prepare(ctx context.Context, _ *work.Task, in *reviewv1.PrepareReviewRequest) (work.Result[*reviewv1.Material], error) {
	none := work.Result[*reviewv1.Material]{}
	material, err := r.gather(ctx, in.Change)
	var refusal *workspace.Refusal
	switch {
	case errors.As(err, &refusal):
		return none, &work.Failure{Reason: taskv1.Reason_REASON_NOT_POSSIBLE, Explanation: "the change cannot be reviewed: " + refusal.Error()}
	case err != nil:
		return none, err
	}
	encoded, err := protojson.Marshal(material)
	if err != nil {
		return none, fmt.Errorf("encode the material: %w", err)
	}
	if len(encoded) > materialLimit {
		return none, &work.Failure{
			Reason:      taskv1.Reason_REASON_NOT_POSSIBLE,
			Explanation: fmt.Sprintf("the change is too large to review: it takes %d bytes, over %d", len(encoded), materialLimit),
		}
	}
	return work.Return(material)
}

func (r Repositories) gather(ctx context.Context, change *reviewv1.Change) (material *reviewv1.Material, err error) {
	w, err := workspace.Open(ctx, workspace.Source{
		Repository: change.GetRepository(), Base: change.GetBase(), Head: change.GetHead(),
		History: true, LocalRepositories: r.Local,
	})
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, w.Close()) }()

	commits, commitsErr := w.Commits(ctx, materialLimit)
	difference, differenceErr := w.Difference(ctx, materialLimit)
	paths, pathsErr := w.ChangedPaths(ctx)
	if err := errors.Join(commitsErr, differenceErr, pathsErr); err != nil {
		return nil, err
	}
	material = &reviewv1.Material{Change: change, Difference: difference}
	for _, c := range commits {
		material.Commits = append(material.Commits, &reviewv1.Commit{Id: c.ID, Message: c.Message, Patch: c.Patch})
	}
	// Stops early, before many large files are held at once.
	total := 0
	read := func(commit, path string) (string, bool) {
		if err != nil {
			return "", false
		}
		var text string
		var ok bool
		text, ok, err = w.File(ctx, commit, path, materialLimit)
		if total += len(text); total > materialLimit {
			err = &workspace.Refusal{Reason: "the changed files and rules are too large to show"}
		}
		return text, ok
	}
	for _, path := range paths {
		// What is under gen/ is never shown, so it is not read either.
		if !strings.HasPrefix(path, "gen/") {
			if text, ok := read(change.Head, path); ok && !generated.MatchString(text) {
				material.Files = append(material.Files, &reviewv1.File{Path: path, Text: text})
				continue
			}
		}
		material.Unshown = append(material.Unshown, path)
	}
	for _, path := range ruleFiles {
		if text, ok := read(change.Base, path); ok {
			material.Rules = append(material.Rules, &reviewv1.File{Path: path, Text: text})
		}
	}
	return material, err
}
