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
	"github.com/davecarr1024/denden/internal/workspace"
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
	Policies []Policy `json:"approval"`
}

// Policy is the lowest step that may approve one effect.
type Policy struct {
	Effect string `json:"effect"`
	Step   string `json:"step"`
	// Files lists the files, and the folders with a slash at the end, whose change can
	// have the effect.
	Files []string `json:"files"`
	// Reviews is what such a change needs if a rule may approve it, or nil for all.
	Reviews *Reviews `json:"reviews"`
}

// denden is who lands, if it is not a person.
const denden = "denden"

// Parse reports whether the text holds standards. It does not say what is wrong,
// because whatever it is would be repeated in a task.
func Parse(text string) (s Standards, valid bool) {
	// A name that is there twice is refused too, because the later value would win.
	err := json.Unmarshal([]byte(text), &s, json.RejectUnknownMembers(true))
	return s, err == nil && (s.Landing.By == denden || s.Landing.By == "person") &&
		(len(s.Owner.Keys) == 0 || isOrigin(s.Owner.Origin)) &&
		!slices.ContainsFunc(s.Owner.Keys, func(key []byte) bool { _, err := passkey.Key(key); return err != nil }) &&
		!slices.ContainsFunc(s.Policies, func(p Policy) bool {
			return names[p.Step] == 0 || p.Effect == "" || len(p.Effect) > maxEffect || len(p.Files) == 0 ||
				p.Reviews != nil && (outside(p.Reviews.Judgments) || outside(p.Reviews.Providers))
		})
}

// outside reports whether nobody could review so often. Landing knows two reviews.
func outside(count int) bool { return count < 1 || count > 2 }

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

func isOrigin(text string) bool { return origin.MatchString(text) && !strings.HasSuffix(text, ":443") }

// Floor is the source of what the code asks for, whatever the standards say.
const Floor = "the floor in the code"

// Need is a step that something needs, why, and the rule's source, which is File or Floor.
type Need struct {
	Step   Step
	Why    string
	Source string
}

// ForFile returns what a change to a file needs: the highest step of the floor and of the
// policies that name it. A file that no policy names could have any effect.
func (s Standards) ForFile(name string) Need {
	need, named := Need{Rule, "", File}, false
	for _, p := range floor {
		if lists(p.files, name) && p.step > need.Step {
			need = Need{p.step, p.why, Floor}
		}
	}
	for _, p := range s.Policies {
		if !lists(p.Files, name) {
			continue
		}
		named = true
		if step := names[p.Step]; step > need.Step {
			need = Need{step, p.Effect, File}
		}
	}
	if !named && need.Step < Person {
		return Need{Person, "no policy names it", File}
	}
	return need
}

func lists(files []string, name string) bool {
	return slices.ContainsFunc(files, func(listed string) bool {
		return name == listed || strings.HasSuffix(listed, "/") && strings.HasPrefix(name, listed)
	})
}

// floor is what the standards cannot lower. A line too many in them opens none of it.
var floor = []struct {
	step  Step
	why   string
	files []string
}{
	{Owner, "it says who has to approve what", []string{".denden/", "internal/approval/"}},
	{Owner, "it holds what the owner has decided", []string{"docs/decisions.md"}},
	{Person, "it holds the rules of approval, or what enforces them", append(workspace.Guarded(),
		".github/", "AGENTS.md", "CLAUDE.md", "compose.yaml", "scripts/", "cmd/",
		"internal/app/", "internal/cli/", "internal/contract/", "internal/decision/",
		"internal/project/", "internal/propose/", "internal/review/",
	)},
	{Person, "it holds logins, secrets, or what confines a program", []string{
		"internal/authority/", "internal/config/", "internal/develop/write.go", "internal/httpserver/", "internal/pages/static/passkey.js", "internal/program/", "internal/push/", "internal/runas/", "internal/stop/", "project.go",
	}},
	{Person, "it holds a limit on spending", []string{
		"internal/claude/", "internal/codex/", "internal/model/", "internal/plans/", "internal/postgres/", "internal/scheduler/", "internal/task/", "internal/work/",
	}},
	{StrongerModel, "a mistake in it could pass unseen, or last", []string{
		"Dockerfile", "go.mod", "go.sum", "gen/", "proto/", "docs/design.md", "docs/roadmap.md", "docs/v2.md",
		"internal/knowledge/", "internal/pages/decisions.go", "internal/pages/decisions.html", "internal/pages/pages.html", "internal/pages/static/", "internal/testkit/", "internal/value/",
	}},
}
