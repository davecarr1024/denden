// Package scripts_test runs the scripts that review and land a change, against
// local repositories and a stand-in for GitHub.
package scripts_test

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

const branch = "a-change"

// Not parallel, because it changes this process's environment.
func TestFixtureIgnoresInheritedGit(t *testing.T) {
	index := filepath.Join(t.TempDir(), "index")
	t.Setenv("GIT_INDEX_FILE", index)

	newRepo(t)

	if _, err := os.Stat(index); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the fixture wrote the caller's index: %v", err)
	}
}

func TestSubmitRefuses(t *testing.T) {
	t.Parallel()
	const none = "has no open pull request to main"
	tests := map[string]struct {
		change func(*pull)
		want   string
	}{
		"a closed pull request":            {func(p *pull) { p.State = "closed" }, none},
		"a pull request with another head": {func(p *pull) { p.Head.SHA = strings.Repeat("0", 40) }, "is not the head of pull request 7"},
		"a pull request to another branch": {func(p *pull) { p.Base.Ref = "other" }, none},
		"a pull request of another branch": {func(p *pull) { p.Head.Ref = "other" }, none},
		"a pull request from a fork":       {func(p *pull) { p.Head.Repo.Name = "fork/denden" }, none},
		"a draft":                          {func(p *pull) { p.Draft = true }, "pull request 7 is a draft"},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := newRepo(t)
			p := r.pull()
			test.change(&p)
			r.github("pulls", []pull{p})

			out, ok := r.submit()

			r.expectRefused(out, ok, test.want)
			r.expectNotChecked()
		})
		t.Run(name+", since the check began", func(t *testing.T) {
			t.Parallel()
			r := newRepo(t)
			p := r.pull()
			test.change(&p)
			r.github("later", []pull{p})
			r.writeGitHub("during-check", `cp "$GITHUB/later.json" "$GITHUB/pulls.json"`)

			out, ok := r.submit()

			r.expectRefused(out, ok, test.want)
		})
	}

	t.Run("main even when a tag has the same name", func(t *testing.T) {
		t.Parallel()
		r := newRepo(t)
		r.git("switch", "-q", "main")
		r.git("tag", "main")

		out, ok := r.submit()

		r.expectRefused(out, ok, "check out the pull request branch")
		r.expectNotChecked()
	})

	for name, body := range map[string]string{
		"a pull request without verdicts":   "It is good.",
		"one that leaves out a rule":        "- small-steps: pass\n- said: pass\n- the rest: pass",
		"one that only names a rule":        "- small-steps: pass\n- said: pass\n- waits is a rule that others may pass over",
		"one with a verdict in another row": "| small-steps | waits | said |\n| pass | pass | pass |",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := newRepo(t)
			p := r.pull()
			p.Body = body
			r.github("pulls", []pull{p})

			out, ok := r.submit()

			r.expectRefused(out, ok, "the pull request gives no verdict on")
			r.expectNotChecked()
		})
	}

	for name, body := range map[string]string{
		"a break of the invariant":      "- small-steps: fail\n- waits: pass\n- said: pass",
		"a break of a rule that blocks": "- small-steps: pass\n- waits: fail\n- said: pass",
		"a break beside another answer": "- small-steps: pass\n- waits: pass\n- waits: fail\n- said: pass",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := newRepo(t)
			p := r.pull()
			p.Body = body
			r.github("pulls", []pull{p})

			out, ok := r.submit()

			r.expectRefused(out, ok, "which blocks it")
			r.expectNotChecked()
		})
	}

	t.Run("a change if main names no rules", func(t *testing.T) {
		t.Parallel()
		r := newRepo(t)
		r.git("switch", "-q", "main")
		r.write(".denden/invariants.json", "{}")
		r.git("commit", "-q", "-am", "no rules")
		r.git("push", "-q", "origin", "main")
		r.git("switch", "-q", branch)
		r.git("rebase", "-q", "main")
		r.git("push", "-q", "-f", "origin", branch)
		r.base, r.commit = r.git("rev-parse", "main"), r.git("rev-parse", "HEAD")
		r.github("pulls", []pull{r.pull()})

		out, ok := r.submit()

		r.expectRefused(out, ok, "main names no rules")
		r.expectNotChecked()
	})

	t.Run("when origin has two push addresses", func(t *testing.T) {
		t.Parallel()
		r := newRepo(t)
		const first, second = address, "git@github.com:dave/other.git"
		r.git("clone", "--quiet", "--bare", r.bare("denden"), r.bare("other"))
		for _, address := range []string{first, second} {
			r.git("remote", "set-url", "--add", "--push", "origin", address)
		}

		out, ok := r.submit()

		r.expectRefused(out, ok, "origin must have one push URL")
		if strings.Contains(out, first) || strings.Contains(out, second) {
			t.Error("the refusal printed a push address")
		}
		if calls := r.read("calls"); calls != "" {
			t.Errorf("called GitHub before checking the push addresses:\n%s", calls)
		}
		if r.git("ls-remote", "--heads", second) != r.git("ls-remote", "--heads", first) {
			t.Error("the second repository has different branches")
		}
	})

	t.Run("when origin fetches from another address than it pushes to", func(t *testing.T) {
		t.Parallel()
		r := newRepo(t)
		const mirror = "git@github.com:mirror/denden.git"
		r.git("init", "-q", "--bare", "-b", "main", filepath.Join(r.dir, "github.com", "mirror", "denden.git"))
		// The mirror lags behind: it has main, but not yet the branch.
		r.git("push", "-q", mirror, r.base+":refs/heads/main")
		r.git("remote", "set-url", "origin", mirror)
		r.git("remote", "set-url", "--push", "origin", address)

		out, ok := r.submit()

		expectFailure(t, out, ok, "origin must fetch from the address it pushes to")
		if strings.Contains(out, "git@") {
			t.Error("the refusal printed an address")
		}
		if calls := r.read("calls"); calls != "" {
			t.Errorf("called GitHub before checking the addresses:\n%s", calls)
		}
		r.git("remote", "set-url", "origin", address)
		r.expectRefs(map[string]string{"main": r.base, branch: r.commit})
	})

	t.Run("when GitHub does not answer", func(t *testing.T) {
		t.Parallel()
		r := newRepo(t)
		r.remove("pulls")

		out, ok := r.submit()

		r.expectRefused(out, ok, "GitHub did not say which pull requests are open")
		r.expectNotChecked()
	})

	t.Run("a commit that failed GitHub's check", func(t *testing.T) {
		t.Parallel()
		r := newRepo(t)
		r.github("runs", runs(r.commit, "failure"))

		out, ok := r.submit()

		r.expectRefused(out, ok, "GitHub's check ended with: failure")
	})

	t.Run("a successful check of another commit on the same branch", func(t *testing.T) {
		t.Parallel()
		r := newRepo(t)
		r.github("runs", runs(r.base, "success"))
		r.github("later", runs(r.commit, "failure"))
		r.writeGitHub("during-check", `cp "$GITHUB/later.json" "$GITHUB/runs.json"`)

		out, ok := r.submit()

		r.expectRefused(out, ok, "GitHub's check ended with: failure")
	})

	t.Run("a commit that failed another run of the check", func(t *testing.T) {
		t.Parallel()
		r := newRepo(t)
		r.github("runs", runs(r.commit, "success", "failure"))

		out, ok := r.submit()

		r.expectRefused(out, ok, "GitHub's check ended with: failure")
	})

	t.Run("when main moved during the check", func(t *testing.T) {
		t.Parallel()
		r := newRepo(t)
		other := r.commitOn(r.base, r.base)
		r.writeGitHub("during-check", "git push -q origin "+other+":refs/heads/main")

		out, ok := r.submit()

		expectFailure(t, out, ok, "failed to push")
		r.expectRefs(map[string]string{"main": other, branch: r.commit})
	})

	t.Run("when main disappears during the check", func(t *testing.T) {
		t.Parallel()
		r := newRepo(t)
		r.writeGitHub("during-check", "git -C ../github.com/dave/denden.git update-ref -d refs/heads/main")

		out, ok := r.submit()

		expectFailure(t, out, ok, "failed to push")
		r.expectRefs(map[string]string{branch: r.commit})
	})

	t.Run("a temporary branch that already exists", func(t *testing.T) {
		t.Parallel()
		r := newRepo(t)
		r.stub("od", "echo 0123")
		taken := "presubmit/" + r.commit[:12] + "-0123"
		for at, want := range map[string]string{r.commit: "already exists", r.base: "could not create the temporary branch"} {
			r.git("push", "-q", "--force", "origin", at+":refs/heads/"+taken)

			out, ok := r.submit()

			expectFailure(t, out, ok, want)
			r.expectRefs(map[string]string{"main": r.base, branch: r.commit, taken: at})
		}
	})
}

