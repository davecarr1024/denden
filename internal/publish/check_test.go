package publish_test

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/davecarr1024/denden/internal/publish"
	"github.com/davecarr1024/denden/internal/testkit/githubtest"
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

func TestACheckThatCanNoLongerPassFailsBeforeItEnds(t *testing.T) {
	lint := githubtest.Job{Name: "cluster-test", Conclusion: "success"}
	longest := githubtest.Job{Name: "home-test"}
	broken := githubtest.Job{Name: "test", Conclusion: "failure", FailedStep: "Run scripts/test.sh", Log: "--- FAIL: TestA\n"}
	network := githubtest.Job{Name: "test", Conclusion: "failure", FailedStep: "Run actions/checkout@v7", Log: "network"}
	skipped := githubtest.Job{Name: "coverage", Conclusion: "skipped"}
	tests := map[string]struct {
		jobs []githubtest.Job
		want string
	}{
		"nothing failed":                 {[]githubtest.Job{lint, longest}, ""},
		"other tests still run":          {[]githubtest.Job{broken, {Name: "cluster-test"}, longest}, ""},
		"only the longest still run":     {[]githubtest.Job{lint, broken, longest, skipped}, "job \"test\" ended with failure:\n--- FAIL: TestA\n\n"},
		"a job that judged nothing":      {[]githubtest.Job{lint, network, longest, skipped}, ""},
		"a job that somebody called off": {[]githubtest.Job{{Name: "test", Conclusion: "cancelled"}, longest, skipped}, ""},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			hub, look := checked(t)
			hub.Progress("presubmit/denden-"+hub.Base, test.jobs...)

			verdict := look()

			if (verdict != nil) != (test.want != "") || verdict != nil && (verdict.Passed || verdict.Log != test.want || verdict.URL == "") {
				t.Fatalf("got %+v, want the log %q", verdict, test.want)
			}
			if runs := hub.Runs(); len(runs) != 1 {
				t.Fatalf("a run was started beside the one that goes on: %v", runs)
			}
		})
	}
}

// Its verdict is known already, and the same run cannot be asked for twice.
func TestAFailedRunEndsBeforeItIsRunOnceMore(t *testing.T) {
	hub, look := checked(t)
	jobs := []githubtest.Job{{Name: "test", Conclusion: "failure", FailedStep: "Run scripts/test.sh", Log: "chance"}, {Name: "coverage", Conclusion: "skipped"}}
	first := "presubmit/denden-" + hub.Base
	hub.Progress(first, jobs...)
	failed := look().URL

	if verdict, err := publish.Check(checking(t), hub.Client(), hub.Base, failed, time.Now()); verdict != nil || err != nil || len(hub.Runs()) != 1 {
		t.Fatalf("got %+v, %v and runs %v while it goes on", verdict, err, hub.Runs())
	}
	hub.Finish(first, "failure", jobs...)
	if verdict, err := publish.Check(checking(t), hub.Client(), hub.Base, failed, time.Now()); verdict != nil || err != nil || len(hub.Runs()) != 2 {
		t.Fatalf("got %+v, %v and runs %v after it ended", verdict, err, hub.Runs())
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
