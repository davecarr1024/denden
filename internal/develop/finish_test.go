package develop

import (
	"strings"
	"testing"
)

func TestBothPromptsAskForALookAtNamesAndImportsBeforeFinishing(t *testing.T) {
	t.Parallel()
	for name, prompt := range map[string]string{"write": writePrompt, "fix": fixPrompt} {
		if !strings.Contains(prompt, finishRule) {
			t.Errorf("the %s prompt does not have the rule:\n%s", name, prompt)
		}
	}
}
