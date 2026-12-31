package trouble

import (
	"strings"
	"time"

	"github.com/davecarr1024/denden/internal/knowledge"
)

// overdue is how old the last copy of Knowledge may be. One is sent each day, up to an
// hour late, so this forgives a day on which it failed once.
const overdue = 50 * time.Hour

// sending starts the key of a case about the copy of Knowledge that leaves the machine. After
// it comes the problem, or one of these.
const (
	sending = "copy|"
	tooOld  = "old"
	unknown = "unknown"
)

// unsent is what a problem with the copy means, and what the owner can do on the server.
type unsent struct {
	title string
	// The remedy is what comes before what the owner does, that, and what comes after.
	// do is "" if a later try may repair it.
	before, do, after string
}

func (u unsent) remedy() string { return strings.TrimSpace(u.before + " " + u.do + " " + u.after) }

var unsents = map[string]unsent{
	knowledge.PlacePublic: {title: "Everybody can read the repository that keeps a copy of Den's knowledge",
		do:    "Make the repository private on GitHub now.",
		after: "Nothing more is sent until then. Whoever saw it may have a copy of what it holds."},
	knowledge.PlaceChanged: {title: "The repository for the copy of Den's knowledge holds what Den did not send",
		before: "Nothing more is sent.",
		do:     "Look at its latest commits on GitHub.",
		after: "If somebody else could write there, replace its deploy key. " +
			"To see what is wrong, run on the server: scripts/den.sh knowledge-backup"},
	knowledge.SecretFound: {title: "Den's knowledge is not copied, because it holds what looks like a key or token",
		before: "Nothing more is copied until it is repaired.",
		do:     "To see which item it is, run on the server: scripts/den.sh knowledge-backup"},
	knowledge.VersionsLost: {title: "Den's knowledge has lost something that its last copy holds",
		before: "The last copy is untouched. If an older backup of Den was restored, that is expected.",
		do:     "To begin a new copy, with the old one kept in its history, run on the server: scripts/den.sh knowledge-backup start-over"},
	knowledge.NotSent: {title: "The last copy of Den's knowledge did not reach GitHub",
		before: "Den tries again each night. To see why it fails, run on the server: scripts/den.sh knowledge-backup"},
	knowledge.NotRestored: {title: "Den's knowledge could not be restored from its copy on GitHub",
		before: "The copy arrived, but a try to restore it into an empty database failed. Den's own data is untouched. Den tries again " +
			"each night. To see why it fails, run on the server: scripts/den.sh knowledge-backup"},
	tooOld: {title: "For more than two days, no copy of Den's knowledge has reached GitHub",
		before: "If this machine is lost, what Den learned since then is lost too.",
		do:     "To see why, run on the server: scripts/den.sh knowledge-backup"},
	unknown: {title: "Den cannot tell whether a copy of its knowledge reached GitHub",
		before: "Its database did not say. The other troubles are looked for all the same."},
}

// Unsent returns what is wrong with the copy of Knowledge that leaves the machine. Without
// a place to send it, nothing is expected.
func Unsent(last *knowledge.Sent, now time.Time) []Case {
	if last == nil {
		return nil
	}
	var cases []Case
	if last.Problem != "" {
		cases = append(cases, unsentCase(last.Problem))
	}
	if now.Sub(last.At) > overdue {
		cases = append(cases, unsentCase(tooOld))
	}
	return cases
}

func unsentCase(problem string) Case {
	title := "Something is wrong with the copy of Den's knowledge that this version does not know"
	if known, listed := unsents[problem]; listed {
		title = known.title
	}
	return Case{Key: sending + problem, Title: title, Phone: needsOwner(sending + problem)}
}
