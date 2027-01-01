package publish_test

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/gen/denden/task/v1/taskv1connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/davecarr1024/denden/internal/publish"
	"github.com/davecarr1024/denden/internal/testkit/githubtest"
	"github.com/davecarr1024/denden/internal/testkit/worktest"
	"github.com/davecarr1024/denden/internal/work"
)

const away = "GitHub to answer"

// trouble is the way to GitHub, which can go wrong for a number of requests.
type trouble struct {
	mu           sync.Mutex
	method, path string
	left, status int
	message      string
	// moved counts the requests to move a branch that reached GitHub.
	moved int
}

// fail has the next requests of a method and path go wrong. No method stands for
// any, and without a status there is no connection.
func (n *trouble) fail(count int, method, path string, status int, message string) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.left, n.method, n.path, n.status, n.message = count, method, path, status, message
}

func (n *trouble) RoundTrip(r *http.Request) (*http.Response, error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.left > 0 && (n.method == "" || r.Method == n.method) && strings.Contains(r.URL.Path, n.path) {
		n.left--
		if n.status == 0 {
			return nil, errors.New("no connection")
		}
		return &http.Response{
			StatusCode: n.status, Header: http.Header{}, Request: r,
			Body: io.NopCloser(strings.NewReader(fmt.Sprintf(`{"message":%q}`, n.message))),
		}, nil
	}
	if r.Method == http.MethodPatch {
		n.moved++
	}
	return http.DefaultTransport.RoundTrip(r)
}

func (n *trouble) moves() int {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.moved
}

// troubled replaces the publisher with one whose way to GitHub can go wrong.
func (o office) troubled(tasks taskv1connect.TaskServiceClient, repositories string) *trouble {
	o.t.Helper()
	way := &trouble{}
	client := o.hub.Client()
	client.HTTP = &http.Client{Transport: way}
	o.first.Stop()
	o.first.Wait()
	o.Worker("troubled", publish.Publisher{
		Hub: client, Tasks: tasks, Wait: 50 * time.Millisecond, LocalRepositories: repositories, Stopped: working, Held: unheld,
		Now: func() time.Time { return time.Now().Add(o.later()) },
	}.Implementations()...).Start()
	return way
}

// waited counts the attempts that waited for GitHub to answer.
func waited(task *taskv1.Task) (count int) {
	for _, attempt := range task.Attempts {
		if attempt.State == taskv1.AttemptState_ATTEMPT_STATE_POSTPONED && attempt.Explanation == away {
			count++
		}
	}
	return count
}

// latest says why the last attempt that has ended did so.
func latest(task *taskv1.Task) (why string) {
	for _, attempt := range task.Attempts {
		if attempt.State != taskv1.AttemptState_ATTEMPT_STATE_ACTIVE {
			why = attempt.Explanation
		}
	}
	return why
}

// published is a head whose check has not ended.
func published(o office) *changev1.Head {
	o.t.Helper()
	head, err := o.publish("publish", o.patch("echo b >> docs/a.md"))
	if err != nil {
		o.t.Fatal(err)
	}
	return head
}

func (o office) checking(head *changev1.Head) work.Handle[*changev1.Checked] {
	o.t.Helper()
	return worktest.Ask(o.Office, "check", publish.CheckChange, &changev1.CheckChangeRequest{Head: head})
}

func passes(o office, checking work.Handle[*changev1.Checked]) {
	o.t.Helper()
	got, err := worktest.Await(o.Office, checking)
	if err != nil || got.Result != changev1.Checked_RESULT_PASSED {
		o.t.Fatalf("got %v, %v", got, err)
	}
}

func givesUp(o office, checking work.Handle[*changev1.Checked]) {
	o.t.Helper()
	if _, err := worktest.Await(o.Office, checking); err == nil || !strings.Contains(err.Error(), "gave up after 3 attempts") {
		o.t.Fatalf("got %v", err)
	}
}

func TestOutagesBetweenGoodLooksDoNotAddUp(t *testing.T) {
	t.Parallel()
	o := publishing(t)
	way := o.troubled(o.Tasks, o.hub.Repositories)
	head := published(o)
	checking := o.checking(head)
	for n := range 3 {
		way.fail(1, "", "/actions/runs", 0, "")
		o.Until(checking.ID, "waiting for GitHub", func(task *taskv1.Task) bool { return waited(task) == n+1 })
		o.Until(checking.ID, "looking again", func(task *taskv1.Task) bool { return latest(task) == "GitHub's check" })
	}
	o.hub.Finish(head.Branch, "success")
	passes(o, checking)
}

