package workspace

import (
	"bytes"
	"go/ast"
	"go/parser"
	"go/token"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// This file is the one home of what Denden may write in its own repository, as
// "Writing And Publishing" in docs/v2.md says. The writer and the publisher get
// it from Allowed, and a contract rule that has no git from CheckPatch.

// guardedCode are the directories that hold these rules, publishing, and who may ask.
// A request has to name a file there to change it.
var guardedCode = []string{"internal/workspace/", "internal/publish/", "internal/github/", "internal/ask/", "internal/approval/", "internal/passkey/"}

// Guarded returns the folders of guardedCode, to tell a writer of them.
func Guarded() []string { return slices.Clone(guardedCode) }

// Allowed returns Denden's rules as Rules.Allow. named are the files that the
// request names, by their full paths.
func Allowed(named []string) func(Changed) error {
	return func(c Changed) error {
		if err := checkWritable(c.Path, !c.Added, named); err != nil {
			return err
		}
		if folded(c.Path) == publishedContracts && !bytes.HasPrefix(c.After, c.Before) {
			return &Refusal{c.Path, "may only be added to"}
		}
		if strings.HasSuffix(c.Path, "_test.go") && setups(c.After) > setups(c.Before) {
			return &Refusal{c.Path, "adds a TestMain or init function to a test"}
		}
		return nil
	}
}

// publishedContracts lists what each published version of a contract looks like. A
// check compares them, so what is there stays.
const publishedContracts = "internal/contract/published-contracts.txt"

// Generates reports whether a request names a file that code in gen/ is made from.
func Generates(named []string) bool { return slices.ContainsFunc(named, contractFile) }

// Generated returns which files of gen/ are made from the contract files that a
// request names, for Generator.Makes.
func Generated(named []string) func(string) bool {
	return func(name string) bool { return generatedFrom(name, named) }
}

func contractFile(name string) bool {
	return strings.HasPrefix(name, "proto/") && strings.HasSuffix(name, ".proto")
}

// generatedFrom reports whether a file in gen/ has the name of one that is made from
// a contract file that the request names: a.pb.go beside it, or a.connect.go in the
// folder of its services. Whether it says what the generator writes is for the check
// to find.
func generatedFrom(name string, named []string) bool {
	return slices.ContainsFunc(named, func(from string) bool {
		if !contractFile(from) {
			return false
		}
		stem := "gen/" + strings.TrimSuffix(strings.TrimPrefix(from, "proto/"), ".proto")
		services := path.Dir(name)
		return name == stem+".pb.go" ||
			strings.HasSuffix(services, "connect") && path.Join(path.Dir(services), path.Base(name)) == stem+".connect.go"
	})
}

// checkWritable judges a path alone. existed says whether the base has the file.
func checkWritable(name string, existed bool, named []string) error {
	refuse := func(reason string) error { return &Refusal{name, reason} }
	// Compared without regard to case and form, as some file systems do.
	key := folded(name)
	parts := strings.Split(key, "/")
	last := parts[len(parts)-1]
	top, _, below := strings.Cut(name, "/")
	switch {
	case top == "gen" && !generatedFrom(name, named):
		return refuse("is generated, and the request names no contract file that it is made from")
	case top == "proto" && !contractFile(name):
		return refuse("is no contract file")
	case !below || !slices.Contains([]string{"cmd", "internal", "docs", "proto", "gen"}, top):
		return refuse("is not under cmd/, internal/, docs/, or proto/")
	case strings.HasPrefix(key, "internal/testkit/"):
		return refuse("is part of the test harness")
	case slices.ContainsFunc(strings.Split(name, "/"), func(part string) bool { return strings.HasPrefix(part, ".") }):
		return refuse("has a name that starts with a dot")
	// Go code is not read as instructions, and denden has some of these names.
	case (strings.HasPrefix(last, "agents") || strings.HasPrefix(last, "claude")) && !strings.HasSuffix(last, ".go"):
		return refuse("has the name of instructions for an agent")
	case last == "go.mod":
		return refuse("controls the build")
	}
	test := strings.HasSuffix(key, "_test.go") || slices.Contains(parts[:len(parts)-1], "testdata")
	needsName := existed && test || key == "docs/roadmap.md" || key == "docs/v2.md" ||
		top == "proto" || key == publishedContracts ||
		slices.ContainsFunc(guardedCode, func(dir string) bool { return strings.HasPrefix(key, dir) })
	if needsName && !slices.Contains(named, name) {
		return refuse("may only be changed if the request names it")
	}
	return nil
}

// setups counts the functions of a Go file that run without being called as a
// test. A file that cannot be read in full is counted as far as it can be, for
// which the parser still returns a file.
func setups(source []byte) int {
	file, _ := parser.ParseFile(token.NewFileSet(), "", source, parser.SkipObjectResolution)
	count := 0
	for _, declaration := range file.Decls {
		if f, ok := declaration.(*ast.FuncDecl); ok && f.Recv == nil && (f.Name.Name == "init" || f.Name.Name == "TestMain") {
			count++
		}
	}
	return count
}

var newFile = regexp.MustCompile(`(?m)^new file mode `)

// CheckPatch judges the paths that a patch names by Denden's rules, without git.
// It is a first look for a contract's rule. Apply is the check that counts: only
// it knows that the patch is what it says, and sees the contents.
func CheckPatch(patch []byte, named []string) error {
	return eachFile(patch, func(name string, file []byte) error {
		return checkWritable(name, !newFile.Match(file), named)
	})
}

// Deletions returns, by path, the part of a patch that deletes each file that it
// deletes, without git. What is not a patch deletes none.
func Deletions(patch []byte) map[string]string {
	gone := map[string]string{}
	if err := eachFile(patch, func(name string, file []byte) error {
		if deletion.Match(file) {
			gone[name] = string(file)
		}
		return nil
	}); err != nil {
		return nil
	}
	return gone
}

// Paths returns the files that a patch names, without git. What is not a patch
// names none.
func Paths(patch []byte) []string {
	var names []string
	if err := eachFile(patch, func(name string, _ []byte) error {
		names = append(names, name)
		return nil
	}); err != nil {
		return nil
	}
	return names
}

// eachFile looks at each file of a patch: its path, and its part of the patch.
func eachFile(patch []byte, look func(name string, file []byte) error) error {
	headers := header.FindAllIndex(patch, -1)
	if len(headers) == 0 || headers[0][0] != 0 {
		return &Refusal{Reason: "the patch is not what git writes"}
	}
	for i, at := range headers {
		end := len(patch)
		if i+1 < len(headers) {
			end = headers[i+1][0]
		}
		line, _, _ := bytes.Cut(patch[at[1]:end], []byte("\n"))
		name, err := headerPath(string(line))
		if err != nil {
			return err
		}
		// Every line of a file's text has a sign or a space before it.
		if err := look(name, patch[at[0]:end]); err != nil {
			return err
		}
	}
	return nil
}

// headerPath returns the path of the rest of a "diff --git" line. Without
// renames both names are the same, so that each is half of the line. git quotes
// an unusual name as Go does.
func headerPath(line string) (string, error) {
	unknown := &Refusal{Reason: "the patch is not what git writes"}
	half := len(line) / 2
	if len(line)%2 == 0 || line[half] != ' ' {
		return "", unknown
	}
	var names [2]string
	for i, name := range []string{line[:half], line[half+1:]} {
		if strings.HasPrefix(name, `"`) {
			unquoted, err := strconv.Unquote(name)
			if err != nil {
				return "", unknown
			}
			name = unquoted
		}
		names[i] = name
	}
	first, fromBase := strings.CutPrefix(names[0], "a/")
	second, fromResult := strings.CutPrefix(names[1], "b/")
	if !fromBase || !fromResult || first != second {
		return "", unknown
	}
	return first, checkPath(first)
}
