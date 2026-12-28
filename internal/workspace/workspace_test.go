package workspace

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

const (
	repository = "owner/name"
	absent     = "0123456789012345678901234567890123456789"
)

// origin is a local repository that workspaces fetch from. Its commits are
// built from git's objects, so that they can hold what a file system or git's
// own commands would not.
type origin struct {
	t    *testing.T
	root string
}

func newOrigin(t *testing.T) *origin {
	o := &origin{t, t.TempDir()}
	if err := os.MkdirAll(filepath.Join(o.root, repository), 0o700); err != nil {
		t.Fatal(err)
	}
	o.run("", "init", "--quiet", "--bare")
	return o
}

func (o *origin) run(input string, args ...string) string {
	o.t.Helper()
	command := exec.Command("git", append([]string{"--git-dir", filepath.Join(o.root, repository)}, args...)...)
	command.Stdin = strings.NewReader(input)
	command.Env = append(os.Environ(), "GIT_AUTHOR_NAME=a", "GIT_AUTHOR_EMAIL=a@example.com",
		"GIT_COMMITTER_NAME=a", "GIT_COMMITTER_EMAIL=a@example.com")
	var stderr bytes.Buffer
	command.Stderr = &stderr
	out, err := command.Output()
	if err != nil {
		o.t.Fatalf("git %v: %v: %s", args, err, stderr.String())
	}
	return strings.TrimSpace(string(out))
}

func (o *origin) blob(content string) string { return o.run(content, "hash-object", "-w", "--stdin") }

// tree stores a tree of the files. A key is a path, after a mode and a space
// for anything but a plain file.
func (o *origin) tree(files map[string]string) string {
	var lines strings.Builder
	below := map[string]map[string]string{}
	for key, content := range files {
		mode, name := regularMode, key
		if before, after, found := strings.Cut(key, " "); found && len(before) == 6 {
			mode, name = before, after
		}
		if dir, rest, found := strings.Cut(name, "/"); found {
			if below[dir] == nil {
				below[dir] = map[string]string{}
			}
			below[dir][mode+" "+rest] = content
			continue
		}
		kind, id := "blob", ""
		if mode == submoduleMode {
			kind, id = "commit", content
		} else {
			id = o.blob(content)
		}
		lines.WriteString(mode + " " + kind + " " + id + "\t" + name + "\x00")
	}
	for dir, inside := range below {
		lines.WriteString("040000 tree " + o.tree(inside) + "\t" + dir + "\x00")
	}
	return o.run(lines.String(), "mktree", "-z", "--missing")
}

func (o *origin) commit(files map[string]string) string {
	id := o.run("message", "commit-tree", o.tree(files))
	o.run("", "update-ref", "refs/heads/"+id, id)
	return id
}

func (o *origin) source(base, head string) Source {
	return Source{Repository: repository, Base: base, Head: head, LocalRepositories: o.root}
}

func (o *origin) open(base, head string) *Workspace {
	o.t.Helper()
	w, err := Open(context.Background(), o.source(base, head))
	if err != nil {
		o.t.Fatal(err)
	}
	o.t.Cleanup(func() {
		if err := w.Close(); err != nil {
			o.t.Error(err)
		}
	})
	return w
}

// checkout opens a workspace on one commit of the files and checks it out.
func checkout(t *testing.T, files map[string]string) (*Workspace, string) {
	t.Helper()
	o := newOrigin(t)
	base := o.commit(files)
	w := o.open(base, base)
	dir, err := w.Checkout(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return w, dir
}

func write(t *testing.T, name, content string) {
	t.Helper()
	if err := errors.Join(os.MkdirAll(filepath.Dir(name), 0o700), os.WriteFile(name, []byte(content), 0o600)); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, name string) string {
	t.Helper()
	content, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	return string(content)
}

func refused(t *testing.T, err error, path, reason string) {
	t.Helper()
	var refusal *Refusal
	if !errors.As(err, &refusal) || refusal.Path != path || !strings.Contains(refusal.Reason, reason) {
		t.Fatalf("got %v, want a refusal of %q that says %q", err, path, reason)
	}
}

func failed(t *testing.T, err error, text string) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), text) {
		t.Fatalf("got %v, want an error that says %q", err, text)
	}
}

func emptyTemporary(t *testing.T) string {
	dir := t.TempDir()
	t.Setenv("TMPDIR", dir)
	return dir
}