func TestALongerOutageMakesEveryStepWait(t *testing.T) {
	t.Parallel()
	o, in := opened(t, ordinary, "echo b >> docs/a.md")
	way := o.troubled(o.Tasks, o.hub.Repositories)
	patch := o.patch("echo c >> docs/a.md")

	way.fail(5, "", "", 0, "")
	head, err := o.publish("during", patch)
	if err != nil || len(o.hub.Runs()) != 2 {
		t.Fatalf("got %v, %v, and runs %v", head, err, o.hub.Runs())
	}

	o.hub.Finish(head.Branch, "success")
	way.fail(5, "", "", 0, "")
	passes(o, o.checking(head))

	way.fail(4, http.MethodPost, "/pulls", http.StatusBadGateway, "away")
	if _, err := worktest.Await(o.Office, worktest.Ask(o.Office, "again", publish.OpenChange, &changev1.OpenChangeRequest{
		Patch: patch, Checked: &changev1.Checked{Head: head, Result: changev1.Checked_RESULT_PASSED},
	})); err != nil {
		t.Fatal(err)
	}
	if pulls, _ := o.hub.Pulls(); len(pulls) != 2 {
		t.Errorf("got %v", pulls)
	}

	commit := in.PullRequest.Head.Repository.Commit
	got, err := o.land(in, func() { way.fail(5, "", "", 0, "") })
	if err != nil || got.Commit != commit || o.hub.Branches()["main"] != commit || way.moves() != 1 {
		t.Errorf("got %v, %v after %d moves of main", got, err, way.moves())
	}
}

func TestARateLimitWhenMainIsMovedMakesALandingWait(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		message string
		waits   bool
	}{
		"a rate limit": {"API rate limit exceeded", true},
		"forbidden":    {"Resource not accessible", false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			o, in := opened(t, ordinary, "echo b >> docs/a.md")
			way := o.troubled(o.Tasks, o.hub.Repositories)
			commit, main, moves, waits := in.PullRequest.Head.Repository.Commit, o.hub.Base, 0, 0
			if test.waits {
				main, moves, waits = commit, 1, 1
			}
			way.fail(1, http.MethodPatch, "/git/refs/heads/main", http.StatusForbidden, test.message)
			got, err := o.land(in, func() {})
			if err != nil {
				t.Fatal(err)
			}
			if test.waits && (got.Commit != commit || len(got.Reasons) != 0) {
				t.Errorf("got %v", got)
			}
			if !test.waits && (got.Commit != "" || len(got.Reasons) != 1 || !strings.Contains(got.Reasons[0], test.message)) {
				t.Errorf("got %v", got)
			}
			if at := o.hub.Branches()["main"]; at != main || way.moves() != moves {
				t.Errorf("main is at %s after %d moves", at, way.moves())
			}
			if count := waited(o.Task("round/next/land")); count != waits {
				t.Errorf("waited %d times, not %d", count, waits)
			}
		})
	}
}

func TestWhatGitHubSaysDecidesWhetherATaskWaits(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		status  int
		message string
		waits   bool
	}{
		"unavailable":  {http.StatusServiceUnavailable, "away", true},
		"too many":     {http.StatusTooManyRequests, "slow down", true},
		"a rate limit": {http.StatusForbidden, "API rate limit exceeded", true},
		"unauthorized": {http.StatusUnauthorized, "Bad credentials", false},
		"not found":    {http.StatusNotFound, "Not Found", false},
		"forbidden":    {http.StatusForbidden, "Resource not accessible", false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			o := publishing(t)
			way := o.troubled(o.Tasks, o.hub.Repositories)
			head := published(o)
			o.hub.Finish(head.Branch, "success")
			count, want := 100, 0
			if test.waits {
				count, want = 4, 4
			}
			way.fail(count, "", "/actions/runs", test.status, test.message)
			checking := o.checking(head)
			if test.waits {
				passes(o, checking)
			} else {
				givesUp(o, checking)
			}
			if got := waited(o.Task(checking.ID)); got != want {
				t.Errorf("waited %d times, not %d", got, want)
			}
		})
	}
}

func TestAnOutageOfADayEndsTheTask(t *testing.T) {
	t.Parallel()
	o := publishing(t)
	way := o.troubled(o.Tasks, o.hub.Repositories)
	head := published(o)
	way.fail(1000, "", "/actions/runs", 0, "")
	checking := o.checking(head)
	o.Until(checking.ID, "waiting for GitHub", func(task *taskv1.Task) bool { return waited(task) >= 2 })
	o.skip.Add(int64(25 * time.Hour))
	givesUp(o, checking)
}

