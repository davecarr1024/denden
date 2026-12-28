package workspace

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha1"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// Rules say what a patch may not do, besides what no patch may.
type Rules struct {
	// Protected are patterns, as of path.Match, of files that may not be
	// added, changed, or deleted. One that ends in a slash protects the whole
	// directory, from the top of the repository. One without a slash matches
	// files of that name in every directory. Any other matches the whole path.
	Protected []string
	// Secret, if not empty, may not appear in the patch or a changed file.
	Secret string
}

func (r Rules) check() error {
	for _, pattern := range r.Protected {
		for _, part := range strings.Split(strings.TrimSuffix(pattern, "/"), "/") {
			if _, err := path.Match(part, "x"); err != nil || part == "" {
				return fmt.Errorf("protected pattern %q is not valid", pattern)
			}
		}
	}
	return nil
}

func (r Rules) protects(name string) bool {
	return slices.ContainsFunc(r.Protected, func(pattern string) bool {
		name := name
		if dir, ok := strings.CutSuffix(pattern, "/"); ok {
			parts := strings.Split(name, "/")
			depth := strings.Count(dir, "/") + 1
			if len(parts) < depth {
				return false
			}
			name = strings.Join(parts[:depth], "/")
			pattern = dir
		} else if !strings.Contains(pattern, "/") {
			name = path.Base(name)
		}
		matched, _ := path.Match(pattern, name)
		return matched
	})
}

func (r Rules) leaks(content []byte) bool {
	return r.Secret != "" && bytes.Contains(content, []byte(r.Secret))
}

// blob is a file of a tree.
type blob struct{ mode, id string }

// list returns everything that a commit or tree holds, by path, and refuses
// one with too many files or bytes.
func (w *Workspace) list(ctx context.Context, tree string) (map[string]blob, error) {
	out, err := w.git(ctx, nil, w.limits.files*512, "ls-tree", "-r", "-z", "-l", "--full-tree", tree)
	if err != nil {
		return nil, err
	}
	blobs := map[string]blob{}
	var total int64
	for _, record := range strings.Split(strings.TrimSuffix(string(out), "\x00"), "\x00") {
		head, name, found := strings.Cut(record, "\t")
		if !found {
			continue
		}
		// git refuses such a tree when it fetches it, but it is cheap to be sure.
		if !filepath.IsLocal(name) || hasGit(name) {
			return nil, &Refusal{name, "is not a path inside a repository"}
		}
		fields := strings.Fields(head)
		size, _ := strconv.ParseInt(fields[3], 10, 64)
		total += size
		blobs[name] = blob{mode: fields[0], id: fields[2]}
	}
	if len(blobs) > w.limits.files || total > w.limits.tree {
		return nil, errors.New("the commit has too many files or bytes")
	}
	return blobs, nil
}

// hasGit reports whether a part of the path is .git, in any case of letters.
func hasGit(name string) bool {
	return slices.ContainsFunc(strings.Split(name, "/"), func(part string) bool {
		return strings.EqualFold(part, ".git")
	})
}

func (w *Workspace) files() string { return filepath.Join(w.root, "files") }

// Checkout writes the files of the base commit into a directory of the
// workspace, replacing what was there, and returns it. Symbolic links and
// submodules are left out, and Patch keeps them as they are.
func (w *Workspace) Checkout(ctx context.Context) (string, error) {
	return w.write(ctx, w.base)
}

// write replaces the workspace's files with those of a tree.
func (w *Workspace) write(ctx context.Context, tree string) (string, error) {
	blobs, err := w.list(ctx, tree)
	if err != nil {
		return "", err
	}
	var names []string
	var ids strings.Builder
	for name, b := range blobs {
		if b.mode != linkMode && b.mode != submoduleMode {
			names = append(names, name)
			ids.WriteString(b.id + "\n")
		}
	}
	// Room for the contents and a line before each.
	out, err := w.git(ctx, strings.NewReader(ids.String()), int(w.limits.tree)+len(names)*128, "cat-file", "--batch")
	if err != nil {
		return "", err
	}
	dir := w.files()
	if err := errors.Join(os.RemoveAll(dir), os.Mkdir(dir, 0o700)); err != nil {
		return "", fmt.Errorf("prepare the files: %w", err)
	}
	contents := bufio.NewReader(bytes.NewReader(out))
	for _, name := range names {
		if err := writeNext(contents, filepath.Join(dir, name), blobs[name].mode); err != nil {
			return "", fmt.Errorf("write %q: %w", name, err)
		}
	}
	return dir, nil
}

