package publish_test

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/anypb"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/github"
	"github.com/davecarr1024/denden/internal/publish"
	"github.com/davecarr1024/denden/internal/testkit/githubtest"
	"github.com/davecarr1024/denden/internal/testkit/worktest"
)

// checking is the context of an attempt that looks at a check.
func checking(t *testing.T) context.Context {
	return githubtest.As(t.Context(), publish.CheckChange.Name, publish.CheckChange.Version)
}

// checked publishes the base commit to its check branch, as a head, and returns
// a way to look at its check.
func checked(t *testing.T) (*githubtest.GitHub, func() *publish.Verdict) {
	t.Helper()
	hub := githubtest.New(t, map[string]string{"a.txt": "a"})
	client := hub.Client()
	if err := client.CreateBranch(checking(t), "presubmit/denden-"+hub.Base, hub.Base); err != nil {
		t.Fatal(err)
	}
	return hub, func() *publish.Verdict {
		t.Helper()
		verdict, err := publish.Check(checking(t), client, hub.Base, "", time.Now())
		if err != nil {
			t.Fatal(err)
		}
		return verdict
	}
}

func TestCheckWaitsForAVerdict(t *testing.T) {
	hub, look := checked(t)
	if verdict := look(); verdict != nil {
		t.Fatalf("got %+v before the run ended", verdict)
	}
	hub.Finish("presubmit/denden-"+hub.Base, "success")
	if verdict := look(); verdict == nil || !verdict.Passed || verdict.Log != "" || verdict.URL == "" {
		t.Fatalf("got %+v", verdict)
	}
}

func TestAFailedCheckSaysWhy(t *testing.T) {
	hub, look := checked(t)
	hub.Finish("presubmit/denden-"+hub.Base, "failure",
		githubtest.Job{Name: "lint", Conclusion: "success"},
		githubtest.Job{Name: "test", Conclusion: "failure", FailedStep: "Run scripts/test.sh", Log: "" +
			"2026-12-28T02:00:00.1234567Z \x1b[31m--- FAIL: TestA\x1b[0m\x07\r\n" +
			"2026-12-28T02:00:01Z token ghp_abcdefghijklmnopqrstuvwx and https://me:secret@host/x\n" +
			"2026-12-28T02:00:02Z -----BEGIN RSA PRIVATE KEY-----\nMIIE\n-----END RSA PRIVATE KEY-----\n"},
		githubtest.Job{Name: "coverage", Conclusion: "skipped"},
		githubtest.Job{Name: "presubmit", Conclusion: "failure", FailedStep: "Run jq", Log: "only repeats"},
	)
	verdict := look()
	if verdict == nil || verdict.Passed {
		t.Fatalf("got %+v", verdict)
	}
	want := "job \"test\" ended with failure:\n--- FAIL: TestA\ntoken [removed] and https://[removed]host/x\n[removed]\n\n"
	if verdict.Log != want {
		t.Fatalf("got %q, want %q", verdict.Log, want)
	}
	if runs := hub.Runs(); len(runs) != 1 {
		t.Fatalf("a failed test was run again: %v", runs)
	}
}

func TestALongLogKeepsItsEnd(t *testing.T) {
	hub, look := checked(t)
	long := strings.Repeat("a line of the log\n", 10000) + "the end\n"
	var jobs []githubtest.Job
	for _, name := range []string{"one", "two", "three", "four", "five"} {
		jobs = append(jobs, githubtest.Job{Name: name, Conclusion: "failure", FailedStep: "Run x", Log: long})
	}
	hub.Finish("presubmit/denden-"+hub.Base, "failure", jobs...)
	log := look().Log
	if len(log) > 16<<10 || strings.Count(log, "the end\n") != 4 || strings.Contains(log, "five") {
		t.Fatalf("got %d bytes: %.200q", len(log), log)
	}
}

