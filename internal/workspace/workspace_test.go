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

// checkout opens a workspace on one commit of the files and writes them, as Edit
// does before it runs the editor.
func checkout(t *testing.T, files map[string]string) (*Workspace, string) {
	t.Helper()
	o := newOrigin(t)
	base := o.commit(files)
	w := o.open(base, base)
	dir, err := w.write(context.Background(), w.base)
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
		// Measured only at the end. See also TestTheWatchStopsALargeFetch.
		{func(l *limits) { l.repository, l.look = 10, time.Hour }, "larger than 10 bytes"},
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
	fetch := func() error {
		_, err := w.git(context.Background(), nil, 100, "fetch", "file://"+filepath.Join(o.root, repository), base)
		return err
	}
	if err := fetch(); err != nil {
		t.Fatal(err)
	}
	w.protocol = "https"
	failed(t, fetch(), "git fetch: exit status 128")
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
	refused(t, err, "", "more than 3 files")
	w.limits.changes = 0
	_, err = w.Changes(context.Background())
	refused(t, err, "", "more than 0 files")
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
	patch, err := w.patch(ctx, rules)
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
	patch, err = w.patch(ctx, rules)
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
	again, err := fresh.patch(ctx, rules)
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

// held has a secret far below its first line.
const held = "first\n2\n3\n4\n5\n6\n7\n8\ns3cret-token\n"

var refusalBase = map[string]string{
	"a": "one\n", "100755 run": "run\n", "120000 link": "a", "160000 module": absent, "image": "a\x00b",
	"held": held, "scripts/x.sh": "x\n", "dir/AGENTS.md": "rules\n", "large": strings.Repeat("x", 100),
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
		"secret":       {func(d string) error { return os.WriteFile(in(d, "new"), []byte("x "+secret), 0o600) }, "new", "secret"},
		"secret in what stays": {func(d string) error {
			return os.WriteFile(in(d, "held"), []byte(strings.Replace(held, "first", "1st", 1)), 0o600)
		}, "held", "secret"},
		"secret taken out":        {func(d string) error { return os.WriteFile(in(d, "held"), []byte("x\n"), 0o600) }, "held", "secret"},
		"secret in a link's name": {func(d string) error { return os.Symlink("x", in(d, secret)) }, "", "secret"},
		"secret in .git":          {func(d string) error { return os.MkdirAll(in(d, secret+"/.git"), 0o700) }, "", "secret"},
		"secret and protected":    {func(d string) error { return os.WriteFile(in(d, "scripts/"+secret), nil, 0o600) }, "", "secret"},
		"attributes":              {func(d string) error { return os.WriteFile(in(d, ".gitattributes"), nil, 0o600) }, ".gitattributes", "protected"},
		"case":                    {func(d string) error { return os.WriteFile(in(d, "A"), nil, 0o600) }, "a", "name of another file"},
		"windows git":             {func(d string) error { return os.WriteFile(in(d, "GIT~1"), nil, 0o600) }, "GIT~1", ".git"},
		"protected in case":       {func(d string) error { return os.WriteFile(in(d, "agents.MD"), nil, 0o600) }, "agents.MD", "protected"},
		"secret name":             {func(d string) error { return os.WriteFile(in(d, secret), nil, 0o600) }, "", "secret"},
	} {
		t.Run(name, func(t *testing.T) {
			w, dir := checkout(t, refusalBase)
			w.limits.file = 64
			if err := test.edit(dir); err != nil {
				t.Fatal(err)
			}
			rules := Rules{Protected: protected, Secret: secret}
			_, err := w.patch(context.Background(), rules)
			err = rules.hide(err)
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

const changeOfA = "diff --git a/a b/a\n--- a/a\n+++ b/a\n@@ -1 +1 @@\n-one\n+two\n"

func TestApplyRefusals(t *testing.T) {
	const secret = "s3cret-token"
	o := newOrigin(t)
	base := o.commit(refusalBase)
	ctx := context.Background()
	rules := Rules{Protected: protected, Secret: secret}
	for name, test := range map[string]struct{ patch, path, reason string }{
		"outside":     {added("../x", "100644", "x"), "../x", "not a path"},
		"not clean":   {added("a/./x", "100644", "x"), "a/./x", "not a path"},
		"absolute":    {added("/etc/x", "100644", "x"), "/etc/x", "not a path"},
		"git":         {added(".git/config", "100644", "x"), ".git/config", "not a path"},
		"git in case": {added("a/.Git/x", "100644", "x"), "a/.Git/x", "not a path"},
		"garbage":     {"not a patch", "", "does not apply"},
		"link":        {added("new", "120000", "/etc"), "new", "symbolic link"},
		"submodule":   {added("new", "160000", "Subproject commit "+absent), "new", "submodule"},
		"program":     {added("new", "100755", "x"), "new", "mode"},
		"mode":        {"diff --git a/a b/a\nold mode 100644\nnew mode 100755\n", "a", "mode"},
		"binary":      {added("new", "100644", "\x00"), "new", "binary"},
		"protected":   {added(".github/workflows/x.yml", "100644", "x"), ".github/workflows/x.yml", "protected"},
		"glob":        {added("cmd/x/main.go", "100644", "x"), "cmd/x/main.go", "protected"},
		"moved away":  {"diff --git a/scripts/x.sh b/y\nsimilarity index 100%\nrename from scripts/x.sh\nrename to y\n", "", "renames"},
		"secret":      {added("new", "100644", secret), "new", "secret"},
		"quoted":      {strings.ReplaceAll(added("new", "100644", "x"), "b/new", `"b/s3cret\055token"`), "", ""},
		"copy":        {"diff --git a/a b/y\nsimilarity index 100%\ncopy from a\ncopy to y\n", "", "copies"},
		"compressed":  {"diff --git a/a b/a\nindex 5626abf..814f4a4 100644\nGIT binary patch\nliteral 4\nLcmb1PVE_WWVE_\n", "", "binary"},
		"twice":       {changeOfA + "diff --git a/a b/a\n--- a/a\n+++ b/a\n@@ -1 +1 @@\n-two\n+three\n", "a", "twice"},
		"large":       {"diff --git a/large b/large\ndeleted file mode 100644\n--- a/large\n+++ /dev/null\n@@ -1 +0,0 @@\n-x\n", "large", "too large"},
		"below link":  {added("link/x", "100644", "x"), "link/x", "a file and a directory"},
		"below file":  {added("a/x", "100644", "x"), "a/x", "a file and a directory"},
		"both new":    {added("n", "100644", "x") + added("n/x", "100644", "x"), "n/x", "a file and a directory"},
		"case":        {added("A", "100644", "x"), "a", "name of another file"},
		"module":      {"diff --git a/module b/module\nindex " + absent + ".." + absent + " 160000\n--- a/module\n+++ b/module\n@@ -1 +1 @@\n-Subproject commit " + strings.Repeat("1", 40) + "\n+Subproject commit " + strings.Repeat("2", 40) + "\n", "", "does not apply"},
		"attributes":  {added("x/.gitattributes", "100644", "* -diff"), "x/.gitattributes", "protected"},
		"modules":     {added(".gitmodules", "100644", "x"), ".gitmodules", "protected"},
		"no header":   {strings.SplitAfterN(changeOfA, "\n", 2)[1], "", "not what git writes"},
		"by hand":     {changeOfA, "", "not what git writes"},
		"other text":  {strings.Replace(changeOfA, "-one", "-uno", 1), "", "does not apply"},
	} {
		t.Run(name, func(t *testing.T) {
			w := o.open(base, base)
			w.limits.file = 64
			_, err := w.Apply(ctx, []byte(test.patch), rules)
			refused(t, err, test.path, test.reason)
		})
	}
	w := o.open(base, base)
	w.limits.patch = 10
	_, err := w.Apply(ctx, []byte(added("new", "100644", "x")), rules)
	refused(t, err, "", "too large")
}

func TestPatchOverTheLimit(t *testing.T) {
	w, dir := checkout(t, map[string]string{"a": "one\n"})
	write(t, filepath.Join(dir, "a"), "two\n")
	w.limits.patch = 10
	_, err := w.patch(context.Background(), Rules{})
	refused(t, err, "", "too large")
}

func TestSecretThatOnlyThePatchHolds(t *testing.T) {
	w, dir := checkout(t, map[string]string{"a": "one\n"})
	write(t, filepath.Join(dir, "a"), "two\n")
	_, err := w.patch(context.Background(), Rules{Secret: "+++ b/a"})
	refused(t, err, "", "secret")
}

func TestProtectedPatterns(t *testing.T) {
	rules := Rules{Protected: []string{".github/", "docs/*/", "AGENTS.md", "*.pem", "cmd/*/main.go"}}
	for name, want := range map[string]bool{
		".github": true, ".GitHub/a": true, ".gitattributes": true, "x/y/.GitAttributes": true, "x/.gitmodules": true, ".gitignore": false, "agents.md": true, ".github/a/b": true, "x/.github/a": false, "docs": false, "docs/a/b": true,
		"AGENTS.md": true, "a/b/AGENTS.md": true, "AGENTS.md.bak": false, "a/key.pem": true,
		"cmd/x/main.go": true, "a/cmd/x/main.go": false, "cmd/x/y/main.go": false,
	} {
		if rules.protects(name) != want {
			t.Errorf("%q: %v", name, !want)
		}
	}
	o := newOrigin(t)
	base := o.commit(map[string]string{"a": "a\n"})
	w := o.open(base, base)
	for _, pattern := range []string{"", "/", "/a", "a//b", "[", "a/[/b", "**", "docs/**", "**/x.go"} {
		bad := Rules{Protected: []string{pattern}}
		_, err := w.Edit(context.Background(), shell("exit"), bad)
		failed(t, err, "protected pattern")
		_, err = w.Apply(context.Background(), nil, bad)
		failed(t, err, "protected pattern")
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
	_, err := w.patch(ctx, Rules{})
	refused(t, err, "", "too many")
	w.limits.files = 1
	_, err = w.write(ctx, w.base)
	failed(t, err, "too many")
	_, err = w.patch(ctx, Rules{})
	failed(t, err, "too many")
}

func TestPatchNeedsTheFiles(t *testing.T) {
	w, dir := checkout(t, map[string]string{"a": "one\n"})
	ctx := context.Background()
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	_, err := w.patch(ctx, Rules{})
	failed(t, err, "read the files")
	write(t, dir, "a file")
	_, err = w.patch(ctx, Rules{})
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
	_, err = w.patch(ctx, Rules{})
	failed(t, err, "read the files")
	chmod("a", 0o600)
	// Listing works, but nothing can be looked at.
	chmod(".", 0o400)
	_, err = w.patch(ctx, Rules{})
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
	dir, err := w.write(context.Background(), w.base)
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
			dir, err := w.write(ctx, w.base)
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
	makePatch := use(func(w *Workspace, _ string) error { _, err := w.patch(ctx, Rules{}); return err })
	apply := func() error { _, err := o.open(base, head).Apply(ctx, patch, Rules{}); return err }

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
		{"read-tree", apply}, {"write-tree", apply}, {"ls-tree", apply}, {"apply", apply},
		{"apply --whitespace=nowarn --cached --check", apply},
	} {
		t.Run(test.command, func(t *testing.T) {
			fakeGit(t, failing(test.command))
			err := test.act()
			failed(t, err, "git "+strings.Fields(test.command)[0]+": exit status 2")
			if strings.Contains(err.Error(), "broken") {
				t.Fatal("the error repeats what git said:", err)
			}
		})
	}
	t.Run("patch needs the list of the base", func(t *testing.T) {
		w := o.open(base, head)
		fakeGit(t, failing("ls-tree"))
		_, err := w.patch(ctx, Rules{})
		failed(t, err, "git ls-tree: exit status 2")
	})
	t.Run("apply fails after the patch was accepted", func(t *testing.T) {
		w := o.open(base, head)
		fakeGit(t, `case "$*" in *" apply --whitespace=nowarn --cached") exit 128;; esac`)
		_, err := w.Apply(ctx, patch, Rules{})
		failed(t, err, "git apply: exit status 128")
		var refusal *Refusal
		if errors.As(err, &refusal) {
			t.Fatal("not the fault of the patch:", err)
		}
	})
	t.Run("apply cannot run", func(t *testing.T) {
		w := o.open(base, head)
		// The program is gone when it is time to apply. Only the stub directory is on PATH.
		fakeGit(t, `case "$*" in *" ls-tree"*) /bin/rm "$0";; esac`)
		t.Setenv("PATH", strings.Split(os.Getenv("PATH"), string(os.PathListSeparator))[0])
		_, err := w.Apply(ctx, patch, Rules{})
		failed(t, err, "git apply: ")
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
	t.Run("the workspace cannot be removed", func(t *testing.T) {
		temporary := emptyTemporary(t)
		w, err := Open(ctx, o.source(base, head))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(temporary, 0o500); err != nil {
			t.Fatal(err)
		}
		failed(t, w.Close(), "remove the workspace: permission denied")
		if err := errors.Join(os.Chmod(temporary, 0o700), w.Close()); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("the files cannot be replaced", func(t *testing.T) {
		w := o.open(base, head)
		dir, err := w.write(ctx, w.base)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(dir, 0o500); err != nil {
			t.Fatal(err)
		}
		_, err = w.write(ctx, w.base)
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

func TestOutputIsLimited(t *testing.T) {
	w, _ := checkout(t, map[string]string{"a": "one\n"})
	out, err := w.git(context.Background(), nil, 2, "cat-file", "commit", w.base)
	if !errors.Is(err, errTooMuch) || len(out) != 2 {
		t.Fatal(out, err)
	}
	// git is stopped, and does not go on for as long as it has something to say.
	fakeGit(t, "exec yes")
	out, err = w.git(t.Context(), nil, 1000, "cat-file")
	if !errors.Is(err, errTooMuch) || len(out) != 1000 {
		t.Fatal(len(out), err)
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
	awaitEnd(t, child)
}

func awaitEnd(t *testing.T, child string) {
	t.Helper()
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

// shell is an editor that runs the shell code.
func shell(script string) func(string) *exec.Cmd {
	return func(string) *exec.Cmd { return exec.Command("/bin/sh", "-c", script) }
}

func TestEdit(t *testing.T) {
	t.Setenv("WORKER_SECRET", "x")
	o := newOrigin(t)
	base := o.commit(map[string]string{"a": "one\n"})
	w := o.open(base, base)
	var seen string
	patch, err := w.Edit(t.Context(), func(dir string) *exec.Cmd {
		seen = dir
		return shell(`echo "two$WORKER_SECRET" > a`)(dir)
	}, Rules{})
	if err != nil || !strings.HasSuffix(string(patch), "@@ -1 +1 @@\n-one\n+two\n") || seen != w.files() {
		t.Fatalf("%q %v", patch, err)
	}

	// An edited workspace is not a fresh one.
	_, err = w.Edit(t.Context(), shell("exit"), Rules{})
	failed(t, err, "used before")
	_, err = w.Apply(t.Context(), patch, Rules{})
	failed(t, err, "used before")
	dir, err := o.open(base, base).Apply(t.Context(), patch, Rules{})
	if err != nil || read(t, filepath.Join(dir, "a")) != "two\n" {
		t.Fatal(err)
	}
}

func TestEditWithoutAPatch(t *testing.T) {
	const secret = "s3cret-token"
	o := newOrigin(t)
	base := o.commit(map[string]string{"a": "one\n"})
	edit := func(script string) error {
		patch, err := o.open(base, base).Edit(t.Context(), shell(script), Rules{Secret: secret})
		if patch != nil || err != nil && strings.Contains(err.Error(), secret) {
			t.Fatalf("%q %v", patch, err)
		}
		return err
	}
	failed(t, edit("echo two > a; echo "+secret+" >&2; exit 3"), "exit status 3")
	refused(t, edit("ln -s x "+secret), "", "secret")
	_, err := o.open(base, base).Edit(t.Context(), func(string) *exec.Cmd { return exec.Command("/absent") }, Rules{})
	failed(t, err, "run the editor")
	w := o.open(base, base)
	w.limits.files = 0
	_, err = w.Edit(t.Context(), shell("exit"), Rules{})
	refused(t, err, "", "too many")
}

// A secret of two lines is split by the signs in a patch, but not in the file.
func TestSecretOfSeveralLines(t *testing.T) {
	const secret = "s3cret\ntoken"
	o := newOrigin(t)
	base := o.commit(map[string]string{"a": "one\n"})
	rules := Rules{Secret: secret}
	_, err := o.open(base, base).Edit(t.Context(), shell("printf 's3cret\\ntoken\\n' > new"), rules)
	refused(t, err, "new", "secret")
	patch := strings.Replace(added("new", "100644", "s3cret\n+token"), "+1 @@", "+1,2 @@", 1)
	_, err = o.open(base, base).Apply(t.Context(), []byte(patch), rules)
	refused(t, err, "new", "secret")
}

// reapOrphans makes this process the parent of what its children leave behind, as
// the first process of a container has to be. It collects the process whose ID the
// file will hold.
func reapOrphans(t *testing.T, file string) {
	t.Helper()
	const setChildSubreaper = 36
	set := func(on uintptr) {
		if _, _, err := syscall.RawSyscall(syscall.SYS_PRCTL, setChildSubreaper, on, 0); err != 0 {
			t.Fatal(err)
		}
	}
	set(1)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for end := time.Now().Add(30 * time.Second); time.Now().Before(end); time.Sleep(time.Millisecond) {
			content, _ := os.ReadFile(file)
			id, err := strconv.Atoi(strings.TrimSpace(string(content)))
			if err != nil {
				continue
			}
			// Until its parent has ended, it is not a child of this process.
			if got, _ := syscall.Wait4(id, nil, syscall.WNOHANG, nil); got == id {
				return
			}
		}
		t.Error("nothing to collect")
	}()
	t.Cleanup(func() {
		<-done
		set(0)
	})
}

func TestTheEditorHasEndedBeforeCollecting(t *testing.T) {
	o := newOrigin(t)
	base := o.commit(map[string]string{"a": "one\n"})
	// What it leaves in its group is ended, whether or not it holds the pipe.
	for name, script := range map[string]string{"with the pipe": "sleep 60 & ", "without it": "sleep 60 3>&- & "} {
		t.Run(name, func(t *testing.T) {
			started := filepath.Join(t.TempDir(), "child")
			reapOrphans(t, started)
			patch, err := o.open(base, base).Edit(t.Context(), shell(script+"echo $! > "+started), Rules{})
			if err != nil || len(patch) != 0 {
				t.Fatalf("%q %v", patch, err)
			}
			id, err := strconv.Atoi(strings.TrimSpace(read(t, started)))
			if err != nil || running(id) {
				t.Fatal("not gone", err)
			}
		})
	}
}

func TestWhatLeavesTheGroupIsNoticed(t *testing.T) {
	started := filepath.Join(t.TempDir(), "child")
	script := "setsid sh -c 'echo $$ > " + started + ".new; mv " + started + ".new " + started + "2; exec sleep 60' & " +
		"until [ -e " + started + "2 ]; do sleep 0.01; done"
	err := runEditor(t.Context(), shell(script)(""), 100*time.Millisecond)
	failed(t, err, "left a program running")
	id, err := strconv.Atoi(strings.TrimSpace(read(t, started+"2")))
	if err != nil {
		t.Fatal(err)
	}
	if err := syscall.Kill(id, syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
}

// A program that nobody has collected still belongs to its group.
func TestAGroupThatDoesNotEnd(t *testing.T) {
	command := shell("exec sleep 60")("")
	command.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := command.Start(); err != nil {
		t.Fatal(err)
	}
	if groupEnded(command, 50*time.Millisecond) {
		t.Error("gone before it was collected")
	}
	if err := command.Wait(); err == nil {
		t.Error("it was not killed")
	}
	if !groupEnded(command, exitDelay) {
		t.Error("still there")
	}
}

func TestCancellationOfTheEditor(t *testing.T) {
	temporary := emptyTemporary(t)
	o := newOrigin(t)
	base := o.commit(map[string]string{"a": "one\n"})
	w := o.open(base, base)
	started := filepath.Join(t.TempDir(), "child")
	ctx, cancel := context.WithCancel(t.Context())
	result := make(chan error)
	go func() {
		_, err := w.Edit(ctx, shell("echo two > a; sleep 60 & echo $! > "+started+".new; mv "+started+".new "+started+"; wait"), Rules{})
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
	awaitEnd(t, child)
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	mustBeEmpty(t, temporary)
	_, err := w.edited(ctx, nil)
	failed(t, err, "read the files")
}

func TestCancellationWhileCollecting(t *testing.T) {
	w, _ := checkout(t, map[string]string{"a": "one\n"})
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := w.edited(ctx, nil); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestTheEditorNeedsAPipe(t *testing.T) {
	var limit syscall.Rlimit
	if err := syscall.Getrlimit(syscall.RLIMIT_NOFILE, &limit); err != nil {
		t.Fatal(err)
	}
	none := limit
	none.Cur = 0
	if err := syscall.Setrlimit(syscall.RLIMIT_NOFILE, &none); err != nil {
		t.Fatal(err)
	}
	err := runEditor(t.Context(), shell("exit")(""), time.Second)
	if err := syscall.Setrlimit(syscall.RLIMIT_NOFILE, &limit); err != nil {
		t.Fatal(err)
	}
	if !errors.Is(err, syscall.EMFILE) {
		t.Fatal(err)
	}
}

// A file can be replaced after it was looked at.
func TestReadEdited(t *testing.T) {
	dir := t.TempDir()
	outside := filepath.Join(t.TempDir(), "outside")
	write(t, outside, "secret")
	write(t, filepath.Join(dir, "a"), "12345")
	if err := errors.Join(
		os.Symlink(outside, filepath.Join(dir, "link")),
		syscall.Mkfifo(filepath.Join(dir, "pipe"), 0o600),
	); err != nil {
		t.Fatal(err)
	}
	if content, err := readEdited(dir, "a", 5); err != nil || string(content) != "12345" {
		t.Fatal(content, err)
	}
	for name, text := range map[string]string{"link": "escapes", "pipe": "replaced", "a": "grown", "absent": "no such"} {
		_, err := readEdited(dir, name, 4)
		failed(t, err, text)
	}
	_, err := readEdited(outside, "a", 4)
	failed(t, err, "not a directory")
}

// A git that was killed says nothing about the patch.
func TestAKilledGitIsNotARefusal(t *testing.T) {
	o := newOrigin(t)
	base := o.commit(map[string]string{"a": "one\n"})
	w := o.open(base, base)
	fakeGit(t, `case "$*" in *" apply "*) kill -9 $$;; esac`)
	_, err := w.Apply(t.Context(), []byte(changeOfA), Rules{})
	failed(t, err, "signal: killed")
	var refusal *Refusal
	if errors.As(err, &refusal) {
		t.Fatal(err)
	}
}

// What git would not take as a path has to be refused here, with a reason.
func TestNamesThatReadAsGit(t *testing.T) {
	for name, want := range map[string]bool{
		".git": true, "a/.GIT/b": true, "git~1": true, "git~1 .": true, ".git.": true, ".git::$INDEX_ALLOCATION": true,
		".g\u200cit": true, `a\.git\b`: true, ".gitignore": false, "a.git": false, ".git-x": false, "git~2": false,
	} {
		if hasGit(name) != want {
			t.Errorf("%q: %v", name, !want)
		}
		if name == ".git" || strings.Contains(name, "/") {
			continue
		}
		w, dir := checkout(t, map[string]string{"a": "a\n"})
		write(t, filepath.Join(dir, name), "x\n")
		if _, err := w.patch(t.Context(), Rules{}); (err != nil) != want {
			t.Errorf("%q: %v", name, err)
		}
	}
}

// A repository's own hooks and configuration are never run, and neither are its
// filters. Nothing it holds takes effect in the workspace.
func TestNothingOfTheRepositoryIsRun(t *testing.T) {
	ran := filepath.Join(t.TempDir(), "ran")
	files := map[string]string{
		"a": "one\n", ".gitattributes": "* filter=x diff=x merge=x\n", ".gitconfig": "[filter \"x\"]\n\tclean = touch " + ran + "\n",
		"100755 hooks/post-checkout": "#!/bin/sh\ntouch " + ran + "\n", "100755 hooks/reference-transaction": "#!/bin/sh\ntouch " + ran + "\n",
	}
	o := newOrigin(t)
	base := o.commit(files)
	head := o.commit(map[string]string{"a": "two\n"})
	w := o.open(base, head)
	if _, err := w.Changes(t.Context()); err != nil {
		t.Fatal(err)
	}
	patch, err := w.Edit(t.Context(), shell("echo two > a"), Rules{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := o.open(base, base).Apply(t.Context(), patch, Rules{}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(ran); !errors.Is(err, fs.ErrNotExist) {
		t.Fatal("something was run", err)
	}
}

// writtenByGit is the patch that adds a file, as git writes it.
func writtenByGit(o *origin, name, content string) string {
	return strings.Replace(added(name, "100644", strings.TrimSuffix(content, "\n")), "\n---",
		"\nindex "+strings.Repeat("0", 40)+".."+o.blob(content)+"\n---", 1)
}

// Whoever reads a patch must see all that it does.
func TestAPatchShowsAllThatItDoes(t *testing.T) {
	o := newOrigin(t)
	base := o.commit(map[string]string{"f": "1\n2\n3\n4\n5\n6\n7\n8\n9\n", "other": "other\n"})
	apply := func(patch string) error {
		_, err := o.open(base, base).Apply(t.Context(), []byte(patch), Rules{})
		return err
	}
	good := writtenByGit(o, "new", "x\n")
	if err := apply(good); err != nil {
		t.Fatal(err)
	}
	f := o.run("", "rev-parse", base+":f")
	other := o.run("", "rev-parse", base+":other")
	for name, patch := range map[string]string{
		"contents not shown": "diff --git a/f b/f\nindex " + f + ".." + other + " 100644\nBinary files a/f and b/f differ\n",
		"another line":       "diff --git a/f b/f\n--- a/f\n+++ b/f\n@@ -900,7 +900,7 @@\n 2\n 3\n 4\n-5\n+five\n 6\n 7\n 8\n",
		"text before":        "Only fixes a typo.\n" + good,
		"text after":         good + "Only fixes a typo.\n",
	} {
		t.Run(name, func(t *testing.T) {
			refused(t, apply(patch), "", "not what git writes")
		})
	}
}

func TestLongPaths(t *testing.T) {
	o := newOrigin(t)
	base := o.commit(map[string]string{"a": "one\n"})
	for name, long := range map[string]string{
		"part": strings.Repeat("x", 256),
		// Under the limit of a patch, but far too deep to look at each parent.
		"deep": strings.Repeat("a/", 100_000) + "x",
	} {
		t.Run(name, func(t *testing.T) {
			_, err := o.open(base, base).Apply(t.Context(), []byte(added(long, "100644", "x")), Rules{})
			refused(t, err, "", "too long")
		})
	}
	long := o.commit(map[string]string{strings.Repeat("a/", 512) + "x": "x\n"})
	_, err := o.open(long, long).Edit(t.Context(), shell("exit"), Rules{})
	refused(t, err, "", "too long")
	// The longest that is accepted can be written.
	most := o.commit(map[string]string{strings.Repeat(strings.Repeat("d", 254)+"/", 4) + "abcd": "x\n"})
	if _, err := o.open(most, most).Edit(t.Context(), shell("exit"), Rules{}); err != nil {
		t.Fatal(err)
	}
}

func TestNamesThatMayBeOneFile(t *testing.T) {
	for _, pair := range [][2]string{
		{"readme", "README"}, {"docs/a", "Docs/b"}, {"caf\u00e9", "cafe\u0301"}, {"stra\u00dfe", "STRASSE"},
		{"a", "a."}, {"a", "a\u200c"}, {"x/a", "X"},
	} {
		o := newOrigin(t)
		both := o.commit(map[string]string{pair[0]: "0\n", pair[1]: "1\n"})
		w := o.open(both, both)
		_, err := w.Edit(t.Context(), shell("exit"), Rules{})
		var refusal *Refusal
		if !errors.As(err, &refusal) || !strings.Contains(refusal.Reason, "name of another file") {
			t.Errorf("%q: %v", pair, err)
		}
		if _, err := os.Stat(w.files()); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("%q: files were written", pair)
		}

		one := o.commit(map[string]string{pair[0]: "0\n"})
		_, err = o.open(one, one).Apply(t.Context(), []byte(writtenByGit(o, pair[1], "1\n")), Rules{})
		if !errors.As(err, &refusal) {
			t.Errorf("%q: %v", pair, err)
		}
	}
	if err := distinct(map[string]blob{"a/b": {}, "a/c": {}, "b": {}, "ab": {}}); err != nil {
		t.Error(err)
	}
}

// A worker whose repository is damaged must not blame the patch.
func TestADamagedRepositoryIsNotARefusal(t *testing.T) {
	o := newOrigin(t)
	base := o.commit(map[string]string{"a": "one\n"})
	for name, test := range map[string]struct{ step, script string }{
		"index at the check":     {"--check", "echo bad > repo.git/index"},
		"index before the check": {"--numstat", "echo bad > repo.git/index"},
		"object at the check":    {"--check", "rm -f repo.git/objects/pack/*"},
		"object before all":      {"read-tree", "rm -f repo.git/objects/pack/*"},
		"object in the list":     {"ls-tree", `printf '100644 blob x BAD\ta\0'; exit`},
	} {
		t.Run(name, func(t *testing.T) {
			w := o.open(base, base)
			fakeGit(t, `case "$*" in *" `+test.step+`"*) `+test.script+`;; esac`)
			_, err := w.Apply(t.Context(), []byte(changeOfA), Rules{})
			failed(t, err, "git")
			var refusal *Refusal
			if errors.As(err, &refusal) {
				t.Fatal(err)
			}
		})
	}
}

func TestTheEditorKeepsItsRestrictions(t *testing.T) {
	const nobody = 65534
	command := shell(`test "$(id -u)" = 65534`)("/")
	given := &syscall.SysProcAttr{Credential: &syscall.Credential{Uid: nobody, Gid: nobody, NoSetGroups: true}}
	command.SysProcAttr = given
	// Only root may become another user. For anyone else the start has to fail,
	// and not go on without the restriction.
	err := runEditor(t.Context(), command, exitDelay)
	if os.Getuid() == 0 && err != nil || os.Getuid() != 0 && !errors.Is(err, syscall.EPERM) {
		t.Fatal(err)
	}
	if given.Setpgid || !command.SysProcAttr.Setpgid || command.SysProcAttr.Credential != given.Credential {
		t.Fatalf("%+v", command.SysProcAttr)
	}
	for _, conflict := range []*syscall.SysProcAttr{{Setsid: true}, {Setctty: true}, {Foreground: true}, {Pgid: 1}} {
		command := shell("exit")("")
		command.SysProcAttr = conflict
		failed(t, runEditor(t.Context(), command, exitDelay), "conflict")
		if command.Process != nil {
			t.Error("it was started")
		}
	}
}
