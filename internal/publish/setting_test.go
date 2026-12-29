package publish

import "testing"

func TestWhatIsASetting(t *testing.T) {
	const good = `{"landing": {"by": "denden", "ordinary": ["docs/"]}}`
	for text, want := range map[string]bool{
		good:                            true,
		`{"landing": {"by": "person"}}`: true,
		`{"landing": {"by": "robot"}}`:  false,
		`{"land": {}}`:                  false,
		`{"landing": {"by": "person"}, "planning": {"by": "person"}}`: true,
		`{"landing": {"by": "person"}, "planning": {"by": "robot"}}`:  false,
		`{}`:        false,
		"":          false,
		good + good: false,
	} {
		if _, valid := parseSetting(text); valid != want {
			t.Errorf("%s is valid: %t, want %t", text, valid, want)
		}
	}
}

func TestWhatIsOrdinary(t *testing.T) {
	var s setting
	s.Landing.Ordinary = []string{"docs/", "internal/", "README.md", "cm"}
	for name, want := range map[string]bool{
		"docs/a.md": true, "internal/pages/a.go": true, "README.md": true,
		"README.md.go": false, "cmd/a.go": false, "other/docs/a.md": false,
		// Whatever the setting lists, these are not.
		"docs/design.md": false, "internal/publish/land.go": false, "internal/project/rules.go": false, "internal/task/task.go": false, "internal/authority/a.go": false, "internal/decision/a.go": false, "internal/pages/decisions.go": false, "internal/pages/decisions.html": false, "internal/propose/a.go": false, "internal/planning/a.go": false, "internal/push/a.go": false,
	} {
		if s.ordinary(name) != want {
			t.Errorf("%s is ordinary: %t, want %t", name, !want, want)
		}
	}
}

func TestOnlyAProjectThatSaysSoIsPlanned(t *testing.T) {
	for text, want := range map[string]bool{
		`{"landing": {"by": "person"}, "planning": {"by": "denden"}}`: true,
		`{"landing": {"by": "denden"}, "planning": {"by": "person"}}`: false,
		`{"landing": {"by": "denden"}}`:                               false,
		`{"planning": {"by": "denden"}}`:                              false,
		"":                                                            false,
	} {
		if MayPlan(text) != want {
			t.Errorf("%s lets Denden plan: %t, want %t", text, !want, want)
		}
	}
}
