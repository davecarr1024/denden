package knowledge_test

import (
	"math/rand/v2"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/encoding/protowire"
	"google.golang.org/protobuf/types/known/anypb"

	knowledgev1 "github.com/davecarr1024/denden/gen/denden/knowledge/v1"
	"github.com/davecarr1024/denden/gen/denden/knowledge/v1/knowledgev1connect"
	"github.com/davecarr1024/denden/internal/testkit/knowledgetest"
	"github.com/davecarr1024/denden/internal/testkit/servertest"
)

// Requests are checked before the database is needed, so the tests in this
// file run without one.
const unreachable = "postgres://127.0.0.1:1/denden"

func expectError(t *testing.T, err error, code connect.Code, want string) {
	t.Helper()
	if connect.CodeOf(err) != code || !strings.Contains(err.Error(), want) {
		t.Errorf("error = %v, want %v with %q", err, code, want)
	}
}

// randomText returns text that does not compress, because PostgreSQL
// compresses text before it applies some of its limits.
func randomText(length int) string {
	letters := make([]byte, length)
	for i := range letters {
		letters[i] = byte('a' + rand.IntN(26))
	}
	return string(letters)
}

func TestPutVersionRejects(t *testing.T) {
	t.Parallel()
	store := knowledgetest.In(t, servertest.Start(t, unreachable).Knowledge)
	unknownField := protowire.AppendVarint(protowire.AppendTag(nil, 99, protowire.VarintType), 1)

	for _, test := range []struct {
		name   string
		change func(*knowledgev1.PutVersionRequest)
		want   string
	}{
		{"invalid item", func(r *knowledgev1.PutVersionRequest) { r.Item = "Upper" }, `"Upper" is not an item name`},
		{"negative version", func(r *knowledgev1.PutVersionRequest) { r.Replaces = -1 }, "a version cannot be negative"},
		{"no source", func(r *knowledgev1.PutVersionRequest) { r.Source = nil }, "needs a source"},
		{"source without a location", func(r *knowledgev1.PutVersionRequest) { r.Source.Uri = "" }, "needs a source"},
		{"zero byte in the location", func(r *knowledgev1.PutVersionRequest) { r.Source.Uri = "a\x00" }, "the source contains a zero byte"},
		{"zero byte in the revision", func(r *knowledgev1.PutVersionRequest) { r.Source.Revision = "a\x00" }, "the source contains a zero byte"},
		{"no value", func(r *knowledgev1.PutVersionRequest) { r.Value = nil }, "a value is required"},
		{"unknown type", func(r *knowledgev1.PutVersionRequest) {
			r.Value = &anypb.Any{TypeUrl: "type.googleapis.com/no.such.Type"}
		}, "cannot be read"},
		{"unknown field", func(r *knowledgev1.PutVersionRequest) { r.Value.Value = unknownField }, "has fields that"},
		{"too large", func(r *knowledgev1.PutVersionRequest) { r.Value = knowledgetest.Text(strings.Repeat("x", 1<<20)) }, "at most 1048576 bytes"},
		{"link without a relation", func(r *knowledgev1.PutVersionRequest) { r.Links[0].Relation = "" }, `"" is not a relation name`},
		{"link with an invalid relation", func(r *knowledgev1.PutVersionRequest) { r.Links[0].Relation = "about/it" }, `"about/it" is not a relation name`},
		{"link with a long relation", func(r *knowledgev1.PutVersionRequest) { r.Links[0].Relation = randomText(201) }, "is not a relation name"},
		{"link with an invalid item", func(r *knowledgev1.PutVersionRequest) { r.Links[0].Item = "a//b" }, `"a//b" is not an item name`},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			request := knowledgetest.Request("a", 0, "text", knowledgetest.Link("about", "b"))
			test.change(request)
			_, err := store.Try(t.Context(), request)
			expectError(t, err, connect.CodeInvalidArgument, test.want)
		})
	}
}

func TestItemNamesAreLowerCasePaths(t *testing.T) {
	t.Parallel()
	client := servertest.Start(t, unreachable).Knowledge

	for _, name := range []string{
		"", "/", "/a", "a/", "a//b", "A", "a b", "a\n", "a\x00", ".a", "a/../b", "-a", "_a", "é", strings.Repeat("a", 201),
	} {
		_, err := client.GetVersion(t.Context(), connect.NewRequest(&knowledgev1.GetVersionRequest{Item: name}))
		expectError(t, err, connect.CodeInvalidArgument, "is not an item name")
		_, err = client.ListVersions(t.Context(), connect.NewRequest(&knowledgev1.ListVersionsRequest{Item: name}))
		expectError(t, err, connect.CodeInvalidArgument, "is not an item name")
	}
}

func TestFiltersCannotContainZeroBytes(t *testing.T) {
	t.Parallel()
	client := servertest.Start(t, unreachable).Knowledge
	for name, filter := range map[string]*knowledgev1.ListItemsRequest{
		"prefix":   {Prefix: "a\x00"},
		"type":     {Type: "a\x00"},
		"relation": {Link: knowledgetest.Link("a\x00", "b")},
		"target":   {Link: knowledgetest.Link("a", "b\x00")},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, err := client.ListItems(t.Context(), connect.NewRequest(filter))
			expectError(t, err, connect.CodeInvalidArgument, "the filter contains a zero byte")
		})
	}
}

func TestANegativeLimitIsRefused(t *testing.T) {
	t.Parallel()
	_, err := servertest.Start(t, unreachable).Knowledge.ListItems(t.Context(), connect.NewRequest(&knowledgev1.ListItemsRequest{Limit: -1}))
	expectError(t, err, connect.CodeInvalidArgument, "the limit must not be negative")
}

func TestStorageFailuresHideTheirCause(t *testing.T) {
	t.Parallel()
	server := servertest.Start(t, unreachable)
	for action, call := range map[string]func(knowledgev1connect.KnowledgeServiceClient) error{
		"put version": func(client knowledgev1connect.KnowledgeServiceClient) error {
			_, err := client.PutVersion(t.Context(), connect.NewRequest(knowledgetest.Request("a", 0, "text")))
			return err
		},
		"get version": func(client knowledgev1connect.KnowledgeServiceClient) error {
			_, err := client.GetVersion(t.Context(), connect.NewRequest(&knowledgev1.GetVersionRequest{Item: "a"}))
			return err
		},
		"list versions": func(client knowledgev1connect.KnowledgeServiceClient) error {
			_, err := client.ListVersions(t.Context(), connect.NewRequest(&knowledgev1.ListVersionsRequest{Item: "a"}))
			return err
		},
		"list items": func(client knowledgev1connect.KnowledgeServiceClient) error {
			_, err := client.ListItems(t.Context(), connect.NewRequest(&knowledgev1.ListItemsRequest{}))
			return err
		},
	} {
		t.Run(action, func(t *testing.T) {
			expectHiddenFailure(t, server, action, call(server.Knowledge), "connect")
		})
	}
}

// expectHiddenFailure checks that the caller learns only that storage failed,
// while the log says why.
func expectHiddenFailure(t *testing.T, server *servertest.Server, action string, err error, cause string) {
	t.Helper()
	if err == nil || err.Error() != "unavailable: storage is unavailable" {
		t.Errorf("error = %v, want only that storage is unavailable", err)
	}
	record := server.Logs.Wait(t, "storage failed", servertest.Fields{"level": "ERROR", "action": action})
	if logged, _ := record["error"].(string); !strings.Contains(logged, cause) {
		t.Errorf("logged %q, want %q", logged, cause)
	}
}
