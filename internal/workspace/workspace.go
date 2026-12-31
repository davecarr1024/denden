// Package workspace holds the files of two commits of a public GitHub
// repository in a temporary directory of its own, and makes and applies patches
// against the first, the base. The second, the head, is where an edit starts. It uses no credential. Everything that comes from a
// repository or a patch is treated as hostile: nothing in it is run, and no
// symbolic link is created or followed.
//
// An editor and the repository belong to the same user, so an editor that is not
// confined could alter the repository that its own patch is checked with. Apply,
// in a workspace that no editor has reached, is therefore the check that counts.
// Whoever runs an editor must show it only the directory it edits, and end every
// process it leaves behind, for example with a container of its own.
//
// The limits here stop early, but are not exact. The disk, memory, and number of
// processes need limits of their own, around the worker.
//
// It needs the git program.
package workspace

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// limits bound what a workspace takes.
type limits struct {
	fetch      time.Duration // to fetch both commits
	look       time.Duration // how often to measure the repository meanwhile
	repository int64         // bytes that the fetched repository has on disk
	tree       int64         // bytes of all files of one commit, unpacked
	files      int           // files of one commit
	file       int64         // bytes of a file that is changed or patched
	changes    int           // changed files
	patch      int           // bytes of a patch
}

var defaults = limits{
	fetch:      5 * time.Minute,
	look:       100 * time.Millisecond,
	repository: 200 << 20,
	tree:       100 << 20,
	files:      20000,
	file:       1 << 20,
	changes:    3000,
	patch:      512 << 10,
}

// Source names what to fetch.
type Source struct {
	// Repository is a public GitHub repository, as owner/name.
	Repository string
	// Base and Head are full commit IDs. They may be the same.
	Base, Head string
	// History fetches every commit before the two as well, which Commits needs.
	History bool
	// LocalRepositories is for tests only. If set, the repository is fetched
	// from the directory owner/name below it, and not from GitHub.
	LocalRepositories string

	limits *limits
}

var (
	repositoryName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]{0,38}/[A-Za-z0-9_.][A-Za-z0-9_.-]{0,99}$`)
	commitID       = regexp.MustCompile(`^[0-9a-f]{40}$`)
)

// location checks the source and returns where to fetch it from, and how.
func (s Source) location() (url, protocol string, err error) {
	_, name, _ := strings.Cut(s.Repository, "/")
	switch {
	case !repositoryName.MatchString(s.Repository) || name == "." || name == "..":
		return "", "", errors.New("the repository is not given as owner/name")
	case !commitID.MatchString(s.Base) || !commitID.MatchString(s.Head):
		return "", "", errors.New("a commit is not given by its full ID")
	case s.LocalRepositories != "":
		return "file://" + filepath.Join(s.LocalRepositories, s.Repository), "file", nil
	}
	return "https://github.com/" + s.Repository, "https", nil
}

// Workspace is a temporary directory with a base and a head commit. Close
// removes it. It is not safe for concurrent use.
type Workspace struct {
	root, protocol, base, head string
	limits                     limits
	// written is set once the workspace has held files, for Edit or Apply.
	written bool
	history bool
}

// Open fetches the two commits into a new workspace. It leaves nothing behind
// if it fails.
func Open(ctx context.Context, source Source) (*Workspace, error) {
	url, protocol, err := source.location()
	if err != nil {
		return nil, err
	}
	root, err := os.MkdirTemp("", "denden-workspace-")
	if err != nil {
		return nil, fmt.Errorf("make a workspace: %w", err)
	}
	w := &Workspace{root: root, protocol: protocol, base: source.Base, head: source.Head, history: source.History, limits: defaults}
	if source.limits != nil {
		w.limits = *source.limits
	}
	if err := w.fetch(ctx, url); err != nil {
		return nil, errors.Join(fmt.Errorf("fetch %s: %w", source.Repository, err), w.Close())
	}
	return w, nil
}

// Close removes the workspace.
func (w *Workspace) Close() error {
	err := os.RemoveAll(w.root)
	if err == nil {
		return nil
	}
	// An edit can leave a directory that nothing can be removed from.
	_ = filepath.WalkDir(w.root, func(name string, entry fs.DirEntry, _ error) error {
		if entry != nil && entry.IsDir() {
			_ = os.Chmod(name, 0o700)
		}
		return nil
	})
	if err := os.RemoveAll(w.root); err != nil {
		return fmt.Errorf("remove the workspace: %w", withoutPath(err))
	}
	return nil
}

// errSlow ends a fetch that has run into its own time limit.
var errSlow = fmt.Errorf("the fetch took too long: %w", context.DeadlineExceeded)

// attributes overrides every .gitattributes file of a repository, so that none
// can hide a change from a diff or alter the bytes of a file.
const attributes = "* !diff !text !eol !ident !filter !working-tree-encoding !merge !whitespace\n"

func (w *Workspace) fetch(ctx context.Context, url string) error {
	ctx, stop := context.WithTimeoutCause(ctx, w.limits.fetch, errSlow)
	defer stop()

	if _, err := w.git(ctx, nil, 4096, "init", "--quiet", "--bare", "--template="); err != nil {
		return err
	}
	info := filepath.Join(w.root, "repo.git", "info")
	if err := errors.Join(
		os.MkdirAll(info, 0o700),
		os.WriteFile(filepath.Join(info, "attributes"), []byte(attributes), 0o600),
	); err != nil {
		return fmt.Errorf("prepare the repository: %w", withoutPath(err))
	}

	tooLarge := fmt.Errorf("the repository is larger than %d bytes", w.limits.repository)
	// The fetch has a context of its own, which also ends the watch of it.
	during, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	watched := make(chan struct{})
	go func() {
		defer close(watched)
		watch(during, w.root, w.limits.repository, w.limits.look, func() { cancel(tooLarge) })
	}()
	// git has no limit of its own on what it fetches.
	arguments := []string{"fetch", "--quiet", "--no-tags", "--no-recurse-submodules"}
	if !w.history {
		arguments = append(arguments, "--depth=1")
	}
	err := w.remote(during, append(arguments, "--end-of-options", url, w.base, w.head)...)
	// A server that does not finish in time was not reached either.
	if errors.Is(err, errSlow) {
		err = fmt.Errorf("%w: %w", ErrUnreachable, err)
	}
	// A repository that is too large stays so, however the fetch of it ended.
	if (err == nil || errors.Is(err, ErrUnreachable)) && size(w.root) > w.limits.repository {
		err = tooLarge
	}
	cancel(nil)
	<-watched
	if err != nil {
		return err
	}
	for _, id := range []string{w.base, w.head} {
		kind, err := w.line(ctx, nil, "cat-file", "-t", id)
		if err != nil {
			return err
		}
		if kind != "commit" {
			return fmt.Errorf("%s is a %s, not a commit", id, kind)
		}
	}
	return nil
}

// watch calls exceeded once the directory holds more than limit bytes, and
// returns then or when the context ends.
func watch(ctx context.Context, dir string, limit int64, every time.Duration, exceeded func()) {
	ticker := time.NewTicker(every)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if size(dir) > limit {
				exceeded()
				return
			}
		}
	}
}

// size adds up the files in a directory. A pack may be renamed while
// walking the directory. Ignore a missing entry, but any other failure
// must stop the fetch as if it were too big.
func size(dir string) int64 {
	var total int64
	err := filepath.Walk(dir, func(_ string, info fs.FileInfo, err error) error {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err == nil && !info.IsDir() {
			total += info.Size()
		}
		return err
	})
	if err != nil {
		return math.MaxInt64
	}
	return total
}
