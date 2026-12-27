package main

import (
	"bufio"
	"fmt"
	"go/ast"
	"go/build"
	"go/parser"
	"go/token"
	"io"
	"path"
	"path/filepath"
	"slices"
	"strings"
)

// report is what a coverage profile says about the required packages.
type report struct {
	statements int
	covered    int
	// uncovered lists blocks no test ran, as file:line.column,line.column.
	uncovered []string
	// missing lists required packages the profile never mentions. No test
	// loaded them, so a percentage alone would hide them.
	missing []string
}

func (r report) passed() bool {
	return r.statements > 0 && r.covered == r.statements && len(r.missing) == 0
}

type block struct {
	statements int
	ran        bool
}

// measure reads a Go text coverage profile. The same block may appear many
// times, once per test binary, and counts as covered if any of them ran it.
func measure(profile io.Reader, required []string) (report, error) {
	blocks := map[string]block{}
	seen := map[string]bool{}
	lines := bufio.NewScanner(profile)
	for lines.Scan() {
		line := lines.Text()
		if strings.HasPrefix(line, "mode:") {
			continue
		}
		position, counts, _ := strings.Cut(line, " ")
		var statements, count int
		if _, err := fmt.Sscanf(counts, "%d %d", &statements, &count); err != nil {
			return report{}, fmt.Errorf("read profile line %q: %w", line, err)
		}
		file, _, _ := strings.Cut(position, ":")
		pkg := path.Dir(file)
		if !slices.Contains(required, pkg) {
			continue
		}
		seen[pkg] = true
		blocks[position] = block{statements, blocks[position].ran || count > 0}
	}
	if err := lines.Err(); err != nil {
		return report{}, fmt.Errorf("read profile: %w", err)
	}

	var r report
	for position, b := range blocks {
		r.statements += b.statements
		if b.ran {
			r.covered += b.statements
		} else {
			r.uncovered = append(r.uncovered, position)
		}
	}
	for _, pkg := range required {
		if !seen[pkg] && !onlyDeclares(pkg) {
			r.missing = append(r.missing, pkg)
		}
	}
	slices.Sort(r.uncovered)
	return r, nil
}

// onlyDeclares reports whether a package has no function bodies, such as one
// with only types. A profile never mentions it, and there is nothing to cover.
func onlyDeclares(pkg string) bool {
	found, err := build.Import(pkg, ".", 0)
	if err != nil {
		return false
	}
	for _, name := range found.GoFiles {
		file, err := parser.ParseFile(token.NewFileSet(), filepath.Join(found.Dir, name), nil, 0)
		if err != nil {
			return false
		}
		hasBody := false
		ast.Inspect(file, func(node ast.Node) bool {
			switch f := node.(type) {
			case *ast.FuncDecl:
				hasBody = hasBody || f.Body != nil
			case *ast.FuncLit:
				hasBody = true
			}
			return !hasBody
		})
		if hasBody {
			return false
		}
	}
	return true
}

// write explains the report and what to do about it.
func (r report) write(out io.Writer) {
	for _, pkg := range r.missing {
		_, _ = fmt.Fprintf(out, "no coverage data: %s\n", pkg)
	}
	for _, position := range r.uncovered {
		_, _ = fmt.Fprintf(out, "not covered: %s\n", position)
	}
	percent := 0.0
	if r.statements > 0 {
		percent = 100 * float64(r.covered) / float64(r.statements)
	}
	verdict := "PASS"
	if !r.passed() {
		verdict = "FAIL"
	}
	_, _ = fmt.Fprintf(out, "%s: %d of %d statements covered (%.2f%%), 100%% required\n",
		verdict, r.covered, r.statements, percent)
}