func TestAGoodLookStartsTheDayAgain(t *testing.T) {
	t.Parallel()
	o := publishing(t)
	way := o.troubled(o.Tasks, o.hub.Repositories)
	head := published(o)
	way.fail(1, "", "/actions/runs", 0, "")
	checking := o.checking(head)
	o.Until(checking.ID, "waiting for GitHub", func(task *taskv1.Task) bool { return waited(task) == 1 })
	good := o.Until(checking.ID, "looking again", func(task *taskv1.Task) bool { return latest(task) == "GitHub's check" })
	// The first outage is made to be more than a day old.
	old := int32(len(good.Attempts))
	o.Tasks.Alter(func(response any) {
		if got, ok := response.(*taskv1.GetResponse); ok {
			for _, attempt := range got.Task.Attempts {
				if attempt.Number <= old && attempt.Explanation == away {
					attempt.EndedAt = timestamppb.New(time.Now().Add(-25 * time.Hour))
				}
			}
		}
	})
	way.fail(3, "", "/actions/runs", 0, "")
	o.Until(checking.ID, "waiting again", func(task *taskv1.Task) bool { return waited(task) == 4 })
	o.hub.Finish(head.Branch, "success")
	passes(o, checking)
}

func TestWithoutTheRecordOfATaskAnOutageCounts(t *testing.T) {
	t.Parallel()
	for name, tasks := range map[string]func(office) taskv1connect.TaskServiceClient{
		"it cannot be read": func(o office) taskv1connect.TaskServiceClient { return forgetful{o.Tasks} },
		"there is no way":   func(office) taskv1connect.TaskServiceClient { return nil },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			o := publishing(t)
			way := o.troubled(tasks(o), o.hub.Repositories)
			head := published(o)
			way.fail(100, "", "/actions/runs", 0, "")
			givesUp(o, o.checking(head))
		})
	}
}

// cutOff has the next fetches or pushes of a workspace go to a port on this
// machine where nothing listens, instead of to the repository.
func cutOff(t *testing.T, command string, times int) {
	t.Helper()
	git, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	count := filepath.Join(dir, "count")
	// Only a workspace's git allows the file protocol alone.
	script := fmt.Sprintf(`#!/bin/sh
case "$GIT_ALLOW_PROTOCOL $* " in
"file "*" %s "*)
	if [ "$(wc -l < '%s')" -lt %d ]; then
		echo >> '%s'
		GIT_ALLOW_PROTOCOL=http exec '%s' -c url.http://127.0.0.1:1/.insteadOf=file:// "$@"
	fi;;
esac
exec '%s' "$@"
`, command, count, times, count, git, git)
	if err := errors.Join(os.WriteFile(count, nil, 0o600), os.WriteFile(filepath.Join(dir, "git"), []byte(script), 0o700)); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

func TestATaskWaitsWhileOnlyGitCannotReachGitHub(t *testing.T) {
	for _, command := range []string{"fetch", "push"} {
		t.Run(command, func(t *testing.T) {
			o := publishing(t)
			patch := o.patch("echo b >> docs/a.md")
			cutOff(t, command, 4)
			asked := worktest.Ask(o.Office, "publish", publish.PublishChange, &changev1.PublishChangeRequest{Patch: patch})
			if _, err := worktest.Await(o.Office, asked); err != nil {
				t.Fatal(err)
			}
			if got := waited(o.Task(asked.ID)); got != 4 {
				t.Errorf("waited %d times, not 4", got)
			}
		})
	}
}

func TestARefusedPushStillFails(t *testing.T) {
	t.Parallel()
	o := publishing(t)
	patch := o.patch("echo b >> docs/a.md")
	config := exec.Command("git", "config", "receive.hideRefs", "refs/heads")
	config.Dir = filepath.Join(o.hub.Repositories, githubtest.Name)
	if out, err := config.CombinedOutput(); err != nil {
		t.Fatal(err, string(out))
	}
	asked := worktest.Ask(o.Office, "publish", publish.PublishChange, &changev1.PublishChangeRequest{Patch: patch})
	if _, err := worktest.Await(o.Office, asked); err == nil || !strings.Contains(err.Error(), "gave up after 3 attempts") {
		t.Fatalf("got %v", err)
	}
	if got := waited(o.Task(asked.ID)); got != 0 {
		t.Errorf("waited %d times", got)
	}
}

// Git cannot fetch from a directory that holds no repository, and says so in words.
func TestAFailureOfGitWaitsOnlyWhileGitHubIsAway(t *testing.T) {
	t.Parallel()
	for name, count := range map[string]int{"GitHub answers": 0, "GitHub is away": 4} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			o := publishing(t)
			patch := o.patch("echo b >> docs/a.md")
			way := o.troubled(o.Tasks, t.TempDir())
			way.fail(count, http.MethodGet, "/git/ref/heads/main", http.StatusServiceUnavailable, "away")
			asked := worktest.Ask(o.Office, "publish", publish.PublishChange, &changev1.PublishChangeRequest{Patch: patch})
			if _, err := worktest.Await(o.Office, asked); err == nil || !strings.Contains(err.Error(), "gave up after 3 attempts") {
				t.Fatalf("got %v", err)
			}
			if got := waited(o.Task(asked.ID)); got != count {
				t.Errorf("waited %d times, not %d", got, count)
			}
		})
	}
}
