package pages_test

import (
	"strings"
	"testing"
)

func TestSettingsThatAreGroupsAreNamedOrCounted(t *testing.T) {
	t.Parallel()
	const config, where = ".denden/project.json", "Changed rule, in .denden/project.json"
	paths := `["internal/develop/", "internal/drift/", "internal/pages/", "internal/show/"]`
	plainOne := func(step string) string { return `{"step": "` + step + `", "files": ` + paths + `}` }
	named := `{"effect": "no promise to a user is at risk", "files": ` + paths + `}`
	long := `"` + strings.Repeat("a", 70) + `"`
	other := `"` + strings.Repeat("b", 70) + `"`
	three := plainOne("a") + "," + plainOne("b") + "," + plainOne("c")
	for name, test := range map[string]struct{ before, after, said string }{
		"nothing to name": {`{"approval": []}`, `{"approval": [` + three + `]}`, "approval: 3 entries added"},
		"one taken out":   {`{"approval": [` + plainOne("a") + `]}`, `{"approval": []}`, "approval: 1 entry taken out"},
		"named": {
			`{"approval": []}`,
			`{"approval": [` + named + `, {"name": "check"}]}`,
			"approval: added “no promise to a user is at risk”, “check”",
		},
		"some named": {
			`{"approval": []}`, `{"approval": [{"name": "check"}, ` + three + `]}`, "approval: added “check” and 3 more",
		},
		"long values":       {`{"x": []}`, `{"x": [` + long + `, ` + other + `]}`, "x: 2 entries added"},
		"long for long":     {`{"x": ` + long + `}`, `{"x": ` + other + `}`, "x: changed, too long to show"},
		"a group for a one": {`{"x": 1}`, `{"x": {"a": 1}}`, "x: from 1 to a group of settings"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			body := compared(t, config, test.before, test.after)
			shows(t, body, summary(test.said, where), "The rest is in the stored version")
		})
	}
}

func TestAShortSentenceIsToldWithWhatFollows(t *testing.T) {
	t.Parallel()
	const watching = "docs/watching.md"
	for name, test := range map[string]struct{ path, before, after, said string }{
		"both new": {
			"AGENTS.md", "## Rule\n", "## Rule\n\n- **Quiet.** These are no decisions.\n",
			"Quiet. These are no decisions.",
		},
		"only the short one new": {
			"AGENTS.md", "## Rule\n\nThese are no decisions.\n", "## Rule\n\nProgress. These are no decisions.\n",
			"Progress. These are no decisions.",
		},
		"two short ones": {
			watching, "", "## New\n\nQuiet. Very quiet. Nothing rings at night.\n",
			"Quiet. Very quiet. Nothing rings at night.",
		},
		"taken out": {
			"AGENTS.md", "## Rule\n\nStays here now. Quiet. Nothing rings at night.\n", "## Rule\n\nStays here now.\n",
			"Taken out: Quiet. Nothing rings at night.",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			body := compared(t, test.path, test.before, test.after)
			shows(t, body, "<summary>"+test.said+"<br>", "<p>"+strings.TrimPrefix(test.said, "Taken out: ")+"</p>")
		})
	}
}

func TestAnOpenedTextDoesNotEndBeforeAMissingList(t *testing.T) {
	t.Parallel()
	const rest = "The rest is in the stored version"
	const list = "\n\n- One thing.\n- Another thing.\n"

	// The items are not new.
	body := compared(t, "AGENTS.md", "## Rule\n"+list, "## Rule\n\nAsk the owner first. Denden does these:"+list)
	shows(t, body, "<p>Ask the owner first.</p>", rest)
	lacks(t, body, "does these:")

	// There is no room for the items.
	long := "Word" + strings.Repeat(" word", 199)
	body = compared(t, "AGENTS.md", "## Rule\n", "## Rule\n\nDenden does these:\n\n- "+long+".\n")
	shows(t, body, rest)
	lacks(t, body, "<p>Denden does these:</p>")

	// What was taken out leaves no empty heading.
	body = compared(t, "AGENTS.md", "## Rule\n\nDenden does these:"+list, "## Rule\n"+list)
	shows(t, body, summary("Taken out: Denden does these:", "Changed rule, in Rule"), `version=1">`+rest)
	lacks(t, body, "<p>Taken out:</p>")
}
