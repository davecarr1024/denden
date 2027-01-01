package publish_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os/exec"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"google.golang.org/protobuf/proto"

	"github.com/davecarr1024/denden/internal/config"
	"github.com/davecarr1024/denden/internal/decision"
	"github.com/davecarr1024/denden/internal/publish"
	"github.com/davecarr1024/denden/internal/testkit/githubtest"
	"github.com/davecarr1024/denden/internal/testkit/worktest"
	"github.com/davecarr1024/denden/internal/workspace"
)

type office struct {
	*worktest.Office
	t   *testing.T
	hub *githubtest.GitHub
	// first is the publisher that the office starts with.
	first *worktest.Worker
	// request is what the work that round begins was asked for.
	request *changev1.ChangeRequest
	// wrote is what the writer makes in that work.
	wrote *changev1.Patch
	// skip is how far ahead the publisher's clock is.
	skip *atomic.Int64
	// stopped, if set, answers whether the owner has stopped Denden.
	stopped *atomic.Pointer[func() (bool, error)]
}

func (o office) later() time.Duration { return time.Duration(o.skip.Load()) }

func publishing(t *testing.T) office {
	t.Helper()
	return publishingTo(t, map[string]string{"docs/a.md": "a\n"})
}

// publishingTo starts with a repository that has the given files.
func publishingTo(t *testing.T, files map[string]string) office {
	t.Helper()
	hub := githubtest.New(t, files)
	o := office{Office: worktest.Real(t, time.Minute, map[string]string{config.HumanContracts: decision.Approve.Name}), t: t, hub: hub, skip: &atomic.Int64{}, stopped: &atomic.Pointer[func() (bool, error)]{}}
	o.first = o.Worker("publisher", publish.Publisher{
		Hub: hub.Client(), Tasks: o.Tasks, Wait: 100 * time.Millisecond, LocalRepositories: hub.Repositories, Now: func() time.Time { return time.Now().Add(o.later()) },
		Stopped: func(context.Context) (bool, error) {
			if answer := o.stopped.Load(); answer != nil {
				return (*answer)()
			}
			return false, nil
		},
		Held: unheld,
	}.Implementations()...).Start()
	return o
}

// patch runs a shell command on the base, and returns what it changed.
func (o office) patch(command string) *changev1.Patch {
	o.t.Helper()
	files, err := workspace.Open(o.t.Context(), workspace.Source{
		Repository: githubtest.Name, Base: o.hub.Base, Head: o.hub.Base, LocalRepositories: o.hub.Repositories,
	})
	if err != nil {
		o.t.Fatal(err)
	}
	defer func() { _ = files.Close() }()
	diff, err := files.Edit(o.t.Context(), func(string) *exec.Cmd { return exec.Command("sh", "-c", command) }, workspace.Rules{Allow: func(workspace.Changed) error { return nil }})
	if err != nil {
		o.t.Fatal(err)
	}
	return &changev1.Patch{
		Request: &changev1.ChangeRequest{
			Repository: &changev1.Repository{Name: githubtest.Name, Commit: o.hub.Base}, Text: "Say b, @owner",
		},
		Diff: string(diff), Title: "Say b", Explanation: "It says b.",
	}
}

func (o office) publish(key string, patch *changev1.Patch) (*changev1.Head, error) {
	o.t.Helper()
	return worktest.Await(o.Office, worktest.Ask(o.Office, key, publish.PublishChange, &changev1.PublishChangeRequest{Patch: patch}))
}

