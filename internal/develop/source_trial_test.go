//go:build integration

package develop

import (
	"context"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	"github.com/davecarr1024/denden/internal/work"
)

// TrialEdit exercises the existing writer without changing the published
// meaning of WriteChange. The extra source never enters the editable files.
func (w Writer) TrialEdit(ctx context.Context, t *work.Task, request *changev1.ChangeRequest, path, source string) (*changev1.Patch, error) {
	facts := asked(request)
	facts["read_only_source"] = map[string]string{path: source}
	return w.edit(ctx, t, request, request.Repository.Commit, writePrompt, facts)
}