func TestARunThatJudgedNothingIsRepeatedABoundedNumberOfTimes(t *testing.T) {
	hub, look := checked(t)
	first := "presubmit/denden-" + hub.Base
	setup := githubtest.Job{Name: "test", Conclusion: "failure", FailedStep: "Run actions/checkout@v7", Log: "network"}
	for i, branch := range []string{first, first + "-2", first + "-3"} {
		if runs := hub.Runs(); len(runs) != i+1 || runs[i] != branch {
			t.Fatalf("got runs %v", runs)
		}
		if verdict := look(); verdict != nil {
			t.Fatalf("got %+v while %s runs", verdict, branch)
		}
		hub.Finish(branch, []string{"failure", "cancelled", "failure"}[i], setup)
		verdict := look()
		if (verdict != nil) != (i == 2) {
			t.Fatalf("after %s: got %+v", branch, verdict)
		}
		if verdict != nil && (verdict.Passed || !strings.Contains(verdict.Log, "network")) {
			t.Fatalf("got %+v", verdict)
		}
	}
	if runs := hub.Runs(); len(runs) != 3 {
		t.Fatalf("got runs %v", runs)
	}
}

func TestARunWithoutJobsSaysHowItEnded(t *testing.T) {
	hub, look := checked(t)
	first := "presubmit/denden-" + hub.Base
	for _, branch := range []string{first, first + "-2", first + "-3"} {
		hub.Finish(branch, "startup_failure")
		if verdict := look(); verdict != nil && !strings.Contains(verdict.Log, "startup_failure") {
			t.Fatalf("got %+v", verdict)
		}
	}
}

// quickRuns adds a run of the quick check to what the stand-in for GitHub shows,
// which starts runs of the check only.
type quickRuns struct {
	mu   sync.Mutex
	runs []github.Run
	jobs []github.Job
	// refuse, if set, has the next request whose path holds it refused.
	refuse string
	// untimed has GitHub not say when a branch was made.
	untimed bool
}

func (q *quickRuns) set(status, conclusion string, jobs ...github.Job) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.runs = []github.Run{{
		ID: 1000, Path: ".github/workflows/quick.yml", Status: status, Conclusion: conclusion, URL: "https://github.test/runs/1000",
	}}
	q.jobs = jobs
}

// client returns a client of the stand-in that sees these runs too.
func (q *quickRuns) client(hub *githubtest.GitHub) github.Client {
	client := hub.Client()
	under := client.HTTP.Transport
	client.HTTP = &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		q.mu.Lock()
		defer q.mu.Unlock()
		status := http.StatusOK
		answer := func(text []byte) *http.Response {
			return &http.Response{StatusCode: status, Header: http.Header{}, Body: io.NopCloser(bytes.NewReader(text)), Request: r}
		}
		switch {
		case q.refuse != "" && strings.Contains(r.URL.Path, q.refuse):
			q.refuse, status = "", http.StatusUnprocessableEntity
			return answer([]byte(`{"message": "no"}`)), nil
		case q.untimed && strings.HasSuffix(r.URL.Path, "/activity"):
			return answer([]byte(`[]`)), nil
		case strings.HasSuffix(r.URL.Path, "/actions/jobs/2000/logs"):
			return answer([]byte("--- FAIL: TestA\n")), nil
		case strings.HasSuffix(r.URL.Path, "/actions/runs/1000/jobs"):
			text, err := json.Marshal(map[string]any{"jobs": q.jobs})
			return answer(text), err
		case !strings.HasSuffix(r.URL.Path, "/actions/runs"):
			return under.RoundTrip(r)
		}
		response, err := under.RoundTrip(r)
		if err != nil {
			return nil, err
		}
		defer func() { _ = response.Body.Close() }()
		var listed struct {
			Total int          `json:"total_count"`
			Runs  []github.Run `json:"workflow_runs"`
		}
		if err := json.NewDecoder(response.Body).Decode(&listed); err != nil {
			return nil, err
		}
		listed.Total += len(q.runs)
		for _, run := range q.runs {
			// A run is of the head's own quick branch, unless a test says otherwise.
			run.Branch = cmp.Or(run.Branch, "quick/denden-"+r.URL.Query().Get("head_sha"))
			listed.Runs = append(listed.Runs, run)
		}
		text, err := json.Marshal(listed)
		return answer(text), err
	})}
	return client
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// brokenJob is a job of the quick check that judged the change.
func brokenJob() github.Job {
	return github.Job{ID: 2000, Name: "part (test)", Conclusion: "failure", Steps: []github.Step{{Name: "Run scripts/quick.sh", Conclusion: "failure"}}}
}

