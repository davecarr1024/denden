//go:build integration

package ask_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	planningv1 "github.com/davecarr1024/denden/gen/denden/planning/v1"
	proposalv1 "github.com/davecarr1024/denden/gen/denden/proposal/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/develop"
	"github.com/davecarr1024/denden/internal/planning"
	"github.com/davecarr1024/denden/internal/publish"
	"github.com/davecarr1024/denden/internal/testkit/githubtest"
	"github.com/davecarr1024/denden/internal/work"
)

const ringFile = "internal/ring/ring_test.go"

// ringFailed is a check's log that says these tests failed in the package of ringFile.
func ringFailed(tests ...string) string {
	return failing(tests...) + "FAIL\nFAIL\texample.com/p/internal/ring\t0.10s\n"
}

// unsteady is a planner whose changes are checked. The text of a request says how: "flaky"
// fails and then passes on the commit that it was made on, "aside" does so on a commit that
// is not on main, "two" passes on another commit than it failed on, "ordinary" only fails,
// and any other is not checked. A change that begins with "Repair" lands the commit that it
// was asked for at.
func unsteady(t *testing.T) *planner {
	t.Helper()
	p := plan(t, 9)
	p.hub = githubtest.New(t, map[string]string{
		"go.mod":    "module example.com/p\n\ngo 1.26\n",
		"docs/a.md": "a\n",
		ringFile:    "package ring\n\nfunc TestRing(t *testing.T) {}\n",
	})
	aside := p.hub.Aside()
	p.work(
		work.Implement(publish.CheckChange, "fake", "1", func(_ context.Context, _ *work.Task, in *changev1.CheckChangeRequest) (work.Result[*changev1.Checked], error) {
			out := &changev1.Checked{Head: in.Head, Result: changev1.Checked_RESULT_PASSED}
			switch in.Head.Base {
			case "fail":
				out.Result, out.Log = changev1.Checked_RESULT_FAILED, ringFailed("TestRing")
			case "both":
				out.Result, out.Log = changev1.Checked_RESULT_FAILED, ringFailed("TestOther", "TestRing")
			}
			return work.Return(out)
		}),
		work.Implement(develop.DevelopChange, "fake", "1", func(ctx context.Context, t *work.Task, in *changev1.DevelopChangeRequest) (work.Result[*changev1.Developed], error) {
			if strings.HasPrefix(in.Request.Text, "Repair") {
				return work.Return(opened(in.Request.Repository.Commit, true))
			}
			at := func(commit, base string) *changev1.Head {
				return &changev1.Head{Repository: &changev1.Repository{Name: githubtest.Name, Commit: commit}, Base: base}
			}
			first, second := at(in.Request.Repository.Commit, "fail"), at(in.Request.Repository.Commit, "pass")
			switch in.Request.Text {
			case "aside":
				first, second = at(aside, "fail"), at(aside, "pass")
			case "two":
				second = at(aside, "pass")
			case "ordinary":
				first, second = at(in.Request.Repository.Commit, "both"), nil
			case "flaky":
			default:
				first.Base, second = "quiet", nil
			}
			steps := work.NewPlan(ctx, t)
			var err error
			if first.Base != "quiet" {
				_, err = work.Outcome(steps, work.Step(steps, "check", publish.CheckChange, &changev1.CheckChangeRequest{Head: first}))
			}
			if err == nil && second != nil {
				_, err = work.Outcome(steps, work.Step(steps, "again", publish.CheckChange, &changev1.CheckChangeRequest{Head: second}))
			}
			if err != nil {
				return work.Result[*changev1.Developed]{}, err
			}
			if in.Request.Text == "ordinary" {
				// It ends as landed, so that the failed checks are all that there is to find.
				return work.Return(opened(in.Request.Repository.Commit, true))
			}
			return work.Return(&changev1.Developed{
				Checked: &changev1.Checked{Head: first, Result: changev1.Checked_RESULT_FAILED}, Rounds: 1,
				End: &changev1.Developed_Stopped_{Stopped: changev1.Developed_STOPPED_NOTHING_CHANGED},
			})
		}))
	return p
}

// found returns what the choice of this number was told went wrong.
func (p *planner) found(choice int) []*planningv1.Finding {
	p.t.Helper()
	p.chosen(choice)
	return p.choices()[choice-1].Record.Findings
}

