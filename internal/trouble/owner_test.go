package trouble

import "testing"

func TestWhetherACaseNeedsTheOwnerComesFromItsKey(t *testing.T) {
	// A key as the box makes it.
	const wish = "wish-abcdefghijklmnopqrstuvwxyz"
	for _, c := range []struct {
		key, do string // do is "" if the case does not need the owner.
	}{
		{"ended|" + wish, tryOrRepair},
		{"ended|fix-abc", suggestRepair},
		{"cause|ask-1|broke", ""},
		{"stuck|month", raiseBudget},
		{"stuck|cap|" + wish, askAgain},
		{"stuck|cap|fix-abc", askAgain},
		{"stuck|cap|ask-2", ""},
		{"stuck|wait|a worker whose " + signIn, renewSignIn},
		{"stuck|wait|the Claude usage limit", ""},
		{"stuck|plan|claude", ""},
		{"stuck|untaken|denden.Write", suggestRepair},
		{"disk|low", makeRoom},
		{"short|claude-plan|weekly|1", askForLess},
		{"short|claude-plan|Fable weekly|1", askForLess},
		{"short|codex-plan|5-hour|1", ""},
		{"release|back|abc", suggestRepair},
		{"release|old|claude", ""},
		{"copy|public", unsents["public"].do},
		{"copy|changed", unsents["changed"].do},
		{"copy|secret", unsents["secret"].do},
		{"copy|lost", unsents["lost"].do},
		{"copy|old", unsents[tooOld].do},
		{"copy|failed", ""},
		{"copy|unrestored", ""},
		{"copy|unknown", ""},
		{"over|ended|" + wish, ""},
		{"over|cause|ask-1|broke", ""},
		{"a-new-kind|of case", suggestRepair},
		{"stuck|a-new-rule", suggestRepair},
	} {
		if got := ownerDo(c.key); got != c.do || needsOwner(c.key) != (c.do != "") {
			t.Errorf("%s: %q, and needs the owner: %t; want %q", c.key, got, needsOwner(c.key), c.do)
		}
	}
	// What a lasting problem of the copy is told with is there.
	for _, problem := range []string{"public", "changed", "secret", "lost", tooOld} {
		if unsents[problem].do == "" {
			t.Errorf("%s has nothing to do", problem)
		}
	}
}
