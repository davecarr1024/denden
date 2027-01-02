package workspace

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha1"
	"errors"
	"fmt"
	"go/format"
	"go/parser"
	"go/token"
	"io"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode"

	"golang.org/x/text/cases"
	"golang.org/x/text/unicode/norm"
)

// Rules say what a patch may not do, besides what no patch may.
type Rules struct {
	// Allow is asked about every file that the patch adds, changes, or deletes,
	// after all other checks of it, and refuses it with a *Refusal. It is needed,
	// so that leaving it out permits nothing. Allowed gives Denden's own rules.
	Allow func(Changed) error
	// Secret, if not empty, may not appear in the patch, in the name of a changed
	// file, or in its contents before or after. Only the plain string is found.
	Secret string
	// EmptyDeletes has Edit and Replace delete a file that has contents in the head
	// and none at all now, and leave out a new one without any. One that is empty in
	// the base may be empty, and stays. Both writers set it, because they cannot
	// delete otherwise. A file of gen/ is the generator's to delete.
	EmptyDeletes bool
	// written is the directory of the files that Edit or Replace wrote, opened before
	// an editor ran, so that a deletion stays in it whatever is replaced since.
	written *os.Root
}

// Generator makes some files of a repository from others.
type Generator struct {
	// Command makes the command that reads the files, in the directory where it runs,
	// and writes what it makes from them below another, which is empty.
	Command func(to string) *exec.Cmd
	// Makes reports whether a file is one of those to make, by its path.
	Makes func(name string) bool
	// Add, if not nil, runs after those files were made, and may add to others of
	// the repository what only a program can tell. It reaches them through their
	// root, and the rules judge what it changed like the rest.
	Add func(ctx context.Context, files *os.Root) error
}

// Changed is one file that differs between the base and the result.
type Changed struct {
	Path           string
	Added, Deleted bool
	// Before and After are the contents, and nil where there is no file.
	Before, After []byte
}

// attributesFile reports whether a file changes what a later checkout does. No
// rules permit changing one.
func attributesFile(name string) bool {
	last := folded(path.Base(name))
	return last == ".gitattributes" || last == ".gitmodules"
}

func (r Rules) leaks(content []byte) bool {
	return r.Secret != "" && bytes.Contains(content, []byte(r.Secret))
}

// hide removes the path from a refusal if it holds the secret. No other error
// names a file.
func (r Rules) hide(err error) error {
	var refusal *Refusal
	if errors.As(err, &refusal) && r.leaks([]byte(refusal.Path)) {
		return &Refusal{Reason: "a path contains the secret"}
	}
	return err
}

// blob is a file of a tree.
type blob struct {
	mode, id string
	size     int64
}

// Files returns the path of every file of the base or the head commit, in order.
func (w *Workspace) Files(ctx context.Context, commit string) ([]string, error) {
	blobs, err := w.list(ctx, commit)
	return slices.Sorted(maps.Keys(blobs)), err
}

// list returns everything that a commit or tree holds, by path, and refuses
// one with too many files or bytes.
func (w *Workspace) list(ctx context.Context, tree string) (map[string]blob, error) {
	out, err := w.git(ctx, nil, w.limits.files*512, "ls-tree", "-r", "-z", "-l", "--full-tree", tree)
	tooMuch := &Refusal{Reason: "the commit or patch gives too many files or bytes"}
	if errors.Is(err, errTooMuch) {
		return nil, tooMuch
	}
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
		if err := checkPath(name); err != nil {
			return nil, err
		}
		fields := strings.Fields(head)
		size, err := strconv.ParseInt(fields[3], 10, 64)
		if err != nil && fields[1] == "blob" {
			return nil, errors.New("git cannot read a file of the commit")
		}
		total += size
		blobs[name] = blob{mode: fields[0], id: fields[2], size: size}
	}
	if len(blobs) > w.limits.files || total > w.limits.tree {
		return nil, tooMuch
	}
	return blobs, distinct(blobs)
}

