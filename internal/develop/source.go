package develop

import (
	"context"
	"errors"
	"regexp"
	"time"
	"unicode/utf8"

	"google.golang.org/protobuf/proto"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	"github.com/davecarr1024/denden/internal/contract"
	"github.com/davecarr1024/denden/internal/work"
	"github.com/davecarr1024/denden/internal/workspace"
)

// ResolveSource screens one pinned file. The result cannot expand the
// caller's scope, even if another implementation supplies it.
var ResolveSource = contract.Must[*changev1.ResolveSourceRequest, *changev1.ResolveSourceResponse]("denden.change.v1.SourceService.ResolveSource").Promising(checkSource)

const sourceLimit = 16 << 10

// No pathspecs, dot segments, generated tree or configuration files.
var goSource = regexp.MustCompile(`^internal/([a-zA-Z0-9_-]+/)+[a-zA-Z0-9_-]+\.go$`)
var pinnedCommit = regexp.MustCompile(`^[0-9a-f]{40}$`)

func requestedSource(in *changev1.ResolveSourceRequest) *changev1.SourceReference {
	n, r := in.GetNeed(), in.GetRepository()
	if !pinnedCommit.MatchString(r.GetCommit()) || n.GetCommit() != r.GetCommit() ||
		n.GetPath() != in.GetAllowedPath() || !goSource.MatchString(n.GetPath()) ||
		(n.GetReason() != changev1.SourceNeed_REASON_DECLARATION && n.GetReason() != changev1.SourceNeed_REASON_BEHAVIOR) {
		return nil
	}
	return &changev1.SourceReference{Repository: r, Path: n.Path}
}

func checkSource(in *changev1.ResolveSourceRequest, out *changev1.ResolveSourceResponse) error {
	if out.Source != nil && !proto.Equal(out.Source, requestedSource(in)) {
		return errors.New("the source differs from the authorized request")
	}
	return nil
}

// SourceReader holds no model or publishing credentials.
type SourceReader struct {
	// LocalRepositories is for tests only, as in workspace.Source.
	LocalRepositories string
}

// Implementation offers one deterministic lookup. Only a path and revision
// go into the task tree. The receiving writer screens the text again.
func (reader SourceReader) Implementation() work.Implementation {
	return work.Implement(ResolveSource, "git", "v1", reader.resolve)
}

func (reader SourceReader) resolve(ctx context.Context, _ *work.Task, in *changev1.ResolveSourceRequest) (work.Result[*changev1.ResolveSourceResponse], error) {
	ref := requestedSource(in)
	if (Writer{LocalRepositories: reader.LocalRepositories}).sourceText(ctx, in, ref) == "" {
		ref = nil
	}
	return work.Return(&changev1.ResolveSourceResponse{Source: ref})
}

// sourceText treats an unavailable source as omitted. Never place it in the
// writable files, or persist the contents, a login or a Git error in history.
func (w Writer) sourceText(ctx context.Context, in *changev1.ResolveSourceRequest, ref *changev1.SourceReference) string {
	if ref == nil || !proto.Equal(requestedSource(in), ref) || !w.mayAsk(ref.Path) || !w.mayAsk(ref.Repository.Name) {
		return ""
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	pin := ref.Repository
	files, err := workspace.Open(ctx, workspace.Source{Repository: pin.Name, Base: pin.Commit, Head: pin.Commit, LocalRepositories: w.LocalRepositories})
	if err != nil {
		return ""
	}
	text, ok, err := files.File(ctx, pin.Commit, ref.Path, sourceLimit)
	if closeErr := files.Close(); err != nil || closeErr != nil || !ok || !utf8.ValidString(text) || !w.mayAsk(text) {
		return ""
	}
	return text
}
