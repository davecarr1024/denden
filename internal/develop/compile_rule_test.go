package develop

import (
	"strings"
	"testing"
)

func TestBothPromptsAskForWhatTheCompilerWould(t *testing.T) {
	for name, prompt := range map[string]string{"write": writePrompt, "fix": fixPrompt} {
		if !strings.Contains(prompt, compileRule) {
			t.Errorf("the %s prompt does not ask to check names and imports:\n%s", name, prompt)
		}
	}
}