// writeNext writes the next file of git's batch of contents.
func writeNext(batch *bufio.Reader, target, mode string) error {
	header, err := batch.ReadString('\n')
	if err != nil {
		return err
	}
	var id, kind string
	var size int
	if _, err := fmt.Sscan(header, &id, &kind, &size); err != nil {
		return err
	}
	// Each file ends with a newline of git's own.
	content := make([]byte, size+1)
	if _, err := io.ReadFull(batch, content); err != nil {
		return err
	}
	permissions := os.FileMode(0o600)
	if mode == programMode {
		permissions = 0o700
	}
	return errors.Join(
		os.MkdirAll(filepath.Dir(target), 0o700),
		os.WriteFile(target, content[:size], permissions),
	)
}

// Patch returns the changes that were made to the checked out files, as a
// patch against the base commit. It is empty if nothing changed. A change that
// is not accepted is a *Refusal.
func (w *Workspace) Patch(ctx context.Context, rules Rules) ([]byte, error) {
	if err := rules.check(); err != nil {
		return nil, err
	}
	blobs, err := w.list(ctx, w.base)
	if err != nil {
		return nil, err
	}
	edited, err := w.edited(blobs)
	if err != nil {
		return nil, err
	}
	// The index is built by hand, so that no ignore or attribute rule of the
	// repository can leave a file out or change it.
	var index strings.Builder
	for name, b := range blobs {
		if _, kept := edited[name]; !kept && b.mode != linkMode && b.mode != submoduleMode {
			fmt.Fprintf(&index, "0 %040d\t%s\x00", 0, name)
		}
	}
	for name, mode := range edited {
		id, err := w.store(ctx, name, blobs[name].id)
		if err != nil {
			return nil, err
		}
		fmt.Fprintf(&index, "%s %s\t%s\x00", mode, id, name)
	}
	if _, err := w.git(ctx, nil, 256, "read-tree", w.base); err != nil {
		return nil, err
	}
	if _, err := w.git(ctx, strings.NewReader(index.String()), 256, "update-index", "-z", "--index-info"); err != nil {
		return nil, err
	}
	_, patch, err := w.judge(ctx, rules)
	return patch, err
}

// edited returns the files that are now checked out, with their modes.
func (w *Workspace) edited(base map[string]blob) (map[string]string, error) {
	dir := w.files()
	modes := map[string]string{}
	var total int64
	err := filepath.WalkDir(dir, func(full string, entry fs.DirEntry, err error) error {
		if err != nil {
			return fmt.Errorf("read the files: %w", err)
		}
		name, _ := filepath.Rel(dir, full)
		switch {
		case hasGit(name):
			return &Refusal{name, "is inside .git"}
		case name == ".":
			if !entry.IsDir() {
				return errors.New("the files are not a directory")
			}
			return nil
		}
		for part := name; part != "."; part = path.Dir(part) {
			if mode := base[part].mode; mode == linkMode || mode == submoduleMode {
				return &Refusal{name, "replaces a symbolic link or submodule"}
			}
		}
		if entry.IsDir() {
			return nil
		}
		info, err := entry.Info()
		switch {
		case err != nil:
			return fmt.Errorf("read the files: %w", err)
		case info.Mode()&fs.ModeSymlink != 0:
			return &Refusal{name, "is a symbolic link"}
		case !info.Mode().IsRegular():
			return &Refusal{name, "is not a regular file"}
		}
		modes[name] = regularMode
		if info.Mode()&0o100 != 0 {
			modes[name] = programMode
		}
		total += info.Size()
		if len(modes) > w.limits.files || total > w.limits.tree {
			return errors.New("the edited files are too many or too large")
		}
		return nil
	})
	return modes, err
}

