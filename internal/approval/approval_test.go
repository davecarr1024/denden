package approval_test

import (
	"encoding/base64"
	"os"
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
		`{}`:                            false,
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
		strings.Replace(good, `"step": "rule"`, `"step": "person", "step": "rule"`, 1):            false,
		`{"landing": {"by": "denden"}, "approval": [{"effect": "None", "step": "robot"}]}`:        false,
		`{"landing": {"by": "denden"}, "approval": [{"step": "rule", "files": ["docs/"]}]}`:       false,
		strings.Replace(good, `"rule"`, `"rule", "reviews": {"judgments": 2, "providers": 1}`, 1): true,
		strings.Replace(good, `"rule"`, `"rule", "reviews": {"judgments": 2}`, 1):                 false,
		strings.Replace(good, `"rule"`, `"rule", "reviews": {"judgments": 3, "providers": 1}`, 1): false,
		`{"landing": {"by": "denden"}, "approval": [{"effect": "None", "step": "rule"}]}`:         false,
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
		unseen = "a mistake in it could pass unseen, or last"
	)
	for name, want := range map[string]approval.Need{
		"docs/a.md":             {Step: approval.Rule, Source: approval.File},
		"README.md":             {Step: approval.Rule, Source: approval.File},
		"internal/drift/a.go":   {Step: approval.Model, Why: "some", Source: approval.File},
		"internal/drift/own.go": {Step: approval.Person, Why: "mine", Source: approval.File},
		// Nobody has said what these can do.
		"README.md.go":    {Step: approval.Person, Why: "no policy names it", Source: approval.File},
		"cmd/a.go":        {Step: approval.Person, Why: rules, Source: approval.Floor},
		"other/docs/a.md": {Step: approval.Person, Why: "no policy names it", Source: approval.File},
		// Whatever the standards say, these stay.
		"docs/design.md":                 {Step: approval.StrongerModel, Why: unseen, Source: approval.Floor},
		"internal/pages/static/live.js":  {Step: approval.StrongerModel, Why: unseen, Source: approval.Floor},
		".denden/project.json":           {Step: approval.Owner, Why: owner, Source: approval.Floor},
		"internal/approval/approval.go":  {Step: approval.Owner, Why: owner, Source: approval.Floor},
		"internal/publish/land.go":       {Step: approval.Person, Why: rules, Source: approval.Floor},
		"internal/task/apply.go":         {Step: approval.Person, Why: "it holds a limit on spending", Source: approval.Floor},
		"internal/authority/a.go":        {Step: approval.Person, Why: "it holds logins, secrets, or what confines a program", Source: approval.Floor},
		"internal/develop/write.go":      {Step: approval.Person, Why: "it holds logins, secrets, or what confines a program", Source: approval.Floor},
		"internal/develop/write_test.go": {Step: approval.Rule, Source: approval.File},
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
		approval.Owner: {".denden/", "docs/decisions.md", "internal/approval/"},
		approval.Person: {
			".github/", "AGENTS.md", "CLAUDE.md", "compose.yaml", "scripts/", "cmd/", "internal/app/", "internal/passkey/", "internal/pages/static/passkey.js", "internal/stop/stop.go", "project.go",
			"internal/ask/", "internal/authority/", "internal/claude/", "internal/cli/", "internal/codex/", "internal/config/",
			"internal/contract/", "internal/decision/", "internal/develop/write.go", "internal/github/", "internal/httpserver/",
			"internal/model/", "internal/plans/", "internal/postgres/", "internal/program/", "internal/project/", "internal/propose/",
			"internal/publish/", "internal/push/", "internal/review/", "internal/runas/", "internal/scheduler/", "internal/task/",
			"internal/work/", "internal/workspace/",
		},
		approval.StrongerModel: {
			"Dockerfile", "go.mod", "go.sum", "gen/", "proto/", "docs/design.md", "docs/roadmap.md", "docs/v2.md", "internal/knowledge/",
			"internal/pages/decisions.go", "internal/pages/decisions.html", "internal/pages/pages.html", "internal/pages/static/live.js", "internal/pages/static/world.css", "internal/testkit/", "internal/value/",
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
	// The trial of a signature is over. Whoever lets one cover files again changes this too.
	if len(s.Owner.Files) != 0 {
		t.Errorf("a signed yes may cover %q", s.Owner.Files)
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
