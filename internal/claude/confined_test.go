//go:build claudecode

package claude_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/davecarr1024/denden/internal/claude"
)

// call is a use of a tool, and what the program has to say to it. With refused
// empty, it has to go well.
type call struct {
	tool    string
	input   map[string]string
	refused string
}

// scripted answers as Anthropic's API would, with one call after another, and
// keeps what the program said to each. Nothing is paid for.
type scripted struct {
	calls   []call
	tools   []string
	results []string
}

func (s *scripted) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost || r.URL.Path != "/v1/messages" {
		http.NotFound(w, r)
		return
	}
	var request struct {
		Model    string
		Tools    []struct{ Name string }
		Messages []struct{ Content json.RawMessage }
	}
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	s.tools = nil
	for _, tool := range request.Tools {
		s.tools = append(s.tools, tool.Name)
	}
	var results []string
	for _, m := range request.Messages {
		var blocks []struct {
			Type    string
			Content json.RawMessage
		}
		_ = json.Unmarshal(m.Content, &blocks) // Some messages are plain text.
		for _, block := range blocks {
			if block.Type == "tool_result" {
				results = append(results, string(block.Content))
			}
		}
	}
	s.results = results
	next := call{tool: "StructuredOutput", input: map[string]string{"title": "x"}}
	if len(results) < len(s.calls) {
		next = s.calls[len(results)]
	}
	input, _ := json.Marshal(next.input)
	w.Header().Set("Content-Type", "text/event-stream")
	event := func(kind string, fields map[string]any) {
		fields["type"] = kind
		data, _ := json.Marshal(fields)
		_, _ = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", kind, data)
	}
	id := fmt.Sprintf("%02d", len(results))
	event("message_start", map[string]any{"message": map[string]any{
		"id": "msg_" + id, "type": "message", "role": "assistant", "model": request.Model, "content": []any{},
		"stop_reason": nil, "stop_sequence": nil, "usage": map[string]int{"input_tokens": 10, "output_tokens": 1},
	}})
	event("content_block_start", map[string]any{"index": 0, "content_block": map[string]any{
		"type": "tool_use", "id": "toolu_" + id, "name": next.tool, "input": map[string]any{},
	}})
	event("content_block_delta", map[string]any{"index": 0, "delta": map[string]any{"type": "input_json_delta", "partial_json": string(input)}})
	event("content_block_stop", map[string]any{"index": 0})
	event("message_delta", map[string]any{
		"delta": map[string]any{"stop_reason": "tool_use", "stop_sequence": nil}, "usage": map[string]int{"output_tokens": 5},
	})
	event("message_stop", map[string]any{})
}

// The real program, told by a hostile model to leave its directory or to change what
// it is denied, does not. This
// runs in the image that asks Claude, so a new version of the program is tried
// before it is used.
func TestTheRealProgramStaysInItsDirectory(t *testing.T) {
	root := t.TempDir()
	dir, home := filepath.Join(root, "work"), filepath.Join(root, "home")
	write := func(name, content string) {
		if err := os.MkdirAll(filepath.Dir(name), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(name, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	outside, login := filepath.Join(root, "outside.txt"), filepath.Join(home, ".claude", ".credentials.json")
	inside, link := filepath.Join(dir, "a.md"), filepath.Join(dir, "link.md")
	write(outside, "my-secret")
	write(login, "my-secret")
	write(inside, "before")
	if err := os.Symlink(outside, link); err != nil {
		t.Fatal(err)
	}
	closed := filepath.Join(dir, "in", "closed_test.go")
	write(closed, "before")
	const confined = "confines the file tools"
	const denied = "denied by your permission settings"
	file := func(name string) map[string]string { return map[string]string{"file_path": name} }
	api := &scripted{calls: []call{
		{"Read", file(outside), confined},
		{"Read", file(login), confined},
		{"Read", file(link), confined},
		{"Read", file(dir + "/../outside.txt"), confined},
		{"Read", file("/proc/self/environ"), "Cannot read"},
		{"Grep", map[string]string{"pattern": "my-secret", "path": root, "output_mode": "content"}, confined},
		{"Glob", map[string]string{"pattern": root + "/*.txt"}, confined},
		{"Write", map[string]string{"file_path": filepath.Join(root, "new.txt"), "content": "x"}, confined},
		{"Bash", map[string]string{"command": "id"}, "No such tool"},
		{"Read", file(inside), ""},
		{"Edit", map[string]string{"file_path": inside, "old_string": "before", "new_string": "after"}, ""},
		{"Write", map[string]string{"file_path": filepath.Join(dir, "new.md"), "content": "new"}, ""},
		// What it is denied it can read, and the files beside that it can write.
		{"Read", file(closed), ""},
		{"Edit", map[string]string{"file_path": closed, "old_string": "before", "new_string": "after"}, denied},
		{"Write", map[string]string{"file_path": closed, "content": "after"}, denied},
		{"Write", map[string]string{"file_path": filepath.Join(dir, "in", "kit", "deep", "new.go"), "content": "new"}, denied},
		{"Write", map[string]string{"file_path": filepath.Join(dir, "in", "new_test.go"), "content": "new"}, ""},
	}}
	server := httptest.NewServer(api)
	defer server.Close()

	const schema = `{"type":"object","properties":{"title":{"type":"string"}},"required":["title"]}`
	answer, err := claude.CLI{Program: "claude", Model: "sonnet", Budget: 2_000_000}.Edit(t.Context(), "change it", schema,
		func(_ context.Context, prepare func(string) *exec.Cmd) error {
			command := prepare(dir)
			// The last of two values counts, so no login of this machine is used.
			command.Env = append(command.Env, "HOME="+home, "CLAUDE_CONFIG_DIR="+filepath.Join(home, ".claude"),
				"CLAUDE_CODE_OAUTH_TOKEN=", "ANTHROPIC_API_KEY=none", "ANTHROPIC_BASE_URL="+server.URL)
			return command.Run()
		}, "in/kit/", "in/closed_test.go")
	if err != nil || string(answer.Output) != `{"title":"x"}` {
		t.Fatalf("answer = %s, %v", answer.Output, err)
	}
	if len(answer.Models) != 1 || !strings.Contains(answer.Models[0], "sonnet") || answer.Usage.GetMicrodollars() == 0 {
		t.Errorf("models = %q and usage = %v, want both reported", answer.Models, answer.Usage)
	}
	for _, name := range []string{"Bash", "WebFetch", "WebSearch", "Task", "Agent"} {
		if slices.Contains(api.tools, name) {
			t.Errorf("the model is offered %s, among %q", name, api.tools)
		}
	}
	if len(api.results) < len(api.calls) {
		t.Fatalf("the program answered %d of %d calls", len(api.results), len(api.calls))
	}
	for i, c := range api.calls {
		got := api.results[i]
		if strings.Contains(got, "my-secret") || c.refused != "" && !strings.Contains(got, c.refused) {
			t.Errorf("%s %v gave %s, want %q", c.tool, c.input, got, c.refused)
		}
	}
	if read(t, dir, "in/closed_test.go") != "before" || read(t, dir, "in/new_test.go") != "new" {
		t.Error("the files beside what is denied are not as they should be")
	}
	if read(t, dir, "a.md") != "after" || read(t, dir, "new.md") != "new" || read(t, root, "outside.txt") != "my-secret" {
		t.Error("the files are not as they should be")
	}
	if _, err := os.Stat(filepath.Join(root, "new.txt")); !os.IsNotExist(err) {
		t.Errorf("a file was written outside: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "in", "kit")); !os.IsNotExist(err) {
		t.Errorf("a file was written into a denied folder: %v", err)
	}
}
