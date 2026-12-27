// Package scripts_test runs the scripts that review and land a change, against
// local repositories and a stand-in for GitHub.
package scripts_test

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const branch = "a-change"

func TestSubmitRefuses(t *testing.T) {
	t.Parallel()
	tests := map[string]struct {
		change func(*pull)
		want   string
	}{
		"a closed pull request":            {func(p *pull) { p.State = "closed" }, "is not the head of an open pull request"},
		"a pull request with a later head": {func(p *pull) { p.Head.SHA = strings.Repeat("0", 40) }, "is not the head of an open pull request"},
		"a pull request to another branch": {func(p *pull) { p.Base.Ref = "other" }, "is not the head of an open pull request"},
		"a pull request from a fork":       {func(p *pull) { p.Head.Repo.Name = "fork/denden" }, "is not the head of an open pull request"},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := newRepo(t)
			p := r.pull()
			test.change(&p)
			r.github("pulls", []pull{p})

			out, ok := r.run("submit.sh")

			r.expectRefused(out, ok, test.want)
			r.expectNotChecked()
		})
		t.Run(name+", since the check began", func(t *testing.T) {
			t.Parallel()
			r := newRepo(t)
			p := r.pull()
			test.change(&p)
			r.github("pulls-after-check", []pull{p})

			out, ok := r.run("submit.sh")

			r.expectRefused(out, ok, test.want)
		})
	}

	t.Run("a commit without a pull request", func(t *testing.T) {
		t.Parallel()
		r := newRepo(t)
		r.github("pulls", []pull{})

		out, ok := r.run("submit.sh")

		r.expectRefused(out, ok, "is not the head of an open pull request")
		r.expectNotChecked()
	})

	t.Run("when GitHub does not answer", func(t *testing.T) {
		t.Parallel()
		r := newRepo(t)
		r.remove("pulls")

		out, ok := r.run("submit.sh")

		r.expectRefused(out, ok, "GitHub did not list the pull requests")
		r.expectNotChecked()
	})

	t.Run("a commit that failed GitHub's check", func(t *testing.T) {
		t.Parallel()
		r := newRepo(t)
		r.github("runs", runs("failure"))

		out, ok := r.run("submit.sh")

		r.expectRefused(out, ok, "GitHub's check ended with: failure")
	})
}

func TestSubmitLands(t *testing.T) {
	t.Parallel()

	t.Run("the exact commit, and deletes the merged branch", func(t *testing.T) {
		t.Parallel()
		r := newRepo(t)

		out, ok := r.run("submit.sh")

		if !ok {
			t.Fatalf("submit.sh failed:\n%s", out)
		}
		r.expectRefs(map[string]string{"main": r.commit})
	})

	t.Run("and keeps a branch that GitHub does not show as merged", func(t *testing.T) {
		t.Parallel()
		r := newRepo(t)
		r.github("pull", map[string]bool{"merged": false})

		out, ok := r.run("submit.sh")

		expectFailure(t, out, ok, "so "+branch+" was kept")
		r.expectRefs(map[string]string{"main": r.commit, branch: r.commit})
	})

	t.Run("and keeps a branch that has moved on", func(t *testing.T) {
		t.Parallel()
		r := newRepo(t)
		later := r.git("commit-tree", "-p", "HEAD", "-m", "later", "HEAD^{tree}")
		r.git("push", "-q", "origin", later+":refs/heads/"+branch)

		out, ok := r.run("submit.sh")

		expectFailure(t, out, ok, "could not be deleted")
		r.expectRefs(map[string]string{"main": r.commit, branch: later})
	})
}

