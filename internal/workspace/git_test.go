package workspace

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// served is a workspace that goes to a small local server over HTTP.
func served(t *testing.T, handler http.HandlerFunc) (*Workspace, string) {
	t.Helper()
	o := newOrigin(t)
	base := o.commit(map[string]string{"a": "one\n"})
	w := o.open(base, base)
	w.protocol = "http"
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	return w, server.URL + "/" + repository
}

// imitation is what a server sends to have git show an outage, behind "remote:".
const imitation = "s3cret words\nfatal: early EOF\nfatal: the remote end hung up unexpectedly\n" +
	"fatal: unable to access 'x': Could not resolve host: y\n"

func answering(status int) http.HandlerFunc {
	return func(response http.ResponseWriter, _ *http.Request) {
		response.Header().Set("Content-Type", "text/plain; charset=utf-8")
		response.WriteHeader(status)
		_, _ = io.WriteString(response, imitation)
	}
}

func TestOnlyAServerThatCannotBeReachedIsUnreachable(t *testing.T) {
	for name, test := range map[string]struct {
		handler     http.HandlerFunc
		refuses     bool
		unreachable bool
	}{
		"refused": {refuses: true, unreachable: true},
		"cut off": {handler: func(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) }, unreachable: true},
		"503":     {handler: answering(http.StatusServiceUnavailable), unreachable: true},
		"429":     {handler: answering(http.StatusTooManyRequests), unreachable: true},
		"401":     {handler: answering(http.StatusUnauthorized)},
		"403":     {handler: answering(http.StatusForbidden)},
		"404":     {handler: answering(http.StatusNotFound)},
	} {
		t.Run(name, func(t *testing.T) {
			w, url := served(t, test.handler)
			if test.refuses {
				closed := httptest.NewServer(nil)
				closed.Close()
				url = closed.URL + "/" + repository
			}
			for command, args := range map[string][]string{
				"fetch": {"fetch", "--quiet", url, absent},
				"push":  {"push", "--quiet", url, w.base + ":refs/heads/a"},
			} {
				err := w.remote(t.Context(), args...)
				// The whole text, so it holds nothing of what git or the server wrote.
				want := "git " + command + ": exit status 128"
				if test.unreachable {
					want = "the other repository could not be reached: " + want
				}
				if err == nil || err.Error() != want || errors.Is(err, ErrUnreachable) != test.unreachable {
					t.Errorf("got %v, not %q", err, want)
				}
			}
		})
	}
}

func TestAFetchThatTakesTooLong(t *testing.T) {
	// stalls answers nothing until git has gone.
	stalls := func(then func()) http.HandlerFunc {
		return func(_ http.ResponseWriter, r *http.Request) {
			then()
			<-r.Context().Done()
		}
	}
	t.Run("its own limit", func(t *testing.T) {
		w, url := served(t, stalls(func() {}))
		w.limits.fetch = 2 * time.Second
		if err := w.fetch(t.Context(), url); !errors.Is(err, ErrUnreachable) || !errors.Is(err, context.DeadlineExceeded) {
			t.Fatal(err)
		}
	})
	t.Run("the caller's context ended", func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		w, url := served(t, stalls(cancel))
		if err := w.fetch(ctx, url); !errors.Is(err, context.Canceled) || errors.Is(err, ErrUnreachable) {
			t.Fatal(err)
		}
	})
	t.Run("the repository is too large", func(t *testing.T) {
		w, url := served(t, stalls(func() {}))
		w.limits.repository = 10
		err := w.fetch(t.Context(), url)
		failed(t, err, "larger than 10 bytes")
		if errors.Is(err, ErrUnreachable) {
			t.Fatal(err)
		}
	})
}

func TestWhatGitSaysAboutTheOtherSide(t *testing.T) {
	const hungUp = "fatal: the remote end hung up unexpectedly\n"
	const access = "fatal: unable to access 'https://github.com/o/r/': "
	check := func(want bool, texts ...string) {
		t.Helper()
		for _, said := range texts {
			if unreached([]byte(said)) != want {
				t.Errorf("%q: %v", said, !want)
			}
		}
	}
	check(true,
		access+"Could not resolve host: github.com\n",
		access+"transfer closed with 5 bytes remaining to read\n",
		access+"The requested URL returned error: 408\n",
		"error: RPC failed; curl 56 Recv failure: Connection reset by peer\n"+hungUp,
		"error: RPC failed; HTTP 502 curl 22 The requested URL returned error: 502\n",
		"fatal: early EOF\n",
		hungUp,
	)
	check(false,
		access+"The requested URL returned error: 401\n",
		access+"server certificate verification failed\n",
		"error: RPC failed; HTTP 403 curl 22 The requested URL returned error: 403\n"+hungUp,
		"fatal: git upload-pack: not our ref 0123\n"+hungUp,
		"fatal: remote error: no\nfatal: early EOF\n",
		" ! [remote rejected] a -> a (no)\n"+hungUp,
		"fatal: repository 'https://github.com/o/r/' not found\n",
		"remote: fatal: early EOF\n",
		"something new\n",
	)
}

func TestOnlyTheEndOfWhatGitSaysIsKept(t *testing.T) {
	kept := &tail{limit: 24}
	write := func(text string) string {
		if n, err := kept.Write([]byte(text)); n != len(text) || err != nil {
			t.Fatal(n, err)
		}
		return string(kept.lines())
	}
	if got := write("one\n"); got != "one\n" {
		t.Errorf("got %q", got)
	}
	// What is left of a line that lost its start is not read.
	if got := write("remote: " + strings.Repeat("x", 20) + "fatal: early EOF\nlast\n"); got != "last\n" {
		t.Errorf("got %q", got)
	}
}
