package develop

import (
	"strings"
	"testing"
)

// The words are spelled out here, so that a check cannot drop out of compileRule unseen.
func TestBothPromptsKeepBothChecks(t *testing.T) {
	checks := []string{
		"so that it is not declared twice",
		"each Go file imports every package that it uses",
		"each proto file every other file that defines a type or a custom option that it uses",
	}
	for name, prompt := range map[string]string{"write": writePrompt, "fix": fixPrompt} {
		// Where a line of the prompt breaks does not matter.
		words := strings.Join(strings.Fields(prompt), " ")
		for _, check := range checks {
			if !strings.Contains(words, check) {
				t.Errorf("the %s prompt does not say %q:\n%s", name, check, prompt)
			}
		}
	}
}
