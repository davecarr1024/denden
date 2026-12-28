// Package home_test checks how people open Den.
package home_test

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/davecarr1024/denden/internal/config"
)

// The launcher waits for a cold database and only then opens just one browser
// tab.
func TestDenOpensWhenReady(t *testing.T) {
	t.Parallel()
	entry, err := os.ReadFile("../../scripts/den.desktop")
	if err != nil {
		t.Fatal(err)
	}
	const prefix = `Exec=sh -c "`
	_, rest, ok := strings.Cut(string(entry), prefix)
	command, _, closed := strings.Cut(rest, "\"\n")
	if !ok || !closed || strings.Count(command, config.DenURL+"/") != 2 {
		t.Fatalf("expected the launcher to wait for and open %s", config.DenURL)
	}

	dir := t.TempDir()
	var calls atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/readyz" {
			t.Errorf("checked %q instead of the readiness endpoint", r.URL.Path)
		}
		switch calls.Add(1) {
		case 1:
			// A starting server may accept a connection and drop it before the headers.
			panic(http.ErrAbortHandler)
		case 2:
			w.WriteHeader(http.StatusServiceUnavailable)
		case 3:
			// Written before the answer, so it is there once curl succeeds.
			if err := os.WriteFile(filepath.Join(dir, "ready"), nil, 0o600); err != nil {
				t.Error(err)
			}
		}
	}))
	defer s.Close()
	// A browser opened before the server is ready prints something else.
	const opener = "#!/bin/sh\n[ -e \"${0%/*}/ready\" ] || echo 'before ready:'\necho \"$1\"\n"
	if err := os.WriteFile(filepath.Join(dir, "xdg-open"), []byte(opener), 0o700); err != nil {
		t.Fatal(err)
	}
	// Only the port changes. The proxy exception for localhost must still
	// work on a desktop with a proxy.
	address := "http://localhost:" + strconv.Itoa(s.Listener.Addr().(*net.TCPAddr).Port)
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "sh", "-c", strings.ReplaceAll(command, config.DenURL, address))
	cmd.Env = append(os.Environ(), "PATH="+dir+":"+os.Getenv("PATH"), "NO_PROXY=", "no_proxy=", "http_proxy=http://127.0.0.1:1")
	// The shell's curl outlives it and holds the output open, so stop waiting
	// for that soon after the time is up.
	cmd.WaitDelay = time.Second
	out, err := cmd.CombinedOutput()
	if err != nil || calls.Load() != 3 || strings.TrimSpace(string(out)) != address+"/" {
		t.Errorf("launcher made %d requests and opened %q, error %v", calls.Load(), out, err)
	}
}