func TestReview(t *testing.T) {
	t.Parallel()

	t.Run("covers commits and staged changes, but not what main gained", func(t *testing.T) {
		t.Parallel()
		r := newRepo(t)
		r.write("staged.txt", "staged\n")
		r.git("add", "staged.txt")
		other := r.git("commit-tree", "-p", r.base, "-m", "other", r.commit+"^{tree}")
		r.git("push", "-q", "origin", other+":refs/heads/main")

		out, ok := r.run("review.sh")

		if !ok {
			t.Fatalf("review.sh failed:\n%s", out)
		}
		reviewed := r.read("reviewed")
		for _, want := range []string{"+++ b/change.txt", "+++ b/staged.txt"} {
			if !strings.Contains(reviewed, want) {
				t.Errorf("the reviewed changes lack %q:\n%s", want, reviewed)
			}
		}
		if n := strings.Count(reviewed, "diff --git"); n != 2 {
			t.Errorf("%d files reviewed, want 2:\n%s", n, reviewed)
		}
		if calls := r.read("calls"); calls != "" {
			t.Errorf("a review alone called GitHub: %s", calls)
		}
	})

	t.Run("has nothing to do when nothing differs from main", func(t *testing.T) {
		t.Parallel()
		r := newRepo(t)
		r.git("reset", "-q", "--hard", r.base)

		out, ok := r.run("review.sh")

		expectFailure(t, out, ok, "nothing differs from main")
	})

	t.Run("puts a kept report on the pull request when asked", func(t *testing.T) {
		t.Parallel()
		r := newRepo(t)
		r.writeGitHub("verdict", "NOT READY")
		out, ok := r.run("review.sh")
		expectFailure(t, out, ok, "did not end with READY")
		report := r.report()

		out, ok = r.run("review.sh", "POST="+report)

		if !ok {
			t.Fatalf("posting failed:\n%s", out)
		}
		tree := r.git("rev-parse", "HEAD^{tree}")
		want := "Review by Codex of the tree " + tree + ", against " + r.base + ".\n\nOne finding.\n\nNOT READY\n"
		if got := r.read("comment-7"); got != want {
			t.Errorf("the comment is %q, want %q", got, want)
		}
	})

	t.Run("posts nothing without an open pull request", func(t *testing.T) {
		t.Parallel()
		r := newRepo(t)
		r.github("pulls", []pull{})

		out, ok := r.run("review.sh", "POST=/dev/null")

		expectFailure(t, out, ok, "is not the head of an open pull request")
	})
}

// pull is a pull request, as GitHub's API describes it.
type pull struct {
	Number int    `json:"number"`
	State  string `json:"state"`
	Head   side   `json:"head"`
	Base   side   `json:"base"`
}

type side struct {
	Ref  string `json:"ref"`
	SHA  string `json:"sha"`
	Repo struct {
		Name string `json:"full_name"`
	} `json:"repo"`
}

func runs(conclusion string) any {
	return map[string]any{"workflow_runs": []any{
		map[string]any{"id": 1, "name": "presubmit", "conclusion": conclusion},
	}}
}

// repo is a clone with the real scripts, on a pushed branch that is one commit
// ahead of main, and a GitHub that has an open pull request for it and is ready
// to accept it.
type repo struct {
	t            *testing.T
	dir          string
	base, commit string
}