func TestTheQuickCheckSaysWhatItFoundOrThatItWillNot(t *testing.T) {
	fetching := github.Job{ID: 2000, Name: "plan", Conclusion: "failure", Steps: []github.Step{{Name: "Run actions/checkout@v7", Conclusion: "failure"}}}
	late := github.Job{ID: 2000, Name: "part (test)", Conclusion: "cancelled"}
	for name, test := range map[string]struct {
		status, conclusion string
		job                github.Job
		waits, passed      bool
		log, none          string
	}{
		"running":          {status: "in_progress", waits: true},
		"passed":           {status: "completed", conclusion: "success", passed: true},
		"failed":           {status: "completed", conclusion: "failure", job: brokenJob(), log: "--- FAIL: TestA"},
		"nothing to fetch": {status: "completed", conclusion: "failure", job: fetching, none: "without judging"},
		"out of time":      {status: "completed", conclusion: "failure", job: late, none: "without judging"},
		"cancelled":        {status: "completed", conclusion: "cancelled", none: "without judging"},
	} {
		t.Run(name, func(t *testing.T) {
			hub := githubtest.New(t, nil)
			runs := &quickRuns{}
			runs.set(test.status, test.conclusion, test.job)
			got, err := publish.CheckQuick(checking(t), runs.client(hub), hub.Base, time.Now())
			if err != nil || (got == nil) != test.waits {
				t.Fatalf("got %+v, %v", got, err)
			}
			if got != nil && (got.Passed != test.passed || !strings.Contains(got.Log, test.log) || (got.Log == "") != (test.log == "") ||
				!strings.Contains(got.NoVerdict, test.none) || (got.NoVerdict == "") != (test.none == "")) {
				t.Errorf("got %+v", got)
			}
		})
	}
}

func TestAFailedQuickRunWithoutJobsHasNoKnownCause(t *testing.T) {
	hub := githubtest.New(t, nil)
	runs := &quickRuns{}
	runs.set("completed", "failure")
	got, err := publish.CheckQuick(checking(t), runs.client(hub), hub.Base, time.Now())
	if err != nil || got == nil || got.Passed || !strings.Contains(got.NoVerdict, "no job") {
		t.Fatalf("got %+v, %v", got, err)
	}
}