func TestSubmitLands(t *testing.T) {
	t.Parallel()

	t.Run("the exact commit, and deletes the merged branch", func(t *testing.T) {
		t.Parallel()
		r := newRepo(t)

		out, ok := r.submit()

		expectSuccess(t, out, ok)
		r.expectRefs(map[string]string{"main": r.commit})
	})

	t.Run("what Denden alone wrote without verdicts on the pull request", func(t *testing.T) {
		t.Parallel()
		r := newRepo(t)
		r.git("commit", "-q", "--amend", "--no-edit", "--author", "Denden <denden@example.invalid>")
		r.git("push", "-q", "-f", "origin", branch)
		r.commit = r.git("rev-parse", "HEAD")
		r.github("runs", runs(r.commit, "success"))
		p := r.pull()
		p.Body = ""
		r.github("pulls", []pull{p})

		out, ok := r.submit()

		expectSuccess(t, out, ok)
		r.expectRefs(map[string]string{"main": r.commit})
	})

	// Another run of the same commit starts out green or queued, and the one for
	// the temporary branch may not be listed yet.
	for name, first := range map[string][]string{
		"only after another run has finished too": {"success", ""},
		"only after its own run has appeared":     {"none", "success"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := newRepo(t)
			r.github("runs", runs(r.commit, first...))
			r.github("later", runs(r.commit, "success", "success"))
			r.writeGitHub("during-check", `git ls-remote origin refs/heads/main >>"$GITHUB/main-during-check"
[ "$(wc -l <"$GITHUB/main-during-check")" -lt 3 ] || cp "$GITHUB/later.json" "$GITHUB/runs.json"`)

			out, ok := r.submit()

			expectSuccess(t, out, ok)
			want := strings.Repeat(r.base+"\trefs/heads/main\n", 4)
			if got := r.read("main-during-check"); got != want {
				t.Errorf("main during each look at the runs is:\n%swant:\n%s", got, want)
			}
			r.expectRefs(map[string]string{"main": r.commit})
		})
	}

	t.Run("without a second check of what Denden published", func(t *testing.T) {
		t.Parallel()
		r := newRepo(t)
		checked := "presubmit/denden-" + r.commit
		r.git("push", "-q", "origin", r.commit+":refs/heads/"+checked)
		// The fake gives a run without a branch the first one that it finds.
		r.github("runs", runs(r.commit, "success"))
		r.writeGitHub("during-check", `git ls-remote origin 'refs/heads/presubmit/*' >>"$GITHUB/refs"`)

		out, ok := r.submit()

		expectSuccess(t, out, ok)
		if got := r.read("refs"); strings.Contains(got, "presubmit/"+r.commit[:12]) {
			t.Errorf("another check was started:\n%s", got)
		}
		r.expectRefs(map[string]string{"main": r.commit, checked: r.commit})
	})

	t.Run("only on the check that Denden's branch passed", func(t *testing.T) {
		t.Parallel()
		r := newRepo(t)
		checked := "presubmit/denden-" + r.commit
		r.git("push", "-q", "origin", r.commit+":refs/heads/"+checked)
		r.github("runs", runs(r.commit, "success"))
		// For a while, GitHub lists only the run of another branch.
		r.github("other", runs(r.commit, "none", "success"))
		r.github("both", runs(r.commit, "success", "success"))
		r.writeGitHub("during-check", `git ls-remote origin refs/heads/main >>"$GITHUB/main-during-check"
[ "$(wc -l <"$GITHUB/main-during-check")" -lt 3 ] && now=other || now=both
cp "$GITHUB/$now.json" "$GITHUB/runs.json"`)

		out, ok := r.submit()

		expectSuccess(t, out, ok)
		want := strings.Repeat(r.base+"\trefs/heads/main\n", 4)
		if got := r.read("main-during-check"); got != want {
			t.Errorf("main during each look at the runs is:\n%swant:\n%s", got, want)
		}
		r.expectRefs(map[string]string{"main": r.commit, checked: r.commit})
	})

	t.Run("and warns about a temporary branch that has moved on", func(t *testing.T) {
		t.Parallel()
		r := newRepo(t)
		later := r.commitOn(r.commit, r.commit)
		r.writeGitHub("during-check", `git push -q origin `+later+`:"refs/heads/$REF"; echo "$REF" >"$GITHUB/ref"`)

		out, ok := r.submit()

		expectSuccess(t, out, ok)
		ref := strings.TrimSpace(r.read("ref"))
		if want := "warning: the temporary branch " + ref + " was not deleted"; !strings.Contains(out, want) {
			t.Errorf("want %q in:\n%s", want, out)
		}
		r.expectRefs(map[string]string{"main": r.commit, ref: later})
	})

	t.Run("and keeps a branch until GitHub shows it as merged", func(t *testing.T) {
		t.Parallel()
		r := newRepo(t)
		r.github("pull", map[string]bool{"merged": false})
		out, ok := r.submit()
		expectFailure(t, out, ok, "so "+branch+" was kept")
		r.expectRefs(map[string]string{"main": r.commit, branch: r.commit})

		// The same commit again finishes the work, also when main has moved on.
		r.github("pull", map[string]bool{"merged": true})
		p := r.pull()
		p.State = "closed"
		r.github("pulls", []pull{p})
		next := r.commitOn(r.commit, r.commit)
		r.git("push", "-q", "origin", next+":refs/heads/main")
		out, ok = r.submit()

		expectSuccess(t, out, ok)
		r.expectRefs(map[string]string{"main": next})

		// And once more finds the branch gone.
		out, ok = r.submit()

		expectSuccess(t, out, ok)
		r.expectRefs(map[string]string{"main": next})
	})

	t.Run("and keeps a branch that has moved on", func(t *testing.T) {
		t.Parallel()
		r := newRepo(t)
		later := r.commitOn(r.commit, r.commit)
		r.git("push", "-q", "origin", later+":refs/heads/"+branch)

		for range 2 { // Running it again must not delete the newer work either.
			out, ok := r.submit()

			expectFailure(t, out, ok, branch+" was kept: it has moved on")
			r.expectRefs(map[string]string{"main": r.commit, branch: later})
		}
	})

	t.Run("in a clone that does not fetch main", func(t *testing.T) {
		t.Parallel()
		r := newRepo(t)
		r.fetchOnlyBranch()
		r.git("update-ref", "-d", "refs/remotes/origin/main")

		out, ok := r.submit()

		expectSuccess(t, out, ok)
		r.expectRefs(map[string]string{"main": r.commit})
	})

	t.Run("nothing when the commit on main has no pull request", func(t *testing.T) {
		t.Parallel()
		r := newRepo(t)
		r.git("reset", "-q", "--hard", r.base)

		out, ok := r.submit()

		expectSuccess(t, out, ok)
		if !strings.Contains(out, "nothing to submit") {
			t.Errorf("want nothing to submit:\n%s", out)
		}
		r.expectRefs(map[string]string{"main": r.base, branch: r.commit})
	})
}