func mustBeEmpty(t *testing.T, dir string) {
	t.Helper()
	if left, err := os.ReadDir(dir); err != nil || len(left) > 0 {
		t.Fatalf("left behind: %v %v", left, err)
	}
}

func TestSourceIsChecked(t *testing.T) {
	good := Source{Repository: repository, Base: absent, Head: absent}
	if url, protocol, err := good.location(); err != nil || url != "https://github.com/owner/name" || protocol != "https" {
		t.Fatal(url, protocol, err)
	}
	for _, name := range []string{"", "name", "a/b/c", "-a/b", "a/-b", "a/..", "a/.", "a b/c", "a/b\nc",
		"a/b?x", "https://github.com/a", "a@host/b", "a/b\n"} {
		s := good
		s.Repository = name
		_, err := Open(context.Background(), s)
		failed(t, err, "owner/name")
	}
	for _, id := range []string{"", "main", "-" + absent[1:], absent[1:], absent + "0", strings.Repeat("A", 40), absent + "\n"} {
		for _, s := range []Source{{Repository: repository, Base: id, Head: absent}, {Repository: repository, Base: absent, Head: id}} {
			_, err := Open(context.Background(), s)
			failed(t, err, "full ID")
		}
	}
}

func TestOpenLeavesNothingBehind(t *testing.T) {
	o := newOrigin(t)
	base := o.commit(map[string]string{"a": "a\n"})
	blob := o.blob("a\n")
	o.run("", "tag", "-a", "-m", "tag", "v1", base)
	tag := o.run("", "rev-parse", "v1")
	temporary := emptyTemporary(t)

	_, err := Open(context.Background(), o.source(base, absent))
	failed(t, err, "fetch owner/name")
	for _, other := range []string{blob, tag} {
		_, err = Open(context.Background(), o.source(base, other))
		failed(t, err, "fetch owner/name")
	}
	for _, small := range []struct {
		change func(*limits)
		text   string
	}{
		{func(l *limits) { l.repository = 10 }, "larger than 10 bytes"},
		{func(l *limits) { l.fetch = time.Nanosecond }, "deadline"},
	} {
		s := o.source(base, base)
		bounds := defaults
		small.change(&bounds)
		s.limits = &bounds
		_, err = Open(context.Background(), s)
		failed(t, err, small.text)
	}
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Open(cancelled, o.source(base, base)); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	mustBeEmpty(t, temporary)

	t.Setenv("TMPDIR", filepath.Join(temporary, "absent"))
	_, err = Open(context.Background(), o.source(base, base))
	failed(t, err, "make a workspace")
}