func TestAQuickCheckThatNeverStartsGivesNoVerdict(t *testing.T) {
	hub := githubtest.New(t, nil)
	client := hub.Client()
	look := func(after time.Duration) *publish.Quick {
		t.Helper()
		got, err := publish.CheckQuick(checking(t), client, hub.Base, time.Now().Add(after))
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	if got := look(time.Hour); got != nil {
		t.Fatalf("got %+v without a branch", got)
	}
	if err := client.CreateBranch(checking(t), "quick/denden-"+hub.Base, hub.Base); err != nil {
		t.Fatal(err)
	}
	if got := look(0); got != nil {
		t.Fatalf("got %+v of a new branch", got)
	}
	if got := look(time.Hour); got == nil || got.Passed || !strings.Contains(got.NoVerdict, "showed no run") {
		t.Fatalf("got %+v", got)
	}
	client.HTTP = &http.Client{Transport: failing{http.MethodGet, "/activity", http.DefaultTransport}}
	if got, err := publish.CheckQuick(checking(t), client, hub.Base, time.Now()); err == nil {
		t.Fatalf("got %+v", got)
	}
}

func TestAQuickRunOfAnotherBranchSaysNothingAboutTheHead(t *testing.T) {
	hub := githubtest.New(t, nil)
	runs := &quickRuns{}
	runs.set("completed", "cancelled")
	runs.runs[0].Branch = "quick/other"
	if got, err := publish.CheckQuick(checking(t), runs.client(hub), hub.Base, time.Now()); err != nil || got != nil {
		t.Fatalf("got %+v, %v", got, err)
	}
}

// quickPublisher replaces the publisher with one that sees these runs, and whose
// clock is late by what the test stores.
func quickPublisher(o office, runs *quickRuns) (late *atomic.Int64) {
	o.first.Stop()
	o.first.Wait()
	late = &atomic.Int64{}
	o.Worker("quick", publish.Publisher{
		Hub: runs.client(o.hub), Tasks: o.Tasks, Wait: 100 * time.Millisecond, LocalRepositories: o.hub.Repositories,
		Now: func() time.Time { return time.Now().Add(time.Duration(late.Load())) }, Held: unheld,
	}.Implementations()...).Start()
	return late
}

func TestAQuickCheckIsNotWaitedForForever(t *testing.T) {
	t.Parallel()
	for name, stalled := range map[string]bool{"its run stalls": true, "its branch has no time": false} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			o := publishing(t)
			runs := &quickRuns{untimed: !stalled}
			if stalled {
				runs.set("in_progress", "")
			}
			late := quickPublisher(o, runs)
			head, err := o.publish("publish", o.patch("echo b >> docs/a.md"))
			if err != nil {
				t.Fatal(err)
			}
			asking := worktest.Ask(o.Office, "quick", publish.CheckQuickly, &changev1.CheckQuicklyRequest{Head: head})
			o.Until(asking.ID, "postponed", func(task *taskv1.Task) bool { return len(task.Attempts) > 1 })
			late.Store(int64(time.Hour))
			got, err := worktest.Await(o.Office, asking)
			if err != nil || got.Result != changev1.QuickChecked_RESULT_NO_VERDICT || !strings.Contains(got.NoVerdict, "within 30 minutes") {
				t.Fatalf("got %v, %v", got, err)
			}
		})
	}
}

func TestNoQuickBranchIsMadeUntilMainIsGuarded(t *testing.T) {
	t.Parallel()
	o := publishing(t)
	runs := &quickRuns{}
	runs.set("completed", "success")
	quickPublisher(o, runs)
	head, err := o.publish("publish", o.patch("echo b >> docs/a.md"))
	if err != nil {
		t.Fatal(err)
	}
	o.hub.Unguard(true)
	asking := worktest.Ask(o.Office, "quick", publish.CheckQuickly, &changev1.CheckQuicklyRequest{Head: head})
	o.Until(asking.ID, "postponed", func(task *taskv1.Task) bool { return len(task.Attempts) > 1 })
	if _, found := o.hub.Branches()["quick/denden-"+head.Repository.Commit]; found {
		t.Fatalf("got branches %v", o.hub.Branches())
	}
	o.hub.Unguard(false)
	if got, err := worktest.Await(o.Office, asking); err != nil || got.Result != changev1.QuickChecked_RESULT_PASSED {
		t.Fatalf("got %v, %v", got, err)
	}
}

func TestTheWaitForTheGuardOfAQuickCheckEnds(t *testing.T) {
	t.Parallel()
	o := publishing(t)
	late := quickPublisher(o, &quickRuns{})
	head, err := o.publish("publish", o.patch("echo b >> docs/a.md"))
	if err != nil {
		t.Fatal(err)
	}
	o.hub.Unguard(true)
	asking := worktest.Ask(o.Office, "quick", publish.CheckQuickly, &changev1.CheckQuicklyRequest{Head: head})
	o.Until(asking.ID, "postponed", func(task *taskv1.Task) bool { return len(task.Attempts) > 1 })
	late.Store(int64(time.Hour))
	got, err := worktest.Await(o.Office, asking)
	if err != nil || got.Result != changev1.QuickChecked_RESULT_NO_VERDICT || !strings.Contains(got.NoVerdict, "ruleset") {
		t.Fatalf("got %v, %v", got, err)
	}
	if _, found := o.hub.Branches()["quick/denden-"+head.Repository.Commit]; found {
		t.Errorf("got branches %v", o.hub.Branches())
	}
}