func TestAPatchBecomesACheckedPullRequest(t *testing.T) {
	t.Parallel()
	o := publishing(t)
	patch := o.patch("echo b >> docs/a.md")
	head, err := o.publish("publish", patch)
	if err != nil {
		t.Fatal(err)
	}
	again, err := o.publish("again", patch)
	if err != nil || again.Repository.Commit != head.Repository.Commit {
		t.Fatalf("a retry gave %v, %v", again, err)
	}
	if runs := o.hub.Runs(); len(runs) != 1 || runs[0] != head.Branch {
		t.Fatalf("got runs %v", runs)
	}

	checking := worktest.Ask(o.Office, "check", publish.CheckChange, &changev1.CheckChangeRequest{Head: head})
	o.Until(checking.ID, "postponed", func(task *taskv1.Task) bool { return len(task.Attempts) > 1 })
	o.hub.Finish(head.Branch, "success")
	checked, err := worktest.Await(o.Office, checking)
	if err != nil || checked.Result != changev1.Checked_RESULT_PASSED {
		t.Fatalf("got %v, %v", checked, err)
	}

	opened := &changev1.OpenChangeRequest{Patch: patch, Checked: checked}
	o.hub.LoseAnswers(1)
	pull, err := worktest.Await(o.Office, worktest.Ask(o.Office, "open", publish.OpenChange, opened))
	if err != nil {
		t.Fatal(err)
	}
	pulls, bodies := o.hub.Pulls()
	if len(pulls) != 1 || pulls[0].URL != pull.Url || pulls[0].Head.SHA != head.Repository.Commit {
		t.Fatalf("got %v, %v", pulls, pull)
	}
	if body := bodies[1]; !strings.Contains(body, "It says b.") || strings.Contains(body, "@owner") {
		t.Errorf("got body %q", body)
	}
	if o.hub.Branches()["main"] != o.hub.Base {
		t.Error("main moved")
	}
}

func TestAHeadThatFailedOnceSaysSoInItsPullRequest(t *testing.T) {
	t.Parallel()
	o := publishing(t)
	patch := o.patch("echo b >> docs/a.md")
	head, err := o.publish("publish", patch)
	if err != nil {
		t.Fatal(err)
	}
	o.hub.Finish(head.Branch, "failure", githubtest.Job{Name: "test", Conclusion: "failure", FailedStep: "Run x"})
	failed, err := worktest.Await(o.Office, worktest.Ask(o.Office, "check", publish.CheckChange, &changev1.CheckChangeRequest{Head: head}))
	if err != nil || failed.Result != changev1.Checked_RESULT_FAILED {
		t.Fatalf("got %v, %v", failed, err)
	}
	checking := worktest.Ask(o.Office, "again", publish.CheckChange,
		&changev1.CheckChangeRequest{Head: head, FailedRunUrl: failed.RunUrl})
	o.Until(checking.ID, "postponed", func(task *taskv1.Task) bool { return len(task.Attempts) > 1 })
	if runs := o.hub.Runs(); len(runs) != 2 {
		t.Fatalf("got runs %v", runs)
	}
	o.hub.Finish(head.Branch+"-2", "success")
	passed, err := worktest.Await(o.Office, checking)
	if err != nil || passed.Result != changev1.Checked_RESULT_PASSED || passed.FailedBeforeUrl != failed.RunUrl {
		t.Fatalf("got %v, %v", passed, err)
	}
	// What the input says of the earlier run is not believed: GitHub is asked.
	passed.FailedBeforeUrl = ""
	if _, err := worktest.Await(o.Office, worktest.Ask(o.Office, "open", publish.OpenChange,
		&changev1.OpenChangeRequest{Patch: patch, Checked: passed})); err != nil {
		t.Fatal(err)
	}
	_, bodies := o.hub.Pulls()
	if want := "The check of this version failed once before it passed: " + failed.RunUrl + "\n"; !strings.Contains(bodies[1], want) {
		t.Errorf("got body %q", bodies[1])
	}
}

func TestAHeadThatHasNotPassedGetsNoPullRequest(t *testing.T) {
	t.Parallel()
	o := publishing(t)
	patch := o.patch("echo b >> docs/a.md")
	head, err := o.publish("publish", patch)
	if err != nil {
		t.Fatal(err)
	}
	// The input claims a pass, and GitHub does not.
	claimed := &changev1.Checked{Head: head, Result: changev1.Checked_RESULT_PASSED}
	_, err = worktest.Await(o.Office, worktest.Ask(o.Office, "open", publish.OpenChange,
		&changev1.OpenChangeRequest{Patch: patch, Checked: claimed}))
	if err == nil || !strings.Contains(err.Error(), "has not passed") {
		t.Fatalf("got %v", err)
	}
}

