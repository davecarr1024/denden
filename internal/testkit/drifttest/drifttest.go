// Package drifttest gives tests of status drift a GitHub of their own.
package drifttest

import (
	"archive/tar"
	"compress/gzip"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	driftv1 "github.com/davecarr1024/denden/gen/denden/drift/v1"
	"github.com/davecarr1024/denden/internal/drift"
)

// CommittedAt is the time of every commit.
var CommittedAt = time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)

// GitHub serves archives of repositories the way GitHub does.
type GitHub struct {
	drift.GitHub
	// Downloads counts the requests so far.
	Downloads atomic.Int32
	// Newest maps repositories to their newest commits. Set it before use.
	Newest map[string]string
}

// Commit returns a full commit hash made of one repeated digit.
func Commit(digit string) string { return strings.Repeat(digit, 40) }

// At names a repository at a commit.
func At(name, commit string) *driftv1.Repository {
	return &driftv1.Repository{Name: name, Commit: commit}
}

// Files maps paths to contents.
type Files map[string]string

// New serves repositories, each named "owner/name@commit".
func New(t testing.TB, repositories map[string]Files) *GitHub {
	t.Helper()
	g := &GitHub{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if name, ok := strings.CutPrefix(r.URL.Path, "/repos/"); ok {
			commit, ok := g.Newest[strings.TrimSuffix(name, "/commits/HEAD")]
			if !ok {
				w.WriteHeader(http.StatusNotFound)
			}
			_, _ = fmt.Fprint(w, commit)
			return
		}
		g.Downloads.Add(1)
		name, commit, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/"), "/tar.gz/")
		files, ok := repositories[name+"@"+commit]
		if !ok {
			http.NotFound(w, r)
			return
		}
		if err := write(w, commit, files); err != nil {
			t.Errorf("serve %s: %v", name, err)
		}
	}))
	t.Cleanup(server.Close)
	g.GitHub = drift.GitHub{Client: server.Client(), Archives: server.URL, API: server.URL, MaxBytes: 1 << 20, MaxFiles: 100}
	return g
}

func write(w http.ResponseWriter, commit string, files Files) error {
	zipped := gzip.NewWriter(w)
	archive := tar.NewWriter(zipped)
	folder := fmt.Sprintf("repository-%s/", commit)
	if err := archive.WriteHeader(&tar.Header{Typeflag: tar.TypeDir, Name: folder, Mode: 0o755, ModTime: CommittedAt}); err != nil {
		return err
	}
	for _, path := range slices.Sorted(maps.Keys(files)) {
		header := &tar.Header{
			Typeflag: tar.TypeReg, Name: folder + path, Mode: 0o644, ModTime: CommittedAt, Size: int64(len(files[path])),
		}
		if err := archive.WriteHeader(header); err != nil {
			return err
		}
		if _, err := archive.Write([]byte(files[path])); err != nil {
			return err
		}
	}
	if err := archive.Close(); err != nil {
		return err
	}
	return zipped.Close()
}
