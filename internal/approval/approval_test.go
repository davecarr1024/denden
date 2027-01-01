package approval_test

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/davecarr1024/denden/internal/approval"
	"github.com/davecarr1024/denden/internal/testkit/passkeytest"
)

func TestWhatHoldsStandards(t *testing.T) {
	t.Parallel()
	const good = `{"landing": {"by": "denden"}, "approval": [{"effect": "None", "step": "rule", "files": ["docs/"]}]}`
	key := base64.StdEncoding.EncodeToString(passkeytest.New(t).Public())
	for text, want := range map[string]bool{
		good:                            true,
		`{"landing": {"by": "person"}}`: true,
		`{"landing": {"by": "robot"}}`:  false,
		`{"land": {}}`:                  false,
		`{"landing": {"by": "person"}, "planning": {"daily": 1}}`:  true,
		`{"landing": {"by": "person"}, "planning": {"daily": -1}}`: false,
		`{}`: false,
		`{"landing": {"by": "denden"}, "owner": {"origin": "https://den.example", "keys": ["` + key + `"]}}`:      true,
		`{"landing": {"by": "denden"}, "owner": {"origin": "https://den.example", "keys": ["bm9uZQ=="]}}`:         false,
		`{"landing": {"by": "denden"}, "owner": {"origin": "https://den.example/", "keys": ["` + key + `"]}}`:     false,
		`{"landing": {"by": "denden"}, "owner": {"origin": "https://den.example:443", "keys": ["` + key + `"]}}`:  false,
		`{"landing": {"by": "denden"}, "owner": {"origin": "https://den.example:0443", "keys": ["` + key + `"]}}`: false,
		`{"landing": {"by": "denden"}, "owner": {"origin": "https://den.example:", "keys": ["` + key + `"]}}`:     false,
		`{"landing": {"by": "denden"}, "owner": {"origin": "https://den.example:8443", "keys": ["` + key + `"]}}`: true,
		`{"landing": {"by": "denden"}, "owner": {"origin": "https://Den.example", "keys": ["` + key + `"]}}`:      false,
		`{"landing": {"by": "denden"}, "owner": {"keys": ["` + key + `"]}}`:                                       false,
		strings.Replace(good, "None", strings.Repeat("x", 201), 1):                                                false,
		"":          false,
		good + good: false,
		strings.Replace(good, `"step": "rule"`, `"step": "person", "step": "rule"`, 1):      false,
		`{"landing": {"by": "denden"}, "approval": [{"effect": "None", "step": "robot"}]}`:  false,
		`{"landing": {"by": "denden"}, "approval": [{"step": "rule", "files": ["docs/"]}]}`: false,
		`{"landing": {"by": "denden"}, "approval": [{"effect": "None", "step": "rule"}]}`:   false,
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
		owner  = "it says who has to approve what"
		rules  = "it holds the rules of approval, or what enforces them"
		starts = "it holds what starts, asks for or connects the work"
		unseen = "a mistake in it could pass unseen, or last"
	)
	for name, want := range map[string]approval.Need{
		"docs/a.md":             {Step: approval.Rule},
		"README.md":             {Step: approval.Rule},
		"internal/drift/a.go":   {Step: approval.Model, Why: "some"},
		"internal/drift/own.go": {Step: approval.Person, Why: "mine"},
		// Nobody has said what these can do.
		"README.md.go":    {Step: approval.Person, Why: "no policy names it"},
		"cmd/a.go":        {Step: approval.Person, Why: starts},
		"other/docs/a.md": {Step: approval.Person, Why: "no policy names it"},
		// Whatever the standards say, these stay.
		"docs/design.md":                 {Step: approval.StrongerModel, Why: unseen},
		"internal/pages/static/live.js":  {Step: approval.StrongerModel, Why: unseen},
		".denden/project.json":           {Step: approval.Owner, Why: owner},
		"internal/approval/approval.go":  {Step: approval.Owner, Why: owner},
		"internal/publish/land.go":       {Step: approval.Owner, Why: rules},
		"internal/task/apply.go":         {Step: approval.Owner, Why: rules},
		"internal/work/work.go":          {Step: approval.Person, Why: "it holds a limit on spending"},
		"internal/config/a.go":           {Step: approval.Person, Why: "it holds logins, secrets, or what confines a program"},
		"internal/develop/write.go":      {Step: approval.Person, Why: "it holds logins, secrets, or what confines a program"},
		"internal/develop/write_test.go": {Step: approval.Rule},
	} {
		if got := s.ForFile(name); got != want {
			t.Errorf("%s needs %v, want %v", name, got, want)
		}
	}
}