func TestPatchesThatAreRefused(t *testing.T) {
	t.Parallel()
	o := publishing(t)
	for key, c := range map[string]struct {
		command, want string
	}{
		"workflow": {"mkdir -p .github && echo x > .github/x", "refused"},
		"key":      {"echo ghp_abcdefghijklmnopqrstuvwx > docs/k.md", "key or token"},
	} {
		if _, err := o.publish(key, o.patch(c.command)); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: got %v", key, err)
		}
	}
	other := o.patch("echo b >> docs/a.md")
	other.Request.Repository.Name = "owner/other"
	if _, err := o.publish("another", other); err == nil || !strings.Contains(err.Error(), "alone") {
		t.Errorf("got %v", err)
	}
	if runs := o.hub.Runs(); len(runs) != 0 {
		t.Errorf("got runs %v", runs)
	}
}

func TestInputsThatCannotBeRight(t *testing.T) {
	t.Parallel()
	o := publishing(t)
	patch := o.patch("echo b >> docs/a.md")
	empty := o.patch("true")
	wrong := o.patch("echo c >> docs/a.md")
	wrong.Diff = strings.Replace(wrong.Diff, " a\n", " z\n", 1)
	head, err := o.publish("publish", patch)
	if err != nil {
		t.Fatal(err)
	}
	for key, c := range map[string]struct {
		patch *changev1.Patch
		want  string
	}{
		"empty": {empty, "changes nothing"},
		"wrong": {wrong, "does not apply"},
	} {
		if _, err := o.publish(key, c.patch); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: got %v", key, err)
		}
	}
	open := func(key string, in *changev1.OpenChangeRequest) error {
		_, err := worktest.Await(o.Office, worktest.Ask(o.Office, key, publish.OpenChange, in))
		return err
	}
	if err := open("nothing", &changev1.OpenChangeRequest{Patch: empty}); err == nil {
		t.Error("an empty patch was opened")
	}
	if err := open("another", &changev1.OpenChangeRequest{Patch: patch}); err == nil || !strings.Contains(err.Error(), "not a pass") {
		t.Errorf("got %v", err)
	}
	look := func(key, repository, commit string) error {
		_, err := worktest.Await(o.Office, worktest.Ask(o.Office, key, publish.CheckChange, &changev1.CheckChangeRequest{
			Head: &changev1.Head{Repository: &changev1.Repository{Name: repository, Commit: commit}, Base: head.Base},
		}))
		return err
	}
	if err := look("elsewhere", "owner/other", head.Repository.Commit); err == nil || !strings.Contains(err.Error(), "alone") {
		t.Errorf("got %v", err)
	}
	if err := look("unpublished", githubtest.Name, o.hub.Base); err == nil || !strings.Contains(err.Error(), "not published") {
		t.Errorf("got %v", err)
	}
}

func TestNothingIsPublishedUntilMainIsGuarded(t *testing.T) {
	t.Parallel()
	o := publishing(t)
	o.hub.Unguard(true)
	patch := o.patch("echo b >> docs/a.md")
	publishing := worktest.Ask(o.Office, "publish", publish.PublishChange, &changev1.PublishChangeRequest{Patch: patch})
	o.Until(publishing.ID, "postponed", func(task *taskv1.Task) bool { return len(task.Attempts) > 1 })
	if branches := o.hub.Branches(); len(branches) != 1 {
		t.Fatalf("got branches %v", branches)
	}
	o.hub.Unguard(false)
	if _, err := worktest.Await(o.Office, publishing); err != nil {
		t.Fatal(err)
	}
}

// late is a GitHub that does not show a check branch until it is told to, also
// after the branch was pushed.
type late struct{ shows *atomic.Bool }

func (l late) RoundTrip(r *http.Request) (*http.Response, error) {
	if !l.shows.Load() && r.Method == http.MethodGet && strings.Contains(r.URL.Path, "/git/ref/heads/presubmit/") {
		return &http.Response{
			StatusCode: http.StatusNotFound, Header: http.Header{}, Request: r,
			Body: io.NopCloser(strings.NewReader(`{"message":"Not Found"}`)),
		}, nil
	}
	return http.DefaultTransport.RoundTrip(r)
}

