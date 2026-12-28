package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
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
	first := begin(t, handler)
	if got := request(t, handler, "POST", "/approval", p.sign(first, nil), nil).Body.String(); !strings.HasPrefix(got, "VALID") {
		t.Fatalf("approving says %q", got)
	}

	var out strings.Builder
	if err := run([]string{"verify", "-key", p.public().fingerprint(), file}, &out); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(out.String(), "VALID") || !strings.Contains(out.String(), first) {
		t.Errorf("verify says %q", out.String())
	}
	err := run([]string{"verify", "-key", p.public().fingerprint(), "-origin", "http://localhost:1", file}, io.Discard)
	wantRefusal(t, err, "REFUSED: it was signed on a page at")

	// The trial must report a passkey that did not verify the person.
	touched := p.sign(begin(t, handler), func(c *ceremony) { c.flags = userPresent })
	if got := request(t, handler, "POST", "/approval", touched, nil).Body.String(); !strings.HasPrefix(got, "REFUSED") {
		t.Errorf("an approval without verification says %q", got)
	}
}

// begin starts an attempt, and returns the text to sign.
func begin(t *testing.T, handler http.Handler) string {
	t.Helper()
	w := request(t, handler, "POST", "/attempt", struct{}{}, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("begin an attempt: %d %s", w.Code, w.Body)
	}
	return w.Body.String()
}

func TestAnOldApprovalCannotPassForANewOne(t *testing.T) {
	t.Parallel()
	file := filepath.Join(t.TempDir(), "approval.json")
	handler, p := (&trial{origin: origin, path: file, out: io.Discard}).handler(), newPasskey(t)
	request(t, handler, "POST", "/key", p.public(), nil)
	old := p.sign(begin(t, handler), nil)
	request(t, handler, "POST", "/approval", old, nil)

	if begin(t, handler) == old.Statement {
		t.Fatal("two attempts have the same text")
	}
	if got := request(t, handler, "POST", "/approval", old, nil); got.Code != http.StatusBadRequest {
		t.Errorf("the old approval gives %d %s", got.Code, got.Body)
	}
	// The new attempt never ended, so there is nothing to verify.
	err := run([]string{"verify", "-key", p.public().fingerprint(), file}, io.Discard)
	wantRefusal(t, err, "no approval")
}

func TestRepeatingUsesTheOriginalPasskey(t *testing.T) {
	t.Parallel()
	p := newPasskey(t)
	file := filepath.Join(t.TempDir(), "trial.json")
	original := record{Key: p.public()}
	if err := original.write(file); err != nil {
		t.Fatal(err)
	}
	h := (&trial{origin: origin, path: file, record: original, out: io.Discard}).handler()
	page := request(t, h, "GET", "/", nil, nil).Body.String()
	if strings.Contains(page, `id="enrol"`) || !strings.Contains(page, "Cancel") || !strings.Contains(page, "existing passkey") {
		t.Errorf("want instructions and no enrolment button:\n%s", page)
	}
	if got := request(t, h, "POST", "/key", newPasskey(t).public(), nil); got.Code != http.StatusConflict {
		t.Fatalf("a replacement key gave %d, want a conflict", got.Code)
	}
	saved, err := readRecord(file)
	if err != nil || saved.Key.fingerprint() != p.public().fingerprint() {
		t.Fatalf("the trial lost its original key: %v", err)
	}
}

func TestTrailingDataStopsTheTrial(t *testing.T) {
	t.Parallel()
	text, err := json.Marshal(record{Key: newPasskey(t).public()})
	if err != nil {
		t.Fatal(err)
	}
	for _, tail := range []string{"{}", "null", "garbage", "{"} {
		path := filepath.Join(t.TempDir(), "trial.json")
		if err := os.WriteFile(path, append(text, tail...), 0o600); err != nil {
			t.Fatal(err)
		}

		_, err := readRecord(path)

		wantRefusal(t, err, "data after the record")
	}
}

func TestOtherFilesAreNotOverwritten(t *testing.T) {
	t.Parallel()
	for _, text := range []string{"", "notes", "{}", `{"name": "denden"}`, `{"key": {}, "more": 1}`} {
		file := filepath.Join(t.TempDir(), "file")
		if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		// Port 0 would be free, so only the file can stop it.
		wantRefusal(t, serve("localhost:0", file, io.Discard), "not a file of this trial")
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
	for _, text := range []string{"", "another text"} { // No attempt has begun.
		other := newPasskey(t).sign(text, nil)
		if got := request(t, server.handler(), "POST", "/approval", other, nil); got.Code != http.StatusBadRequest {
			t.Errorf("the text %q gives %d", text, got.Code)
		}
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
