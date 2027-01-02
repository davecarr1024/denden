package trouble

import (
	"strings"

	"github.com/davecarr1024/denden/internal/propose"
)

// What the owner can do about a case. A card says these too.
const (
	suggestRepair = "I suggest letting Denden propose a repair."
	tryOrRepair   = "Try again, or let Denden propose a repair if it would only fail the same way."
	raiseBudget   = "Only you can raise the budget, on the server."
	askAgain      = "You can ask it again as a new request, which starts beside this one, or leave it."
	renewSignIn   = "Only you can renew it, on the server."
	makeRoom      = "To make room, make the disk larger at your provider, which adds a little to the monthly bill."
	askForLess    = "To make it last, ask for less."
	lookAtBackup  = "Only you can look into it, on the server, with “scripts/den.sh check”."
)

// ownerDo is what the owner can do about the case of a key, in one sentence. It is
// "" if the case does not need them and is Denden's to handle. A key of a kind that
// is not known here needs them, so that a new rule that forgets this is seen.
func ownerDo(key string) string {
	kind, rest, _ := strings.Cut(key, "|")
	switch kind {
	case "over", "cause":
		return ""
	case "ended": // Only a request that was started in Den has one.
		if propose.FromBox(rest) {
			return tryOrRepair
		}
	case "stuck":
		rule, what, _ := strings.Cut(rest, "|")
		switch rule {
		case "month":
			return raiseBudget
		case "cap":
			if !owners(what) {
				return ""
			}
			return askAgain
		case "wait":
			if !strings.Contains(what, signIn) {
				return ""
			}
			return renewSignIn
		case "plan":
			return ""
		}
	case "disk":
		return makeRoom
	case "unproven":
		return lookAtBackup
	case "short":
		// Before the time of its reset is the window's name. Five hours are over
		// before anybody could do anything about them.
		if !strings.HasSuffix(key[:strings.LastIndex(key, "|")], "weekly") {
			return ""
		}
		return askForLess
	case "release":
		if strings.HasPrefix(rest, "old|") {
			return ""
		}
	case "copy":
		if known, listed := unsents[rest]; listed {
			return known.do
		}
	}
	return suggestRepair
}

// needsOwner reports whether the case of a key is for the owner, and so for their phone.
func needsOwner(key string) bool { return ownerDo(key) != "" }