func TestNoQuickBranchIsMadeAfterTheWait(t *testing.T) {
	t.Parallel()
	o := publishing(t)
	runs := &quickRuns{}
	late := quickPublisher(o, runs)
	head, err := o.publish("publish", o.patch("echo b >> docs/a.md"))
	if err != nil {
		t.Fatal(err)
	}
	late.Store(int64(time.Hour))
	// A look at the rules that GitHub refuses is tried again.
	runs.mu.Lock()
	runs.refuse = "/rules/"
	runs.mu.Unlock()
	got, err := worktest.Await(o.Office, worktest.Ask(o.Office, "quick", publish.CheckQuickly, &changev1.CheckQuicklyRequest{Head: head}))
	if err != nil || got.Result != changev1.QuickChecked_RESULT_NO_VERDICT || !strings.Contains(got.NoVerdict, "asked for no quick check") {
		t.Fatalf("got %v, %v", got, err)
	}
	if _, found := o.hub.Branches()["quick/denden-"+head.Repository.Commit]; found {
		t.Errorf("got branches %v", o.hub.Branches())
	}
}

func TestAQuickCheckNeedsToKnowWhenItsTaskBegan(t *testing.T) {
	t.Parallel()
	o := publishing(t)
	runs := &quickRuns{}
	runs.set("completed", "success")
	quickPublisher(o, runs)
	head, err := o.publish("publish", o.patch("echo b >> docs/a.md"))
	if err != nil {
		t.Fatal(err)
	}
	o.Tasks.Next("Get", worktest.Refused(connect.CodeInvalidArgument))
	asking := worktest.Ask(o.Office, "quick", publish.CheckQuickly, &changev1.CheckQuicklyRequest{Head: head})
	// Awaiting would read the task too, so wait for its end first.
	if task := o.Ended(asking.ID); len(task.Attempts) != 2 {
		t.Errorf("got attempts %v", task.Attempts)
	}
	if got, err := worktest.Await(o.Office, asking); err != nil || got.Result != changev1.QuickChecked_RESULT_PASSED {
		t.Fatalf("got %v, %v", got, err)
	}
}

func TestAQuickBranchAtAnotherCommitIsLeftThere(t *testing.T) {
	t.Parallel()
	o := publishing(t)
	head, err := o.publish("publish", o.patch("echo b >> docs/a.md"))
	if err != nil {
		t.Fatal(err)
	}
	branch := "quick/denden-" + head.Repository.Commit
	if err := o.hub.Client().CreateBranch(checking(t), branch, o.hub.Base); err != nil {
		t.Fatal(err)
	}
	got, err := worktest.Await(o.Office, worktest.Ask(o.Office, "quick", publish.CheckQuickly, &changev1.CheckQuicklyRequest{Head: head}))
	if err != nil || got.Result != changev1.QuickChecked_RESULT_NO_VERDICT || !strings.Contains(got.NoVerdict, "another commit") {
		t.Fatalf("got %v, %v", got, err)
	}
	if at := o.hub.Branches()[branch]; at != o.hub.Base {
		t.Errorf("the branch moved to %s", at)
	}
}

func TestAFailingGitHubFailsTheQuickLook(t *testing.T) {
	for _, path := range []string{"/actions/runs", "/jobs", "/logs"} {
		t.Run(path, func(t *testing.T) {
			hub := githubtest.New(t, nil)
			runs := &quickRuns{}
			runs.set("completed", "failure", brokenJob())
			client := runs.client(hub)
			client.HTTP = &http.Client{Transport: failing{http.MethodGet, path, client.HTTP.Transport}}
			if got, err := publish.CheckQuick(checking(t), client, hub.Base, time.Now()); err == nil {
				t.Fatalf("got %+v", got)
			}
		})
	}
}

