package publish

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/davecarr1024/denden/internal/github"
)

const (
	// maxLog bounds what a failed check says, as a stored value and as input to
	// the fixer.
	maxLog = 16 << 10 // bytes
	// maxRead is how much of the end of one job's log is read, before cleaning.
	maxRead = 4 * maxLog
	// summary is the job that only repeats the results of the others.
	summary = "presubmit"
)

var (
	timestamp = regexp.MustCompile(`(?m)^\x{FEFF}?\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d(\.\d+)?Z ?`)
	escape    = regexp.MustCompile(`\x1b(\[[0-?]*[ -/]*[@-~]|\][^\x07\x1b]*(\x07|\x1b\\)?|.)?`)
	// secrets are the forms that keys and tokens are known to have.
	secrets = regexp.MustCompile(`(?s)-----BEGIN [A-Z ]*PRIVATE KEY-----.*?(-----END [A-Z ]*PRIVATE KEY-----|\z)` +
		`|\b(gh[pousr]_[A-Za-z0-9]{16,}|github_pat_[A-Za-z0-9_]{20,}|sk-[A-Za-z0-9_-]{20,}|AKIA[0-9A-Z]{16}|eyJ[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,})` +
		`|(://)[^/\s:@]+:[^/\s@]+@`)
)

// clean turns the bytes of a log into plain text without known secrets.
func clean(log []byte) string {
	text := strings.ToValidUTF8(string(log), "\uFFFD")
	text = escape.ReplaceAllString(text, "")
	text = timestamp.ReplaceAllString(text, "")
	text = strings.Map(func(r rune) rune {
		if r != '\n' && r != '\t' && (unicode.IsControl(r) || unicode.Is(unicode.Cf, r)) {
			return -1
		}
		return r
	}, text)
	return secrets.ReplaceAllString(text, "${3}[removed]")
}

// Public makes text from a task safe to publish: plain, without known secrets, and
// without notifying anyone whom it names.
func Public(text string) string {
	return strings.ReplaceAll(clean([]byte(text)), "@", "@\u200b")
}

// end returns the last bytes of a text, from the start of a line if it can.
func end(text string, keep int) string {
	if len(text) <= keep {
		return text
	}
	text = text[len(text)-keep:]
	if _, rest, found := strings.Cut(text, "\n"); found {
		return rest
	}
	return strings.ToValidUTF8(text, "")
}

// failedJobs returns the jobs of a run that did not pass, without the summary
// if others say more.
func failedJobs(jobs []github.Job) []github.Job {
	failed := slices.DeleteFunc(jobs, func(job github.Job) bool {
		return job.Conclusion == "success" || job.Conclusion == "skipped"
	})
	if len(failed) > 1 {
		failed = slices.DeleteFunc(failed, func(job github.Job) bool { return job.Name == summary })
	}
	return failed
}

// outside reports whether every job failed before anything could judge the
// change: while GitHub set the job up, or in a step that fetches what the check
// needs. A change cannot alter any of these.
func outside(failed []github.Job) bool {
	for _, job := range failed {
		at := slices.IndexFunc(job.Steps, func(step github.Step) bool { return step.Conclusion == "failure" })
		if at < 0 || !fetches(job.Steps[at].Name) {
			return false
		}
	}
	return len(failed) > 0
}

func fetches(step string) bool {
	return step == "Set up job" || step == "Run scripts/install-tools.sh" ||
		strings.HasPrefix(step, "Run actions/") || strings.HasPrefix(step, "Run git fetch ")
}

// failureLog names the failed jobs of a run, and keeps the end of their logs.
func failureLog(ctx context.Context, hub github.Client, run github.Run, failed []github.Job) (string, error) {
	if len(failed) == 0 {
		return "the check ended with " + clean([]byte(run.Conclusion)) + ", and no job says why", nil
	}
	// A matrix could give any number of jobs.
	failed = failed[:min(len(failed), 4)]
	var all strings.Builder
	for _, job := range failed {
		log, err := hub.JobLog(ctx, job.ID, maxRead)
		if err != nil {
			return "", err
		}
		name := end(clean([]byte(job.Name)), 100)
		heading := fmt.Sprintf("job %q ended with %s:\n", name, job.Conclusion)
		all.WriteString(heading + end(clean(log), maxLog/len(failed)-len(heading)-200) + "\n")
	}
	return all.String(), nil
}

// HoldsSecret reports whether text matches a credential format known to the publisher.
func HoldsSecret(text string) bool { return secrets.MatchString(text) }
