package develop

import (
	"strings"
	"testing"
)

func TestBothPromptsHoldAPrescribedWayAgainstItsPurpose(t *testing.T) {
	for name, prompt := range map[string]string{"write": writePrompt, "fix": fixPrompt} {
		if !strings.Contains(prompt, wayRule) {
			t.Errorf("the %s prompt does not weigh a prescribed way against its purpose:\n%s", name, prompt)
		}
	}
}
