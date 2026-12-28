package develop_test

import (
	"errors"
	"strings"
	"testing"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/develop"
	"github.com/davecarr1024/denden/internal/work"
)

func TestARequestThatPermitsWhatIsNeverWrittenCostsNothing(t *testing.T) {
	t.Parallel()
	root, base, head := repository(t)
	for name, test := range map[string]struct{ path, reason string }{
		"the test harness":        {"internal/testkit/x.go", "is part of the test harness"},
		"a file of the build":     {"Makefile", "is not under cmd/"},
		"instructions":            {"docs/AGENTS.md", "instructions for an agent"},
		"code without a contract": {"gen/denden/a/v1/a.pb.go", "is generated"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			e := &editor{script: "echo x >docs/x.md", title: "Add", explanation: "Because."}
			w := develop.Writer{Editor: e, LocalRepositories: root}
			// What may be written does not make up for what may not.
			request := asking(base)
			request.MayChange = append(request.MayChange, test.path)

			written, _, writeErr := run(t, w, develop.WriteChange, &changev1.WriteChangeRequest{Request: request})
			fixed, _, fixErr := run(t, w, develop.FixChange, &changev1.FixChangeRequest{
				Patch:   &changev1.Patch{Request: request},
				Checked: &changev1.Checked{Head: &changev1.Head{Repository: &changev1.Repository{Name: "o/r", Commit: head}}},
			})

			for _, err := range []error{writeErr, fixErr} {
				var failure *work.Failure
				if !errors.As(err, &failure) || failure.Reason != taskv1.Reason_REASON_NOT_PERMITTED ||
					!strings.Contains(failure.Explanation, test.path) || !strings.Contains(failure.Explanation, test.reason) {
					t.Errorf("the error is %v, want not permitted, %q, and %q", err, test.path, test.reason)
				}
			}
			for _, task := range []*taskv1.Task{written, fixed} {
				if len(task.Attempts) != 1 || task.Attempts[0].Usage == nil || task.Attempts[0].Usage.Microdollars != 0 {
					t.Errorf("the attempts are %v, want one that cost nothing", task.Attempts)
				}
			}
			if e.question != "" {
				t.Errorf("the model was asked %q", e.question)
			}
		})
	}
}