func TestPublishingWaitsUntilGitHubShowsTheBranch(t *testing.T) {
	t.Parallel()
	o := publishing(t)
	shows := &atomic.Bool{}
	client := o.hub.Client()
	client.HTTP = &http.Client{Transport: late{shows}}
	o.first.Stop()
	o.first.Wait()
	o.Worker("late", publish.Publisher{
		Hub: client, Wait: 100 * time.Millisecond, Now: time.Now, LocalRepositories: o.hub.Repositories,
	}.Implementations()...).Start()
	asked := worktest.Ask(o.Office, "publish", publish.PublishChange,
		&changev1.PublishChangeRequest{Patch: o.patch("echo b >> docs/a.md")})
	// The later attempts find the branch in the repository, and that is no error.
	o.Until(asked.ID, "waiting for the branch", func(task *taskv1.Task) bool {
		return len(task.Attempts) > 2 && task.WaitingFor == "GitHub to show the pushed branch"
	})
	shows.Store(true)
	head, err := worktest.Await(o.Office, asked)
	if err != nil {
		t.Fatal(err)
	}
	if at := o.hub.Branches()[head.Branch]; at != head.Repository.Commit {
		t.Errorf("the branch is at %q, not at %s", at, head.Repository.Commit)
	}
	if runs := o.hub.Runs(); len(runs) != 1 {
		t.Errorf("got runs %v", runs)
	}
}

func TestOnlyAddedLinesAreSearchedForKeys(t *testing.T) {
	t.Parallel()
	o := publishing(t)
	// The line with the key is in the base, and only near the change.
	o.hub.Commit("docs/a.md", "ghp_abcdefghijklmnopqrstuvwx\na\n")
	if _, err := o.publish("publish", o.patch("echo b >> docs/a.md")); err != nil {
		t.Fatal(err)
	}
}

func TestWhatFailsOnGitHubFailsTheTask(t *testing.T) {
	t.Parallel()
	// Each request that the three contracts make, failing in turn.
	for name, broken := range map[string]failing{
		"the rules":        {method: "GET", path: "/rules/"},
		"a branch":         {method: "GET", path: "/git/ref/"},
		"the runs":         {method: "GET", path: "/actions/runs"},
		"the pull request": {method: "GET", path: "/pulls"},
		"a new one":        {method: "POST", path: "/pulls"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			broken.under = http.DefaultTransport
			o := publishing(t)
			patch := o.patch("echo b >> docs/a.md")
			head, err := o.publish("publish", patch)
			if err != nil {
				t.Fatal(err)
			}
			o.hub.Finish(head.Branch, "success")
			client := o.hub.Client()
			client.HTTP = &http.Client{Transport: denying(broken)}
			o.Office = worktest.Real(t, time.Minute)
			o.Worker("broken", publish.Publisher{Hub: client, Now: time.Now, LocalRepositories: o.hub.Repositories}.Implementations()...).Start()
			_, published := o.publish("publish", patch)
			_, checked := worktest.Await(o.Office, worktest.Ask(o.Office, "check", publish.CheckChange,
				&changev1.CheckChangeRequest{Head: head}))
			_, opened := worktest.Await(o.Office, worktest.Ask(o.Office, "open", publish.OpenChange,
				&changev1.OpenChangeRequest{Patch: patch, Checked: &changev1.Checked{Head: head, Result: changev1.Checked_RESULT_PASSED}}))
			if errors.Join(published, checked, opened) == nil {
				t.Fatal("nothing failed")
			}
		})
	}
}

