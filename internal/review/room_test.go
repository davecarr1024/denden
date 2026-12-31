package review

import (
	"slices"
	"strings"
	"testing"

	reviewv1 "github.com/davecarr1024/denden/gen/denden/review/v1"
	"github.com/davecarr1024/denden/internal/project"
)

func TestTheStandInIsShownWhatHasRoom(t *testing.T) {
	const rest = standInRoom - 1000
	standIn := defects
	standIn.room = standInRoom
	material := func(changed int) *reviewv1.Material {
		return &reviewv1.Material{
			Rules: []*reviewv1.File{
				{Path: "AGENTS.md", Text: strings.Repeat("a", 400)},
				{Path: "docs/design.md", Text: strings.Repeat("d", 300)},
				{Path: "docs/developing.md", Text: strings.Repeat("e", 100)},
				{Path: "docs/watching.md", Text: strings.Repeat("w", 200)},
			},
			// Each part of a change counts.
			Commits:    []*reviewv1.Commit{{Message: "m", Patch: strings.Repeat("p", 9)}},
			Difference: strings.Repeat("c", 10),
			Files:      []*reviewv1.File{{Path: "a.go", Text: strings.Repeat("f", changed-20)}},
		}
	}
	for name, test := range map[string]struct {
		kind    kind
		changed int
		left    []string
	}{
		"exactly enough room":     {standIn, rest, nil},
		"the largest goes first":  {standIn, rest + 1, []string{"docs/design.md"}},
		"then the next":           {standIn, rest + 301, []string{"docs/design.md", "docs/watching.md"}},
		"the core rules stay":     {standIn, 2 * standInRoom, []string{"docs/design.md", "docs/developing.md", "docs/watching.md"}},
		"others are shown it all": {defects, 2 * standInRoom, nil},
	} {
		t.Run(name, func(t *testing.T) {
			m := material(test.changed)
			if got := leftOut(test.kind, m); !slices.Equal(got, test.left) {
				t.Errorf("left out %v, want %v", got, test.left)
			}
			q := question(test.kind, m, project.Definition())
			for _, rule := range m.Rules {
				if shown := strings.Contains(q, "# Rules: "+rule.Path); shown == slices.Contains(test.left, rule.Path) {
					t.Errorf("%s shown: %v", rule.Path, shown)
				}
			}
			if named := "left out here: " + strings.Join(test.left, ", ") + "\n"; len(test.left) > 0 && !strings.Contains(q, named) {
				t.Errorf("the question does not say %q", named)
			}
		})
	}
}
