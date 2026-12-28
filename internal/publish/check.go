// Package publish puts a change on GitHub: it has a head checked, reads the
// verdict, opens the pull request, and lands what the project lets it. Everything that
// GitHub or a change says is treated as hostile text.
package publish

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/davecarr1024/denden/internal/github"
)

const (
	// workflow is the check that main requires.
	workflow = ".github/workflows/presubmit.yml"
	// checks is how often one head is checked, if runs end without a verdict.
	checks = 3
	// runStarts is how long GitHub may take to start the run of a new branch.
	runStarts = 10 * time.Minute
	// branchShows is how long a check waits for a branch that it finds missing,
	// because GitHub can show a pushed branch late.
	branchShows = 10 * time.Minute
	// unseenBranch is what a task waits for while GitHub does not show a branch.
	// A check also reads it in its earlier attempts, to tell how long it has
	// waited.
	unseenBranch = "GitHub to show the pushed branch"
)

// ErrNoRun says that GitHub started no run for a head, however often it was
// given the chance. Waiting longer would never end.
var ErrNoRun = errors.New("GitHub started no run of the check")

// checkRef names the branch that starts one run of the check on a head. Only a
// new branch starts a new run.
func checkRef(commit string, try int) string {
	ref := "presubmit/denden-" + commit
	if try > 1 {
		ref += fmt.Sprintf("-%d", try)
	}
	return ref
}

// Verdict is what GitHub says about a head.
type Verdict struct {
	Passed bool
	// Log says why the check failed. It is empty if it passed.
	Log string
	URL string
}

// checkRuns lists the runs of the check on a commit.
func checkRuns(ctx context.Context, hub github.Client, commit string) ([]github.Run, error) {
	runs, err := hub.Runs(ctx, commit)
	return slices.DeleteFunc(runs, func(run github.Run) bool {
		path, _, _ := strings.Cut(run.Path, "@")
		return path != workflow
	}), err
}

// Check looks once at the check of a head that is on its first check branch. It
// returns nothing while there is no verdict yet. A run that ended without
// judging the change, such as a cancelled one, is started again a bounded number
// of times, as is one that GitHub did not start in a while. Looking again is
// always safe.
func Check(ctx context.Context, hub github.Client, commit string, now time.Time) (*Verdict, error) {
	runs, err := checkRuns(ctx, hub, commit)
	if err != nil {
		return nil, err
	}
	// A success counts, whichever branch started it.
	for _, run := range runs {
		if run.Status == "completed" && run.Conclusion == "success" {
			return &Verdict{Passed: true, URL: run.URL}, nil
		}
	}
	// Find the newest check branch that exists.
	try := 1
	for ; try < checks; try++ {
		_, found, err := hub.Branch(ctx, checkRef(commit, try+1))
		if err != nil {
			return nil, err
		}
		if !found {
			break
		}
	}
	ref := checkRef(commit, try)
	at := slices.IndexFunc(runs, func(run github.Run) bool { return run.Branch == ref })
	if at < 0 {
		made, known, err := hub.BranchMade(ctx, ref)
		switch {
		case err != nil || !known || now.Sub(made) < runStarts:
			return nil, err
		case try < checks:
			return nil, hub.CreateBranch(ctx, checkRef(commit, try+1), commit)
		}
		return nil, ErrNoRun
	}
	if runs[at].Status != "completed" {
		return nil, nil
	}
	run := runs[at]
	jobs, err := hub.Jobs(ctx, run.ID)
	if err != nil {
		return nil, err
	}
	failed := failedJobs(jobs)
	// A run that was cancelled or never got going says nothing about the change.
	if (run.Conclusion != "failure" || outside(failed)) && try < checks {
		return nil, hub.CreateBranch(ctx, checkRef(commit, try+1), commit)
	}
	log, err := failureLog(ctx, hub, run, failed)
	if err != nil {
		return nil, err
	}
	return &Verdict{Log: log, URL: run.URL}, nil
}