// Standards that open everything open none of these, so each line of the floor is here.
func TestTheFloorHoldsWhateverTheStandardsSay(t *testing.T) {
	t.Parallel()
	open := approval.Standards{Policies: []approval.Policy{{Effect: "all", Step: "rule"}}}
	floor := map[approval.Step][]string{
		approval.Owner: {
			".denden/", "docs/decisions.md", "internal/approval/", ".github/", "AGENTS.md", "CLAUDE.md", "scripts/submit.sh", "scripts/coverage-exceptions.txt",
			"internal/decision/", "internal/github/", "internal/judge/", "internal/passkey/", "internal/project/", "internal/publish/", "internal/review/",
			"internal/workspace/", "internal/postgres/migrations/", "internal/task/", "internal/authority/", "internal/testkit/", "internal/contract/shape.go",
			"internal/contract/published_test.go", "internal/contract/shapes_test.go", "tools/", "Makefile", ".golangci.yml", "buf.yaml", "buf.gen.yaml", "compose.test.yaml",
		},
		approval.Person: {
			"Dockerfile", "go.mod", "go.sum", "compose.yaml", "scripts/", "cmd/", "internal/app/", "internal/pages/static/passkey.js", "internal/stop/stop.go", "project.go",
			"internal/ask/", "internal/claude/", "internal/cli/", "internal/codex/", "internal/config/",
			"internal/contract/", "internal/develop/write.go", "internal/httpserver/",
			"internal/model/", "internal/planning/", "internal/plans/", "internal/postgres/", "internal/program/", "internal/propose/",
			"internal/push/", "internal/runas/", "internal/scheduler/",
			"internal/work/",
		},
		approval.StrongerModel: {
			"gen/", "proto/", "docs/design.md", "docs/roadmap.md", "docs/v2.md", "internal/knowledge/",
			"internal/pages/decisions.go", "internal/pages/decisions.html", "internal/pages/pages.html", "internal/pages/static/live.js", "internal/pages/static/world.css", "internal/value/",
		},
	}
	for want, paths := range floor {
		for _, path := range paths {
			if strings.HasSuffix(path, "/") {
				path += "a.go"
			}
			open.Policies[0].Files = []string{path}
			if got := open.ForFile(path); got.Step != want {
				t.Errorf("%s needs a %s, want a %s", path, got.Step, want)
			}
		}
	}
	if got := approval.StrongerModel.String() + ", " + approval.Step(0).String(); got != "stronger model, nobody" {
		t.Errorf("the steps are called %q", got)
	}
}