func TestAQuickPassIsNoProofForOpeningOrLanding(t *testing.T) {
	t.Parallel()
	o := publishing(t)
	o.first.Stop()
	o.first.Wait()
	runs := &quickRuns{}
	client := runs.client(o.hub)
	o.Worker("quick", publish.Publisher{
		Hub: client, Tasks: o.Tasks, Wait: 100 * time.Millisecond, LocalRepositories: o.hub.Repositories, Now: time.Now,
		Stopped: func(context.Context) (bool, error) { return false, nil }, Held: unheld,
	}.Implementations()...).Start()
	patch := o.patch("echo b >> docs/a.md")
	head, err := o.publish("publish", patch)
	if err != nil {
		t.Fatal(err)
	}
	asking := worktest.Ask(o.Office, "quick", publish.CheckQuickly, &changev1.CheckQuicklyRequest{Head: head})
	o.Until(asking.ID, "postponed", func(task *taskv1.Task) bool { return len(task.Attempts) > 1 })
	if _, found := o.hub.Branches()["quick/denden-"+head.Repository.Commit]; !found {
		t.Fatalf("no quick check was started: %v", o.hub.Branches())
	}
	runs.set("completed", "success")
	quick, err := worktest.Await(o.Office, asking)
	if err != nil || quick.Result != changev1.QuickChecked_RESULT_PASSED || !proto.Equal(quick.Head, head) {
		t.Fatalf("got %v, %v", quick, err)
	}
	// Landing asks GitHub the same way as opening does.
	if verdict, err := publish.Check(checking(t), client, head.Repository.Commit, "", time.Now()); err != nil || verdict != nil {
		t.Fatalf("the quick check counted as the check: %+v, %v", verdict, err)
	}
	claimed := &changev1.Checked{Head: head, Result: changev1.Checked_RESULT_PASSED, RunUrl: quick.RunUrl}
	_, err = worktest.Await(o.Office, worktest.Ask(o.Office, "open", publish.OpenChange, &changev1.OpenChangeRequest{Patch: patch, Checked: claimed}))
	if err == nil || !strings.Contains(err.Error(), "has not passed") {
		t.Fatalf("a quick pass opened a pull request: %v", err)
	}
}

func TestTheQuickCheckTaskSaysEachResult(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		conclusion string
		want       changev1.QuickChecked_Result
	}{
		"it fails":   {"failure", changev1.QuickChecked_RESULT_FAILED},
		"no verdict": {"cancelled", changev1.QuickChecked_RESULT_NO_VERDICT},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			o := publishing(t)
			o.first.Stop()
			o.first.Wait()
			// A look that GitHub refuses is tried again.
			runs := &quickRuns{refuse: "quick/"}
			runs.set("completed", test.conclusion, brokenJob())
			o.Worker("quick", publish.Publisher{
				Hub: runs.client(o.hub), Tasks: o.Tasks, Wait: 100 * time.Millisecond, LocalRepositories: o.hub.Repositories,
				Now: time.Now, Held: unheld,
			}.Implementations()...).Start()
			head, err := o.publish("publish", o.patch("echo b >> docs/a.md"))
			if err != nil {
				t.Fatal(err)
			}
			got, err := worktest.Await(o.Office, worktest.Ask(o.Office, "quick", publish.CheckQuickly, &changev1.CheckQuicklyRequest{Head: head}))
			if err != nil || got.Result != test.want {
				t.Fatalf("got %v, %v", got, err)
			}
			unpublished := proto.CloneOf(head)
			unpublished.Repository.Commit = o.hub.Base
			_, err = worktest.Await(o.Office, worktest.Ask(o.Office, "other", publish.CheckQuickly, &changev1.CheckQuicklyRequest{Head: unpublished}))
			if err == nil || !strings.Contains(err.Error(), "not published") {
				t.Errorf("got %v", err)
			}
		})
	}
}

