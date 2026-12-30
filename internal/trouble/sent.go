package trouble

import (
	"time"

	"github.com/davecarr1024/denden/internal/knowledge"
)

// overdue is how old the last copy of Knowledge may be. One is sent each day, up to an
// hour late, so this forgives a day on which it failed once.
const overdue = 50 * time.Hour

// sending starts the key of a case about the copy of Knowledge that leaves the machine.
const sending = "copy|"

// unsent are the problems of sending a copy that no later try repairs. Any other one
// passes, or the copy becomes too old.
var unsent = map[string]string{
	knowledge.PlacePublic:  "Everybody can read the repository that keeps a copy of Den's knowledge",
	knowledge.PlaceChanged: "The repository for the copy of Den's knowledge holds what Den did not send",
	knowledge.SecretFound:  "Den's knowledge is not copied, because it holds what looks like a key or token",
	knowledge.VersionsLost: "Den's knowledge has lost something that its last copy holds",
}

// Unsent returns what is wrong with the copy of Knowledge that leaves the machine. Without
// a place to send it, nothing is expected.
func Unsent(last *knowledge.Sent, now time.Time) []Case {
	if last == nil {
		return nil
	}
	var cases []Case
	if title, lasting := unsent[last.Problem]; lasting {
		cases = append(cases, Case{Key: sending + last.Problem, Title: title, Phone: true})
	} else if last.Problem != "" {
		cases = append(cases, Case{Key: sending + last.Problem, Title: "The last copy of Den's knowledge did not reach GitHub"})
	}
	if now.Sub(last.At) > overdue {
		cases = append(cases, Case{Key: sending + "old", Title: "For more than two days, no copy of Den's knowledge has reached GitHub", Phone: true})
	}
	return cases
}

// remedies say what the owner can do about each, on the server.
var remedies = map[string]string{
	knowledge.PlacePublic: "Make the repository private on GitHub now. Nothing more is sent until then. " +
		"Whoever saw it may have a copy of what it holds.",
	knowledge.PlaceChanged: "Look at its latest commits on GitHub. If somebody else could write there, replace its deploy key. " +
		"To go on from what it holds now, run on the server: scripts/den.sh knowledge-backup start-over",
	knowledge.SecretFound: "Nothing more is copied until it is repaired. To see which item it is, run on the server: scripts/den.sh knowledge-backup",
	knowledge.VersionsLost: "The last copy is untouched. If an older backup of Den was restored, that is expected. To begin a new " +
		"copy, with the old one kept in its history, run on the server: scripts/den.sh knowledge-backup start-over",
	knowledge.NotSent: "Den tries again each night. To see why it fails, run on the server: scripts/den.sh knowledge-backup",
	"old":             "If this machine is lost, what Den learned since then is lost too. To see why, run on the server: scripts/den.sh knowledge-backup",
}
