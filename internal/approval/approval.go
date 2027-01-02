// Package approval says who has to approve something. A project's standards name
// effects, how each is recognized, and the lowest step that may say yes to it. Below them
// is a floor in the code, which no setting lowers.
package approval

import (
	"regexp"
	"slices"
	"strings"

	"github.com/go-json-experiment/json"

	"github.com/davecarr1024/denden/internal/passkey"
)

// File is where a project keeps its standards. Denden cannot write a name that starts
// with a dot.
const File = ".denden/project.json"

// maxEffect is the most bytes of an effect, because the reasons for each file repeat it.
const maxEffect = 200

// Step is who can say yes. A higher one may decide whatever a lower one may.
type Step int

// The steps, from the lowest.
const (
	Rule Step = iota + 1
	Model
	StrongerModel
	// Person is whoever coordinates the project's development.
	Person
	// Owner is the one whom the project belongs to, by a signature.
	Owner
)

var names = map[string]Step{"rule": Rule, "model": Model, "stronger model": StrongerModel, "person": Person, "owner": Owner}

func (s Step) String() string {
	for name, step := range names {
		if step == s {
			return name
		}
	}
	return "nobody"
}

// Standards are what a project has set. Those of an organization and of a person can join
// them, and then the strictest counts.
type Standards struct {
	Landing struct {
		// By is "denden" if it may land what is approved, or "person" if every change
		// waits for one.
		By string `json:"by"`
		// Judged has a model that wrote none of a change approve what a person may, if it
		// finds that the change loosens nothing, costs nothing and can be undone. What is
		// left to the owner stays with the owner.
		Judged bool `json:"judged"`
	} `json:"landing"`
	// Owner is how the owner's signature is recognized. Without it, what is left to the
	// owner waits like what is left to a person.
	Owner struct {
		// Origin is the address of the pages, such as "https://den.example".
		Origin string `json:"origin"`
		// Keys are the public keys of the owner's passkeys.
		Keys [][]byte `json:"keys"`
		// Files lists, as in a policy, everything that a change may touch for a signed yes to
		// land it. Without them a signed yes lands nothing.
		Files []string `json:"files"`
	} `json:"owner"`
	// Planning says how much Denden may start by itself of what the plan has decided.
	Planning struct {
		// Daily is the most changes that it starts in 24 hours. Without it, it starts none.
		Daily int `json:"daily"`
	} `json:"planning"`
	Policies []Policy `json:"approval"`
}

// Policy is the lowest step that may approve one effect.
type Policy struct {
	Effect string `json:"effect"`
	Step   string `json:"step"`
	// Files lists the files, and the folders with a slash at the end, whose change can
	// have the effect.
	Files []string `json:"files"`
}

// Parse reports whether the text holds standards. It does not say what is wrong,
// because whatever it is would be repeated in a task.
func Parse(text string) (s Standards, valid bool) {
	// A name that is there twice is refused too, because the later value would win.
	err := json.Unmarshal([]byte(text), &s, json.RejectUnknownMembers(true))
	return s, err == nil && (s.Landing.By == "denden" || s.Landing.By == "person") &&
		s.Planning.Daily >= 0 && (len(s.Owner.Keys) == 0 || isOrigin(s.Owner.Origin)) &&
		!slices.ContainsFunc(s.Owner.Keys, func(key []byte) bool { _, err := passkey.Key(key); return err != nil }) &&
		!slices.ContainsFunc(s.Policies, func(p Policy) bool {
			return names[p.Step] == 0 || p.Effect == "" || len(p.Effect) > maxEffect || len(p.Files) == 0
		})
}

// origin is an address as a browser names it when a passkey is used: in small letters, and
// without the usual port.
var origin = regexp.MustCompile(`^https://[a-z0-9-]+(\.[a-z0-9-]+)*(:[1-9][0-9]*)?$`)

// Passkeys returns the address of the pages and the public keys of the owner's passkeys, or
// nothing if the text holds no valid standards.
func Passkeys(text string) (origin string, keys [][]byte) {
	if s, valid := Parse(text); valid {
		origin, keys = s.Owner.Origin, s.Owner.Keys
	}
	return origin, keys
}