func TestOneFailureByChanceIsFoundBehindManyLaterRequests(t *testing.T) {
	t.Parallel()
	p := unsteady(t)
	p.chooses(nil)
	p.submitAt(p.hub.Base, "github", "ask-1", "flaky")
	p.ended()
	for n := range 26 {
		p.submitAt(p.hub.Base, "den", fmt.Sprintf("ask-%d", n+100), "quiet")
	}
	p.ended()
	for n := range 3 {
		p.submitAt(p.hub.Base, "github", fmt.Sprintf("ask-%d", n+2), "ordinary")
	}
	p.ended()
	p.plans(p.hub.Base)

	found := p.found(1)
	if len(found) != 2 {
		t.Fatalf("found %v", found)
	}
	ring, other := found[0], found[1]
	slices.Sort(ring.Requests)
	if ring.What != "GitHub's check failed on TestRing" || !slices.Equal(ring.Requests, []string{"ask-1", "ask-2", "ask-3", "ask-4"}) ||
		!strings.HasPrefix(ring.Latest, "The test failed and then passed on the same version, so it fails by chance.") ||
		!strings.Contains(ring.Latest, "--- FAIL: TestRing") {
		t.Errorf("found first %v", ring)
	}
	if other.What != "GitHub's check failed on TestOther" || len(other.Requests) != 3 {
		t.Errorf("found then %v", other)
	}

	// A second look does not list a finished request again.
	p.tasks.lost.Store("List ask-1", true)
	p.later(25 * time.Hour)
	if found := p.found(2); len(found) != 2 {
		t.Errorf("found again %v", found)
	}
	if _, unused := p.tasks.lost.Load("List ask-1"); !unused {
		t.Error("a finished request was listed again")
	}

	// After three days it is forgotten, and what failed three times is not.
	p.later(48 * time.Hour)
	found = p.found(3)
	if len(found) != 2 || slices.ContainsFunc(found, func(f *planningv1.Finding) bool {
		return len(f.Requests) != 3 || strings.HasPrefix(f.Latest, "The test failed")
	}) {
		t.Errorf("found at last %v", found)
	}
}

func TestWhatIsNotCertainOrIsOverIsNotFound(t *testing.T) {
	t.Parallel()
	for name, one := range map[string]struct {
		origin, text string
		// after happens once the request has ended.
		after func(*planner)
	}{
		"three days later": {"github", "flaky", func(p *planner) { p.later(73 * time.Hour) }},
		"not on main":      {"github", "aside", nil},
		"the file changed": {"github", "flaky", func(p *planner) {
			p.hub.Commit(ringFile, "package ring\n\nfunc TestRing(t *testing.T) {} // steadier\n")
		}},
		"the test is gone": {"github", "flaky", func(p *planner) { p.hub.Commit(ringFile, "package ring\n") }},
		"private":          {"den", "flaky", nil},
		"different heads":  {"github", "two", nil},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			p := unsteady(t)
			p.chooses(nil)
			p.submitAt(p.hub.Base, one.origin, "ask-1", one.text)
			p.ended()
			if one.after != nil {
				one.after(p)
			}
			p.plans(p.hub.Base)
			if found := p.found(1); len(found) != 0 {
				t.Errorf("found %v", found)
			}
		})
	}
}

func TestAFailureByChanceIsNotTakenToBeOverWhileItsTestCannotBeRead(t *testing.T) {
	t.Parallel()
	p := unsteady(t)
	p.chooses(nil)
	p.submitAt(p.hub.Base, "github", "ask-1", "flaky")
	p.ended()
	// Else a failed review could be what the log tells of.
	p.judgedToday()
	p.local = t.TempDir()
	stop := p.plans(p.hub.Base)
	p.logged("could not serve every request")
	p.chosen(0)
	stop()
	p.local = ""
	p.plans(p.hub.Base)
	if found := p.found(1); len(found) != 1 {
		t.Errorf("found %v", found)
	}
}

// failFetches puts a git before the real one until the test ends, which fails each fetch
// that names this commit, and says this about it. After mend it fails no more. A test that
// calls this cannot run beside others.
func failFetches(t *testing.T, commit, said string) (mend func()) {
	t.Helper()
	git, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	broken := filepath.Join(dir, "broken")
	script := fmt.Sprintf(`#!/bin/sh
case " $* " in
*" fetch "*" %s "*)
	if [ -e '%s' ]; then
		echo "%s" >&2
		exit 128
	fi
	;;
esac
exec '%s' "$@"
`, commit, broken, said, git)
	if err := errors.Join(os.WriteFile(broken, nil, 0o600), os.WriteFile(filepath.Join(dir, "git"), []byte(script), 0o700)); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return func() {
		if err := os.Remove(broken); err != nil {
			t.Fatal(err)
		}
	}
}

