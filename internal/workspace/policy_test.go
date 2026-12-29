package workspace

import (
	"slices"
	"strings"
	"testing"
)

func TestAllowedPaths(t *testing.T) {
	named := []string{"internal/a/a_test.go", "docs/v2.md", "internal/workspace/git.go", "proto/denden/a/v1/a.proto", "proto/buf.lock", "proto/top.proto"}
	for name, test := range map[string]struct {
		existed bool
		reason  string
	}{
		"cmd/denden/main.go": {true, ""}, "internal/a/a.go": {false, ""}, "docs/design.md": {true, ""},
		"internal/claude/claude.go": {true, ""}, "internal/a/new_test.go": {false, ""},
		"internal/a/testdata/new": {false, ""},
		// Named by the request.
		"internal/a/a_test.go": {true, ""}, "docs/v2.md": {true, ""}, "internal/workspace/git.go": {true, ""},

		"README.md": {true, "not under"}, "cmd": {false, "not under"}, "docs": {false, "not under"},
		"scripts/submit.sh":       {true, "not under"},
		".github/workflows/x.yml": {false, "not under"}, "Internal/a.go": {false, "not under"},
		"internal/testkit/x.go":                     {false, "test harness"},
		"internal/TestKit/x.go":                     {false, "test harness"},
		"internal/a/.env":                           {false, "dot"},
		"docs/.hidden/a.md":                         {false, "dot"},
		"docs/CLAUDE.local.md":                      {false, "instructions"},
		"internal/a/agents.md":                      {false, "instructions"},
		"cmd/Claude":                                {false, "instructions"},
		"internal/a/go.mod":                         {false, "build"},
		"internal/contract/published-contracts.txt": {true, "names it"},
		// The first of these is named, and so is the last.
		"proto/denden/a/v1/a.proto":                 {false, ""},
		"proto/denden/a/v1/b.proto":                 {true, "names it"},
		"proto/buf.yaml":                            {false, "no contract file"},
		"proto/buf.lock":                            {false, "no contract file"},
		"gen/denden/a/v1/a.pb.go":                   {true, ""},
		"gen/denden/a/v1/av1connect/a.connect.go":   {false, ""},
		"gen/denden/a/v1/av1connect/b.connect.go":   {false, "generated"},
		"gen/denden/a/v1/av1connect/x/a.connect.go": {false, "generated"},
		"gen/denden/a/v1/other/a.connect.go":        {false, "generated"},
		"gen/denden/a/v1/a.connect.go":              {false, "generated"},
		"gen/denden/a/v1/b.pb.go":                   {true, "generated"},
		"gen/denden/a/v1/notes.txt":                 {false, "generated"},
		"gen/top.pb.go":                             {false, ""},
		"gen/denden/a/v10/a.pb.go":                  {true, "generated"},
		"gen/denden/b/v1/b.pb.go":                   {false, "generated"},
		"gen/a.go":                                  {true, "generated"},
		"proto":                                     {false, "no contract file"},
		"internal/publish/a.go":                     {false, "names it"},
		"internal/ask/a.go":                         {false, "names it"},
		"internal/approval/a.go":                    {false, "names it"},
		"internal/passkey/a.go":                     {false, "names it"},
		"internal/github/a.go":                      {true, "names it"},
		"internal/a/GO.MOD":                         {false, "build"},
		"internal/a/old_test.go":                    {true, "names it"},
		"internal/a/testdata/x":                     {true, "names it"},
		"internal/a/TestData/x":                     {true, "names it"},
		"docs/roadmap.md":                           {true, "names it"},
		"docs/Roadmap.md":                           {false, "names it"},
		"internal/workspace/a.go":                   {false, "names it"},
		"internal/Workspace/a.go":                   {false, "names it"},
		"internal/a/a_test.go/x":                    {true, ""},
		"docs/testdata":                             {true, ""},
		"internal/a/claude_x.go":                    {false, ""},
		"internal/a/a_Test.go":                      {true, "names it"},
		"internal/a/x/claude/y.md":                  {false, ""},
	} {
		err := checkWritable(name, test.existed, named)
		if test.reason == "" {
			if err != nil {
				t.Errorf("%q: %v", name, err)
			}
			continue
		}
		t.Run(name, func(t *testing.T) { refused(t, err, name, test.reason) })
	}
}

func TestGuardedCannotBeUsedToChangeWhatIsRefused(t *testing.T) {
	folders := Guarded()
	name := folders[0] + "new.go"
	folders[0] = "elsewhere/"
	refused(t, checkWritable(name, false, nil), name, "names it")
}