func TestConfigurationOfTheHostHasNoEffect(t *testing.T) {
	o := newOrigin(t)
	base := o.commit(map[string]string{"a": "a\n"})
	home := t.TempDir()
	write(t, filepath.Join(home, ".gitconfig"), "[url \"file:///nowhere/\"]\n\tinsteadOf = file://\n")
	t.Setenv("HOME", home)
	t.Setenv("GIT_DIR", "/nowhere")
	t.Setenv("GIT_CONFIG_COUNT", "1")
	t.Setenv("GIT_CONFIG_KEY_0", "url.file:///nowhere/.insteadOf")
	t.Setenv("GIT_CONFIG_VALUE_0", "file://")
	source := o.source(base, base)
	w, err := Open(context.Background(), source)
	if err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestOnlyHTTPSWithoutTheTestOption(t *testing.T) {
	o := newOrigin(t)
	base := o.commit(map[string]string{"a": "a\n"})
	w := o.open(base, base)
	w.protocol = "https"
	_, err := w.git(context.Background(), nil, 100, "fetch", "file://"+filepath.Join(o.root, repository), base)
	failed(t, err, "not allowed")
}

func TestChanges(t *testing.T) {
	long := strings.Repeat("line\n", 20)
	o := newOrigin(t)
	base := o.commit(map[string]string{
		"kept": "kept\n", "edited": "old\n", "gone": "gone\n", "moved": long, "mode": "run\n",
		"image": "a\x00b", "latin": "caf\xe9\n", "large": "small\n", "kind": "text\n",
		"160000 module": absent,
		// A repository may not hide its changes from a review.
		".gitattributes": "* -diff binary working-tree-encoding=UTF-16 eol=crlf\n",
	})
	hostile := "-new\nline\t\"quoted\" \xff"
	head := o.commit(map[string]string{
		"kept": "kept\n", "edited": "new\n", "sub/moved": long, "100755 mode": "run\n",
		"image": "a\x00c", "latin": "cafe\n", "large": strings.Repeat("x", 100), "120000 kind": "target",
		"160000 module": strings.Repeat("1", 40), "void": "", hostile: "hostile\n",
		"huge-image": "\x00" + strings.Repeat("x", 100), "huge-text": strings.Repeat("é", 100),
		".gitattributes": "* -diff binary working-tree-encoding=UTF-16 eol=crlf\n",
	})
	w := o.open(base, head)
	w.limits.file = 64

	changes, err := w.Changes(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, c := range changes {
		name := c.Path
		if name == "" {
			name = c.OldPath
		}
		got[name] = strings.Join([]string{c.Status, c.OldMode, c.Mode, strconv.FormatBool(c.Binary), c.Omitted}, ",")
		if (c.Diff == "") == (c.Omitted == "") {
			t.Errorf("%q: text %q and reason %q", name, c.Diff, c.Omitted)
		}
		if name == "edited" && (c.Diff != "@@ -1 +1 @@\n-old\n+new\n" || c.OldSize != 4 || c.Size != 4) {
			t.Errorf("edited: %+v", c)
		}
		if name == "sub/moved" && c.OldPath != "moved" {
			t.Errorf("moved from %q", c.OldPath)
		}
	}
	want := map[string]string{
		"edited":     "modified,100644,100644,false,",
		"gone":       "deleted,100644,000000,false,",
		"sub/moved":  "renamed,100644,100644,false,contents unchanged",
		"mode":       "modified,100644,100755,false,contents unchanged",
		"image":      "modified,100644,100644,true,binary",
		"latin":      "modified,100644,100644,true,binary",
		"large":      "modified,100644,100644,false,too large",
		"kind":       "type changed,100644,120000,false,",
		"module":     "modified,160000,160000,false,submodule",
		"void":       "added,000000,100644,false,empty file",
		hostile:      "added,000000,100644,false,",
		"huge-image": "added,000000,100644,true,binary",
		"huge-text":  "added,000000,100644,false,too large",
	}
	for name, line := range want {
		if got[name] != line {
			t.Errorf("%q: got %q, want %q", name, got[name], line)
		}
	}
	if len(got) != len(want) {
		t.Errorf("got %v", got)
	}

	w.limits.diffs = 0
	changes, err = w.Changes(context.Background())
	if err != nil || !slices.ContainsFunc(changes, func(c Change) bool { return c.Omitted == omittedNoRoom }) {
		t.Fatal(changes, err)
	}
	w.limits.changes = 3
	_, err = w.Changes(context.Background())
	failed(t, err, "more than 3 files")
}

func TestReadFile(t *testing.T) {
	o := newOrigin(t)
	base := o.commit(map[string]string{
		"dir/file": "content\n", "120000 link": "/etc/passwd", "120000 way": "dir", "160000 module": absent,
		"large": strings.Repeat("x", 100), "*": "star",
	})
	w := o.open(base, base)
	w.limits.file = 64
	ctx := context.Background()

	file, err := w.ReadFile(ctx, base, "dir/file")
	if err != nil || string(file.Content) != "content\n" || file.Size != 8 || file.Mode != regularMode {
		t.Fatal(file, err)
	}
	for name, reason := range map[string]string{
		"dir": "is a directory", "module": "is a submodule", "link": "is a symbolic link",
		"large": "is too large", "../file": "outside", "/etc/passwd": "outside", "": "outside",
	} {
		file, err := w.ReadFile(ctx, base, name)
		refused(t, err, name, reason)
		if file.Content != nil {
			t.Errorf("%q has content", name)
		}
	}
	// A link to a directory is not followed, and a pattern matches only itself.
	for _, name := range []string{"absent", "way/file", "dir/", "di?", "."} {
		if _, err := w.ReadFile(ctx, base, name); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("%q: %v", name, err)
		}
	}
	_, err = w.ReadFile(ctx, absent, "dir/file")
	failed(t, err, "neither")
}

func TestCheckoutAndPatchKeepWhatWasNotEdited(t *testing.T) {
	files := map[string]string{
		"a": "one\n", "dir/b": "two\n", "100755 run": "run\n", "120000 link": "/etc/passwd",
		"160000 module": absent, ".gitignore": "ignored\n", "crlf": "x\r\n",
		".gitattributes": "* text eol=crlf ident working-tree-encoding=UTF-16\n", "ident": "$Id$\n",
		"-\n\xff": "hostile\n", "becomes-dir": "x\n", "becomes-file/inside": "y\n",
	}
	w, dir := checkout(t, files)
	ctx := context.Background()
	rules := Rules{}

	if _, err := os.Lstat(filepath.Join(dir, "link")); !errors.Is(err, fs.ErrNotExist) {
		t.Fatal("the link was written", err)
	}
	for name, content := range map[string]string{"crlf": "x\r\n", "ident": "$Id$\n", "-\n\xff": "hostile\n"} {
		if got := read(t, filepath.Join(dir, name)); got != content {
			t.Errorf("%q: %q", name, got)
		}
	}
	patch, err := w.Patch(ctx, rules)
	if err != nil || len(patch) != 0 {
		t.Fatalf("%q %v", patch, err)
	}

	write(t, filepath.Join(dir, "a"), "changed\n")
	write(t, filepath.Join(dir, "ignored"), "not left out\n")
	write(t, filepath.Join(dir, "-new\nname \xff"), "new\n")
	if err := errors.Join(
		os.Remove(filepath.Join(dir, "dir/b")),
		os.Remove(filepath.Join(dir, "becomes-dir")),
		os.RemoveAll(filepath.Join(dir, "becomes-file")),
	); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(dir, "becomes-dir/inside"), "z\n")
	write(t, filepath.Join(dir, "becomes-file"), "w\n")
	patch, err = w.Patch(ctx, rules)
	if err != nil {
		t.Fatal(err)
	}

	// The patch gives the same files in a fresh workspace.
	o := newOrigin(t)
	base := o.commit(files)
	fresh := o.open(base, base)
	applied, err := fresh.Apply(ctx, patch, rules)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := snapshot(t, applied), snapshot(t, dir); got != want {
		t.Fatalf("applied %q, edited %q", got, want)
	}
	again, err := fresh.Patch(ctx, rules)
	if err != nil || !bytes.Equal(again, patch) {
		t.Fatalf("%q %v", again, err)
	}
}