// TestOriginAddress posts a report, which needs the repository's name but none
// of its contents.
func TestOriginAddress(t *testing.T) {
	t.Parallel()

	for _, url := range []string{
		address,
		"https://github.com/dave/denden.git",
		"https://user:secret@github.com/dave/denden",
		"ssh://git@github.com/dave/denden.git",
	} {
		t.Run("accepts "+url, func(t *testing.T) {
			t.Parallel()
			r := newRepo(t)
			r.git("remote", "set-url", "origin", url)

			out, ok := r.review("POST=/dev/null")

			expectSuccess(t, out, ok)
		})
	}

	for name, url := range map[string]string{
		"a local path":               "/srv/secret/github.com/dave/denden.git",
		"a relative path":            "secret/github.com/dave/denden.git",
		"a file":                     "file:///secret/github.com/dave/denden.git",
		"a path on another host":     "https://user:secret@example.com/github.com/dave/denden.git",
		"github.com as a user":       "https://github.com@secret.example.com/dave/denden.git",
		"github.com after the host":  "https://secret.example.com?@github.com/dave/denden.git",
		"a longer host":              "https://github.com.secret.example.com/dave/denden.git",
		"another host over SSH":      "git@secret.example.com:github.com/dave/denden.git",
		"an address Git rewrites to": "https://github.com/secret/denden.git",
	} {
		t.Run("refuses "+name, func(t *testing.T) {
			t.Parallel()
			r := newRepo(t)
			r.git("remote", "set-url", "origin", url)
			if name == "an address Git rewrites to" {
				r.git("config", "url./srv/github.com/.insteadOf", "https://github.com/")
			}

			out, ok := r.review("POST=/dev/null")

			expectFailure(t, out, ok, "origin is not a repository on GitHub")
			if strings.Contains(out, "secret") {
				t.Errorf("the refusal printed the address:\n%s", out)
			}
			if calls := r.read("calls"); calls != "" {
				t.Errorf("called GitHub:\n%s", calls)
			}
		})
	}
}

