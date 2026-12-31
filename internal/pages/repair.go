package pages

import (
	"fmt"
	"regexp"
	"strings"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	"github.com/davecarr1024/denden/internal/authority"
	"github.com/davecarr1024/denden/internal/project"
)

// namedFailures is how many failures of a check the page of a request names.
const namedFailures = 5

var (
	// failedTest is the line with which Go says that a test failed.
	failedTest = regexp.MustCompile(`^( *)--- FAIL: (\S+) \(`)
	// testPlace is where a test says what is wrong, below that line.
	testPlace = regexp.MustCompile(`^( +)([^\s:]+\.go):(\d+): `)
	// sourcePlace is a finding of the compiler or the linter. It has a column, or
	// is of a formatter. So a line of a test that was cut in two is not taken.
	sourcePlace = regexp.MustCompile(`^(?:vet: )?([^\s:]+\.(?:go|proto)):(\d+)(?::\d+:|: .*\((?:gofmt|goimports)\)$)`)
	// projectRun is the address of a run of this project's check.
	projectRun = regexp.MustCompile(`^https://github\.com/` + regexp.QuoteMeta(project.Repository) + `/actions/runs/[0-9]+(/attempts/[0-9]+)?$`)
)

// leftToRepair is what the log of the last check names of a change that stopped
// without passing it.
type leftToRepair struct {
	Named []string
	// More counts the failures that are not named, and Tests the tests that failed.
	More, Tests int
	// Run is the address of the run, if it may be a link.
	Run string
}

// toRepair is what is left to repair of a request, or nil if it did not stop
// without passing its check.
func (r *request) toRepair() *leftToRepair {
	developed := &changev1.Developed{}
	if r.Root.Outcome.GetValue().UnmarshalTo(developed) != nil {
		return nil
	}
	return repairOf(developed)
}

// repairOf is nil for a reader, who is shown no log.
func repairOf(developed *changev1.Developed) *leftToRepair {
	checked := developed.GetChecked()
	if _, stopped := developed.GetEnd().(*changev1.Developed_Stopped_); !stopped ||
		checked.GetResult() != changev1.Checked_RESULT_FAILED || checked.GetLog() == authority.Hidden {
		return nil
	}
	left := &leftToRepair{}
	if projectRun.MatchString(checked.RunUrl) {
		left.Run = checked.RunUrl
	}
	failures := failuresIn(checked.Log)
	tests := map[string]bool{}
	for _, f := range failures {
		if f.test != "" {
			tests[f.test] = true
		}
	}
	left.Tests = len(tests)
	for _, f := range failures[:min(len(failures), namedFailures)] {
		left.Named = append(left.Named, f.String())
	}
	left.More = len(failures) - len(left.Named)
	return left
}

// checkFailure is a failed test, a place in a file, or both.
type checkFailure struct{ test, file, line string }

func (f checkFailure) String() string {
	test, file := cutName(f.test), cutName(f.file)
	switch {
	case file == "":
		return test
	case test == "":
		return file + ", line " + f.line
	}
	return test + " in " + file + ", line " + f.line
}

func cutName(name string) string {
	if runes := []rune(name); len(runes) > nameRunes {
		return string(runes[:nameRunes]) + "…"
	}
	return name
}

// failuresIn reads a log once. It gives each failure once, though two jobs may
// say it, in the order of the log.
func failuresIn(log string) []checkFailure {
	var all []checkFailure
	seen := map[checkFailure]bool{}
	add := func(f checkFailure) {
		if !seen[f] {
			seen[f], all = true, append(all, f)
		}
	}
	// The failed test whose lines follow, by how far its own line is indented.
	current := map[int]string{}
	// The tests that have a place, or a subtest that failed.
	said := map[string]bool{}
	for line := range strings.SplitSeq(log, "\n") {
		if m := failedTest.FindStringSubmatch(line); m != nil {
			if m[1] == "" {
				clear(current)
			}
			current[len(m[1])] = m[2]
			for i, c := range m[2] {
				if c == '/' {
					said[m[2][:i]] = true
				}
			}
			add(checkFailure{test: m[2]})
		} else if m := testPlace.FindStringSubmatch(line); m != nil {
			// A line that is indented further goes on with a message. Without
			// any test, the log was cut before the line that names it.
			indent := len(m[1])
			if test, ok := current[indent-4]; ok || indent == 4 && len(current) == 0 {
				add(checkFailure{test, m[2], m[3]})
				said[test] = true
			}
		} else if line != "" && line[0] != ' ' {
			clear(current)
			if m := sourcePlace.FindStringSubmatch(line); m != nil {
				add(checkFailure{file: m[1], line: m[2]})
			}
		}
	}
	// A test that is said with a place, or by its subtests, is not said alone.
	kept := all[:0]
	for _, f := range all {
		if f.file != "" || !said[f.test] {
			kept = append(kept, f)
		}
	}
	return kept
}

// InWords says how many tests failed, for the list of changes.
func (l *leftToRepair) InWords() string {
	if l == nil || l.Tests == 0 {
		return ""
	}
	return fmt.Sprintf("%d failed %s in the log", l.Tests, plural(l.Tests, "test"))
}
