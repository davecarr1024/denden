// Package findings says what goes wrong again and again in Denden's own record.
package findings

import (
	"cmp"
	"maps"
	"regexp"
	"slices"
	"strings"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	planningv1 "github.com/davecarr1024/denden/gen/denden/planning/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/publish"
)

const (
	// leftOften is in how many requests a change has to be left to somebody else for the
	// same reason to be a finding.
	leftOften = 3
	// maxLeftWhat is the most letters that say why, after the kind of the reason.
	maxLeftWhat = 160
	// maxLeftLatest is the most letters that are kept of what was said the last time.
	maxLeftLatest = 1500
)

var (
	// leftQuoted are quoted words. An apostrophe inside a word opens and closes nothing.
	leftQuoted = regexp.MustCompile(`"(?:\\.|[^"\\])*"|` + "`[^`]*`" + `|\B'[^'\n]*'\B`)
	// leftVarying marks a word that differs from one time to the next: a commit, a number,
	// a path, the name of a task or of a file.
	leftVarying = regexp.MustCompile(`[0-9/]|\w\.[A-Za-z]`)
)

// leftStopped words why a change ended without a pull request.
var leftStopped = map[changev1.Developed_Stopped]string{
	changev1.Developed_STOPPED_ROUND_LIMIT:     "the last round that was allowed still failed the check",
	changev1.Developed_STOPPED_NOTHING_CHANGED: "the fix of a failed check changed nothing",
}

// leftReason is one reason why a change was left to somebody else.
type leftReason struct{ kind, said string }

// LeftToOthers says why changes were left to somebody else again and again, which is where
// a session or a person had to help. It takes ended tasks of DevelopChange, the latest
// first, and returns the findings, the most frequent first and then by their words.
//
// Finding.id stays empty: the caller sets it. Finding.requests are the IDs of the tasks,
// and Finding.latest is what was said, so the caller passes only requests whose words it
// may show.
func LeftToOthers(ended []*taskv1.Task) []*planningv1.Finding {
	found := map[string]*planningv1.Finding{}
	for _, t := range ended {
		for _, reason := range leftReasons(t) {
			said := publish.Public(reason.said)
			cause := leftCause(said, t.Id)
			if cause == "" {
				continue
			}
			what := reason.kind + ": " + cause
			f := found[what]
			if f == nil {
				f = &planningv1.Finding{What: what, Latest: leftCut(said, maxLeftLatest)}
				found[what] = f
			}
			if !slices.Contains(f.Requests, t.Id) {
				f.Requests = append(f.Requests, t.Id)
			}
		}
	}
	all := slices.DeleteFunc(slices.Collect(maps.Values(found)), func(f *planningv1.Finding) bool {
		return len(f.Requests) < leftOften
	})
	slices.SortFunc(all, func(a, b *planningv1.Finding) int {
		return cmp.Or(cmp.Compare(len(b.Requests), len(a.Requests)), cmp.Compare(a.What, b.What))
	})
	return all
}

// leftReasons says why one request was left to somebody else. One that was cancelled, or
// whose result cannot be read, says nothing.
func leftReasons(t *taskv1.Task) (reasons []leftReason) {
	developed := &changev1.Developed{}
	if t.State != taskv1.State_STATE_SUCCEEDED || t.Outcome.GetValue().UnmarshalTo(developed) != nil {
		return nil
	}
	switch end := developed.End.(type) {
	case *changev1.Developed_Stopped_:
		why := cmp.Or(leftStopped[end.Stopped], "for a reason that this program does not know")
		reasons = append(reasons, leftReason{"stopped", why})
	case *changev1.Developed_PullRequest:
		asked := &changev1.DevelopChangeRequest{}
		// Of an input that cannot be read, nothing says that no review was wanted.
		_ = t.Input.UnmarshalTo(asked)
		if asked.WithoutReview {
			break
		}
		for _, why := range developed.Landing.GetReasons() {
			if !leftOnPurpose(why) {
				reasons = append(reasons, leftReason{"not landed", why})
			}
		}
	}
	if developed.RepairFailed != "" {
		reasons = append(reasons, leftReason{"repair failed", developed.RepairFailed})
	}
	return reasons
}

// leftOnPurpose reports whether a reason for not landing only says that somebody has to
// approve the change, in the words of internal/publish.
func leftOnPurpose(reason string) bool {
	return strings.Contains(reason, " has to approve it: ") ||
		reason == "the project has a person land every change" ||
		strings.HasPrefix(reason, "no signed yes may cover ")
}

// leftCause is what a reason says, in one line, without what differs from one time to the
// next. The name is that of the request. One without a hyphen could be a word of the
// reason, so it stays.
func leftCause(said, name string) string {
	words := strings.Fields(leftQuoted.ReplaceAllString(said, "…"))
	named := strings.Contains(name, "-")
	for i, word := range words {
		if leftVarying.MatchString(word) || named && strings.Trim(word, ".,:;()") == name {
			words[i] = "…"
		}
	}
	return leftCut(strings.Join(words, " "), maxLeftWhat)
}

// leftCut keeps at most so many letters of a text.
func leftCut(text string, keep int) string {
	letters := []rune(text)
	return string(letters[:min(len(letters), keep)])
}