// checkPath refuses a path that cannot be written, or not inside the files. git
// refuses most of them too, but not all, and without saying why. A long path is
// not repeated.
func checkPath(name string) error {
	const longest, longestPart = 1024, 255
	switch {
	case len(name) > longest,
		slices.ContainsFunc(strings.Split(name, "/"), func(part string) bool { return len(part) > longestPart }):
		return &Refusal{Reason: "a path is too long"}
	case name == "." || strings.ContainsRune(name, 0) || !filepath.IsLocal(name) || path.Clean(name) != name || hasGit(name):
		return &Refusal{name, "is not a path inside a repository"}
	}
	return nil
}

// distinct refuses files that some file system would take for one, and a file
// that is also a directory. Otherwise one could replace another when they are
// written, after both were checked.
func distinct(files map[string]blob) error {
	type use struct {
		name string
		file bool
	}
	uses := map[string]use{}
	// In order, so that the same files always give the same answer.
	for _, name := range slices.Sorted(maps.Keys(files)) {
		// Both have the same number of parts. The parents are parts of the same two
		// strings, so that a deep path takes little memory.
		part, key := name, folded(name)
		for more := true; more; {
			now := use{part, part == name}
			before, found := uses[key]
			switch {
			case !found:
				uses[key] = now
			case before.name != part:
				return &Refusal{name, "has the name of another file, but for case or form"}
			case before.file || now.file:
				return &Refusal{name, "is a file and a directory"}
			}
			part, more = parent(part)
			key, _ = parent(key)
		}
	}
	return nil
}

// parent returns the directory that a path is in, and false at the top.
func parent(name string) (string, bool) {
	at := strings.LastIndexByte(name, '/')
	return name[:max(at, 0)], at >= 0
}

// folded returns the path in a form that is the same for all names that macOS or
// Windows may take for one: without regard to case, to how accents are written, to
// characters that do not show, and to dots and spaces at the end of a part. Bytes
// that are not UTF-8 all count as the same character.
func folded(name string) string {
	parts := strings.Split(name, "/")
	for i, part := range parts {
		part = strings.Map(func(r rune) rune {
			if unicode.Is(unicode.Cf, r) {
				return -1
			}
			return r
		}, part)
		parts[i] = strings.TrimRight(norm.NFC.String(cases.Fold().String(norm.NFD.String(part))), " .")
	}
	return strings.Join(parts, "/")
}

// hasGit reports whether a part of the path is .git, or is read as .git by the
// file systems of macOS or Windows. git refuses the same names, but does not say
// that this was the reason.
func hasGit(name string) bool {
	separator := func(r rune) bool { return r == '/' || r == '\\' }
	return slices.ContainsFunc(strings.FieldsFunc(name, separator), func(part string) bool {
		part, _, _ = strings.Cut(part, ":")
		part = folded(part)
		return part == ".git" || part == "git~1"
	})
}

func (w *Workspace) files() string { return filepath.Join(w.root, "files") }

// unused checks the rules, and that the workspace is as Open left it.
func (w *Workspace) unused(rules Rules) error {
	switch {
	case w.written:
		return errors.New("the workspace was used before")
	case rules.Allow == nil:
		return errors.New("the rules do not say what is allowed")
	}
	return nil
}

// Edit writes the files of the head commit into a directory, runs an editor
// there, and returns a patch against the base that holds the whole difference:
// what the head already changed, and what the editor did. The rules judge all of
// it, because the head may come from an earlier editor. With the head at the
// base, this is what the editor changed. The patch is empty if the result equals
// the base. A change that is not accepted is a *Refusal. Symbolic links and
// submodules are not written, and stay as they are.
//
// A .go file outside gen/ that the editor changed or added is formatted as gofmt
// does, if it parses, and the patch and the rules see the result. The files in
// the directory stay as the editor left them, but for one that the rules have
// deleted for being empty.
//
// The editor makes the command for the directory, which is also where it runs. It
// gets only the environment that the command names. If it fails, or a process
// that it started is seen to go on, there is no patch. The settings that confine
// the command are kept, but it always gets a process group of its own. What it prints goes where
// the command says, so the caller has to limit it and must not trust it.
func (w *Workspace) Edit(ctx context.Context, editor func(dir string) *exec.Cmd, rules Rules) ([]byte, error) {
	return w.EditAndGenerate(ctx, editor, nil, rules)
}