func TestAQuickVerdictIsAboutItsHeadAndSaysWhatItMust(t *testing.T) {
	head := &changev1.Head{Repository: &changev1.Repository{Name: "o/r", Commit: strings.Repeat("a", 40)}}
	packed := func(value proto.Message) *anypb.Any {
		t.Helper()
		out, err := anypb.New(value)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	in := packed(&changev1.CheckQuicklyRequest{Head: head})
	const (
		passed = changev1.QuickChecked_RESULT_PASSED
		failed = changev1.QuickChecked_RESULT_FAILED
		none   = changev1.QuickChecked_RESULT_NO_VERDICT
	)
	for i, test := range []struct {
		out  *changev1.QuickChecked
		fine bool
	}{
		{&changev1.QuickChecked{Head: head, Result: passed}, true},
		{&changev1.QuickChecked{Head: head, Result: failed, Log: "x"}, true},
		{&changev1.QuickChecked{Head: head, Result: none, NoVerdict: "x"}, true},
		{&changev1.QuickChecked{Head: &changev1.Head{Branch: "b"}, Result: passed}, false},
		{&changev1.QuickChecked{Head: head}, false},
		{&changev1.QuickChecked{Head: head, Result: 4}, false},
		{&changev1.QuickChecked{Head: head, Result: failed}, false},
		{&changev1.QuickChecked{Head: head, Result: none}, false},
	} {
		if _, err := publish.CheckQuickly.CheckOutput(in, packed(test.out)); (err == nil) != test.fine {
			t.Errorf("case %d: got %v", i, err)
		}
	}
	// A verdict about no commit is none, also if the request names none.
	for _, unnamed := range []*changev1.Head{nil, {Repository: &changev1.Repository{Name: "o/r", Commit: "a"}}} {
		in := packed(&changev1.CheckQuicklyRequest{Head: unnamed})
		if _, err := publish.CheckQuickly.CheckOutput(in, packed(&changev1.QuickChecked{Head: unnamed, Result: passed})); err == nil {
			t.Errorf("a pass of %v was accepted", unnamed)
		}
	}
}

// failing fails the requests whose method and path hold a text.
type failing struct {
	method, path string
	under        http.RoundTripper
}

func (f failing) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.Method == f.method && strings.Contains(r.URL.Path, f.path) {
		return nil, errors.New("the network failed")
	}
	return f.under.RoundTrip(r)
}

func TestAFailingGitHubFailsTheLook(t *testing.T) {
	for name, path := range map[string]string{
		"runs": "/actions/runs", "branches": "presubmit/", "jobs": "/jobs", "logs": "/logs",
	} {
		t.Run(name, func(t *testing.T) {
			hub, _ := checked(t)
			hub.Finish("presubmit/denden-"+hub.Base, "failure",
				githubtest.Job{Name: "test", Conclusion: "failure", FailedStep: "Run x"})
			client := hub.Client()
			client.HTTP = &http.Client{Transport: failing{http.MethodGet, path, http.DefaultTransport}}
			if verdict, err := publish.Check(checking(t), client, hub.Base, "", time.Now()); err == nil {
				t.Fatalf("got %+v", verdict)
			}
		})
	}
}

func TestARunThatNeverStartsDoesNotKeepTheCheckWaiting(t *testing.T) {
	t.Parallel()
	hub := githubtest.New(t, nil)
	hub.Silence()
	client := hub.Client()
	first := "presubmit/denden-" + hub.Base
	if err := client.CreateBranch(checking(t), first, hub.Base); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	look := func() error {
		verdict, err := publish.Check(checking(t), client, hub.Base, "", now)
		if verdict != nil {
			t.Fatalf("got %+v", verdict)
		}
		return err
	}
	if err := look(); err != nil || len(hub.Branches()) != 2 {
		t.Fatalf("a new branch was given no time: %v, %v", hub.Branches(), err)
	}
	now = now.Add(11 * time.Minute)
	for _, branches := range []int{3, 4} {
		if err := look(); err != nil || len(hub.Branches()) != branches {
			t.Fatalf("got %v, %v", hub.Branches(), err)
		}
	}
	if err := look(); !errors.Is(err, publish.ErrNoRun) {
		t.Fatalf("got %v", err)
	}
	client.HTTP = &http.Client{Transport: failing{http.MethodGet, "/activity", http.DefaultTransport}}
	if _, err := publish.Check(checking(t), client, hub.Base, "", now); err == nil {
		t.Fatal("GitHub failed, and the look did not")
	}
}

