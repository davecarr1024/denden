package develop

import (
	"strings"
	"testing"

	"google.golang.org/protobuf/proto"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	"github.com/davecarr1024/denden/internal/testkit/githubtest"
)

func TestResolveSourceChecksThePinAndReader(t *testing.T) {
	t.Parallel()
	const path = "internal/other/source.go"
	const safe = "package other\nconst Token = 42\n"
	hub := githubtest.New(t, map[string]string{path: safe, "internal/other/large.go": strings.Repeat("x", sourceLimit+1),
		"internal/other/limit.go": strings.Repeat("x", sourceLimit), "internal/other/key.go": "ghp_" + strings.Repeat("A", 36),
		"internal/other/binary.go": "a\x00b"})

	writer := Writer{LocalRepositories: hub.Repositories}
	request := func(name string) *changev1.ResolveSourceRequest {
		return &changev1.ResolveSourceRequest{Repository: &changev1.Repository{Name: githubtest.Name, Commit: hub.Base}, AllowedPath: name, Need: &changev1.SourceNeed{Path: name, Commit: hub.Base, Reason: changev1.SourceNeed_REASON_BEHAVIOR}}
	}
	in := request(path)
	ref := requestedSource(in)
	if got := writer.sourceText(t.Context(), in, ref); got != safe {
		t.Fatal("missing the pinned text")
	}
	for _, login := range []string{"Token", "source.go", githubtest.Name} {
		writer.Login = login
		if writer.sourceText(t.Context(), in, ref) != "" {
			t.Fatal("login in the lookup")
		}
	}
	writer.Login = ""
	edge := request("internal/other/limit.go")
	if len(writer.sourceText(t.Context(), edge, requestedSource(edge))) != sourceLimit {
		t.Fatal("refused the exact byte limit")
	}
	for _, name := range []string{"internal/other/missing.go", "internal/other/key.go", "internal/other/large.go", "internal/other/binary.go", "internal/../source.go", "internal/other/*.go", "gen/other/source.go"} {
		q := request(name)
		if writer.sourceText(t.Context(), q, requestedSource(q)) != "" {
			t.Errorf("read %q", name)
		}
	}
	for _, mutate := range []func(*changev1.ResolveSourceRequest){
		func(q *changev1.ResolveSourceRequest) { q.Need.Commit = "HEAD" },
		func(q *changev1.ResolveSourceRequest) { q.Repository.Commit = "main"; q.Need.Commit = "main" },
		func(q *changev1.ResolveSourceRequest) { q.Need.Reason = 0 },
		func(q *changev1.ResolveSourceRequest) { q.Need.Reason = 999 },
		func(q *changev1.ResolveSourceRequest) { q.AllowedPath = "internal/other/other.go" },
		func(q *changev1.ResolveSourceRequest) { q.Need = nil },
	} {
		q := proto.CloneOf(in)
		mutate(q)
		if requestedSource(q) != nil || checkSource(q, &changev1.ResolveSourceResponse{Source: ref}) == nil {
			t.Fatal("accepted a mismatched source")
		}
	}
	wrong := proto.CloneOf(ref)
	wrong.Repository.Name = "another/project"
	if writer.sourceText(t.Context(), in, wrong) != "" || checkSource(in, &changev1.ResolveSourceResponse{Source: wrong}) == nil {
		t.Fatal("accepted a different repository")
	}
	missing := request(path)
	missing.Repository.Name = "../bad"
	if writer.sourceText(t.Context(), missing, requestedSource(missing)) != "" {
		t.Fatal("invalid repository")
	}
}
