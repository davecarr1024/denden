package approval_test

import (
	"os"
	"testing"

	"github.com/davecarr1024/denden/internal/approval"
)

func TestWhatHoldsStandards(t *testing.T) {
	t.Parallel()
	const good = `{"landing": {"by": "denden"}, "approval": [{"effect": "None", "step": "rule", "files": ["docs/"]}]}`
	for text, want := range map[string]bool{
		good:                            true,
		`{"landing": {"by": "person"}}`: true,
		`{"landing": {"by": "robot"}}`:  false,
		`{"land": {}}`:                  false,
		`{}`:                            false,
		"":                              false,
		good + good:                     false,
		`{"landing": {"by": "denden"}, "approval": [{"effect": "None", "step": "robot"}]}`: false,
		`{"landing": {"by": "denden"}, "approval": [{"step": "rule"}]}`:                    false,
	} {
		if _, valid := approval.Parse(text); valid != want {
			t.Errorf("%s is valid: %t, want %t", text, valid, want)
		}
	}
}

func TestTheHighestStepOfAFileCounts(t *testing.T) {
	t.Parallel()
	s, valid := approval.Parse(`{"landing": {"by": "denden"}, "approval": [
		{"effect": "all", "step": "rule", "files": ["docs/", "internal/", "README.md", "cm", ".denden/"]},
		{"effect": "some", "step": "model", "files": ["internal/drift/"]},
		{"effect": "mine", "step": "person", "files": ["internal/drift/own.go", "internal/publish/"]}]}`)
	if !valid {
		t.Fatal("the standards are not valid")
	}
	const (
		rules  = "it holds the rules of approval, or what enforces them"
		unseen = "a mistake in it could pass unseen, or last"
	)
	for name, want := range map[string]approval.Need{
		"docs/a.md":             {Step: approval.Rule, Why: "all"},
		"README.md":             {Step: approval.Rule, Why: "all"},
		"internal/drift/a.go":   {Step: approval.Model, Why: "some"},
		"internal/drift/own.go": {Step: approval.Person, Why: "mine"},
		// Nobody has said what these can do.
		"README.md.go":    {Step: approval.Person, Why: "no policy names it"},
		"cmd/a.go":        {Step: approval.Person, Why: "no policy names it"},
		"other/docs/a.md": {Step: approval.Person, Why: "no policy names it"},
		// Whatever the standards say, these stay.
		"docs/design.md":                 {Step: approval.StrongerModel, Why: unseen},
		"internal/pages/static/live.js":  {Step: approval.StrongerModel, Why: unseen},
		".denden/project.json":           {Step: approval.Person, Why: rules},
		"internal/approval/approval.go":  {Step: approval.Person, Why: rules},
		"internal/publish/land.go":       {Step: approval.Person, Why: "mine"},
		"internal/task/apply.go":         {Step: approval.Person, Why: "it holds a limit on spending"},
		"internal/authority/a.go":        {Step: approval.Person, Why: "it holds logins, secrets, or what confines a program"},
		"internal/develop/write.go":      {Step: approval.Person, Why: "it holds logins, secrets, or what confines a program"},
		"internal/develop/write_test.go": {Step: approval.Rule, Why: "all"},
	} {
		if got := s.ForFile(name); got != want {
			t.Errorf("%s needs %v, want %v", name, got, want)
		}
	}
}

func TestTheHighestNeedCounts(t *testing.T) {
	t.Parallel()
	for want, needs := range map[string][]approval.Need{
		"rule":           nil,
		"stronger model": {{Step: approval.Model}, {Step: approval.StrongerModel}, {Step: approval.Rule}},
		"nobody":         {{Step: approval.Person + 1}},
	} {
		if got := approval.Highest(needs).String(); got != want {
			t.Errorf("got %s, want %s", got, want)
		}
	}
}

func TestThisProjectsStandards(t *testing.T) {
	t.Parallel()
	text, err := os.ReadFile("../../" + approval.File)
	if err != nil {
		t.Fatal(err)
	}
	s, valid := approval.Parse(string(text))
	if !valid || s.Landing.By != "denden" {
		t.Fatalf("%s is not valid, or keeps Denden from landing", approval.File)
	}
	for name, want := range map[string]approval.Step{
		"docs/watching.md": approval.Rule, "internal/pages/pages.go": approval.Rule, "internal/develop/develop.go": approval.Rule,
		"internal/view/service.go": approval.Model, "internal/postgres/migrations/1.sql": approval.StrongerModel,
		"docs/roadmap.md": approval.StrongerModel, "internal/app/app.go": approval.Person, "internal/new/a.go": approval.Person,
	} {
		if got := s.ForFile(name); got.Step != want {
			t.Errorf("a change to %s needs a %s, want a %s", name, got.Step, want)
		}
	}
}