func TestReview(t *testing.T) {
	t.Parallel()

	t.Run("covers each commit and what is staged, but not what main gained", func(t *testing.T) {
		t.Parallel()
		r := newRepo(t)
		r.git("rm", "-q", "change.txt")
		r.git("commit", "-q", "-m", "take it back")
		r.write("staged.txt", "staged\n")
		r.git("add", "staged.txt")
		r.write("unstaged.txt", "unstaged\n")
		r.write("gained.txt", "gained\n")
		r.git("push", "-q", "origin", r.commitOn(r.base, r.commit)+":refs/heads/main")

		out, ok := r.review()

		expectSuccess(t, out, ok)
		reviewed := r.read("reviewed")
		for _, want := range []string{"    change\n", "+changed", "    take it back\n", "-changed", "+staged"} {
			if strings.Count(reviewed, want) != 1 {
				t.Errorf("want %q once in the reviewed changes:\n%s", want, reviewed)
			}
		}
		if n := strings.Count(reviewed, "diff --git"); n != 3 {
			t.Errorf("%d changes to files reviewed, want 3:\n%s", n, reviewed)
		}
		r.expectNotPosted()
	})

	t.Run("compares with main in a clone that does not fetch it", func(t *testing.T) {
		t.Parallel()
		r := newRepo(t)
		// main has the branch's commit, but the clone still remembers the old one.
		r.git("push", "-q", "origin", r.commit+":refs/heads/main")
		r.fetchOnlyBranch()
		r.git("update-ref", "refs/remotes/origin/main", r.base)
		r.write("staged.txt", "staged\n")
		r.git("add", "staged.txt")

		out, ok := r.review()

		expectSuccess(t, out, ok)
		if got := r.read("reviewed"); strings.Contains(got, "+changed") || !strings.Contains(got, "+staged") {
			t.Errorf("want only what main does not have:\n%s", got)
		}
	})

	t.Run("covers a change on main that a merge took out", func(t *testing.T) {
		t.Parallel()
		r := newRepo(t)
		r.git("switch", "-q", "-c", "other", r.base)
		r.write("fixed.txt", "fixed on main\n")
		r.git("add", "fixed.txt")
		r.git("commit", "-q", "-m", "fix")
		r.git("push", "-q", "origin", "HEAD:refs/heads/main")
		r.git("switch", "-q", branch)
		r.git("merge", "-q", "-s", "ours", "-m", "merge", "other")

		out, ok := r.review()

		expectSuccess(t, out, ok)
		if got := r.read("reviewed"); !strings.Contains(got, "-fixed on main") {
			t.Errorf("the missing fix should be reviewed:\n%s", got)
		}
	})

	t.Run("covers commits that cancel out", func(t *testing.T) {
		t.Parallel()
		r := newRepo(t)
		r.git("revert", "--no-edit", "HEAD")

		out, ok := r.review()

		expectSuccess(t, out, ok)
		if reviewed := r.read("reviewed"); !strings.Contains(reviewed, "+changed") || !strings.Contains(reviewed, "-changed") {
			t.Errorf("both commits should be reviewed:\n%s", reviewed)
		}
	})

	t.Run("covers staged changes without a commit", func(t *testing.T) {
		t.Parallel()
		r := newRepo(t)
		r.git("reset", "-q", "--soft", r.base)

		out, ok := r.review()

		expectSuccess(t, out, ok)
		if reviewed := r.read("reviewed"); !strings.Contains(reviewed, "+changed") {
			t.Errorf("the staged change should be reviewed:\n%s", reviewed)
		}
	})

	t.Run("has nothing to do when nothing differs from main", func(t *testing.T) {
		t.Parallel()
		r := newRepo(t)
		r.git("reset", "-q", "--hard", r.base)

		out, ok := r.review()

		expectFailure(t, out, ok, "nothing differs from main")
	})

	t.Run("stops a reviewer that hangs", func(t *testing.T) {
		t.Parallel()
		r := newRepo(t)
		r.writeGitHub("hang", "")

		out, ok := r.make([]string{"DENDEN_REVIEW_LIMIT=1s"}, "review")

		expectFailure(t, out, ok, "Codex did not finish in 1s")
	})

	for _, signal := range []syscall.Signal{syscall.SIGINT, syscall.SIGTERM} {
		t.Run("stops the reviewer on "+signal.String(), func(t *testing.T) {
			t.Parallel()
			r := newRepo(t)
			r.writeGitHub("hang", "")
			// A shell cannot trap a signal that was ignored when it started.
			cmd := r.command("env", "--default-signal=INT,TERM", "scripts/review.sh")
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			var reviewer int
			eventually(t, "the reviewer to start", func() bool {
				data, _ := os.ReadFile(filepath.Join(r.dir, "github", "reviewer"))
				reviewer, _ = strconv.Atoi(strings.TrimSpace(string(data)))
				return reviewer > 0
			})
			t.Cleanup(func() { _ = syscall.Kill(reviewer, syscall.SIGKILL) })

			if err := cmd.Process.Signal(signal); err != nil {
				t.Fatal(err)
			}

			_ = cmd.Wait()
			if code := cmd.ProcessState.ExitCode(); code != 130 {
				t.Errorf("exit code %d, want 130", code)
			}
			eventually(t, "the reviewer to stop", func() bool {
				return errors.Is(syscall.Kill(reviewer, 0), syscall.ESRCH)
			})
		})
	}

	t.Run("does not ask for a review without the notes", func(t *testing.T) {
		t.Parallel()
		r := newRepo(t)
		notes := filepath.Join(r.dir, "notes")
		r.writeFile("notes", "A finding.\n", 0o600)
		// The notes go after the script has looked for them.
		mktemp, err := exec.LookPath("mktemp")
		if err != nil {
			t.Fatal(err)
		}
		r.stub("mktemp", `rm -f "$NOTES"; exec `+mktemp+` "$@"`)

		out, ok := r.make([]string{"NOTES=" + notes}, "review")

		expectFailure(t, out, ok, notes)
		if _, err := os.Stat(filepath.Join(r.dir, "github", "reviewed")); err == nil {
			t.Errorf("Codex was asked to review:\n%s", out)
		}
	})

	t.Run("gives the reviewer the notes", func(t *testing.T) {
		t.Parallel()
		r := newRepo(t)
		r.writeFile("notes", "A finding.\n", 0o600)

		out, ok := r.make([]string{"NOTES=" + filepath.Join(r.dir, "notes")}, "review")

		expectSuccess(t, out, ok)
		if prompt := r.read("prompt"); !strings.Contains(prompt, "A finding.") || strings.Contains(prompt, "not for Codex") {
			t.Errorf("the prompt should hold the notes and nothing given to make:\n%s", prompt)
		}
	})

	t.Run("puts a kept report on the pull request only when make is told to", func(t *testing.T) {
		t.Parallel()
		r := newRepo(t)
		r.writeGitHub("verdict", "NOT READY")
		r.write("first.txt", "first\n")
		r.git("add", "first.txt")
		tree := r.git("write-tree")
		r.writeGitHub("stage", "later\n")
		out, ok := r.review()
		expectFailure(t, out, ok, "did not end with READY")
		report := r.report()
		if got := r.read("reviewed"); strings.Contains(got, "+later") {
			t.Errorf("the review includes work staged after it started:\n%s", got)
		}
		if now := r.git("write-tree"); now == tree {
			t.Fatal("the reviewer did not move the index")
		}

		out, ok = r.make([]string{"POST=" + report}, "review")
		expectFailure(t, out, ok, "did not end with READY")
		r.expectNotPosted()

		out, ok = r.review("POST=" + report)

		expectSuccess(t, out, ok)
		want := "Review by Codex of the tree " + tree + ", against " + r.base + ".\n\nOne finding.\n\nNOT READY\n"
		if got := r.read("comment-7"); got != want {
			t.Errorf("the comment is %q, want %q", got, want)
		}
	})

	t.Run("posts nothing without an open pull request", func(t *testing.T) {
		t.Parallel()
		r := newRepo(t)
		r.github("pulls", []pull{})

		out, ok := r.review("POST=/dev/null")

		expectFailure(t, out, ok, "has no open pull request to main")
	})
}

