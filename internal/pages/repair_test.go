package pages_test

import (
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/authority"
	"github.com/davecarr1024/denden/internal/pages"
)

const checkRunAddress = "https://github.com/davecarr1024/denden/actions/runs/42"

func stoppedAt(log, run string) *changev1.Developed {
	return &changev1.Developed{Rounds: 3, End: stopped(changev1.Developed_STOPPED_ROUND_LIMIT),
		Checked: &changev1.Checked{Result: changev1.Checked_RESULT_FAILED, Log: log, RunUrl: run}}
}

// belowTheEnd is what the page of a request says between the sentence on how it
// ended and its steps.
func belowTheEnd(body string) string {
	_, said, _ := strings.Cut(body, `<h2>How it went</h2><p class="result">`)
	_, said, _ = strings.Cut(said, "</p>")
	said, _, _ = strings.Cut(said, `<ol class="timeline">`)
	said, _, _ = strings.Cut(said, `<p class="none">Nothing yet.</p>`)
	said, _, _ = strings.Cut(said, `</section>`)
	return said
}

func repairSaid(t *testing.T, value *changev1.Developed) string {
	t.Helper()
	answer, _ := open(changing{tree: []*taskv1.Task{returned(t, value)}}, "/task?id=job")
	if answer.Code != http.StatusOK {
		t.Fatalf("the page = %d %s", answer.Code, answer.Body)
	}
	return belowTheEnd(answer.Body.String())
}

func namedAre(items ...string) string {
	said := "<p>The log of the failed check names:</p><ul>"
	for _, item := range items {
		said += "<li>" + item + "</li>"
	}
	return said + "</ul>"
}

func TestAStoppedChangeNamesWhatItsCheckFound(t *testing.T) {
	t.Parallel()
	const none = "<p>The log of the failed check names no test and no place in a file.</p>"
	long := "Test" + strings.Repeat("a", 100)
	for name, test := range map[string]struct{ log, want string }{
		"a test with a file and a line": {
			"job \"test\" ended with failure:\n--- FAIL: TestTooFewAttempts (0.00s)\n" +
				"    principles_test.go:163: got 1, want 2\n        more.go:7: of the message\n" +
				"    principles_test.go:163: got 1, want 2\nFAIL\n",
			namedAre("TestTooFewAttempts in principles_test.go, line 163")},
		"subtests": {
			"--- FAIL: TestA (0.00s)\n    --- FAIL: TestA/one (0.00s)\n        a_test.go:5: no\n    --- FAIL: TestA/two (0.00s)\n",
			namedAre("TestA/one in a_test.go, line 5", "TestA/two")},
		"a compiler's error": {
			"# github.com/davecarr1024/denden/internal/pages\ninternal/pages/x.go:12:3: undefined: y\nvet: internal/pages/x_test.go:5:2: undefined: z\n",
			namedAre("internal/pages/x.go, line 12", "internal/pages/x_test.go, line 5")},
		"findings of the linter": {
			"internal/pages/x.go:8:2: ineffectual assignment to err (ineffassign)\n\terr = nil // see y.go:1:1: no\n\t^\n" +
				"internal/pages/y.go:3: File is not properly formatted (gofmt)\n",
			namedAre("internal/pages/x.go, line 8", "internal/pages/y.go, line 3")},
		"two jobs": {
			"job \"lint\" ended with failure:\ninternal/a.go:1:1: bad (revive)\n\njob \"test\" ended with failure:\n" +
				"--- FAIL: TestB (0.00s)\n    b_test.go:2: no\n",
			namedAre("internal/a.go, line 1", "TestB in b_test.go, line 2")},
		"more than five": {
			"--- FAIL: TestC (0.00s)\n    c_test.go:1: a\n    c_test.go:2: b\n    c_test.go:3: c\n    c_test.go:4: d\n" +
				"    c_test.go:5: e\n    c_test.go:6: f\n    c_test.go:7: g\n",
			namedAre("TestC in c_test.go, line 1", "TestC in c_test.go, line 2", "TestC in c_test.go, line 3",
				"TestC in c_test.go, line 4", "TestC in c_test.go, line 5", "and 2 more")},
		"cut in the middle of a line": {
			"job \"test\" ended with failure:\nles_test.go:163: got 1\n    d_test.go:9: no\n--- FAIL: TestTooF",
			namedAre("d_test.go, line 9")},
		"markup in a name": {
			"--- FAIL: TestD/<a_href=x> (0.00s)\n",
			namedAre("TestD/&lt;a_href=x&gt;")},
		"a long name":   {"--- FAIL: " + long + " (0.00s)\n", namedAre(long[:80] + "…")},
		"names nothing": {"##[group]Run make\nmake: *** [Makefile:7: unit] Error 1\n", none},
		"no log":        {"", none},
	} {
		if got := repairSaid(t, stoppedAt(test.log, "")); got != test.want+"\n" && got != test.want {
			t.Errorf("%s: the page says %q, want %q", name, got, test.want)
		}
	}
}

