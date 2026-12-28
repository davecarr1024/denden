package workspace

import (
	"bytes"
	"context"
	"errors"
	"fmt"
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

// entry is one file that differs between two trees.
type entry struct {
	oldMode, mode, oldID, id string
	// status is git's letter: A for added, D for deleted, M for modified, T for
	// a changed type.
	status byte
	path   string
}

// tooManyFiles refuses a change of more files than the workspace takes.
func (w *Workspace) tooManyFiles() error {
	return &Refusal{Reason: fmt.Sprintf("more than %d files changed", w.limits.changes)}
}

// compare lists the files that differ between two trees. Renames are not
// looked for, so that moving a file away is seen as a deletion.
func (w *Workspace) compare(ctx context.Context, from, to string) ([]entry, error) {
	out, err := w.git(ctx, nil, w.limits.changes*1024, "diff-tree", "-r", "-z", "--raw", "--no-abbrev",
		"--ignore-submodules=none", "--no-renames", from, to)
	if errors.Is(err, errTooMuch) {
		return nil, w.tooManyFiles()
	}
	if err != nil {
		return nil, err
	}
	var entries []entry
	fields := strings.Split(string(out), "\x00")
	// Each record is its modes, IDs and status, and then its path.
	for i := 0; i+1 < len(fields); i += 2 {
		head := strings.Fields(strings.TrimPrefix(fields[i], ":"))
		entries = append(entries, entry{oldMode: head[0], mode: head[1], oldID: head[2], id: head[3],
			status: head[4][0], path: fields[i+1]})
	}
	if len(entries) > w.limits.changes {
		return nil, w.tooManyFiles()
	}
	return entries, nil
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