// movedOn is a planner with a failure by chance on a commit that main has moved on from.
func movedOn(t *testing.T) (p *planner, failed string) {
	t.Helper()
	p = unsteady(t)
	p.chooses(nil)
	failed = p.hub.Base
	p.submitAt(failed, "github", "ask-1", "flaky")
	p.ended()
	p.hub.Commit("docs/a.md", "b\n")
	return p, failed
}

// Not parallel, because it changes where git is found.
func TestAFailureByChanceWhoseVersionCannotBeFetchedIsNoFinding(t *testing.T) {
	p, failed := movedOn(t)
	failFetches(t, failed, "fatal: git upload-pack: not our ref "+failed)
	p.plans(p.hub.Base)
	if found := p.found(1); len(found) != 0 {
		t.Errorf("found %v", found)
	}
	p.logged("the version that failed cannot be fetched")
}

// Not parallel, because it changes where git is found.
func TestADeskTriesAgainIfItCannotTellWhetherAVersionIsGone(t *testing.T) {
	for name, one := range map[string]struct {
		// main says that the fetches of main fail, and not those of the version that failed.
		main bool
		said string
	}{
		"not reached":      {false, "fatal: unable to access 'x': Could not resolve host: github.com"},
		"main is not read": {true, "fatal: git upload-pack: not our ref 0123"},
	} {
		t.Run(name, func(t *testing.T) {
			p, commit := movedOn(t)
			if one.main {
				commit = p.hub.Base
			}
			mend := failFetches(t, commit, one.said)
			// Else a failed review could be what the log tells of.
			p.judgedToday()
			p.plans(p.hub.Base)
			p.logged("could not serve every request")
			p.chosen(0)
			mend()
			if found := p.found(1); len(found) != 1 {
				t.Errorf("found %v", found)
			}
		})
	}
}

func TestRepairsOlderThanTheRecentWorkStillCount(t *testing.T) {
	t.Parallel()
	p := unsteady(t)
	p.work(work.Implement(planning.ChooseNext, "fake", "1", func(_ context.Context, _ *work.Task, in *planningv1.ChooseNextRequest) (work.Result[*planningv1.Choice], error) {
		p.mu.Lock()
		defer p.mu.Unlock()
		p.asked = append(p.asked, in)
		if len(in.Record.Findings) == 0 {
			return work.Return(&planningv1.Choice{Pick: &planningv1.Pick{Reason: "All is well."}})
		}
		return work.Return(&planningv1.Choice{
			Pick:   &planningv1.Pick{Reason: "It wastes work.", Piece: &planningv1.Piece{Aim: "It is steady.", Finding: in.Record.Findings[0].Id}},
			Change: &proposalv1.Step{Title: fmt.Sprintf("Repair %d", len(p.asked)), Text: "Do it."},
		})
	}))
	p.submitAt(p.hub.Base, "github", "ask-1", "flaky")
	p.ended()
	p.hub.Commit("docs/a.md", "steady\n")
	fix := p.hub.Base
	stop := p.plans(fix)
	p.changes(1)
	p.ended()

	// A repair that landed ends it, until it fails by chance again.
	p.later(25 * time.Hour)
	if found := p.found(2); len(found) != 0 {
		t.Errorf("found after the repair %v", found)
	}
	stop()
	p.submitAt(fix, "github", "ask-2", "flaky")
	p.ended()
	p.later(25 * time.Hour)
	stop = p.plans(fix)
	p.changes(2)
	p.ended()
	stop()

	for n := range 26 {
		p.submitAt(fix, "den", fmt.Sprintf("ask-%d", n+100), "quiet")
	}
	p.ended()
	p.submitAt(fix, "github", "ask-3", "flaky")
	p.ended()
	p.later(time.Hour)
	p.plans(fix)
	if found := p.found(4); len(found) != 0 {
		t.Errorf("offered after two repairs %v", found)
	}
	p.changes(2)
	repairs := 0
	for _, w := range p.choices()[3].Record.Recent {
		if w.Finding != "" {
			repairs++
		}
	}
	listed, err := p.real.Tasks.List(t.Context(), connect.NewRequest(&taskv1.ListRequest{Roots: true, IdPrefix: "unrepaired-"}))
	if err != nil {
		t.Fatal(err)
	}
	if repairs != 2 || len(listed.Msg.Tasks) != 1 {
		t.Errorf("knows of %d repairs, and asked for %v", repairs, listed.Msg.Tasks)
	}
}
