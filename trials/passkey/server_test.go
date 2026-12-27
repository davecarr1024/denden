package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

// request sends one request to the page's server, as the page would.
func request(t *testing.T, handler http.Handler, method, path string, body any, change func(*http.Request)) *httptest.ResponseRecorder {
	t.Helper()
	text, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest(method, origin+path, bytes.NewReader(text))
	r.Header.Set("Origin", origin)
	if change != nil {
		change(r)
	}
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, r)
	return w
}

// From the page to the file, and from the file alone to the verdict.
func TestTrial(t *testing.T) {
	t.Parallel()
	file := filepath.Join(t.TempDir(), "approval.json")
	server := &trial{origin: origin, path: file, out: io.Discard}
	handler, p := server.handler(), newPasskey(t)

	if got := request(t, handler, "POST", "/key", p.public(), nil).Body.String(); !strings.Contains(got, p.public().fingerprint()) {
		t.Fatalf("enrolling says %q", got)
	}
	if got := request(t, handler, "GET", "/", nil, nil).Body.String(); !strings.Contains(got, p.public().fingerprint()) {
		t.Errorf("the page does not show the enrolled key: %s", got)
	}
	if got := request(t, handler, "POST", "/approval", p.sign(server.statement(), nil), nil).Body.String(); !strings.HasPrefix(got, "VALID") {
		t.Fatalf("approving says %q", got)
	}

	var out strings.Builder
	if err := run([]string{"verify", "-key", p.public().fingerprint(), file}, &out); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(out.String(), "VALID") || !strings.Contains(out.String(), server.statement()) {
		t.Errorf("verify says %q", out.String())
	}
	err := run([]string{"verify", "-key", p.public().fingerprint(), "-origin", "http://localhost:1", file}, io.Discard)
	wantRefusal(t, err, "REFUSED: it was signed on a page at")

	// The trial must report a passkey that did not verify the person.
	touched := p.sign(server.statement(), func(c *ceremony) { c.flags = userPresent })
	if got := request(t, handler, "POST", "/approval", touched, nil).Body.String(); !strings.HasPrefix(got, "REFUSED") {
		t.Errorf("an approval without verification says %q", got)
	}
}

func TestOthersCannotUseThePage(t *testing.T) {
	t.Parallel()
	handler := (&trial{origin: origin, path: filepath.Join(t.TempDir(), "f"), out: io.Discard}).handler()
	for name, change := range map[string]func(*http.Request){
		"another name":   func(r *http.Request) { r.Host = "example.org:7391" },
		"another origin": func(r *http.Request) { r.Header.Set("Origin", "https://example.org") },
		"no origin":      func(r *http.Request) { r.Header.Del("Origin") },
	} {
		if got := request(t, handler, "POST", "/key", newPasskey(t).public(), change); got.Code != http.StatusForbidden {
			t.Errorf("%s: %d, want forbidden", name, got.Code)
		}
	}
}

func TestOnlyPublicDataIsAccepted(t *testing.T) {
	t.Parallel()
	server := &trial{origin: origin, path: filepath.Join(t.TempDir(), "f"), out: io.Discard}
	if got := request(t, server.handler(), "POST", "/key", map[string]string{"private": "AA=="}, nil); got.Code != http.StatusBadRequest {
		t.Errorf("an unknown field gives %d", got.Code)
	}
	other := newPasskey(t).sign("another text", nil)
	if got := request(t, server.handler(), "POST", "/approval", other, nil); got.Code != http.StatusBadRequest {
		t.Errorf("another text gives %d", got.Code)
	}
}

func TestArguments(t *testing.T) {
	t.Parallel()
	for want, args := range map[string][]string{
		"usage":          {},
		"usage:":         {"verify", "file"}, // no fingerprint
		"localhost:PORT": {"serve", "-addr", "127.0.0.1:7391", "file"},
	} {
		wantRefusal(t, run(args, io.Discard), want)
	}
}
