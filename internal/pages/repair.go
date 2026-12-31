package pages

import (
	"fmt"
	"regexp"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	"github.com/davecarr1024/denden/internal/authority"
	"github.com/davecarr1024/denden/internal/project"
	"github.com/davecarr1024/denden/internal/publish"
)

// namedFailures is how many failures of a check the page of a request names.
const namedFailures = 5

// projectRun is the address of a run of this project's check.
var projectRun = regexp.MustCompile(`^https://github\.com/` + regexp.QuoteMeta(project.Repository) + `/actions/runs/[0-9]+(/attempts/[0-9]+)?$`)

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
	failures := publish.FailuresIn(checked.Log)
	tests := map[string]bool{}
	for _, f := range failures {
		if f.Test != "" {
			tests[f.Test] = true
		}
	}
	left.Tests = len(tests)
	for _, f := range failures[:min(len(failures), namedFailures)] {
		left.Named = append(left.Named, failureWords(f))
	}
	left.More = len(failures) - len(left.Named)
	return left
}

func failureWords(f publish.CheckFailure) string {
	test, file := cutName(f.Test), cutName(f.File)
	switch {
	case file == "":
		return test
	case test == "":
		return file + ", line " + f.Line
	}
	return test + " in " + file + ", line " + f.Line
}

func cutName(name string) string {
	if runes := []rune(name); len(runes) > nameRunes {
		return string(runes[:nameRunes]) + "…"
	}
	return name
}

// InWords says how many tests failed, for the list of changes.
func (l *leftToRepair) InWords() string {
	if l == nil || l.Tests == 0 {
		return ""
	}
	return fmt.Sprintf("%d failed %s in the log", l.Tests, plural(l.Tests, "test"))
}
