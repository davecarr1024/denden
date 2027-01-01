package review

import (
	"regexp"
	"slices"
	"strings"
	"testing"

	reviewv1 "github.com/davecarr1024/denden/gen/denden/review/v1"
	"github.com/davecarr1024/denden/internal/project"
)

// section is a section with a name, as the long documents have them.
func section(name, heading, body string) string {
	return "<a name=\"" + name + "\"></a>\n## " + heading + "\n\n" + body + "\n\n"
}

// touching is the material of a change to a file, under a design.
func touching(design, file, lines string) *reviewv1.Material {
	m := &reviewv1.Material{
		Rules:      []*reviewv1.File{{Path: "docs/design.md", Text: design}},
		Difference: "diff --git a/f b/f\n--- a/from_header\n+++ b/from_header\n@@ -1 +1 @@\n" + lines,
	}
	if file != "" {
		m.Files = []*reviewv1.File{{Path: file}}
	}
	return m
}

func TestWhichSectionsConcernAChange(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		body, file, lines string
		want              bool
	}{
		"a changed file":            {"In [the code](../internal/a/b.go).", "internal/a/b.go", "", true},
		"its folder":                {"`internal/a/` does it.", "internal/a/b.go", "", true},
		"a folder under cmd":        {"It is in cmd/x.", "cmd/x/main.go", "", true},
		"a file at the top":         {"Read go.mod.", "go.mod", "", true},
		"a folder elsewhere":        {"`web/` does it.", "web/page.js", "", false},
		"the top of the code":       {"`internal/` holds it.", "internal/b.go", "", false},
		"another file of it":        {"`internal/a/c.go` does it.", "internal/a/b.go", "", false},
		"a longer name":             {"`internal/ab` does it.", "internal/a/b.go", "", false},
		"the same name elsewhere":   {"`x/go.mod`", "go.mod", "", false},
		"no file":                   {"Anything.", "", "", false},
		"a name with a capital":     {"`work.HandOff` ends it.", "x", "-\twork.HandOff()\n", true},
		"a name with an underscore": {"Set `max_tries`.", "x", "+max_tries = 1\n", true},
		"a word":                    {"`Claim` it.", "x", "+Claim()\n", false},
		"a short name":              {"`aB_`", "x", "+aB_\n", false},
		"outside a code span":       {"HandOff ends it.", "x", "+HandOff\n", false},
		"in a fenced block":         {"```\n`HandOff`\n```", "x", "+HandOff\n", false},
		"on an unchanged line":      {"`HandOff`", "x", " HandOff\n", false},
		"in the head of a diff":     {"`from_header`", "x", "", false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			m := touching(section("one", "One", test.body), test.file, test.lines)
			shown := shownRules(m)["docs/design.md"]
			if got := strings.Contains(shown, "## One"); got != test.want {
				t.Errorf("shown = %q, want the section: %v", shown, test.want)
			}
		})
	}
}

func TestASectionThatTheChangeAltersConcernsIt(t *testing.T) {
	t.Parallel()
	one, two := section("one", "One", "First"), section("two", "Two", "Second")
	base := one + strings.TrimSuffix(two, "\n")
	altered := touching(base, "docs/design.md", "")
	altered.Files[0].Text = section("one", "One", "Changed") + two + section("new", "New", "Third")
	deleted := touching(base, "", "")
	deleted.Unshown = []string{"docs/design.md"}
	for name, test := range map[string]struct {
		material *reviewv1.Material
		want     string
	}{
		"altered": {altered, one + "\n[This document also has these sections, which are not shown here: Two]\n"},
		"deleted": {deleted, base},
	} {
		if got := shownRules(test.material)["docs/design.md"]; got != test.want {
			t.Errorf("%s: shown = %q, want %q", name, got, test.want)
		}
	}
}

func TestOneStepOfLinksIsFollowed(t *testing.T) {
	t.Parallel()
	design := "Before.\n\n" +
		section("a", "A", "`internal/a` does [this](#b) and [that](developing.md#d).") +
		section("b", "B", "See [more](#c).") +
		section("c", "C", "Too far.")
	m := touching(design, "internal/a/a.go", "")
	m.Rules = append(m.Rules,
		&reviewv1.File{Path: "docs/developing.md", Text: section("d", "D", "Linked.") + section("e", "E", "Not.")},
		&reviewv1.File{Path: "docs/watching.md", Text: "## No names\n\nAll of it.\n"},
		&reviewv1.File{Path: "AGENTS.md", Text: section("f", "F", "Whole.")})

	got := shownRules(m)

	const left = "\n[This document also has these sections, which are not shown here: "
	for path, want := range map[string]string{
		"docs/design.md": section("a", "A", "`internal/a` does [this](#b) and [that](developing.md#d).") +
			section("b", "B", "See [more](#c).") + left + "what stands before the first heading; C]\n",
		"docs/developing.md": section("d", "D", "Linked.") + left + "E]\n",
		"docs/watching.md":   "## No names\n\nAll of it.\n",
		"AGENTS.md":          section("f", "F", "Whole."),
	} {
		if got[path] != want {
			t.Errorf("%s: shown = %q, want %q", path, got[path], want)
		}
	}
}

func TestTheStandInWithLittleRoomIsShownTheSections(t *testing.T) {
	t.Parallel()
	design := section("one", "One", "`internal/a` does it.") + section("two", "Two", strings.Repeat("d", standInRoom))
	m := touching(design, "internal/a/a.go", "")
	standIn := defects
	standIn.room = standInRoom

	left := leftOut(standIn, m)
	asked := question(standIn, m, project.Definition())

	if !slices.Equal(left, nil) || !strings.Contains(asked, "## One") || strings.Contains(asked, "## Two") {
		t.Errorf("left out %v, and asked %q", left, asked)
	}
}

func TestAnInvariantQuestionIsOtherwiseAsBefore(t *testing.T) {
	t.Parallel()
	one := section("one", "One", "`internal/a` does it.")
	long := touching(one+section("two", "Two", "Not."), "internal/a/a.go", "")
	short := touching("SHOWN", "internal/a/a.go", "")
	border := regexp.MustCompile(`material [0-9a-f]{64}`)

	got := question(defects, long, project.Definition())
	want := question(defects, short, project.Definition())

	shown := one + "\n[This document also has these sections, which are not shown here: Two]\n"
	got = border.ReplaceAllString(strings.Replace(got, shown, "SHOWN", 1), "material")
	if want = border.ReplaceAllString(want, "material"); got != want {
		t.Errorf("question = %q, want %q", got, want)
	}
}