func TestABranchThatIsInTheWayIsNotMoved(t *testing.T) {
	t.Parallel()
	o := publishing(t)
	patch := o.patch("echo b >> docs/a.md")
	head, err := o.publish("publish", patch)
	if err != nil {
		t.Fatal(err)
	}
	o.hub.Finish(head.Branch, "success")
	taken := "denden/" + head.Repository.Commit[:12]
	other := o.patch("echo c >> docs/a.md")
	// Someone else made the branches that would be used, at another commit.
	o.hub.Block(taken)
	_, err = worktest.Await(o.Office, worktest.Ask(o.Office, "open", publish.OpenChange,
		&changev1.OpenChangeRequest{Patch: patch, Checked: &changev1.Checked{Head: head, Result: changev1.Checked_RESULT_PASSED}}))
	if err == nil || o.hub.Branches()[taken] != o.hub.Base {
		t.Fatalf("got %v", err)
	}
	other.Request.Repository.Commit = strings.Repeat("0", 40)
	if _, err := o.publish("nobase", other); err == nil {
		t.Fatal("a missing base was published on")
	}
}

func TestAPatchIsBroughtUpToMain(t *testing.T) {
	t.Parallel()
	o := publishingTo(t, map[string]string{"docs/a.md": "a\n", "docs/b.md": "b\n"})
	patch := o.patch("echo b >> docs/a.md")
	update := func(key string, patch *changev1.Patch) (*changev1.Patch, error) {
		return worktest.Await(o.Office, worktest.Ask(o.Office, key, publish.UpdateChange, &changev1.UpdateChangeRequest{Patch: patch}))
	}
	if got, err := update("still", patch); err != nil || !proto.Equal(got, patch) {
		t.Errorf("main has not moved, and the patch became %v, %v", got, err)
	}
	o.hub.Commit("docs/b.md", "c\n")
	main := o.hub.Branches()["main"]
	moved, err := update("moved", patch)
	if err != nil || moved.Request.Repository.Commit != main || moved.Title != patch.Title {
		t.Fatalf("got %v, %v, want the patch on %s", moved, err, main)
	}
	if head, err := o.publish("publish", moved); err != nil || head.Base != main {
		t.Errorf("got %v, %v, want a head on %s", head, err, main)
	}
	o.hub.Commit("docs/a.md", "other\n")
	missing, elsewhere := proto.CloneOf(patch), proto.CloneOf(patch)
	missing.Request.Repository.Commit, elsewhere.Request.Repository.Name = strings.Repeat("a", 40), "o/other"
	for key, test := range map[string]struct {
		patch *changev1.Patch
		want  string
	}{
		"conflict":   {patch, "change the same lines"},
		"no-base":    {missing, "fetch"},
		"other-repo": {elsewhere, "serves"},
	} {
		if got, err := update(key, test.patch); err == nil || !strings.Contains(err.Error(), test.want) {
			t.Errorf("%s gave %v, %v, want %q", key, got, err, test.want)
		}
	}
	main = o.hub.Branches()["main"]
	kept, err := worktest.Await(o.Office, worktest.Ask(o.Office, "kept", publish.UpdateChange,
		&changev1.UpdateChangeRequest{Patch: patch, KeepConflict: true}))
	if err != nil || kept.Request.Repository.Commit != main || !strings.Contains(kept.Diff, "\n+<<<<<<< main\n") {
		t.Fatalf("got %v, %v, want the conflict on %s", kept, err, main)
	}
	if head, err := o.publish("publish-kept", kept); err != nil || head.Base != main {
		t.Errorf("got %v, %v, want a head on %s", head, err, main)
	}
}

// Without a conflict the field changes nothing.
func TestAnUpdateThatKeepsConflictsNeedsNone(t *testing.T) {
	t.Parallel()
	o := publishingTo(t, map[string]string{"docs/a.md": "a\n", "docs/b.md": "b\n"})
	patch := o.patch("echo b >> docs/a.md")
	o.hub.Commit("docs/b.md", "c\n")
	moved, err := worktest.Await(o.Office, worktest.Ask(o.Office, "kept", publish.UpdateChange,
		&changev1.UpdateChangeRequest{Patch: patch, KeepConflict: true}))
	if err != nil || moved.Request.Repository.Commit != o.hub.Branches()["main"] || strings.Contains(moved.Diff, "<<<<<<<") {
		t.Errorf("got %v, %v, want the patch on the newest main", moved, err)
	}
}