// EditAndGenerate is Edit with a generator, if that is not nil, which makes its
// files again from what the editor left. It never sees an edit that the rules refuse.
func (w *Workspace) EditAndGenerate(
	ctx context.Context, editor func(dir string) *exec.Cmd, generator *Generator, rules Rules,
) ([]byte, error) {
	if err := w.unused(rules); err != nil {
		return nil, err
	}
	dir, err := w.write(ctx, w.head)
	if err == nil {
		rules.written, err = os.OpenRoot(dir)
	}
	if err != nil {
		return nil, rules.hide(withoutPath(err))
	}
	defer func() { _ = rules.written.Close() }()
	command := editor(dir)
	command.Dir = dir
	if err := runEditor(ctx, command, exitDelay); err != nil {
		return nil, fmt.Errorf("run the editor: %w", err)
	}
	return w.finishEdit(ctx, generator, rules)
}

// Replace applies complete file contents supplied as data. A path names an
// ordinary file of the pinned head, or a new file that the head has nothing in
// the way of. No path from an answer is opened before it was checked so.
// The whole result, including changes already in the head, passes the same
// checks and generation as an edit made by a program.
func (w *Workspace) Replace(ctx context.Context, files map[string]string, generator *Generator, rules Rules) ([]byte, error) {
	if err := w.unused(rules); err != nil {
		return nil, err
	}
	dir, err := w.writeReplacing(ctx, w.head, files, rules.EmptyDeletes)
	if err == nil {
		rules.written, err = os.OpenRoot(dir)
	}
	if err != nil {
		return nil, rules.hide(withoutPath(err))
	}
	defer func() { _ = rules.written.Close() }()
	return w.finishEdit(ctx, generator, rules)
}

func (w *Workspace) finishEdit(ctx context.Context, generator *Generator, rules Rules) ([]byte, error) {
	patch, err := w.patch(ctx, rules)
	if err == nil && generator != nil {
		if err = w.generate(ctx, *generator, rules.written); err == nil {
			patch, err = w.patch(ctx, rules)
		}
	}
	return patch, rules.hide(err)
}

// generate replaces the files that a generator makes. If it ends with an error it
// did not understand what the editor wrote. Then the files stay as they are, for a
// check to say what is wrong.
func (w *Workspace) generate(ctx context.Context, generator Generator, written *os.Root) error {
	dir, made := w.files(), filepath.Join(w.root, "made")
	if err := os.Mkdir(made, 0o700); err != nil {
		return fmt.Errorf("prepare the generator: %w", withoutPath(err))
	}
	command := generator.Command(made)
	command.Dir = dir
	err := runEditor(ctx, command, exitDelay)
	if ended := (*exec.ExitError)(nil); errors.As(err, &ended) && ended.Exited() {
		return nil
	}
	if err != nil {
		return fmt.Errorf("run the generator: %w", err)
	}
	// each does something with the files below a directory that the generator makes.
	each := func(root string, do func(full, name string) error) error {
		return filepath.WalkDir(root, func(full string, entry fs.DirEntry, err error) error {
			name, _ := filepath.Rel(root, full)
			if err != nil || entry.IsDir() || !generator.Makes(name) {
				return err
			}
			return do(full, name)
		})
	}
	err = errors.Join(
		each(dir, func(old, _ string) error { return os.Remove(old) }),
		each(made, func(full, name string) error {
			target := filepath.Join(dir, name)
			return errors.Join(os.MkdirAll(filepath.Dir(target), 0o700), os.Rename(full, target))
		}))
	if err != nil {
		return fmt.Errorf("take what the generator made: %w", withoutPath(err))
	}
	if generator.Add == nil {
		return nil
	}
	return withoutPath(generator.Add(ctx, written))
}

