package workspace

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Modes that git gives to the entries of a tree.
const (
	noMode        = "000000"
	regularMode   = "100644"
	programMode   = "100755"
	linkMode      = "120000"
	submoduleMode = "160000"
)

// Why a change has no text.
const (
	omittedBinary    = "binary"
	omittedEmpty     = "empty file"
	omittedSame      = "contents unchanged"
	omittedSubmodule = "submodule"
	omittedTooLarge  = "too large"
	omittedNoRoom    = "no room left for its text"
)

// Refusal says why a file or a patch is not accepted.
type Refusal struct {
	// Path is the file that was refused, or empty if it is not about one file.
	Path   string
	Reason string
}

func (r *Refusal) Error() string {
	if r.Path == "" {
		return "refused: " + r.Reason
	}
	return fmt.Sprintf("refused: %q %s", r.Path, r.Reason)
}

// Change is one file that differs between two commits. Paths are the bytes
// that git holds, which need not be UTF-8, and neither must the text.
type Change struct {
	// Status is added, deleted, modified, renamed, or type changed.
	Status string
	// OldPath is empty for an added file, and Path for a deleted one.
	OldPath, Path string
	// OldMode and Mode are git's modes: 100644 for a file, 100755 for a
	// program, 120000 for a symbolic link, 160000 for a submodule, and 000000
	// where there is no file.
	OldMode, Mode string
	OldSize, Size int64
	Binary        bool
	// Diff holds the hunks of the change. If it is empty, Omitted says why.
	Diff    string
	Omitted string
}

// entry is one line of git's raw comparison of two trees.
type entry struct {
	oldMode, mode, oldID, id string
	status                   byte
	oldPath, path            string
}

var statuses = map[byte]string{'A': "added", 'D': "deleted", 'M': "modified", 'R': "renamed", 'T': "type changed"}

// compare lists the files that differ between two trees.
func (w *Workspace) compare(ctx context.Context, from, to string, renames string) ([]entry, error) {
	out, err := w.git(ctx, nil, w.limits.changes*1024, "diff-tree", "-r", "-z", "--raw", "--no-abbrev",
		"--ignore-submodules=none", renames, from, to)
	tooMany := &Refusal{Reason: fmt.Sprintf("more than %d files changed", w.limits.changes)}
	if errors.Is(err, errTooMuch) {
		return nil, tooMany
	}
	if err != nil {
		return nil, err
	}
	var entries []entry
	fields := strings.Split(string(out), "\x00")
	// Each record is its modes, IDs and status, and then one or two paths.
	for i := 0; i+1 < len(fields); i += 2 {
		head := strings.Fields(strings.TrimPrefix(fields[i], ":"))
		e := entry{oldMode: head[0], mode: head[1], oldID: head[2], id: head[3], status: head[4][0],
			oldPath: fields[i+1], path: fields[i+1]}
		switch e.status {
		case 'A':
			e.oldPath = ""
		case 'D':
			e.path = ""
		case 'R':
			i++
			e.path = fields[i+1]
		}
		entries = append(entries, e)
	}
	if len(entries) > w.limits.changes {
		return nil, tooMany
	}
	return entries, nil
}

// Changes lists every file that differs between the base and the head, with
// the text of each change or the reason why there is none.
func (w *Workspace) Changes(ctx context.Context) ([]Change, error) {
	entries, err := w.compare(ctx, w.base, w.head, "--find-renames")
	if err != nil {
		return nil, err
	}
	// git compares a new or deleted file with the empty one.
	empty, err := w.line(ctx, strings.NewReader(""), "hash-object", "-w", "--stdin")
	if err != nil {
		return nil, err
	}
	changes := make([]Change, 0, len(entries))
	room := w.limits.diffs
	for _, e := range entries {
		change, err := w.change(ctx, e, empty)
		if err != nil {
			return nil, err
		}
		if len(change.Diff) > room {
			change.Diff, change.Omitted = "", omittedNoRoom
		}
		room -= len(change.Diff)
		changes = append(changes, change)
	}
	return changes, nil
}