// Daily returns how many changes the project lets Denden start of its own accord in a day,
// which is none if the text holds no valid standards.
func Daily(text string) int {
	if s, valid := Parse(text); valid {
		return s.Planning.Daily
	}
	return 0
}

func isOrigin(text string) bool { return origin.MatchString(text) && !strings.HasSuffix(text, ":443") }

// Need is a step that something needs, and why.
type Need struct {
	Step Step
	Why  string
}

// ForFile returns what a change to a file needs: the highest step of the floor and of the
// policies that name it. A file that no policy names could have any effect.
func (s Standards) ForFile(name string) Need {
	need, named := Need{Rule, ""}, false
	for _, p := range floor {
		if lists(p.files, name) && p.Step > need.Step {
			need = p.Need
		}
	}
	for _, p := range s.Policies {
		if !lists(p.Files, name) {
			continue
		}
		named = true
		if step := names[p.Step]; step > need.Step {
			need = Need{step, p.Effect}
		}
	}
	if !named && need.Step < Person {
		return Need{Person, "no policy names it"}
	}
	return need
}

// Signable reports whether a signed yes may cover a change to a file.
func (s Standards) Signable(name string) bool { return lists(s.Owner.Files, name) }

func lists(files []string, name string) bool {
	return slices.ContainsFunc(files, func(listed string) bool {
		return name == listed || strings.HasSuffix(listed, "/") && strings.HasPrefix(name, listed)
	})
}

// floor is what the standards cannot lower. A line too many in them opens none of it.
var floor = []struct {
	Need
	files []string
}{
	{Need{Owner, "it says who has to approve what"}, []string{".denden/", "internal/approval/"}},
	{Need{Owner, "it holds what the owner has decided"}, []string{"docs/decisions.md"}},
	{Need{Owner, "it holds the rules of approval, or what enforces them"}, []string{
		"AGENTS.md", "CLAUDE.md", "internal/authority/", "internal/decision/", "internal/github/", "internal/judge/", "internal/passkey/",
		"internal/project/", "internal/publish/", "internal/review/", "internal/task/", "internal/workspace/", "scripts/review.sh", "scripts/submit.sh",
	}},
	{Need{Owner, "GitHub's check is made of it"}, []string{
		".github/", ".golangci.yml", "Makefile", "buf.gen.yaml", "buf.yaml", "compose.test.yaml", "internal/contract/published_test.go",
		"internal/contract/lines.go", "internal/contract/shape.go", "internal/contract/shapes_test.go", "internal/testkit/", "scripts/check.sh", "scripts/cluster-test.sh",
		"scripts/coverage-exceptions.txt", "scripts/coverage.sh", "scripts/install-tools.sh", "scripts/lib.sh", "scripts/lint.sh",
		"scripts/production-packages.sh", "scripts/quick.sh", "scripts/test.sh", "tools/",
	}},
	{Need{Owner, "going back does not repair it"}, []string{"internal/postgres/migrations/"}},
	{Need{Person, "it holds what starts, asks for or connects the work"}, []string{
		".dockerignore", ".gitignore", "Dockerfile", "compose.yaml", "go.mod", "go.sum", "scripts/", "cmd/", "internal/app/", "internal/ask/", "internal/cli/", "internal/contract/",
		"internal/planning/", "internal/propose/",
	}},
	{Need{Person, "it holds logins, secrets, or what confines a program"}, []string{
		"internal/config/", "internal/develop/write.go", "internal/httpserver/", "internal/pages/static/passkey.js", "internal/program/", "internal/push/", "internal/runas/", "internal/stop/", "project.go",
	}},
	{Need{Person, "it holds a limit on spending"}, []string{
		"internal/claude/", "internal/codex/", "internal/model/", "internal/plans/", "internal/postgres/", "internal/scheduler/", "internal/work/",
	}},
	{Need{StrongerModel, "a mistake in it could pass unseen, or last"}, []string{
		"gen/", "proto/", "docs/design.md", "docs/roadmap.md", "docs/v2.md",
		"internal/knowledge/", "internal/pages/decisions.go", "internal/pages/decisions.html", "internal/pages/pages.html", "internal/pages/static/", "internal/value/",
	}},
}