// runEditor runs the command and returns once it and what it started have ended.
func runEditor(ctx context.Context, command *exec.Cmd, patience time.Duration) error {
	// A copy, because the caller may use its settings again.
	var settings syscall.SysProcAttr
	if command.SysProcAttr != nil {
		settings = *command.SysProcAttr
	}
	if settings.Setsid || settings.Setctty || settings.Foreground || settings.Pgid != 0 {
		return errors.New("its settings conflict with a process group of its own")
	}
	settings.Setpgid = true
	command.SysProcAttr = &settings
	if command.Env == nil {
		// Otherwise it would get all that the worker has, with its secrets.
		command.Env = []string{}
	}
	// The programs that the editor starts inherit this pipe, also those that leave
	// its process group. It shows one that left and did not close the pipe. Only a
	// container or process namespace of its own ends one that closed it too.
	alive, held, err := os.Pipe()
	if err != nil {
		return err
	}
	defer func() { _ = alive.Close() }()
	command.ExtraFiles = append(command.ExtraFiles, held)
	command.WaitDelay = patience
	err = command.Start()
	_ = held.Close()
	if err != nil {
		return err
	}
	stop := context.AfterFunc(ctx, func() {
		_ = endGroup(command)
		// It could have moved to another group.
		_ = command.Process.Kill()
	})
	err = command.Wait()
	stop()
	ended := groupEnded(command, patience)
	_ = alive.SetReadDeadline(time.Now().Add(patience))
	_, left := io.Copy(io.Discard, alive)
	switch {
	case ctx.Err() != nil:
		return context.Cause(ctx)
	case err != nil:
		return err
	case !ended || left != nil:
		return errors.New("it left a program running")
	}
	return nil
}

// groupEnded kills what is left of the command's process group, and reports
// whether all of it was gone in time. A process that ended counts until its
// parent, or the first process of the container, has collected it.
func groupEnded(command *exec.Cmd, patience time.Duration) bool {
	for end := time.Now().Add(patience); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		if errors.Is(endGroup(command), syscall.ESRCH) {
			return true
		}
	}
	return false
}

// write replaces the workspace's files with those of a tree.
func (w *Workspace) write(ctx context.Context, tree string) (string, error) {
	return w.writeReplacing(ctx, tree, nil, false)
}

func (w *Workspace) writeReplacing(ctx context.Context, tree string, files map[string]string, emptyDeletes bool) (string, error) {
	w.written = true
	blobs, err := w.list(ctx, tree)
	if err != nil {
		return "", err
	}
	added, err := w.newFiles(blobs, files, emptyDeletes)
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
		return "", fmt.Errorf("prepare the files: %w", withoutPath(err))
	}
	contents := bufio.NewReader(bytes.NewReader(out))
	for _, name := range names {
		replacement, replace := files[name]
		if err := writeNext(contents, filepath.Join(dir, name), blobs[name].mode, replacement, replace); err != nil {
			return "", fmt.Errorf("write the files: %w", withoutPath(err))
		}
	}
	for _, name := range added {
		target := filepath.Join(dir, name)
		err = errors.Join(err, os.MkdirAll(filepath.Dir(target), 0o700), os.WriteFile(target, []byte(files[name]), 0o600))
	}
	return dir, withoutPath(err)
}

// newFiles returns which of the files the tree does not have, and refuses one
// that cannot be written beside what it has.
func (w *Workspace) newFiles(blobs map[string]blob, files map[string]string, emptyDeletes bool) ([]string, error) {
	var added []string
	all := maps.Clone(blobs)
	for _, name := range slices.Sorted(maps.Keys(files)) {
		b, ok := blobs[name]
		switch {
		case !ok:
			if err := checkPath(name); err != nil {
				return nil, err
			}
			added, all[name] = append(added, name), blob{mode: regularMode}
		case b.mode != regularMode && b.mode != programMode:
			return nil, &Refusal{Path: name, Reason: "replacement needs a regular file"}
		}
	}
	if len(added) == 0 {
		return nil, nil
	}
	// The limit is on what there is after the deletions.
	count := len(all)
	for name, content := range files {
		if b, there := blobs[name]; emptyDeletes && content == "" && (!there || b.size > 0) && !strings.HasPrefix(name, "gen/") {
			count--
		}
	}
	// A file that is emptied is deleted, so a new one may have its name in another
	// case or form, as a rename does.
	for name, content := range files {
		if content == "" && blobs[name].size > 0 && slices.ContainsFunc(added, func(other string) bool {
			return other != name && folded(other) == folded(name)
		}) {
			delete(all, name)
		}
	}
	// Empty files are written before they are deleted, so they are not without end.
	if count > w.limits.files || len(all) > 2*w.limits.files {
		return nil, &Refusal{Reason: "the new files are too many"}
	}
	// A link or a submodule counts as a file, so nothing can be added below one.
	return added, distinct(all)
}