// store returns the ID of an edited file's contents, and adds them to the
// repository if they are not the ones that the base has.
func (w *Workspace) store(ctx context.Context, name, baseID string) (string, error) {
	content, err := os.ReadFile(filepath.Join(w.files(), name))
	if err != nil {
		return "", fmt.Errorf("read the files: %w", err)
	}
	id := fmt.Sprintf("%x", sha1.Sum(append(fmt.Appendf(nil, "blob %d\x00", len(content)), content...)))
	if id == baseID {
		return id, nil
	}
	return w.line(ctx, bytes.NewReader(content), "hash-object", "-w", "--no-filters", "--stdin")
}

// Apply applies a patch to the base commit and checks out the result,
// replacing what was checked out, and returns the directory. A patch that is
// not accepted is a *Refusal, and changes no file.
func (w *Workspace) Apply(ctx context.Context, patch []byte, rules Rules) (string, error) {
	if err := rules.check(); err != nil {
		return "", err
	}
	switch {
	case len(patch) > w.limits.patch:
		return "", &Refusal{Reason: "is too large"}
	case rules.leaks(patch):
		return "", &Refusal{Reason: "contains the secret"}
	}
	if _, err := w.git(ctx, nil, 256, "read-tree", w.base); err != nil {
		return "", err
	}
	// git itself refuses paths outside the repository or inside .git.
	_, err := w.git(ctx, bytes.NewReader(patch), 256, "apply", "--cached", "--whitespace=nowarn", "-")
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return "", &Refusal{Reason: "does not apply: " + err.Error()}
	}
	if err != nil {
		return "", err
	}
	tree, _, err := w.judge(ctx, rules)
	if err != nil {
		return "", err
	}
	return w.write(ctx, tree)
}

// judge checks what the index changes against the base, whoever made it so,
// and returns the tree of the index and its patch.
func (w *Workspace) judge(ctx context.Context, rules Rules) (string, []byte, error) {
	tree, err := w.line(ctx, nil, "write-tree")
	if err != nil {
		return "", nil, err
	}
	// Without renames, moving a file away from a protected path is a deletion.
	entries, err := w.compare(ctx, w.base, tree, "--no-renames")
	if err != nil {
		return "", nil, err
	}
	for _, e := range entries {
		if err := w.judgeEntry(ctx, e, rules); err != nil {
			return "", nil, err
		}
	}
	patch, err := w.git(ctx, nil, w.limits.patch, "diff-tree", "-r", "-p", "--no-renames", "--full-index",
		"--no-ext-diff", "--no-textconv", "--no-color", "--text", w.base, tree)
	switch {
	case errors.Is(err, errTooMuch):
		return "", nil, &Refusal{Reason: "is too large"}
	case err != nil:
		return "", nil, err
	case rules.leaks(patch):
		return "", nil, &Refusal{Reason: "contains the secret"}
	}
	return tree, patch, nil
}

func (w *Workspace) judgeEntry(ctx context.Context, e entry, rules Rules) error {
	name := e.path
	if name == "" {
		name = e.oldPath
	}
	refuse := func(reason string) error { return &Refusal{name, reason} }
	modes := []string{e.oldMode, e.mode}
	switch {
	case !filepath.IsLocal(name):
		return refuse("is outside the repository")
	case hasGit(name):
		return refuse("is inside .git")
	case rules.protects(name):
		return refuse("is protected")
	case rules.leaks([]byte(name)):
		// The name is not repeated, because it holds the secret.
		return &Refusal{Reason: "contains the secret"}
	case slices.Contains(modes, linkMode):
		return refuse("is a symbolic link")
	case slices.Contains(modes, submoduleMode):
		return refuse("is a submodule")
	case e.status == 'A' && e.mode != regularMode, e.status != 'A' && e.status != 'D' && e.mode != e.oldMode:
		return refuse("changes a mode")
	}
	for i, id := range []string{e.oldID, e.id} {
		if modes[i] == noMode {
			continue
		}
		size, isBinary, err := w.inspect(ctx, id)
		switch {
		case err != nil:
			return err
		case isBinary:
			return refuse("has binary contents")
		case size > w.limits.file:
			return refuse("is too large")
		}
	}
	return nil
}