func TestOnlyARunOfThisProjectIsALink(t *testing.T) {
	t.Parallel()
	link := `<a href="` + checkRunAddress + `">The run of the check at GitHub</a>`
	if got := repairSaid(t, stoppedAt("", checkRunAddress)); !strings.Contains(got, link) {
		t.Errorf("the page does not lead to the run: %q", got)
	}
	for _, run := range []string{
		"javascript:alert(1)", "https://github.com/other/repository/actions/runs/1",
		"https://example.com/davecarr1024/denden/actions/runs/1", checkRunAddress + "/../../../x",
	} {
		if got := repairSaid(t, stoppedAt("", run)); strings.Contains(got, "<a ") {
			t.Errorf("the page leads to %q: %q", run, got)
		}
	}
}

func TestOnlyAChangeThatStoppedSaysWhatToRepair(t *testing.T) {
	t.Parallel()
	passed := stoppedAt("--- FAIL: TestE (0.00s)\n", checkRunAddress)
	passed.Checked.Result = changev1.Checked_RESULT_PASSED
	opened := stoppedAt("--- FAIL: TestE (0.00s)\n", checkRunAddress)
	opened.End = pulled(7, "")
	for name, value := range map[string]*changev1.Developed{"passed": passed, "a pull request": opened} {
		if got := repairSaid(t, value); strings.Contains(got, "failed check") {
			t.Errorf("%s: the page says %q", name, got)
		}
	}
}

func TestTheListOfChangesSaysHowManyTestsFailed(t *testing.T) {
	t.Parallel()
	for _, test := range []struct{ log, want string }{
		{"--- FAIL: TestF (0.00s)\n    f_test.go:1: a\n    f_test.go:2: b\n", "<br>1 failed test in the log</td>"},
		{"--- FAIL: TestF (0.00s)\n--- FAIL: TestG (0.00s)\n", "<br>2 failed tests in the log</td>"},
		{"internal/a.go:1:1: bad (revive)", "still failed the check</td>"},
	} {
		tasks := []*taskv1.Task{developed(t, "limit", "Stop", stoppedAt(test.log, checkRunAddress))}
		answer, _ := open(changing{tree: tasks}, "/changes")
		body := answer.Body.String()
		if !strings.Contains(body, test.want) || strings.Contains(body, "TestF") || strings.Contains(body, checkRunAddress) {
			t.Errorf("of %q the list does not say only %q:\n%s", test.log, test.want, body)
		}
	}
}

func TestAReaderIsNotToldWhatTheLogNames(t *testing.T) {
	t.Parallel()
	read := func(login, path string) string {
		// Made anew each time, because what is kept from a reader is taken out in place.
		task := developed(t, "job", "Stop", stoppedAt("--- FAIL: TestSecret (0.00s)\n", checkRunAddress))
		// It ended just now, so the map still shows it.
		task.Attempts = []*taskv1.Attempt{{State: taskv1.AttemptState_ATTEMPT_STATE_SUCCEEDED, EndedAt: timestamppb.New(noon.Add(-time.Second))}}
		tasks := changing{tree: []*taskv1.Task{task}}
		api := around(tasks)
		api.Tasks = authority.ReadTasks{TaskServiceClient: tasks}
		handler := authority.Entrance(authority.Only([]string{"ann"}))(pages.Handler(api, "denden", "", nil))
		request, answer := httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, http.NoBody), httptest.NewRecorder()
		request.Header.Set("Tailscale-User-Login", login)
		handler.ServeHTTP(answer, request)
		if answer.Code != http.StatusOK {
			t.Fatalf("%s = %d %s", path, answer.Code, answer.Body)
		}
		return answer.Body.String()
	}
	if got := read("ann", "/task?id=job"); !strings.Contains(got, "<li>TestSecret</li>") {
		t.Errorf("who may act is not told the test:\n%s", got)
	}
	if got := read("ann", "/changes"); !strings.Contains(got, "1 failed test in the log") {
		t.Errorf("who may act is not told how many failed:\n%s", got)
	}
	// The story that the inspector of the map shows of the request.
	inspected := func(login string) string {
		_, story, _ := strings.Cut(read(login, "/world?id=job"), `<div class="story">`)
		story, _, _ = strings.Cut(story, "<h3>")
		if !strings.Contains(story, `<p class="result">`) {
			t.Fatalf("the inspector does not tell %s how it went: %q", login, story)
		}
		return story
	}
	got := inspected("ann")
	for _, want := range []string{namedAre("TestSecret"), `<a href="` + checkRunAddress + `">The run of the check at GitHub</a>`} {
		if !strings.Contains(got, want) {
			t.Errorf("the inspector does not say %q:\n%s", want, got)
		}
	}
	for path, got := range map[string]string{
		"/task?id=job": read("eve", "/task?id=job"), "/changes": read("eve", "/changes"), "the inspector": inspected("eve"),
	} {
		for _, kept := range []string{"TestSecret", "failed check", "in the log", checkRunAddress} {
			if strings.Contains(got, kept) {
				t.Errorf("%s tells a reader %q:\n%s", path, kept, got)
			}
		}
	}
}

func TestTheTwoFormsOfHowItWentDifferOnlyInWhatIsLeftToRepair(t *testing.T) {
	t.Parallel()
	went := func(file string) string {
		source, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		_, defined, _ := strings.Cut(string(source), `{{define "went"}}`)
		defined, _, _ = strings.Cut(defined, `{{define `)
		return strings.TrimSpace(defined)
	}
	here := strings.Replace(went("went.html"), `{{with .Repair}}{{template "repair" .}}{{end}}`, "", 1)
	if there := went("pages.html"); here != there {
		t.Errorf("went.html has %q, and pages.html %q", here, there)
	}
}