func TestThisProjectsStandards(t *testing.T) {
	t.Parallel()
	text, err := os.ReadFile("../../" + approval.File)
	if err != nil {
		t.Fatal(err)
	}
	s, valid := approval.Parse(string(text))
	if !valid {
		t.Fatalf("%s is not valid", approval.File)
	}
	if origin, keys := approval.Passkeys(string(text)); origin != s.Owner.Origin || len(keys) == 0 {
		t.Errorf("the owner's passkeys are %q at %q", keys, origin)
	}
	broken := strings.Replace(string(text), `"step": "rule"`, `"step": "nobody"`, 1)
	if origin, keys := approval.Passkeys(broken); origin != "" || keys != nil {
		t.Errorf("standards that are not valid name the passkeys %q at %q", keys, origin)
	}
	// A name with a slip in it would guard nothing.
	for _, p := range s.Policies {
		for _, name := range p.Files {
			if info, err := os.Stat("../../" + name); err != nil || info.IsDir() != strings.HasSuffix(name, "/") {
				t.Errorf("%q is no file, or no folder with a slash at its end: %v", name, err)
			}
		}
	}
	// The owner opened these three areas to a signed yes. Whoever adds another changes this too.
	// What else is listed may go with such a change, and must need less than a person by itself.
	areas := []string{"internal/ask/", "internal/plans/", "internal/push/"}
	for _, name := range s.Owner.Files {
		if info, err := os.Stat("../../" + name); err != nil || info.IsDir() != strings.HasSuffix(name, "/") {
			t.Errorf("%q is no file, or no folder with a slash at its end: %v", name, err)
		}
		if need := s.ForFile(name); need.Step >= approval.Person && !slices.Contains(areas, name) {
			t.Errorf("a signed yes may cover %q, which needs a %s", name, need.Step)
		}
	}
	for _, name := range areas {
		if !s.Signable(name + "a.go") {
			t.Errorf("no signed yes may cover %q", name)
		}
	}
	for _, name := range []string{approval.File, "docs/decisions.md", "internal/approval/approval.go", "internal/pages/static/passkey.js", "internal/publish/land.go", "internal/task/apply.go"} {
		if s.Signable(name) {
			t.Errorf("a signed yes may cover %q", name)
		}
	}
	for name, want := range map[string]approval.Step{
		"docs/watching.md": approval.Rule, "internal/pages/pages.go": approval.Rule, "internal/develop/develop.go": approval.Rule,
		"internal/view/service.go": approval.Model, "internal/knowledge/service.go": approval.StrongerModel,
		"docs/roadmap.md": approval.StrongerModel, "docs/decisions.md": approval.Owner, "internal/app/app.go": approval.Person, "internal/new/a.go": approval.Person,
	} {
		if got := s.ForFile(name); got.Step != want {
			t.Errorf("a change to %s needs a %s, want a %s", name, got.Step, want)
		}
	}
}

func TestOnlyValidStandardsLetDendenStartSomething(t *testing.T) {
	t.Parallel()
	for text, want := range map[string]int{
		`{"landing": {"by": "denden"}, "planning": {"daily": 2}}`:  2,
		`{"landing": {"by": "denden"}}`:                            0,
		`{"landing": {"by": "denden"}, "planning": {"daily": -1}}`: 0,
		`{"planning": {"daily": 2}}`:                               0,
	} {
		if got := approval.Daily(text); got != want {
			t.Errorf("%s allows %d, want %d", text, got, want)
		}
	}
}

// A file that nobody thought of would go to a model.
func TestWhatTheCheckRunsIsLeftToTheOwner(t *testing.T) {
	t.Parallel()
	text, err := os.ReadFile("../../" + approval.File)
	if err != nil {
		t.Fatal(err)
	}
	s, _ := approval.Parse(string(text))
	runs := map[string]bool{}
	for _, pattern := range []string{"../../.github/workflows/*", "../../scripts/check.sh"} {
		files, err := filepath.Glob(pattern)
		if err != nil || len(files) == 0 {
			t.Fatalf("%s names %q, %v", pattern, files, err)
		}
		for _, name := range files {
			text, err := os.ReadFile(name)
			if err != nil {
				t.Fatal(err)
			}
			for _, script := range regexp.MustCompile(`scripts/[\w-]+\.sh`).FindAllString(string(text), -1) {
				runs[script] = true
			}
		}
	}
	if len(runs) < 4 {
		t.Errorf("the check runs only %v", runs)
	}
	for script := range runs {
		if got := s.ForFile(script); got.Step != approval.Owner {
			t.Errorf("the check runs %s, which needs a %s", script, got.Step)
		}
	}
	files, err := os.ReadDir("../..")
	if err != nil {
		t.Fatal(err)
	}
	for _, one := range files {
		if got := s.ForFile(one.Name()); one.Type().IsRegular() && one.Name() != ".git" && got.Why == "no policy names it" {
			t.Errorf("nobody says who approves a change to %s", one.Name())
		}
	}
}
