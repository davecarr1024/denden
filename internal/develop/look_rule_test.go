package develop

import (
	"strings"
	"testing"
)

// The words are spelled out here, so that a part cannot drop out of lookRule unseen.
func TestBothPromptsLookBeforeAnEdit(t *testing.T) {
	parts := []string{
		"Before you edit, check the tests that bear on the change",
		"look for a simpler way to meet the whole request within what you may write",
		"name in the explanation the specific obstacle and the smallest useful follow-up",
		"This drops no part of the request, and lifts no limit or check",
	}
	for name, prompt := range map[string]string{"write": writePrompt, "fix": fixPrompt} {
		// Where a line of the prompt breaks does not matter.
		words := strings.Join(strings.Fields(prompt), " ")
		for _, part := range parts {
			if !strings.Contains(words, part) {
				t.Errorf("the %s prompt does not say %q:\n%s", name, part, prompt)
			}
		}
	}
}