// eventually waits for something that another process does.
func eventually(t *testing.T, what string, done func() bool) {
	t.Helper()
	for deadline := time.Now().Add(30 * time.Second); !done(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("gave up waiting for %s", what)
		}
	}
}

// address is where origin is, as far as the scripts know. A stand-in for ssh
// takes Git there, to a repository beside the clone.
const address = "git@github.com:dave/denden.git"

// bare is the path of one of dave's repositories.
func (r *repo) bare(name string) string {
	return filepath.Join(r.dir, "github.com", "dave", name+".git")
}

// pull is a pull request, as GitHub's API describes it.
type pull struct {
	Number int    `json:"number"`
	State  string `json:"state"`
	Draft  bool   `json:"draft"`
	Body   string `json:"body"`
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

// runs are the runs of the check on a commit. The first is for the temporary
// branch, and any others are for the pull request's. One with no conclusion is
// still queued, and "none" is not listed.
func runs(commit string, conclusions ...string) any {
	listed := []any{}
	for i, conclusion := range conclusions {
		if conclusion == "none" {
			continue
		}
		run := map[string]any{"id": i + 1, "head_sha": commit}
		if conclusion != "" {
			run["conclusion"] = conclusion
		}
		if i > 0 {
			run["head_branch"] = branch
		}
		listed = append(listed, run)
	}
	return map[string]any{"workflow_runs": listed}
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
	for _, dir := range []string{"work/scripts", "github", "bin", "home"} {
		if err := os.MkdirAll(filepath.Join(r.dir, dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"Makefile", "scripts/lib.sh", "scripts/submit.sh", "scripts/review.sh"} {
		contents, err := os.ReadFile(filepath.Join("..", "..", name))
		if err != nil {
			t.Fatal(err)
		}
		r.writeFile(filepath.Join("work", name), string(contents), 0o755)
	}
	if err := os.MkdirAll(filepath.Join(r.dir, "work/.denden"), 0o755); err != nil {
		t.Fatal(err)
	}
	r.write(".denden/invariants.json", `{"invariants": [{"name": "small-steps", "version": 1}], "rules": [
    {"name": "waits", "version": 1, "rank": "blocking"},
    {"name": "said", "version": 1, "rank": "should fix"}
]}`)
	r.git("init", "-q", "--bare", "-b", "main", r.bare("denden"))
	r.git("init", "-q", "-b", "main")
	r.git("remote", "add", "origin", address)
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
	r.github("runs", runs(r.commit, "success"))
	r.writeGitHub("calls", "")
	r.writeGitHub("verdict", "READY")
	return r
}

// verdicts is what a pull request says of the rules in the fixture's main.
const verdicts = "- `small-steps`: pass, it does one thing.\r\n- waits: unknown, nothing shows it.\r\n- said: fail, it guesses.\r\n"

// pull is the open pull request for the branch.
func (r *repo) pull() pull {
	p := pull{Number: 7, State: "open", Head: side{Ref: branch, SHA: r.commit}, Base: side{Ref: "main", SHA: r.base}, Body: verdicts}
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
	// A hook's GIT_INDEX_FILE or GIT_DIR would point the fixture's Git at the
	// caller's own repository.
	cmd.Env = slices.DeleteFunc(os.Environ(), func(setting string) bool {
		return strings.HasPrefix(setting, "GIT_")
	})
	cmd.Env = append(cmd.Env,
		"PATH="+filepath.Join(r.dir, "bin")+":"+stubs+":"+os.Getenv("PATH"),
		"GITHUB="+filepath.Join(r.dir, "github"),
		"XDG_DATA_HOME="+filepath.Join(r.dir, "home"),
		"NOTES=", "GH_REPO=fork/denden", "GH_HOST=example.com",
		"GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null",
		"GIT_SSH_COMMAND=ssh", "GIT_SSH_VARIANT=simple",
		"GIT_AUTHOR_NAME=test", "GIT_AUTHOR_EMAIL=test@example.com",
		"GIT_COMMITTER_NAME=test", "GIT_COMMITTER_EMAIL=test@example.com",
	)
	return cmd
}

// make runs a target, and returns what it printed and whether it succeeded.
func (r *repo) make(env []string, args ...string) (string, bool) {
	r.t.Helper()
	cmd := r.command("make", args...)
	cmd.Env = append(cmd.Env, env...)
	cmd.Stdin = strings.NewReader("this is not for Codex")
	out, err := cmd.CombinedOutput()
	return string(out), err == nil
}

func (r *repo) submit() (string, bool) {
	r.t.Helper()
	return r.make(nil, "submit")
}

func (r *repo) review(args ...string) (string, bool) {
	r.t.Helper()
	return r.make(nil, append([]string{"review"}, args...)...)
}

func (r *repo) git(args ...string) string {
	r.t.Helper()
	out, err := r.command("git", args...).CombinedOutput()
	if err != nil {
		r.t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// fetchOnlyBranch narrows what the clone fetches to the branch.
func (r *repo) fetchOnlyBranch() {
	r.t.Helper()
	r.git("config", "remote.origin.fetch", "+refs/heads/"+branch+":refs/remotes/origin/"+branch)
}

// commitOn makes a commit with this parent and the files of another commit.
func (r *repo) commitOn(parent, files string) string {
	r.t.Helper()
	return r.git("commit-tree", "-p", parent, "-m", "other", files+"^{tree}")
}

func (r *repo) writeFile(name, contents string, mode os.FileMode) {
	r.t.Helper()
	if err := os.WriteFile(filepath.Join(r.dir, name), []byte(contents), mode); err != nil {
		r.t.Fatal(err)
	}
}

func (r *repo) write(name, contents string) {
	r.t.Helper()
	r.writeFile(filepath.Join("work", name), contents, 0o644)
}

// stub replaces a command for this repository only.
func (r *repo) stub(name, script string) {
	r.t.Helper()
	r.writeFile(filepath.Join("bin", name), "#!/bin/sh\n"+script+"\n", 0o755)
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
	r.writeFile(filepath.Join("github", name), contents, 0o644)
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

func expectSuccess(t *testing.T, out string, ok bool) {
	t.Helper()
	if !ok {
		t.Fatalf("failed:\n%s", out)
	}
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
	if calls := r.read("calls"); strings.Contains(calls, "actions/workflows") {
		r.t.Errorf("GitHub was asked to check the commit:\n%s", calls)
	}
}

func (r *repo) expectNotPosted() {
	r.t.Helper()
	if calls := r.read("calls"); calls != "" {
		r.t.Errorf("a review alone called GitHub:\n%s", calls)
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
