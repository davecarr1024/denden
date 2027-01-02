// Package githubtest stands in for GitHub where changes are published: a real
// git repository, and the part of the REST API that is used. A push to a check
// branch starts a run, which a test then ends as it likes.
package githubtest

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/github"
	"github.com/davecarr1024/denden/internal/work"
)

// Name is the repository that the fake holds.
const Name = "owner/project"

// token begins what the fake gives to an App. After it comes what the token may write.
const token = "fake-installation-token"

// Bot is the account that the fake's App comments under.
const Bot = "publisher[bot]"

// GitHub is a fake with one repository.
type GitHub struct {
	// Base is the commit that main starts at.
	Base string
	// Repositories is the directory below which the repository lies, as
	// owner/name, for those that fetch from and push to it.
	Repositories string

	t      testing.TB
	server *httptest.Server

	mu     sync.Mutex
	runs   []*run
	pulls  []github.Pull
	heads  map[int]string
	bodies map[int]string
	// comments are all comments, oldest first.
	comments []github.Comment
	// made says when each branch was first seen. silent stops runs from starting.
	made   map[string]time.Time
	silent bool
	// unguarded says that main has no rule that restricts updates.
	unguarded bool
	// opened says that main lets the App move it forward.
	opened bool
	// renamed says that the App comments under another account than it says.
	renamed bool
	// lose says how many answers to requests that change something are lost
	// after the change was made.
	lose int
}

type run struct {
	github.Run
	commit string
	jobs   []Job
}

// Job is one job of an ended run, with its log.
type Job struct {
	Name, Conclusion, Log string
	// FailedStep names the step that failed, if the job did.
	FailedStep string
}

