// Package approval says who has to approve something. A project's standards name
// effects, how each is recognized, and the lowest step that may say yes to it. Below them
// is a floor in the code, which no setting lowers.
package approval

import (
	"encoding/json"
	"errors"
	"io"
	"slices"
	"strings"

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
	Person
)

var names = map[string]Step{"rule": Rule, "model": Model, "stronger model": StrongerModel, "person": Person}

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
	decoder := json.NewDecoder(strings.NewReader(text))
	decoder.DisallowUnknownFields()
	err := decoder.Decode(&s)
	_, after := decoder.Token()
	return s, err == nil && errors.Is(after, io.EOF) && (s.Landing.By == "denden" || s.Landing.By == "person") &&
		!slices.ContainsFunc(s.Policies, func(p Policy) bool {
			return names[p.Step] == 0 || p.Effect == "" || len(p.Effect) > maxEffect || len(p.Files) == 0
		})
}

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
	{Need{Person, "it holds the rules of approval, or what enforces them"}, append(workspace.Guarded(),
		".denden/", ".github/", "AGENTS.md", "CLAUDE.md", "docs/decisions.md", "compose.yaml", "scripts/", "cmd/",
		"internal/app/", "internal/cli/", "internal/contract/", "internal/decision/",
		"internal/project/", "internal/propose/", "internal/review/",
	)},
	{Need{Person, "it holds logins, secrets, or what confines a program"}, []string{
		"internal/authority/", "internal/config/", "internal/develop/write.go", "internal/httpserver/", "internal/program/", "internal/push/", "internal/runas/",
	}},
	{Need{Person, "it holds a limit on spending"}, []string{
		"internal/claude/", "internal/codex/", "internal/model/", "internal/plans/", "internal/postgres/", "internal/scheduler/", "internal/task/", "internal/work/",
	}},
	{Need{StrongerModel, "a mistake in it could pass unseen, or last"}, []string{
		"Dockerfile", "go.mod", "go.sum", "gen/", "proto/", "docs/design.md", "docs/roadmap.md", "docs/v2.md",
		"internal/knowledge/", "internal/pages/decisions.go", "internal/pages/decisions.html", "internal/pages/static/live.js", "internal/testkit/", "internal/value/",
	}},
}
