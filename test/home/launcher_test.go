// Package home_test checks how people open Den.
package home_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/davecarr1024/denden/internal/config"
)

// The launcher waits for a cold database and opens just one browser tab.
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

	var calls atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/readyz" {
			t.Errorf("checked %q instead of the readiness endpoint", r.URL.Path)
		}
		if calls.Add(1) == 1 {
			w.WriteHeader(http.StatusServiceUnavailable)
		}
	}))
	defer s.Close()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "xdg-open"), []byte("#!/bin/sh\necho \"$1\"\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "sh", "-c", strings.ReplaceAll(command, config.DenURL, s.URL))
	cmd.Env = append(os.Environ(), "PATH="+dir+":"+os.Getenv("PATH"), "NO_PROXY=127.0.0.1")
	out, err := cmd.CombinedOutput()
	if err != nil || calls.Load() != 2 || strings.TrimSpace(string(out)) != s.URL+"/" {
		t.Errorf("launcher made %d requests and opened %q, error %v", calls.Load(), out, err)
	}
}
