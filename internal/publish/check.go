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
	// quickWorkflow is the quick check, which never counts as the check.
	quickWorkflow = ".github/workflows/quick.yml"
	// quickStarts is how long GitHub may take to start a quick check. It is short,
	// because going on without one loses only time.
	quickStarts = 5 * time.Minute
	// quickLasts bounds the whole wait for a quick check, also if its run stalls or
	// GitHub does not say when its branch was made.
	quickLasts = 30 * time.Minute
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
	return runsOf(ctx, hub, commit, workflow)
}

// runsOf lists the runs of one workflow on a commit.
func runsOf(ctx context.Context, hub github.Client, commit, file string) ([]github.Run, error) {
	runs, err := hub.Runs(ctx, commit)
	return slices.DeleteFunc(runs, func(run github.Run) bool {
		path, _, _ := strings.Cut(run.Path, "@")
		return path != file
	}), err
}

// quickRef names the branch that starts the quick check of a head.
func quickRef(commit string) string { return "quick/denden-" + commit }

// Quick is what GitHub's quick check says about a head. It is no Verdict, so that
// nothing takes it for the check.
type Quick struct {
	Passed bool
	// NoVerdict says why there will be no verdict. It is empty if there is one.
	NoVerdict string
	// Log says why the quick check failed. It is empty otherwise.
	Log string
	URL string
}

// CheckQuick looks once at the quick check of a head that is on its quick branch.
// It returns nothing while that is to be waited for. No run is started again: the
// check judges the head in any case.
func CheckQuick(ctx context.Context, hub github.Client, commit string, now time.Time) (*Quick, error) {
	runs, err := runsOf(ctx, hub, commit, quickWorkflow)
	if err != nil {
		return nil, err
	}
	// A run of another branch at this commit is not the one that was asked for.
	runs = slices.DeleteFunc(runs, func(run github.Run) bool { return run.Branch != quickRef(commit) })
	running := false
	for _, run := range runs {
		if run.Status == "completed" && run.Conclusion == "success" {
			return &Quick{Passed: true, URL: run.URL}, nil
		}
		running = running || run.Status != "completed"
	}
	if running {
		return nil, nil
	}
	why := "the quick check ended without judging the change"
	for _, run := range runs {
		if run.Conclusion != "failure" {
			continue
		}
		jobs, err := hub.Jobs(ctx, run.ID)
		if err != nil {
			return nil, err
		}
		if len(jobs) == 0 {
			why = "the quick check failed, and GitHub shows no job that could say why"
		}
		// A job that was cancelled, such as for its time, judged nothing.
		broken := slices.DeleteFunc(failedJobs(jobs), func(job github.Job) bool { return job.Conclusion != "failure" })
		if len(broken) == 0 || outside(broken) {
			continue
		}
		log, err := failureLog(ctx, hub, run, broken)
		if err != nil {
			return nil, err
		}
		return &Quick{Log: log, URL: run.URL}, nil
	}
	if len(runs) > 0 {
		return &Quick{NoVerdict: why, URL: runs[0].URL}, nil
	}
	made, known, err := hub.BranchMade(ctx, quickRef(commit))
	if err != nil || !known || now.Sub(made) < quickStarts {
		return nil, err
	}
	return &Quick{NoVerdict: "GitHub showed no run of the quick check within five minutes"}, nil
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
	if runs[at].Status != "completed" {
		return nil, nil
	}
	run := runs[at]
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
	log, err := failureLog(ctx, hub, run, broken)
	if err != nil {
		return nil, err
	}
	return &Verdict{Log: log, URL: run.URL}, nil
}
