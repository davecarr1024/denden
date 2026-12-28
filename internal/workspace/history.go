package workspace

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

// maxCommits is more commits than one change should have.
const maxCommits = 200

// Commit is one commit since the base.
type Commit struct {
	ID, Message string
	// Patch is what the commit changed. For a merge it shows only what differs
	// from both of the commits that were merged.
	Patch string
}

// text runs a git command whose output is shown to a reader, and refuses what
// cannot be shown whole. The output may have what is left of limit after used
// bytes.
func (w *Workspace) text(ctx context.Context, limit, used int, args ...string) (string, error) {
	out, err := w.git(ctx, nil, limit-used, args...)
	switch {
	case errors.Is(err, errTooMuch):
		return "", &Refusal{Reason: fmt.Sprintf("more than %d bytes to show", limit)}
	case err != nil:
		return "", err
	case !utf8.Valid(out):
		return "", &Refusal{Reason: "text that is not UTF-8"}
	}
	return string(out), nil
}

// since lists the commits from the base to the head, oldest first.
func (w *Workspace) since(ctx context.Context) ([]string, error) {
	list, err := w.text(ctx, (maxCommits+1)*41, 0, "rev-list", "--reverse", "--topo-order",
		"--max-count="+strconv.Itoa(maxCommits+1), w.head, "^"+w.base)
	ids := strings.Fields(list)
	if len(ids) > maxCommits {
		err = &Refusal{Reason: fmt.Sprintf("more than %d commits", maxCommits)}
	}
	return ids, err
}

// Commits returns every commit from the base to the head, oldest first. All
// their messages and patches together may have at most limit bytes. The
// workspace must have been opened with its history, and the base must be an
// ancestor of the head.
func (w *Workspace) Commits(ctx context.Context, limit int) ([]Commit, error) {
	if _, err := w.git(ctx, nil, 0, "merge-base", "--is-ancestor", w.base, w.head); err != nil {
		if ctx.Err() != nil {
			return nil, err
		}
		return nil, &Refusal{Reason: "the base is not an ancestor of the head"}
	}
	ids, err := w.since(ctx)
	var commits []Commit
	used := 0
	for i := 0; err == nil && i < len(ids); i++ {
		var message, patch string
		message, err = w.text(ctx, limit, used, "log", "-1", "--no-show-signature", "--format=%B", ids[i])
		used += len(message)
		if err == nil {
			patch, err = w.text(ctx, limit, used, "diff-tree", "--root", "--no-commit-id", "-p", "--cc", "--no-renames",
				"--no-textconv", "--no-ext-diff", ids[i])
			used += len(patch)
		}
		commits = append(commits, Commit{ID: ids[i], Message: message, Patch: patch})
	}
	if err != nil {
		return nil, err
	}
	return commits, nil
}

// Difference returns how the tree of the head differs from that of the base, in
// at most limit bytes.
func (w *Workspace) Difference(ctx context.Context, limit int) (string, error) {
	return w.text(ctx, limit, 0, "diff-tree", "-r", "-p", "--no-renames", "--no-textconv", "--no-ext-diff", w.base, w.head)
}

// ChangedPaths returns the files that differ between the base and the head, and
// those that some commit since the base touched, each once and sorted. A merge
// touches what differs from all of the commits that were merged. The workspace
// must have been opened with its history.
func (w *Workspace) ChangedPaths(ctx context.Context) ([]string, error) {
	entries, err := w.compare(ctx, w.base, w.head)
	if err != nil {
		return nil, err
	}
	paths := make([]string, len(entries))
	for i, e := range entries {
		paths[i] = e.path
	}
	ids, err := w.since(ctx)
	for i := 0; err == nil && i < len(ids) && len(paths) <= w.limits.changes; i++ {
		var out []byte
		out, err = w.git(ctx, nil, w.limits.changes*1024, "diff-tree", "--root", "--no-commit-id", "-r", "-z",
			"--name-only", "-c", "--ignore-submodules=none", "--no-renames", ids[i])
		// Every name ends with a zero byte.
		names := strings.Split(string(out), "\x00")
		paths = append(paths, names[:len(names)-1]...)
		slices.Sort(paths)
		paths = slices.Compact(paths)
	}
	switch {
	case errors.Is(err, errTooMuch) || len(paths) > w.limits.changes:
		return nil, w.tooManyFiles()
	case err != nil:
		return nil, err
	}
	return paths, nil
}

// File returns a file of the base or the head commit, and whether it is there as
// text of at most limit bytes. A file that is not text, or not a file, is
// reported as absent; one that is over the limit is refused.
func (w *Workspace) File(ctx context.Context, commit, path string, limit int) (string, bool, error) {
	out, err := w.git(ctx, nil, 4096, "ls-tree", "-z", "--full-tree", commit, "--", path)
	if err != nil {
		return "", false, err
	}
	fields := strings.Fields(string(out))
	if len(fields) < 3 || fields[1] != "blob" || fields[0] == linkMode {
		return "", false, nil
	}
	content, err := w.git(ctx, nil, limit, "cat-file", "blob", fields[2])
	switch {
	case errors.Is(err, errTooMuch):
		return "", false, &Refusal{Path: path, Reason: fmt.Sprintf("is over %d bytes", limit)}
	case err != nil || binary(int64(len(content)), content):
		return "", false, err
	}
	return string(content), true, nil
}