func newRepo(t *testing.T) *repo {
	t.Helper()
	r := &repo{t: t, dir: t.TempDir()}
	for _, dir := range []string{"work/scripts", "github", "home"} {
		if err := os.MkdirAll(filepath.Join(r.dir, dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"lib.sh", "submit.sh", "review.sh"} {
		script, err := os.ReadFile(filepath.Join("..", "..", "scripts", name))
		if err != nil {
			t.Fatal(err)
		}
		r.write(filepath.Join("scripts", name), string(script))
	}
	r.git("init", "-q", "--bare", "-b", "main", "../origin.git")
	r.git("init", "-q", "-b", "main")
	r.git("remote", "add", "origin", "../origin.git")
	r.git("add", ".")
	r.git("commit", "-q", "-m", "base")
	r.git("push", "-q", "origin", "main")
	r.base = r.git("rev-parse", "HEAD")
	r.git("switch", "-q", "-c", branch)
	r.write("change.txt", "changed\n")
	r.git("add", ".")
	r.git("commit", "-q", "-m", "change")
	r.git("push", "-q", "origin", branch)
	r.commit = r.git("rev-parse", "HEAD")

	r.github("pulls", []pull{r.pull()})
	r.github("pull", map[string]bool{"merged": true})
	r.github("runs", runs("success"))
	r.writeGitHub("calls", "")
	r.writeGitHub("verdict", "READY")
	return r
}

// pull is the open pull request for the branch.
func (r *repo) pull() pull {
	p := pull{Number: 7, State: "open", Head: side{Ref: branch, SHA: r.commit}, Base: side{Ref: "main", SHA: r.base}}
	p.Head.Repo.Name = "dave/denden"
	p.Base.Repo.Name = "dave/denden"
	return p
}

func (r *repo) command(name string, args ...string) *exec.Cmd {
	r.t.Helper()
	stubs, err := filepath.Abs("testdata/bin")
	if err != nil {
		r.t.Fatal(err)
	}
	cmd := exec.CommandContext(r.t.Context(), name, args...)
	cmd.Dir = filepath.Join(r.dir, "work")
	cmd.Env = append(os.Environ(),
		"PATH="+stubs+":"+os.Getenv("PATH"),
		"GITHUB="+filepath.Join(r.dir, "github"),
		"XDG_DATA_HOME="+filepath.Join(r.dir, "home"),
		"NOTES=", "POST=",
		"GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null",
		"GIT_AUTHOR_NAME=test", "GIT_AUTHOR_EMAIL=test@example.com",
		"GIT_COMMITTER_NAME=test", "GIT_COMMITTER_EMAIL=test@example.com",
	)
	return cmd
}

// run runs a script, and returns what it printed and whether it succeeded.
func (r *repo) run(script string, env ...string) (string, bool) {
	r.t.Helper()
	cmd := r.command("bash", filepath.Join("scripts", script))
	cmd.Env = append(cmd.Env, env...)
	out, err := cmd.CombinedOutput()
	return string(out), err == nil
}

func (r *repo) git(args ...string) string {
	r.t.Helper()
	out, err := r.command("git", args...).CombinedOutput()
	if err != nil {
		r.t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func (r *repo) write(name, contents string) {
	r.t.Helper()
	if err := os.WriteFile(filepath.Join(r.dir, "work", name), []byte(contents), 0o644); err != nil {
		r.t.Fatal(err)
	}
}

// github sets one of GitHub's answers.
func (r *repo) github(answer string, value any) {
	r.t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		r.t.Fatal(err)
	}
	r.writeGitHub(answer+".json", string(data))
}

func (r *repo) writeGitHub(name, contents string) {
	r.t.Helper()
	if err := os.WriteFile(filepath.Join(r.dir, "github", name), []byte(contents), 0o644); err != nil {
		r.t.Fatal(err)
	}
}

// remove makes GitHub fail instead of giving this answer.
func (r *repo) remove(answer string) {
	r.t.Helper()
	if err := os.Remove(filepath.Join(r.dir, "github", answer+".json")); err != nil {
		r.t.Fatal(err)
	}
}

func (r *repo) read(name string) string {
	r.t.Helper()
	data, err := os.ReadFile(filepath.Join(r.dir, "github", name))
	if err != nil {
		r.t.Fatal(err)
	}
	return string(data)
}

// report is the path of the one report that was kept.
func (r *repo) report() string {
	r.t.Helper()
	found, err := filepath.Glob(filepath.Join(r.dir, "home", "denden", "reviews", "*.md"))
	if err != nil || len(found) != 1 {
		r.t.Fatalf("kept reports are %v (%v), want one", found, err)
	}
	return found[0]
}

func expectFailure(t *testing.T, out string, ok bool, want string) {
	t.Helper()
	if ok || !strings.Contains(out, want) {
		t.Errorf("succeeded: %v, want a failure that says %q:\n%s", ok, want, out)
	}
}

// expectRefused expects that main and the branch are as they were, and that
// nothing temporary is left.
func (r *repo) expectRefused(out string, ok bool, want string) {
	r.t.Helper()
	expectFailure(r.t, out, ok, want)
	r.expectRefs(map[string]string{"main": r.base, branch: r.commit})
}

func (r *repo) expectNotChecked() {
	r.t.Helper()
	if calls := r.read("calls"); strings.Contains(calls, "actions/runs") {
		r.t.Errorf("GitHub was asked to check the commit:\n%s", calls)
	}
}

// expectRefs expects exactly these branches on GitHub.
func (r *repo) expectRefs(want map[string]string) {
	r.t.Helper()
	got := map[string]string{}
	for line := range strings.Lines(r.git("ls-remote", "--heads", "origin")) {
		commit, ref, _ := strings.Cut(strings.TrimSpace(line), "\t")
		got[strings.TrimPrefix(ref, "refs/heads/")] = commit
	}
	if len(got) != len(want) {
		r.t.Errorf("branches are %v, want %v", got, want)
	}
	for name, commit := range want {
		if got[name] != commit {
			r.t.Errorf("%s is at %q, want %q", name, got[name], commit)
		}
	}
}