// New makes a repository whose main has one commit with the given files.
func New(t testing.TB, files map[string]string) *GitHub {
	t.Helper()
	g := &GitHub{t: t, Repositories: t.TempDir(), heads: map[int]string{}, bodies: map[int]string{},
		made: map[string]time.Time{}}
	work := t.TempDir()
	g.git(work, "init", "--quiet", "--initial-branch=main")
	for name, content := range files {
		path := filepath.Join(work, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	g.git(work, "add", "--all")
	g.git(work, "-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "--quiet", "--allow-empty", "-m", "base")
	g.Base = g.git(work, "rev-parse", "HEAD")
	g.git(work, "clone", "--quiet", "--bare", work, g.dir())
	// A fetch may name a commit that no branch is at.
	g.git(g.dir(), "config", "uploadpack.allowAnySHA1InWant", "true")
	g.server = httptest.NewServer(http.HandlerFunc(g.serve))
	t.Cleanup(g.server.Close)
	return g
}

func (g *GitHub) dir() string { return filepath.Join(g.Repositories, Name) }

func (g *GitHub) git(dir string, args ...string) string {
	g.t.Helper()
	command := exec.Command("git", args...)
	command.Dir = dir
	command.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1")
	out, err := command.CombinedOutput()
	if err != nil {
		g.t.Errorf("git %v: %v: %s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// Commit changes one file on main, and makes that the base.
func (g *GitHub) Commit(name, content string) {
	g.t.Helper()
	work := g.t.TempDir()
	g.git(work, "clone", "--quiet", g.dir(), ".")
	if err := os.WriteFile(filepath.Join(work, name), []byte(content), 0o600); err != nil {
		g.t.Fatal(err)
	}
	g.git(work, "-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "--quiet", "--all", "-m", name)
	g.git(work, "push", "--quiet", "origin", "main")
	g.Base = g.git(work, "rev-parse", "HEAD")
}

// URL is the address of the fake's API.
func (g *GitHub) URL() string { return g.server.URL }

// App returns the credentials of an App that the fake accepts.
func (g *GitHub) App() *github.App {
	g.t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		g.t.Fatal(err)
	}
	return &github.App{HTTP: g.server.Client(), API: g.server.URL, ID: 1, Installation: 2,
		Repository: "project", Key: key, Now: time.Now}
}

// Client returns a client of the fake's repository.
func (g *GitHub) Client() github.Client {
	g.t.Helper()
	return github.Client{HTTP: g.server.Client(), API: g.server.URL, Repository: Name, Tokens: g.App()}
}

// As returns the context of an attempt at a contract, with which an App gives what that
// contract permits.
func As(ctx context.Context, name string, version int32) context.Context {
	return work.InAttempt(ctx, &taskv1.Lease{Task: "a", Attempt: 1}, name, version)
}

// Branches returns every branch and its commit.
func (g *GitHub) Branches() map[string]string {
	branches := map[string]string{}
	listed := g.git(g.dir(), "for-each-ref", "--format=%(refname:strip=2) %(objectname)", "refs/heads")
	for _, line := range strings.Split(listed, "\n") {
		name, commit, _ := strings.Cut(line, " ")
		branches[name] = commit
	}
	return branches
}

// Block puts a branch at main's commit, as someone else might.
func (g *GitHub) Block(branch string) {
	g.t.Helper()
	g.git(g.dir(), "update-ref", "refs/heads/"+branch, g.Base)
}

// Land puts main at a branch's commit, as a person might.
func (g *GitHub) Land(branch string) {
	g.t.Helper()
	g.git(g.dir(), "update-ref", "refs/heads/main", "refs/heads/"+branch)
}

// Aside makes a commit that is not on main, and returns it.
func (g *GitHub) Aside() string {
	g.t.Helper()
	return g.git(g.dir(), "-c", "user.name=t", "-c", "user.email=t@example.com", "commit-tree", "-p", g.Base, "-m", "aside", g.Base+"^{tree}")
}

// Pulls returns the pull requests, and their bodies by number.
func (g *GitHub) Pulls() ([]github.Pull, map[int]string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	return slices.Clone(g.pulls), g.bodies
}

// Comment adds a comment, after which the test may still change it.
func (g *GitHub) Comment(pull int, body string, change ...func(*github.Comment)) github.Comment {
	g.mu.Lock()
	defer g.mu.Unlock()
	made := github.Comment{ID: int64(len(g.comments) + 1), Body: body, Association: "OWNER", Created: time.Now()}
	made.URL = fmt.Sprintf("https://github.test/pull/%d#issuecomment-%d", pull, made.ID)
	made.Updated, made.User.Type = made.Created, "User"
	for _, c := range change {
		c(&made)
	}
	g.comments = append(g.comments, made)
	return made
}

// Said returns what the App commented, oldest first.
func (g *GitHub) Said() []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	var said []string
	for _, c := range g.comments {
		if c.User.Type == "Bot" && c.User.Login == Bot {
			said = append(said, c.Body)
		}
	}
	return said
}

// Runs returns the check branches that have started a run.
func (g *GitHub) Runs() []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.start()
	var branches []string
	for _, r := range g.runs {
		branches = append(branches, r.Branch)
	}
	return branches
}

// Finish ends the run that a branch started.
func (g *GitHub) Finish(branch, conclusion string, jobs ...Job) {
	g.t.Helper()
	g.mu.Lock()
	defer g.mu.Unlock()
	g.start()
	for _, r := range g.runs {
		if r.Branch == branch {
			r.Status, r.Conclusion, r.jobs = "completed", conclusion, jobs
			return
		}
	}
	g.t.Fatalf("no run for %s", branch)
}

// Progress says how the jobs of a run that goes on have done so far. One that still
// runs has no conclusion.
func (g *GitHub) Progress(branch string, jobs ...Job) {
	g.t.Helper()
	g.Finish(branch, "", jobs...)
	g.mu.Lock()
	defer g.mu.Unlock()
	for _, r := range g.runs {
		if r.Branch == branch {
			r.Status = "in_progress"
		}
	}
}

// Unguard removes, or with false restores, the rule that keeps the App from
// updating main.
func (g *GitHub) Unguard(unguarded bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.unguarded = unguarded
}

// LetIn has the rules of main let the App move it forward.
func (g *GitHub) LetIn() {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.opened = true
}

// ChangePull changes a pull request, as a person might.
func (g *GitHub) ChangePull(number int, change func(*github.Pull)) {
	g.mu.Lock()
	defer g.mu.Unlock()
	change(&g.pulls[number-1])
}

// Silence stops branches from starting runs.
func (g *GitHub) Silence() {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.silent = true
}

// Rename has the App comment under another account than GitHub says it has.
func (g *GitHub) Rename() {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.renamed = true
}

// Comments returns how many comments there are.
func (g *GitHub) Comments() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return len(g.comments)
}

// LoseAnswers makes the next changes happen, and their answers fail.
func (g *GitHub) LoseAnswers(count int) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.lose = count
}

// start gives every new check branch its run, as a push does.
func (g *GitHub) start() {
	branches := g.Branches()
	for branch, commit := range branches {
		if _, seen := g.made[branch]; !seen {
			g.made[branch] = time.Now()
		}
		if !g.silent && strings.HasPrefix(branch, "presubmit/") &&
			!slices.ContainsFunc(g.runs, func(r *run) bool { return r.Branch == branch }) {
			id := int64(len(g.runs) + 1)
			g.runs = append(g.runs, &run{commit: commit, Run: github.Run{
				ID: id, Branch: branch, Status: "in_progress", Path: ".github/workflows/presubmit.yml",
				URL: "https://github.test/runs/" + strconv.FormatInt(id, 10),
			}})
		}
	}
}

func (g *GitHub) serve(w http.ResponseWriter, r *http.Request) {
	g.mu.Lock()
	defer g.mu.Unlock()
	refuse := func(status int, message string) {
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(map[string]string{"message": message})
	}
	answer := func(status int, value any) {
		if r.Method != http.MethodGet && g.lose > 0 {
			g.lose--
			refuse(http.StatusBadGateway, "the answer was lost")
			return
		}
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(value)
	}
	if r.URL.Path == "/app/installations/2/access_tokens" {
		var asked struct{ Permissions map[string]string }
		_ = json.NewDecoder(r.Body).Decode(&asked)
		given := token
		for _, name := range []string{"contents", "pull_requests"} {
			if asked.Permissions[name] == "write" {
				given += " " + name
			}
		}
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(map[string]any{"token": given, "expires_at": time.Now().Add(time.Hour)})
		return
	}
	if r.URL.Path == "/app" {
		_ = json.NewEncoder(w).Encode(map[string]string{"slug": strings.TrimSuffix(Bot, "[bot]")})
		return
	}
	// Signed addresses of logs need no token.
	if log, found := strings.CutPrefix(r.URL.Path, "/signed/"); found {
		var id, job int
		_, _ = fmt.Sscanf(log, "%d/%d", &id, &job)
		_, _ = w.Write([]byte(g.runs[id-1].jobs[job].Log))
		return
	}
	writes, known := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer "+token)
	if !known {
		refuse(http.StatusUnauthorized, "bad credentials")
		return
	}
	path, found := strings.CutPrefix(r.URL.Path, "/repos/"+Name)
	if !found {
		refuse(http.StatusNotFound, "Not Found")
		return
	}
	needs := "pull_requests"
	if strings.HasPrefix(path, "/git/") {
		needs = "contents"
	}
	if r.Method != http.MethodGet && !strings.Contains(writes, needs) {
		refuse(http.StatusForbidden, "Resource not accessible by integration")
		return
	}
	g.start()
	var id, job int
	switch {
	case r.Method == http.MethodGet && strings.HasPrefix(path, "/git/ref/heads/"):
		commit, found := g.Branches()[strings.TrimPrefix(path, "/git/ref/heads/")]
		if !found {
			refuse(http.StatusNotFound, "Not Found")
			return
		}
		answer(http.StatusOK, map[string]any{"object": map[string]string{"sha": commit}})
	case r.Method == http.MethodPost && path == "/git/refs":
		var made struct{ Ref, SHA string }
		_ = json.NewDecoder(r.Body).Decode(&made)
		if _, found := g.Branches()[strings.TrimPrefix(made.Ref, "refs/heads/")]; found {
			refuse(http.StatusUnprocessableEntity, "Reference already exists")
			return
		}
		g.git(g.dir(), "update-ref", made.Ref, made.SHA)
		answer(http.StatusCreated, struct{}{})
	case r.Method == http.MethodPatch && path == "/git/refs/heads/main":
		var moved struct {
			SHA   string
			Force bool
		}
		_ = json.NewDecoder(r.Body).Decode(&moved)
		main := g.Branches()["main"]
		if !g.opened || moved.Force || g.git(g.dir(), "merge-base", main, moved.SHA) != main {
			refuse(http.StatusUnprocessableEntity, "Repository rule violations found")
			return
		}
		g.git(g.dir(), "update-ref", "refs/heads/main", moved.SHA)
		answer(http.StatusOK, struct{}{})
	case path == "/activity":
		activity := []map[string]time.Time{}
		if at, found := g.made[strings.TrimPrefix(r.URL.Query().Get("ref"), "refs/heads/")]; found {
			activity = append(activity, map[string]time.Time{"timestamp": at})
		}
		answer(http.StatusOK, activity)
	case path == "/rules/branches/main":
		rules := []map[string]string{{"type": "deletion"}}
		if !g.unguarded {
			rules = append(rules, map[string]string{"type": "update"})
		}
		answer(http.StatusOK, rules)
	case path == "/actions/runs":
		var runs []github.Run
		for _, run := range g.runs {
			if run.commit == r.URL.Query().Get("head_sha") {
				runs = append(runs, run.Run)
			}
		}
		answer(http.StatusOK, map[string]any{"workflow_runs": runs})
	case scan(path, "/actions/runs/%d/jobs", &id):
		var jobs []github.Job
		for i, j := range g.runs[id-1].jobs {
			made := github.Job{ID: int64(id*100 + i), Name: j.Name, Conclusion: j.Conclusion}
			if j.FailedStep != "" {
				made.Steps = []github.Step{{Name: "Set up job ok", Conclusion: "success"}, {Name: j.FailedStep, Conclusion: "failure"}}
			}
			jobs = append(jobs, made)
		}
		answer(http.StatusOK, map[string]any{"jobs": jobs})
	case scan(path, "/actions/jobs/%d/logs", &job):
		http.Redirect(w, r, fmt.Sprintf("/signed/%d/%d", job/100, job%100), http.StatusFound)
	case path == "/pulls" && r.Method == http.MethodGet:
		open := []github.Pull{}
		for _, pull := range g.pulls {
			if head := r.URL.Query().Get("head"); head == "" && pull.State == "open" || "owner:"+g.heads[pull.Number] == head {
				open = append(open, pull)
			}
		}
		slices.Reverse(open)
		if size, _ := strconv.Atoi(r.URL.Query().Get("per_page")); size > 0 {
			number, _ := strconv.Atoi(r.URL.Query().Get("page"))
			from := min((max(number, 1)-1)*size, len(open))
			open = open[from:min(from+size, len(open))]
		}
		answer(http.StatusOK, open)
	case path == "/pulls":
		var asked struct{ Head, Base, Title, Body string }
		_ = json.NewDecoder(r.Body).Decode(&asked)
		for _, head := range g.heads {
			if head == asked.Head {
				refuse(http.StatusUnprocessableEntity, "A pull request already exists")
				return
			}
		}
		pull := github.Pull{Number: len(g.pulls) + 1, Title: asked.Title, State: "open"}
		pull.URL = "https://github.test/pull/" + strconv.Itoa(pull.Number)
		pull.Head.Repo.Name = Name
		pull.Head.SHA, pull.Base.Ref = g.Branches()[asked.Head], asked.Base
		g.pulls = append(g.pulls, pull)
		g.heads[pull.Number], g.bodies[pull.Number] = asked.Head, asked.Body
		answer(http.StatusCreated, pull)
	case scan(path, "/pulls/%d", &id) && id <= len(g.pulls):
		pull := g.pulls[id-1]
		pull.Base.SHA = g.Branches()["main"]
		answer(http.StatusOK, pull)
	case strings.HasPrefix(path, "/compare/"):
		one, other, _ := strings.Cut(strings.TrimPrefix(path, "/compare/"), "...")
		answer(http.StatusOK, map[string]any{"merge_base_commit": map[string]string{"sha": g.git(g.dir(), "merge-base", one, other)}})
	case path == "/issues/comments":
		answer(http.StatusOK, page(g.comments, r.URL.Query()))
	case scan(path, "/issues/%d/comments", &id):
		var asked struct{ Body string }
		_ = json.NewDecoder(r.Body).Decode(&asked)
		made := github.Comment{ID: int64(len(g.comments) + 1), Body: asked.Body, Association: "NONE", Created: time.Now()}
		made.Updated = made.Created
		made.User.Type, made.User.Login = "Bot", Bot
		if g.renamed {
			made.User.Login = "other[bot]"
		}
		g.comments = append(g.comments, made)
		answer(http.StatusCreated, made)
	default:
		refuse(http.StatusNotFound, "Not Found")
	}
}

// page returns one page of the comments since a time, newest first.
func page(comments []github.Comment, query url.Values) []github.Comment {
	since, _ := time.Parse(time.RFC3339, query.Get("since"))
	size, _ := strconv.Atoi(query.Get("per_page"))
	number, _ := strconv.Atoi(query.Get("page"))
	found := slices.DeleteFunc(slices.Clone(comments), func(c github.Comment) bool { return c.Updated.Before(since) })
	slices.Reverse(found)
	from := min((number-1)*size, len(found))
	return found[from:min(from+size, len(found))]
}

// scan reports whether a path is of the given form, with one number.
func scan(path, form string, number *int) bool {
	_, err := fmt.Sscanf(path, form, number)
	return err == nil && fmt.Sprintf(form, *number) == path
}