func TestAFailedRunIsRunOnceMore(t *testing.T) {
	first := githubtest.Job{Name: "test", Conclusion: "failure", FailedStep: "Run x", Log: "by chance"}
	for name, conclusion := range map[string]string{"it passes": "success", "it fails again": "failure"} {
		t.Run(name, func(t *testing.T) {
			hub, look := checked(t)
			branch := "presubmit/denden-" + hub.Base
			hub.Finish(branch, "failure", first)
			failed := look().URL
			client := hub.Client()
			again := func() *publish.Verdict {
				t.Helper()
				verdict, err := publish.Check(checking(t), client, hub.Base, failed, time.Now())
				if err != nil {
					t.Fatal(err)
				}
				return verdict
			}
			for range 2 {
				if verdict := again(); verdict != nil {
					t.Fatalf("got %+v before the new run ended", verdict)
				}
			}
			if runs := hub.Runs(); len(runs) != 2 || runs[1] != branch+"-2" {
				t.Fatalf("got runs %v", runs)
			}
			hub.Finish(branch+"-2", conclusion, first)
			verdict := again()
			if verdict == nil || verdict.URL == failed || verdict.Passed != (conclusion == "success") {
				t.Fatalf("got %+v", verdict)
			}
			want := ""
			if verdict.Passed {
				want = failed
			}
			if verdict.FailedBefore != want || len(hub.Runs()) != 2 {
				t.Fatalf("got %+v and runs %v", verdict, hub.Runs())
			}
		})
	}
}

func TestAHeadWithNoRunLeftKeepsItsVerdict(t *testing.T) {
	hub, look := checked(t)
	branch := "presubmit/denden-" + hub.Base
	for _, ref := range []string{branch, branch + "-2"} {
		hub.Finish(ref, "cancelled")
		look()
	}
	hub.Finish(branch+"-3", "failure", githubtest.Job{Name: "test", Conclusion: "failure", FailedStep: "Run x"})
	failed := look().URL
	verdict, err := publish.Check(checking(t), hub.Client(), hub.Base, failed, time.Now())
	if err != nil || verdict == nil || verdict.Passed || verdict.URL != failed || len(hub.Runs()) != 3 {
		t.Fatalf("got %+v, %v, and runs %v", verdict, err, hub.Runs())
	}
}

// A run that could not judge the change does not count as a failure of it.
func TestAPassNamesOnlyARunThatJudged(t *testing.T) {
	hub, look := checked(t)
	branch := "presubmit/denden-" + hub.Base
	hub.Finish(branch, "failure", githubtest.Job{Name: "test", Conclusion: "failure", FailedStep: "Run actions/checkout@v7"})
	look()
	hub.Finish(branch+"-2", "success")
	if verdict := look(); verdict == nil || !verdict.Passed || verdict.FailedBefore != "" {
		t.Fatalf("got %+v", verdict)
	}
}

func TestAPassIsNotGivenWithoutKnowingWhatFailed(t *testing.T) {
	hub, look := checked(t)
	branch := "presubmit/denden-" + hub.Base
	hub.Finish(branch, "failure", githubtest.Job{Name: "test", Conclusion: "failure", FailedStep: "Run x"})
	failed := look().URL
	client := hub.Client()
	if _, err := publish.Check(checking(t), client, hub.Base, failed, time.Now()); err != nil {
		t.Fatal(err)
	}
	hub.Finish(branch+"-2", "success")
	client.HTTP = &http.Client{Transport: failing{http.MethodGet, "/jobs", http.DefaultTransport}}
	if verdict, err := publish.Check(checking(t), client, hub.Base, failed, time.Now()); err == nil {
		t.Fatalf("got %+v", verdict)
	}
}