func TestPublishedContractsAreOnlyAddedTo(t *testing.T) {
	allow := Allowed([]string{publishedContracts})
	for name, test := range map[string]struct {
		after string
		fine  bool
	}{
		"a new line": {"a 1 x\nb 1 y\n", true}, "another hash": {"a 1 z\n", false}, "deleted": {"", false},
	} {
		err := allow(Changed{Path: publishedContracts, Before: []byte("a 1 x\n"), After: []byte(test.after)})
		if test.fine != (err == nil) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestPathsOfAPatch(t *testing.T) {
	patch := "diff --git a/a b/a\nnew file mode 100644\n--- /dev/null\n+++ b/a\n@@ -0,0 +1 @@\n+x\n" +
		"diff --git a/b/c d b/b/c d\n--- a/b/c d\n+++ b/b/c d\n@@ -1 +1 @@\n-x\n+y\n"
	if got := Paths([]byte(patch)); !slices.Equal(got, []string{"a", "b/c d"}) {
		t.Errorf("got %q", got)
	}
	if got := Paths([]byte(patch + "diff --git a/x b/y\n")); got != nil {
		t.Errorf("got %q of what is no patch", got)
	}
}

func TestWhatNeedsAGenerator(t *testing.T) {
	if Generates([]string{"internal/proto/a.go", "docs/a.proto", "proto/README.md"}) {
		t.Error("no contract file is named")
	}
	if !Generates([]string{"internal/a.go", "proto/denden/a/v1/a.proto"}) {
		t.Error("a contract file is named")
	}
	makes := Generated([]string{"proto/denden/a/v1/a.proto"})
	if !makes("gen/denden/a/v1/a.pb.go") || makes("gen/denden/a/v1/b.pb.go") {
		t.Error("only the code of the named file is made")
	}
}

func TestAllowedRefusesNewTestSetup(t *testing.T) {
	const plain = "package a\n\nfunc (x) init() {}\n\nfunc TestA() {}\n"
	allow := Allowed([]string{"internal/a/a_test.go"})
	for name, test := range map[string]struct {
		path, before, after string
		refused             bool
	}{
		"init":             {"internal/a/b_test.go", "", plain + "func init() {}\n", true},
		"main":             {"internal/a/a_test.go", plain, plain + "func TestMain() {}\n", true},
		"before an error":  {"internal/a/b_test.go", "", plain + "func init() {}\nfunc {", true},
		"kept":             {"internal/a/a_test.go", plain + "func init() {}\n", plain + "func init() {}\n// x\n", false},
		"a method":         {"internal/a/b_test.go", "", plain, false},
		"not a test":       {"internal/a/b.go", "", plain + "func init() {}\n", false},
		"no Go at all":     {"internal/a/b_test.go", "", "", false},
		"a second in file": {"internal/a/a_test.go", "package a\nfunc init() {}\n", "package a\nfunc init() {}\nfunc init() {}\n", true},
	} {
		t.Run(name, func(t *testing.T) {
			c := Changed{Path: test.path, Added: test.before == "", After: []byte(test.after)}
			if !c.Added {
				c.Before = []byte(test.before)
			}
			err := allow(c)
			if test.refused {
				refused(t, err, test.path, "TestMain or init")
			} else if err != nil {
				t.Fatal(err)
			}
		})
	}
	refused(t, allow(Changed{Path: "Makefile", Added: true}), "Makefile", "not under")
}

func TestCheckPatch(t *testing.T) {
	change := func(name string) string {
		return strings.ReplaceAll(changeOfA, "a/a b/a", "a/"+name+" b/"+name)
	}
	quoted := "diff --git \"a/docs/caf\\303\\251\" \"b/docs/caf\\303\\251\"\nnew file mode 100644\n"
	for _, patch := range []string{
		added("docs/x", "100644", "x"), added("docs/a b", "100644", "x"), quoted,
		change("internal/a/a.go") + added("internal/a/b_test.go", "100644", "new file mode 100644"),
	} {
		if err := CheckPatch([]byte(patch), nil); err != nil {
			t.Errorf("%q: %v", patch, err)
		}
	}
	for name, test := range map[string]struct{ patch, path, reason string }{
		"empty":       {"", "", "not what git writes"},
		"text before": {"x\n" + added("docs/x", "100644", "x"), "", "not what git writes"},
		"two names":   {"diff --git a/docs/x b/docs/y\n", "", "not what git writes"},
		"odd":         {"diff --git a b\n\n", "", "not what git writes"},
		"even":        {"diff --git ab\n", "", "not what git writes"},
		"no prefix":   {"diff --git x/a y/a\n", "", "not what git writes"},
		"bad quotes":  {"diff --git \"a/\\q\" \"b/\\q\"\n", "", "not what git writes"},
		"outside":     {added("docs/../../x", "100644", "x"), "docs/../../x", "not a path"},
		"second":      {added("docs/x", "100644", "x") + added("Makefile", "100644", "x"), "Makefile", "not under"},
		// A new test is fine, but the same file as an old one has to be named.
		"old test": {change("internal/a/a_test.go"), "internal/a/a_test.go", "names it"},
	} {
		t.Run(name, func(t *testing.T) {
			refused(t, CheckPatch([]byte(test.patch), nil), test.path, test.reason)
		})
	}
	// What git writes passes, with Denden's own rules throughout.
	o := newOrigin(t)
	base := o.commit(map[string]string{"docs/a": "one\n"})
	patch, err := o.open(base, base).Edit(t.Context(),
		shell(`echo two > docs/a; printf x > "$(printf 'docs/q\"\t\303\251')"`), Rules{Allow: Allowed(nil)})
	if err != nil {
		t.Fatal(err)
	}
	if err := CheckPatch(patch, nil); err != nil {
		t.Fatalf("%q: %v", patch, err)
	}
}