// writeNext writes the next file of git's batch of contents.
func writeNext(batch *bufio.Reader, target, mode, replacement string, replace bool) error {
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
	content = content[:size]
	if replace {
		content = []byte(replacement)
	}
	permissions := os.FileMode(0o600)
	if mode == programMode {
		permissions = 0o700
	}
	return errors.Join(
		os.MkdirAll(filepath.Dir(target), 0o700),
		os.WriteFile(target, content, permissions),
	)
}

// patch returns the files of the head, as they are written now, as a patch
// against the base commit.
func (w *Workspace) patch(ctx context.Context, rules Rules) ([]byte, error) {
	blobs, headErr := w.list(ctx, w.head)
	before, baseErr := w.list(ctx, w.base)
	if err := errors.Join(headErr, baseErr); err != nil {
		return nil, err
	}
	edited, err := w.edited(ctx, blobs)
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
	empty := blobID(nil)
	for name, mode := range edited {
		id, err := w.store(ctx, name, blobs[name].id)
		if err != nil {
			return nil, err
		}
		old, there := blobs[name]
		if !there {
			// A file that comes back is as it was in the base, also in its mode,
			// which no writer can set.
			if old = before[name]; old.mode == programMode {
				mode = programMode
			}
		}
		if rules.EmptyDeletes && id == empty && old.id != empty && before[name].id != empty && !strings.HasPrefix(name, "gen/") {
			// Gone from the files too, so that a generator does not read it.
			if err := rules.written.Remove(name); err != nil && !errors.Is(err, fs.ErrNotExist) {
				return nil, fmt.Errorf("delete an emptied file: %w", withoutPath(err))
			}
			mode, id = "0", fmt.Sprintf("%040d", 0)
		}
		fmt.Fprintf(&index, "%s %s\t%s\x00", mode, id, name)
	}
	if _, err := w.git(ctx, nil, 256, "read-tree", w.head); err != nil {
		return nil, err
	}
	if _, err := w.git(ctx, strings.NewReader(index.String()), 256, "update-index", "-z", "--index-info"); err != nil {
		return nil, err
	}
	_, patch, err := w.judge(ctx, rules)
	return patch, err
}

