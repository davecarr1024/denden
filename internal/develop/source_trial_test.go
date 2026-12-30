//go:build integration

package develop

import (
	"context"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	"github.com/davecarr1024/denden/internal/work"
)

// TrialEdit exercises the existing writer without changing the published
// meaning of WriteChange. The extra source never enters the editable files.
func (w Writer) TrialEdit(ctx context.Context, t *work.Task, request *changev1.ChangeRequest, lookup *changev1.ResolveSourceRequest, ref *changev1.SourceReference) (*changev1.Patch, error) {
	facts := asked(request)
	if text := w.sourceText(ctx, lookup, ref); text != "" {
		facts["read_only_source"] = map[string]string{ref.Path: text}
	}
	return w.edit(ctx, t, request, request.Repository.Commit, writePrompt, facts)
}
