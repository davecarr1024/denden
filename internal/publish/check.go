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
	// FailedBefore is the address of a run that failed, if the head passed all
	// the same.
	FailedBefore string
}

// checkRuns lists the runs of the check on a commit.
func checkRuns(ctx context.Context, hub github.Client, commit string) ([]github.Run, error) {
	runs, err := hub.Runs(ctx, commit)
	return slices.DeleteFunc(runs, func(run github.Run) bool {
		path, _, _ := strings.Cut(run.Path, "@")
		return path != workflow
	}), err
}

// failedRun returns the address of a run that failed on the change itself, and
// not before anything could judge it. It returns "" if there is none.
func failedRun(ctx context.Context, hub github.Client, runs []github.Run) (string, error) {
	for _, run := range runs {
		if run.Status != "completed" || run.Conclusion != "failure" {
			continue
		}
		jobs, err := hub.Jobs(ctx, run.ID)
		if err != nil {
			return "", err
		}
		if !outside(failedJobs(jobs)) {
			return run.URL, nil
		}
	}
	return "", nil
}

// failedOn is the verdict of a run that failed on the change, in these jobs.
func failedOn(ctx context.Context, hub github.Client, run github.Run, broken []github.Job) (*Verdict, error) {
	log, err := failureLog(ctx, hub, run, broken)
	if err != nil {
		return nil, err
	}
	return &Verdict{Log: log, URL: run.URL}, nil
}

// failsAlready returns the verdict of a run that goes on although it can no longer
// pass. GitHub skips a job as soon as all jobs that it needs have ended and one of
// them failed. So the tests of packages and lint have said all that they will, and
// only the longest tests still run. A repair need not wait for those.
func failsAlready(ctx context.Context, hub github.Client, run github.Run) (*Verdict, error) {
	jobs, err := hub.Jobs(ctx, run.ID)
	if err != nil || !slices.ContainsFunc(jobs, func(job github.Job) bool { return job.Conclusion == "skipped" }) {
		return nil, err
	}
	// Those that still run have no conclusion, and a cancelled one judged nothing.
	broken := slices.DeleteFunc(jobs, func(job github.Job) bool { return job.Conclusion != "failure" })
	if len(broken) == 0 || outside(broken) {
		return nil, nil
	}
	return failedOn(ctx, hub, run, broken)
}

// Check looks once at the check of a head that is on its first check branch. It
// returns nothing while there is no verdict yet. A run that ended without
// judging the change, such as a cancelled one, is started again a bounded number
// of times, as is one that GitHub did not start in a while. So is the run at the
// address failed, which the caller wants to have run once more, unless the head
// has no runs left: then its verdict stands. Looking again is always safe.
func Check(ctx context.Context, hub github.Client, commit, failed string, now time.Time) (*Verdict, error) {
	runs, err := checkRuns(ctx, hub, commit)
	if err != nil {
		return nil, err
	}
	// A success counts, whichever branch started it.
	for _, run := range runs {
		if run.Status == "completed" && run.Conclusion == "success" {
			before, err := failedRun(ctx, hub, runs)
			if err != nil {
				return nil, err
			}
			return &Verdict{Passed: true, URL: run.URL, FailedBefore: before}, nil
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
	run := runs[at]
	if run.Status != "completed" {
		if run.URL == failed {
			return nil, nil // It can be run once more only when it has ended.
		}
		return failsAlready(ctx, hub, run)
	}
	// Once the next branch exists, its run is the newest, so this starts only one.
	if run.URL == failed && try < checks {
		return nil, hub.CreateBranch(ctx, checkRef(commit, try+1), commit)
	}
	jobs, err := hub.Jobs(ctx, run.ID)
	if err != nil {
		return nil, err
	}
	broken := failedJobs(jobs)
	// A run that was cancelled or never got going says nothing about the change.
	if (run.Conclusion != "failure" || outside(broken)) && try < checks {
		return nil, hub.CreateBranch(ctx, checkRef(commit, try+1), commit)
	}
	return failedOn(ctx, hub, run, broken)
}