func snapshot(t *testing.T, dir string) string {
	var all strings.Builder
	err := filepath.WalkDir(dir, func(name string, entry fs.DirEntry, err error) error {
		if err == nil && !entry.IsDir() {
			info, _ := entry.Info()
			all.WriteString(strings.TrimPrefix(name, dir) + " " + info.Mode().String() + " " + read(t, name) + "|")
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return all.String()
}

var refusalBase = map[string]string{
	"a": "one\n", "100755 run": "run\n", "120000 link": "a", "160000 module": absent, "image": "a\x00b",
	"scripts/x.sh": "x\n", "dir/AGENTS.md": "rules\n", "large": strings.Repeat("x", 100),
}

var protected = []string{".github/", "scripts/", "AGENTS.md", "go.mod", "cmd/*/main.go"}

func TestPatchRefusals(t *testing.T) {
	const secret = "s3cret-token"
	in := func(dir, name string) string { return filepath.Join(dir, name) }
	for name, test := range map[string]struct {
		edit         func(dir string) error
		path, reason string
	}{
		"git":          {func(d string) error { return os.MkdirAll(in(d, "x/.GiT"), 0o700) }, "x/.GiT", ".git"},
		"git file":     {func(d string) error { return os.WriteFile(in(d, ".git"), nil, 0o600) }, ".git", ".git"},
		"link":         {func(d string) error { return os.Symlink("/etc/passwd", in(d, "new")) }, "new", "symbolic link"},
		"link as file": {func(d string) error { return os.WriteFile(in(d, "link"), []byte("x"), 0o600) }, "link", "symbolic link or submodule"},
		"in submodule": {func(d string) error { return os.MkdirAll(in(d, "module/in"), 0o700) }, "module", "symbolic link or submodule"},
		"pipe":         {func(d string) error { return syscall.Mkfifo(in(d, "pipe"), 0o600) }, "pipe", "not a regular file"},
		"mode":         {func(d string) error { return os.Chmod(in(d, "a"), 0o700) }, "a", "mode"},
		"mode lost":    {func(d string) error { return os.Chmod(in(d, "run"), 0o600) }, "run", "mode"},
		"new program":  {func(d string) error { return os.WriteFile(in(d, "new"), []byte("x"), 0o700) }, "new", "mode"},
		"binary":       {func(d string) error { return os.WriteFile(in(d, "new"), []byte("\x00"), 0o600) }, "new", "binary"},
		"not UTF-8":    {func(d string) error { return os.WriteFile(in(d, "a"), []byte("\xff"), 0o600) }, "a", "binary"},
		"was binary":   {func(d string) error { return os.Remove(in(d, "image")) }, "image", "binary"},
		"too large":    {func(d string) error { return os.WriteFile(in(d, "new"), bytes.Repeat([]byte("x"), 100), 0o600) }, "new", "too large"},
		"was large":    {func(d string) error { return os.Remove(in(d, "large")) }, "large", "too large"},
		"protected":    {func(d string) error { return os.Remove(in(d, "scripts/x.sh")) }, "scripts/x.sh", "protected"},
		"nested rules": {func(d string) error { return os.Remove(in(d, "dir/AGENTS.md")) }, "dir/AGENTS.md", "protected"},
		"secret":       {func(d string) error { return os.WriteFile(in(d, "new"), []byte("x "+secret), 0o600) }, "", "secret"},
		"secret name":  {func(d string) error { return os.WriteFile(in(d, secret), nil, 0o600) }, "", "secret"},
	} {
		t.Run(name, func(t *testing.T) {
			w, dir := checkout(t, refusalBase)
			w.limits.file = 64
			if err := test.edit(dir); err != nil {
				t.Fatal(err)
			}
			_, err := w.Patch(context.Background(), Rules{Protected: protected, Secret: secret})
			refused(t, err, test.path, test.reason)
			if strings.Contains(err.Error(), secret) {
				t.Fatal("the error repeats the secret")
			}
		})
	}
}

// added is a patch that adds a file of one line.
func added(name, mode, line string) string {
	return "diff --git a/" + name + " b/" + name + "\nnew file mode " + mode +
		"\n--- /dev/null\n+++ b/" + name + "\n@@ -0,0 +1 @@\n+" + line + "\n"
}

func TestApplyRefusals(t *testing.T) {
	const secret = "s3cret-token"
	w, _ := checkout(t, refusalBase)
	ctx := context.Background()
	rules := Rules{Protected: protected, Secret: secret}
	for name, test := range map[string]struct{ patch, path, reason string }{
		"outside":     {added("../x", "100644", "x"), "", "does not apply"},
		"absolute":    {added("/etc/x", "100644", "x"), "etc/x", ""},
		"git":         {added(".git/config", "100644", "x"), "", "does not apply"},
		"git in case": {added("a/.Git/x", "100644", "x"), "", "does not apply"},
		"garbage":     {"not a patch", "", "does not apply"},
		"link":        {added("new", "120000", "/etc"), "new", "symbolic link"},
		"submodule":   {added("new", "160000", "Subproject commit "+absent), "new", "submodule"},
		"program":     {added("new", "100755", "x"), "new", "mode"},
		"mode":        {"diff --git a/a b/a\nold mode 100644\nnew mode 100755\n", "a", "mode"},
		"binary":      {added("new", "100644", "\x00"), "new", "binary"},
		"protected":   {added(".github/workflows/x.yml", "100644", "x"), ".github/workflows/x.yml", "protected"},
		"glob":        {added("cmd/x/main.go", "100644", "x"), "cmd/x/main.go", "protected"},
		"moved away":  {"diff --git a/scripts/x.sh b/y\nsimilarity index 100%\nrename from scripts/x.sh\nrename to y\n", "scripts/x.sh", "protected"},
		"secret":      {added("new", "100644", secret), "", "secret"},
	} {
		t.Run(name, func(t *testing.T) {
			dir, err := w.Apply(ctx, []byte(test.patch), rules)
			if name == "absolute" {
				// git reads the path as one below the top of the repository.
				if err == nil {
					if read(t, filepath.Join(dir, test.path)) != "x\n" {
						t.Fatal("not below the files")
					}
					return
				}
				test.path = ""
			}
			refused(t, err, test.path, test.reason)
		})
	}
	w.limits.patch = 10
	_, err := w.Apply(ctx, []byte(added("new", "100644", "x")), rules)
	refused(t, err, "", "too large")
}

func TestPatchOverTheLimit(t *testing.T) {
	w, dir := checkout(t, map[string]string{"a": "one\n"})
	write(t, filepath.Join(dir, "a"), "two\n")
	w.limits.patch = 10
	_, err := w.Patch(context.Background(), Rules{})
	refused(t, err, "", "too large")
}

func TestSecretThatOnlyThePatchHolds(t *testing.T) {
	w, dir := checkout(t, map[string]string{"a": "one\n"})
	write(t, filepath.Join(dir, "a"), "two\n")
	_, err := w.Patch(context.Background(), Rules{Secret: "+++ b/a"})
	refused(t, err, "", "secret")
}

func TestProtectedPatterns(t *testing.T) {
	rules := Rules{Protected: []string{".github/", "docs/*/", "AGENTS.md", "*.pem", "cmd/*/main.go"}}
	for name, want := range map[string]bool{
		".github": true, ".github/a/b": true, "x/.github/a": false, "docs": false, "docs/a/b": true,
		"AGENTS.md": true, "a/b/AGENTS.md": true, "AGENTS.md.bak": false, "a/key.pem": true,
		"cmd/x/main.go": true, "a/cmd/x/main.go": false, "cmd/x/y/main.go": false,
	} {
		if rules.protects(name) != want {
			t.Errorf("%q: %v", name, !want)
		}
	}
	w, _ := checkout(t, map[string]string{"a": "a\n"})
	for _, pattern := range []string{"", "/", "/a", "a//b", "[", "a/[/b"} {
		bad := Rules{Protected: []string{pattern}}
		_, err := w.Patch(context.Background(), bad)
		failed(t, err, "not valid")
		_, err = w.Apply(context.Background(), nil, bad)
		failed(t, err, "not valid")
	}
}

// A tree that git would not fetch is refused here too.
func TestPathsAreCheckedAgain(t *testing.T) {
	o := newOrigin(t)
	base := o.commit(map[string]string{"a": "a\n"})
	w := o.open(base, base)
	ctx := context.Background()
	for name, reason := range map[string]string{"../a": "outside", ".git": ".git"} {
		refused(t, w.judgeEntry(ctx, entry{status: 'A', path: name}, Rules{}), name, reason)
	}
	bad := "100644 blob " + o.blob("x") + "\t.git\x00"
	tree, err := w.line(ctx, strings.NewReader(bad), "mktree", "-z", "--missing")
	if err != nil {
		t.Fatal(err)
	}
	_, err = w.list(ctx, tree)
	refused(t, err, ".git", "not a path")
}

func TestLimitsOfACommit(t *testing.T) {
	w, dir := checkout(t, map[string]string{"a": "one\n", "b": "two\n"})
	ctx := context.Background()
	w.limits.files = 3
	write(t, filepath.Join(dir, "c"), "c")
	write(t, filepath.Join(dir, "d"), "d")
	_, err := w.Patch(ctx, Rules{})
	failed(t, err, "too many")
	w.limits.files = 1
	_, err = w.Checkout(ctx)
	failed(t, err, "too many")
	_, err = w.Patch(ctx, Rules{})
	failed(t, err, "too many")
}

func TestPatchNeedsTheFiles(t *testing.T) {
	w, dir := checkout(t, map[string]string{"a": "one\n"})
	ctx := context.Background()
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	_, err := w.Patch(ctx, Rules{})
	failed(t, err, "read the files")
	write(t, dir, "a file")
	_, err = w.Patch(ctx, Rules{})
	failed(t, err, "not a directory")
	if os.Getuid() == 0 {
		return
	}
	if err := os.Remove(dir); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(dir, "a"), "one\n")
	chmod := func(name string, mode os.FileMode) {
		if err := os.Chmod(filepath.Join(dir, name), mode); err != nil {
			t.Fatal(err)
		}
	}
	chmod("a", 0)
	_, err = w.Patch(ctx, Rules{})
	failed(t, err, "read the files")
	chmod("a", 0o600)
	// Listing works, but nothing can be looked at.
	chmod(".", 0o400)
	_, err = w.Patch(ctx, Rules{})
	failed(t, err, "read the files")
	chmod(".", 0o700)
}

func TestCloseRemovesWhatCannotBeWrittenTo(t *testing.T) {
	temporary := emptyTemporary(t)
	o := newOrigin(t)
	base := o.commit(map[string]string{"dir/a": "a\n"})
	w, err := Open(context.Background(), o.source(base, base))
	if err != nil {
		t.Fatal(err)
	}
	dir, err := w.Checkout(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(filepath.Join(dir, "dir"), 0o500); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	mustBeEmpty(t, temporary)
}

// fakeGit puts a script before git that runs the shell code first.
func fakeGit(t *testing.T, script string) {
	t.Helper()
	gitPath, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	body := "#!/bin/sh\n" + script + "\nexec " + gitPath + " \"$@\"\n"
	if err := os.WriteFile(filepath.Join(dir, "git"), []byte(body), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

func failing(command string) string {
	return `case "$*" in *" ` + command + `"*) echo broken >&2; exit 2;; esac`
}

func TestEveryFailureOfGitIsReported(t *testing.T) {
	o := newOrigin(t)
	base := o.commit(map[string]string{"a": "one\n", "b": "b\n"})
	head := o.commit(map[string]string{"a": "two\n"})
	ctx := context.Background()
	patch := []byte(added("new", "100644", "x"))
	open := func() error {
		w, err := Open(ctx, o.source(base, head))
		if err == nil {
			err = w.Close()
		}
		return err
	}
	use := func(act func(w *Workspace, dir string) error) func() error {
		return func() error {
			w := o.open(base, head)
			dir, err := w.Checkout(ctx)
			if err != nil {
				return err
			}
			write(t, filepath.Join(dir, "a"), "new\n")
			return act(w, dir)
		}
	}
	changes := use(func(w *Workspace, _ string) error { _, err := w.Changes(ctx); return err })
	readFile := use(func(w *Workspace, _ string) error { _, err := w.ReadFile(ctx, base, "a"); return err })
	checkOut := use(func(*Workspace, string) error { return nil })
	makePatch := use(func(w *Workspace, _ string) error { _, err := w.Patch(ctx, Rules{}); return err })
	apply := use(func(w *Workspace, _ string) error { _, err := w.Apply(ctx, patch, Rules{}); return err })

	for _, test := range []struct {
		command string
		act     func() error
	}{
		{"init", open}, {"cat-file -t", open},
		{"diff-tree", changes}, {"hash-object", changes}, {"cat-file -s", changes},
		{"cat-file blob", changes}, {"diff --no-ext-diff", changes},
		{"ls-tree -z -l", readFile},
		{"ls-tree", checkOut}, {"cat-file --batch", checkOut},
		{"hash-object", makePatch}, {"read-tree", makePatch}, {"update-index", makePatch},
		{"write-tree", makePatch}, {"diff-tree -r -z", makePatch}, {"cat-file -s", makePatch},
		{"diff-tree -r -p", makePatch},
		{"read-tree", apply}, {"write-tree", apply},
	} {
		t.Run(test.command, func(t *testing.T) {
			fakeGit(t, failing(test.command))
			failed(t, test.act(), "broken")
		})
	}
	t.Run("patch needs the list of the base", func(t *testing.T) {
		w := o.open(base, head)
		fakeGit(t, failing("ls-tree"))
		_, err := w.Patch(ctx, Rules{})
		failed(t, err, "broken")
	})
	t.Run("apply cannot run", func(t *testing.T) {
		w := o.open(base, head)
		// The program is gone when it is time to apply. Only the stub directory is on PATH.
		fakeGit(t, `case "$*" in *" read-tree"*) /bin/rm "$0";; esac`)
		t.Setenv("PATH", strings.Split(os.Getenv("PATH"), string(os.PathListSeparator))[0])
		_, err := w.Apply(ctx, patch, Rules{})
		if err == nil {
			t.Fatal("applied")
		}
		var refusal *Refusal
		if errors.As(err, &refusal) {
			t.Fatal("a broken program is not a bad patch:", err)
		}
	})
	for name, script := range map[string]string{
		"size":  `case "$*" in *" cat-file -s"*) echo many; exit;; esac`,
		"batch": `case "$*" in *" cat-file --batch"*) exit;; esac`,
		"line":  `case "$*" in *" cat-file --batch"*) echo odd; exit;; esac`,
		"short": `case "$*" in *" cat-file --batch"*) echo "x blob 9"; exit;; esac`,
	} {
		t.Run(name, func(t *testing.T) {
			fakeGit(t, script)
			if changes() == nil && checkOut() == nil {
				t.Fatal("accepted")
			}
		})
	}
	t.Run("the repository cannot be prepared", func(t *testing.T) {
		fakeGit(t, `case "$*" in *" init"*) : > repo.git; exit;; esac`)
		failed(t, open(), "prepare the repository")
	})
	if os.Getuid() == 0 {
		return
	}
	t.Run("the files cannot be replaced", func(t *testing.T) {
		w := o.open(base, head)
		dir, err := w.Checkout(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(dir, 0o500); err != nil {
			t.Fatal(err)
		}
		_, err = w.Checkout(ctx)
		failed(t, err, "prepare the files")
	})
}

func TestCheckoutOfAnEmptyCommit(t *testing.T) {
	t.Parallel()
	_, dir := checkout(t, map[string]string{})
	mustBeEmpty(t, dir)
}

func TestTheWatchStopsALargeFetch(t *testing.T) {
	temporary := emptyTemporary(t)
	o := newOrigin(t)
	base := o.commit(map[string]string{"a": "one\n"})
	s := o.source(base, base)
	small := defaults
	small.repository = 4096
	small.fetch = 5 * time.Second
	s.limits = &small
	// Make a large temporary file during the fetch and wait for the watcher to stop it.
	fakeGit(t, `case "$*" in *" fetch --quiet"*) dd if=/dev/zero of=pack.tmp bs=8192 count=1 2>/dev/null; exec sleep 30;; esac`)
	_, err := Open(t.Context(), s)
	failed(t, err, "larger than 4096 bytes")
	mustBeEmpty(t, temporary)
}

func TestDiagnosticsAreLimited(t *testing.T) {
	w, _ := checkout(t, map[string]string{"a": "one\n"})
	fakeGit(t, `case "$*" in *" cat-file"*) dd if=/dev/zero bs=4096 count=1 2>/dev/null | tr '\000' 'x' >&2; echo tail >&2; exit 1;; esac`)
	_, err := w.git(t.Context(), nil, 1, "cat-file", "-t", w.base)
	if err == nil || strings.Contains(err.Error(), "tail") || !strings.Contains(err.Error(), strings.Repeat("x", 2048)) {
		t.Errorf("got %v; want the first 2048 bytes of stderr", err)
	}
}

func TestOutputIsLimited(t *testing.T) {
	w, _ := checkout(t, map[string]string{"a": "one\n"})
	out, err := w.git(context.Background(), nil, 2, "cat-file", "commit", w.base)
	if !errors.Is(err, errTooMuch) || len(out) != 2 {
		t.Fatal(out, err)
	}
}

// Cancelling ends the programs that git has started too.
func TestCancellation(t *testing.T) {
	temporary := emptyTemporary(t)
	o := newOrigin(t)
	base := o.commit(map[string]string{"a": "one\n"})
	started := filepath.Join(t.TempDir(), "child")
	fakeGit(t, `case "$*" in *" fetch"*) sleep 60 & echo $! > `+started+`.new; mv `+started+`.new `+started+`; wait;; esac`)
	ctx, cancel := context.WithCancel(context.Background())
	result := make(chan error)
	go func() {
		_, err := Open(ctx, o.source(base, base))
		result <- err
	}()
	child := awaitFile(t, started)
	cancel()
	select {
	case err := <-result:
		if !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("still running")
	}
	mustBeEmpty(t, temporary)
	id, err := strconv.Atoi(strings.TrimSpace(child))
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for running(id) {
		if time.Now().After(deadline) {
			t.Fatal("the child is still running")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func awaitFile(t *testing.T, name string) string {
	deadline := time.Now().Add(30 * time.Second)
	for {
		if content, err := os.ReadFile(name); err == nil {
			return string(content)
		}
		if time.Now().After(deadline) {
			t.Fatal("never written:", name)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// running reports whether the process exists and is not only waiting to be
// reaped.
func running(id int) bool {
	status, err := os.ReadFile("/proc/" + strconv.Itoa(id) + "/stat")
	return err == nil && !strings.Contains(string(status), ") Z ")
}

func TestWatch(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "sub/file"), "0123456789")
	if got := size(dir); got != 10 {
		t.Fatal(got)
	}
	if got := size(filepath.Join(dir, "absent")); got != 0 {
		t.Fatal(got)
	}
	// A failure that is not a missing file must err on the side of stopping.
	if got := size(filepath.Join(dir, "sub/file/child")); got != math.MaxInt64 {
		t.Fatalf("an unreadable tree counted as %d bytes", got)
	}
	ctx, cancel := context.WithCancel(context.Background())
	exceeded := false
	watch(ctx, dir, 5, time.Millisecond, func() { exceeded = true })
	if !exceeded {
		t.Fatal("not noticed")
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		watch(ctx, dir, 100, time.Millisecond, func() { t.Error("noticed") })
	}()
	// Let it look at least once.
	time.Sleep(20 * time.Millisecond)
	cancel()
	<-done
}