// edited returns the files that are there now, with their modes.
func (w *Workspace) edited(ctx context.Context, base map[string]blob) (map[string]string, error) {
	dir := w.files()
	modes := map[string]string{}
	var total int64
	err := filepath.WalkDir(dir, func(full string, entry fs.DirEntry, err error) error {
		if err != nil {
			return fmt.Errorf("read the files: %w", withoutPath(err))
		}
		if ctx.Err() != nil {
			return context.Cause(ctx)
		}
		name, _ := filepath.Rel(dir, full)
		switch {
		case hasGit(name):
			return &Refusal{name, "is inside .git"}
		case name == ".":
			if !entry.IsDir() {
				return &Refusal{Reason: "the files are not a directory"}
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
			return fmt.Errorf("read the files: %w", withoutPath(err))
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
		// The files of the result are counted when the patch is judged. This bounds the
		// work until then: emptied files are not in the way, but are not without end.
		if len(modes) > 2*w.limits.files || total > w.limits.tree {
			return &Refusal{Reason: "the edited files are too many or too large"}
		}
		return nil
	})
	return modes, err
}

// store returns the ID of an edited file's contents, formatted if the editor
// changed them, and adds them to the repository if they are not the ones that
// the head has.
func (w *Workspace) store(ctx context.Context, name, headID string) (string, error) {
	content, err := readEdited(w.files(), name, w.limits.tree)
	if err != nil {
		return "", fmt.Errorf("read the files: %w", withoutPath(err))
	}
	id := blobID(content)
	if id != headID {
		content = w.formatted(name, content)
		id = blobID(content)
	}
	if id == headID {
		return id, nil
	}
	return w.line(ctx, bytes.NewReader(content), "hash-object", "-w", "--no-filters", "--stdin")
}

// blobID returns the ID that git gives a file with these contents.
func blobID(content []byte) string {
	return fmt.Sprintf("%x", sha1.Sum(append(fmt.Appendf(nil, "blob %d\x00", len(content)), content...)))
}

// formatted returns the contents of a Go file as gofmt writes them. The code is
// only read. Other files, those under gen/, and those that do not parse come out
// as they are. So does a file far over the limit, which would take much memory
// to parse and is refused for its size.
func (w *Workspace) formatted(name string, content []byte) []byte {
	if !strings.HasSuffix(name, ".go") || strings.HasPrefix(name, "gen/") || int64(len(content)) > 2*w.limits.file {
		return content
	}
	// go/format also takes a part of a file, which gofmt does not.
	if _, err := parser.ParseFile(token.NewFileSet(), "", content, parser.PackageClauseOnly); err != nil {
		return content
	}
	result, err := format.Source(content)
	if err != nil {
		return content
	}
	return result
}

// readEdited reads a file below a directory. The file was looked at before, but
// a process that outlived the editor could have replaced it since. So this never
// leaves the directory, never waits for a pipe, and looks at the opened file.
func readEdited(dir, name string, limit int64) ([]byte, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer func() { _ = root.Close() }()
	file, err := root.OpenFile(name, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	defer func() { _ = file.Close() }()
	info, err := file.Stat()
	if err == nil && !info.Mode().IsRegular() {
		err = errors.New("a file was replaced")
	}
	if err != nil {
		return nil, err
	}
	content, err := io.ReadAll(io.LimitReader(file, limit+1))
	if int64(len(content)) > limit {
		err = errors.New("a file has grown")
	}
	return content, err
}

// Apply applies a patch to the base commit, writes the resulting files into a
// directory of the workspace, and returns it. A patch that is not accepted is a
// *Refusal, and writes no file. It needs a workspace of its own, in which nothing
// was edited or applied.
//
// The patch must be, byte for byte, what git writes for the change that it makes,
// as Edit returns it. So whoever reads the patch sees all that it does. An empty
// patch does not apply, so there is no point in passing on an Edit that changed
// nothing.
func (w *Workspace) Apply(ctx context.Context, patch []byte, rules Rules) (string, error) {
	if err := w.unused(rules); err != nil {
		return "", err
	}
	tree, err := w.stage(ctx, patch, rules)
	if err != nil {
		return "", rules.hide(err)
	}
	dir, err := w.write(ctx, tree)
	return dir, rules.hide(err)
}

// stage applies a patch to the base in git's index, and returns the tree.
func (w *Workspace) stage(ctx context.Context, patch []byte, rules Rules) (string, error) {
	switch {
	case len(patch) > w.limits.patch:
		return "", errPatchTooLarge
	case unwanted.Match(patch):
		return "", &Refusal{Reason: "the patch renames, copies, or has binary contents"}
	}
	if _, err := w.git(ctx, nil, 256, "read-tree", w.base); err != nil {
		return "", err
	}
	if err := w.screen(ctx, patch); err != nil {
		return "", err
	}
	// The patch is known to apply, so a failure now is not the patch's fault.
	if _, err := w.git(ctx, bytes.NewReader(patch), 256, applying("--cached")...); err != nil {
		return "", err
	}
	tree, canonical, err := w.judge(ctx, rules)
	if err != nil {
		return "", err
	}
	if !bytes.Equal(canonical, patch) {
		return "", errNotCanonical
	}
	return tree, nil
}

// Rebase returns the patch that makes the same change to the head commit. It takes
// what Apply takes, in a workspace of its own. If the lines around a change differ
// between the two commits, that is a *Refusal.
func (w *Workspace) Rebase(ctx context.Context, patch []byte, rules Rules) ([]byte, error) {
	return w.rebase(ctx, patch, rules, false)
}

// RebaseKeeping is Rebase, but if both commits changed the same lines, the files of
// the patch that it returns hold both sides between git's conflict markers: the head's
// after "<<<<<<< main", and the patch's before ">>>>>>> change". It is still a
// *Refusal if a conflict cannot be shown so, such as when one side deleted the file.
func (w *Workspace) RebaseKeeping(ctx context.Context, patch []byte, rules Rules) ([]byte, error) {
	return w.rebase(ctx, patch, rules, true)
}

func (w *Workspace) rebase(ctx context.Context, patch []byte, rules Rules, keep bool) ([]byte, error) {
	if err := w.unused(rules); err != nil {
		return nil, err
	}
	w.written = true
	if _, err := w.stage(ctx, patch, rules); err != nil {
		return nil, rules.hide(err)
	}
	// A merge needs the patched base as a commit, which only the index holds now.
	var patched string
	if keep {
		var err error
		if patched, err = w.Commit(ctx, "change"); err != nil {
			return nil, err
		}
	}
	if _, err := w.git(ctx, nil, 256, "read-tree", w.head); err != nil {
		return nil, err
	}
	// The patch applied to the base, so what is wrong now is that both changed.
	_, err := w.git(ctx, bytes.NewReader(patch), 256, applying("--cached", "--3way")...)
	switch {
	case exitedWith(err, 1) && !keep:
		return nil, errConflict
	case exitedWith(err, 1):
		err = w.markConflicts(ctx, patched)
	}
	if err != nil {
		return nil, rules.hide(err)
	}
	w.base = w.head
	_, moved, err := w.judge(ctx, rules)
	if err == nil && len(moved) == 0 {
		err = errAlreadyThere
	}
	return moved, rules.hide(err)
}

// markConflicts fills the index with the merge of the patched commit into the head,
// with conflict markers. It returns errConflict unless every conflict shows in its file.
func (w *Workspace) markConflicts(ctx context.Context, patched string) error {
	// The names of these branches are what the markers say.
	for branch, commit := range map[string]string{"main": w.head, "change": patched} {
		if _, err := w.git(ctx, nil, 256, "update-ref", "refs/heads/"+branch, commit); err != nil {
			return err
		}
	}
	// Told on its input what to merge, merge-tree also ends with success if there is a
	// conflict. Otherwise the tree that it names would be lost with its failure.
	out, err := w.git(ctx, strings.NewReader(w.base+" -- main change\n"), w.limits.files*512,
		"merge-tree", "--write-tree", "--stdin", "--no-messages")
	if err != nil {
		return err
	}
	// Whether it was clean, the tree, and the sides of each file in conflict, up to an
	// empty record.
	records := strings.Split(string(out), "\x00")
	if len(records) < 3 || records[0] != "0" {
		return errConflict
	}
	tree, sides := records[1], map[string]int{}
	for _, record := range records[2:] {
		head, name, found := strings.Cut(record, "\t")
		if !found {
			break
		}
		// The stage of the head's side is 2, and that of the patched one 3.
		sides[name] |= map[string]int{"2": 1, "3": 2}[head[len(head)-1:]]
	}
	blobs, err := w.list(ctx, tree)
	if err != nil {
		return err
	}
	for name, both := range sides {
		var content []byte
		if b, ok := blobs[name]; ok {
			if _, content, err = w.inspect(ctx, b.id); err != nil {
				return err
			}
		}
		if both != 3 || !bytes.Contains(append([]byte("\n"), content...), []byte("\n<<<<<<< main")) {
			return errConflict
		}
	}
	_, err = w.git(ctx, nil, 256, "read-tree", tree)
	return err
}

var (
	errConflict      = &Refusal{Reason: "the patch and the newer commit change the same lines"}
	errAlreadyThere  = &Refusal{Reason: "the newer commit already has the change"}
	errPatchTooLarge = &Refusal{Reason: "the patch is too large"}
	errPatchLeaks    = &Refusal{Reason: "the patch contains the secret"}
	errDoesNotApply  = &Refusal{Reason: "the patch does not apply"}
	errNotCanonical  = &Refusal{Reason: "the patch is not what git writes for the change it makes"}
)

// unwanted finds the headers of what Edit never writes, and what lets a small
// patch make git produce very much. Every line of a file's text has a sign or a
// space before it, so none can match, nor can one be taken for a header.
var (
	unwanted = regexp.MustCompile(`(?m)^(rename |copy |GIT binary patch)`)
	header   = regexp.MustCompile(`(?m)^diff --git `)
	deletion = regexp.MustCompile(`(?m)^deleted file mode `)
)

func applying(options ...string) []string {
	return append([]string{"apply", "--whitespace=nowarn"}, options...)
}

// screen refuses a patch that does not apply, before git stores anything. A
// patch may change each file once, and no large one, because git stores the whole
// file again for each change.
func (w *Workspace) screen(ctx context.Context, patch []byte) error {
	files, err := w.list(ctx, w.base)
	if err != nil {
		return err
	}
	// This only reads the patch, not the repository, so a failure is the patch's.
	// Each file has a header, which is longer than its line of counts.
	out, err := w.git(ctx, bytes.NewReader(patch), len(patch)+4096, applying("--numstat", "-z")...)
	if exitedWith(err, 1, 128) {
		return errDoesNotApply
	}
	if err != nil {
		return err
	}
	records := strings.Split(strings.TrimSuffix(string(out), "\x00"), "\x00")
	headers := header.FindAllIndex(patch, -1)
	if len(headers) != len(records) {
		return errNotCanonical
	}
	var old []blob
	seen := map[string]bool{}
	for i, record := range records {
		// Two counts of lines, and the path.
		_, rest, _ := strings.Cut(record, "\t")
		_, name, _ := strings.Cut(rest, "\t")
		if err := checkPath(name); err != nil {
			return err
		}
		before, exists := files[name]
		switch {
		case seen[name]:
			return &Refusal{name, "is changed twice"}
		case before.size > w.limits.file:
			return &Refusal{name, "is too large"}
		}
		seen[name] = true
		if exists {
			old = append(old, before)
		}
		end := len(patch)
		if i+1 < len(headers) {
			end = headers[i+1][0]
		}
		if deletion.Match(patch[headers[i][0]:end]) {
			delete(files, name)
		} else {
			files[name] = blob{}
		}
	}
	// git would only notice a file below another file while it stores the result.
	if err := distinct(files); err != nil {
		return err
	}
	_, err = w.git(ctx, bytes.NewReader(patch), 256, applying("--cached", "--check")...)
	if !exitedWith(err, 1) {
		return err
	}
	// git ends the same way if it cannot read a file that the patch changes.
	for _, b := range old {
		if b.mode == submoduleMode {
			continue
		}
		if _, _, err := w.inspect(ctx, b.id); err != nil {
			return err
		}
	}
	return errDoesNotApply
}

// exitedWith reports whether a program ended by itself with one of the codes.
func exitedWith(err error, codes ...int) bool {
	var exit *exec.ExitError
	return errors.As(err, &exit) && slices.Contains(codes, exit.ExitCode())
}

// judge checks what the index changes against the base, whoever made it so,
// and returns the tree of the index and its patch.
func (w *Workspace) judge(ctx context.Context, rules Rules) (string, []byte, error) {
	tree, err := w.line(ctx, nil, "write-tree")
	if err != nil {
		return "", nil, err
	}
	if _, err := w.list(ctx, tree); err != nil {
		return "", nil, err
	}
	entries, err := w.compare(ctx, w.base, tree)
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
		return "", nil, errPatchTooLarge
	case err != nil:
		return "", nil, err
	case rules.leaks(patch):
		return "", nil, errPatchLeaks
	}
	return tree, patch, nil
}

func (w *Workspace) judgeEntry(ctx context.Context, e entry, rules Rules) error {
	name := e.path
	refuse := func(reason string) error { return &Refusal{name, reason} }
	modes := []string{e.oldMode, e.mode}
	switch {
	case !filepath.IsLocal(name):
		return refuse("is outside the repository")
	case hasGit(name):
		return refuse("is inside .git")
	case attributesFile(name):
		return refuse("is protected")
	case rules.leaks([]byte(name)):
		return refuse("contains the secret")
	case slices.Contains(modes, linkMode):
		return refuse("is a symbolic link")
	case slices.Contains(modes, submoduleMode):
		return refuse("is a submodule")
	case e.status == 'A' && e.mode != regularMode, e.status != 'A' && e.status != 'D' && e.mode != e.oldMode:
		return refuse("changes a mode")
	}
	var contents [2][]byte
	for i, id := range []string{e.oldID, e.id} {
		if modes[i] == noMode {
			continue
		}
		size, content, err := w.inspect(ctx, id)
		switch {
		case err != nil:
			return err
		case binary(size, content):
			return refuse("has binary contents")
		case size > w.limits.file:
			return refuse("is too large")
		case rules.leaks(content):
			// The patch need not show it: it can be in a part that did not change, or
			// be split by the signs before each line.
			return refuse("contains the secret")
		}
		contents[i] = content
	}
	return rules.Allow(Changed{Path: name, Added: e.status == 'A', Deleted: e.status == 'D',
		Before: contents[0], After: contents[1]})
}