func TestAnUpdateFailsIfItCannotSeeMain(t *testing.T) {
	t.Parallel()
	o := publishing(t)
	client := o.hub.Client()
	client.HTTP = &http.Client{Transport: denying{method: "GET", path: "/git/ref/heads/main", under: http.DefaultTransport}}
	o.replace(client, o.Tasks)
	in := &changev1.UpdateChangeRequest{Patch: o.patch("echo b >> docs/a.md")}
	if got, err := worktest.Await(o.Office, worktest.Ask(o.Office, "update", publish.UpdateChange, in)); err == nil {
		t.Errorf("got %v", got)
	}
}

// denying gives a lasting refusal to the requests that failing would not send.
type denying failing

func (f denying) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.Method == f.method && strings.Contains(r.URL.Path, f.path) {
		return &http.Response{
			StatusCode: http.StatusUnauthorized, Header: http.Header{}, Request: r,
			Body: io.NopCloser(strings.NewReader(`{"message":"Bad credentials"}`)),
		}, nil
	}
	return f.under.RoundTrip(r)
}

// before does something ahead of each request that is sent.
type before func(*http.Request)

func (b before) RoundTrip(r *http.Request) (*http.Response, error) {
	b(r)
	return http.DefaultTransport.RoundTrip(r)
}

func TestAPullRequestAtAnotherCommitFailsTheTask(t *testing.T) {
	t.Parallel()
	for name, found := range map[string]bool{"one that was found": true, "one that was just made": false} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			o := publishing(t)
			patch := o.patch("echo b >> docs/a.md")
			head, err := o.publish("publish", patch)
			if err != nil {
				t.Fatal(err)
			}
			o.hub.Finish(head.Branch, "success")
			branch := "denden/" + head.Repository.Commit[:12]
			client := o.hub.Client()
			if found {
				// Someone moved the branch of a pull request that is open.
				o.hub.Block(branch)
				if _, err := client.CreatePull(t.Context(), branch, "main", "t", "b"); err != nil {
					t.Fatal(err)
				}
			} else {
				// Someone moves the branch between the push and the pull request.
				client.HTTP = &http.Client{Transport: before(func(r *http.Request) {
					if r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/pulls") {
						o.hub.Block(branch)
					}
				})}
			}
			o.Office = worktest.Real(t, time.Minute)
			o.Worker("opener", publish.Publisher{Hub: client, Now: time.Now, LocalRepositories: o.hub.Repositories}.Implementations()...).Start()
			_, err = worktest.Await(o.Office, worktest.Ask(o.Office, "open", publish.OpenChange,
				&changev1.OpenChangeRequest{Patch: patch, Checked: &changev1.Checked{Head: head, Result: changev1.Checked_RESULT_PASSED}}))
			if err == nil || !strings.Contains(err.Error(), head.Repository.Commit) || !strings.Contains(err.Error(), o.hub.Base) {
				t.Fatalf("got %v", err)
			}
		})
	}
}

func TestAPublishedBranchThatMovedIsNotTakenBack(t *testing.T) {
	t.Parallel()
	o := publishing(t)
	patch := o.patch("echo b >> docs/a.md")
	head, err := o.publish("publish", patch)
	if err != nil {
		t.Fatal(err)
	}
	o.hub.Block(head.Branch)
	if _, err := o.publish("again", patch); err == nil || o.hub.Branches()[head.Branch] != o.hub.Base {
		t.Fatalf("got %v", err)
	}
}

func TestACheckThatGitHubNeverStartsFailsTheTask(t *testing.T) {
	t.Parallel()
	o := publishing(t)
	o.hub.Silence()
	head, err := o.publish("publish", o.patch("echo b >> docs/a.md"))
	if err != nil {
		t.Fatal(err)
	}
	checking := worktest.Ask(o.Office, "check", publish.CheckChange, &changev1.CheckChangeRequest{Head: head})
	for _, branches := range []int{2, 3, 4} {
		o.Until(checking.ID, "waiting", func(*taskv1.Task) bool { return len(o.hub.Branches()) >= branches })
		o.skip.Add(int64(time.Hour))
	}
	if _, err := worktest.Await(o.Office, checking); err == nil || !strings.Contains(err.Error(), "started no run") {
		t.Fatalf("got %v", err)
	}
}