func (w *Workspace) change(ctx context.Context, e entry, empty string) (Change, error) {
	c := Change{Status: statuses[e.status], OldPath: e.oldPath, Path: e.path, OldMode: e.oldMode, Mode: e.mode}
	ids := []string{e.oldID, e.id}
	var sizes [2]int64
	for i, mode := range []string{e.oldMode, e.mode} {
		if mode == noMode || mode == submoduleMode {
			ids[i] = empty
			continue
		}
		size, content, err := w.inspect(ctx, ids[i])
		if err != nil {
			return Change{}, err
		}
		sizes[i], c.Binary = size, c.Binary || binary(size, content)
	}
	c.OldSize, c.Size = sizes[0], sizes[1]
	switch {
	case e.oldMode == submoduleMode || e.mode == submoduleMode:
		c.Omitted = omittedSubmodule
	case e.oldID == e.id:
		c.Omitted = omittedSame
	case c.Binary:
		c.Omitted = omittedBinary
	case max(c.OldSize, c.Size) > w.limits.file:
		c.Omitted = omittedTooLarge
	default:
		// A file of short lines grows by a sign on each, and by its headers.
		out, err := w.git(ctx, nil, int(w.limits.file)*5+4096, "diff", "--no-ext-diff", "--no-textconv",
			"--no-color", "--text", ids[0], ids[1])
		if err != nil {
			return Change{}, err
		}
		if at := bytes.Index(out, []byte("\n@@ ")); at >= 0 {
			c.Diff = string(out[at+1:])
		} else {
			c.Omitted = omittedEmpty
		}
	}
	return c, nil
}

// inspect returns the size of a file and its contents, or only their start if
// the file is over the limit.
func (w *Workspace) inspect(ctx context.Context, id string) (int64, []byte, error) {
	text, err := w.line(ctx, nil, "cat-file", "-s", id)
	if err != nil {
		return 0, nil, err
	}
	size, err := strconv.ParseInt(text, 10, 64)
	if err != nil {
		return 0, nil, errors.New("git gave no size of a file")
	}
	content, err := w.git(ctx, nil, int(w.limits.file), "cat-file", "blob", id)
	if errors.Is(err, errTooMuch) {
		err = nil
	}
	return size, content, err
}

// binary reports whether a file has a zero byte or is not UTF-8. If only its
// start was read, the last character may be cut in half, so only zero bytes count.
func binary(size int64, content []byte) bool {
	return bytes.IndexByte(content, 0) >= 0 || int64(len(content)) == size && !utf8.Valid(content)
}

// File is one file of a commit.
type File struct {
	Mode    string
	Size    int64
	Content []byte
}

// ReadFile reads a file of the base or the head commit. A missing file is
// fs.ErrNotExist. A symbolic link, a submodule, a directory, and a file over
// the limit are a *Refusal, and have no content.
func (w *Workspace) ReadFile(ctx context.Context, commit, name string) (File, error) {
	if commit != w.base && commit != w.head {
		return File{}, errors.New("the commit is neither the base nor the head")
	}
	if !filepath.IsLocal(name) {
		return File{}, &Refusal{name, "is outside the repository"}
	}
	out, err := w.git(ctx, nil, 8192, "ls-tree", "-z", "-l", "--full-tree", commit, "--", name)
	if err != nil {
		return File{}, err
	}
	record, _, found := strings.Cut(string(out), "\x00")
	head, listed, _ := strings.Cut(record, "\t")
	if !found || listed != name {
		return File{}, fmt.Errorf("read %q: %w", name, fs.ErrNotExist)
	}
	fields := strings.Fields(head)
	file := File{Mode: fields[0]}
	// Directories and submodules have no size.
	file.Size, _ = strconv.ParseInt(fields[3], 10, 64)
	switch {
	case fields[1] == "tree":
		return file, &Refusal{name, "is a directory"}
	case file.Mode == submoduleMode:
		return file, &Refusal{name, "is a submodule"}
	case file.Mode == linkMode:
		return file, &Refusal{name, "is a symbolic link"}
	case file.Size > w.limits.file:
		return file, &Refusal{name, "is too large"}
	}
	file.Content, err = w.git(ctx, nil, int(w.limits.file), "cat-file", "blob", fields[2])
	return file, err
}
