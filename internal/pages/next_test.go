package pages_test

import (
	"os"
	"strings"
	"testing"
)

const nextHeading = "### What Comes First\n\n"

// nextText has text around its list, and an entry that goes over several lines.
const nextText = "# Where Things Stand\n\n" + nextHeading +
	"Three things go on:\n\n```\n1. An example.\n```\n\n" +
	"1. **I can see the progress.** The page answers,\n   one [part](x.md) after\n\n   the <other>.\n" +
	"2. **Changes land.** Fewer need a session.\n\n" +
	"After that comes more.\n\n- **Not numbered** at all.\n\n### Not For Denden To Pick\n\n1. **Not of the list.** No.\n"

// nextOf is the part of the page of changes about what comes next.
func nextOf(t *testing.T, body string) string {
	t.Helper()
	_, after, found := strings.Cut(body, `<section id="next">`)
	part, _, ended := strings.Cut(after, "</section>")
	if !found || !ended {
		t.Fatalf("the page says nothing of what comes next:\n%s", body)
	}
	return part
}

func TestTheChangesSayWhatComesNext(t *testing.T) {
	t.Parallel()
	knowledge := standingOf(t, nextText)
	read := changesWith(t, knowledge)
	body := read()
	part := nextOf(t, body)
	inOrder(t, part,
		"<details><summary>I can see the progress.</summary><p>The page answers, one part after the &lt;other&gt;.</p></details>",
		"<details><summary>Changes land.</summary><p>Fewer need a session.</p></details>",
		`From main at revision abc123, read <time datetime="2026-12-27T12:00:00Z">`,
	)
	for _, unwanted := range []string{"x.md", "An example", "After that", "Not numbered", "Not of the list", "flag"} {
		if strings.Contains(part, unwanted) {
			t.Errorf("want no %q:\n%s", unwanted, part)
		}
	}
	inOrder(t, body, `<section id="now">`, `<section id="next">`, `<h1 id="list">`)

	// The same version is not fetched again. A newer one is, once it is checked.
	fetched := knowledge.gets
	read()
	if knowledge.gets != fetched {
		t.Errorf("the version was fetched again, %d times in all", knowledge.gets)
	}
	knowledge.value, knowledge.version = standingOf(t, "## What Comes First\r\n\r\n1. **Something new.** Because.\r\n").value, 2
	knowledge.checkedBy = ""
	shows(t, nextOf(t, read()), "no record that it checked")
	knowledge.checkedBy = "docs-abc123-1"
	shows(t, nextOf(t, read()), "<summary>Something new.</summary><p>Because.</p>")
}

func TestWhatComesNextInAnotherFormIsNotShown(t *testing.T) {
	t.Parallel()
	const otherForm = "does not hold one numbered list"
	const good = "1. **Title** and why.\n"
	for name, test := range map[string]struct{ text, want string }{
		"no section":           {"## Other\n\n" + good, "has no “What Comes First” section."},
		"no list":              {nextHeading + "Nothing now.\n", otherForm},
		"bullets":              {nextHeading + "- **Title** and why.\n", otherForm},
		"no title":             {nextHeading + good + "2. No title here.\n", otherForm},
		"no reason":            {nextHeading + good + "2. **Only a title**\n", otherForm},
		"only a mark":          {nextHeading + good + "2. **Only a title**.\n", otherForm},
		"a second list":        {nextHeading + good + "\nText.\n\n2. **More** and why.\n", otherForm},
		"a line not indented":  {nextHeading + good + "goes on.\n", otherForm},
		"a list after a fence": {nextHeading + good + "```\n```\n" + good, otherForm},
	} {
		body := changesWith(t, standingOf(t, test.text))()
		part := nextOf(t, body)
		if !strings.Contains(part, test.want) || strings.Count(part, "<p") != 1 || strings.Contains(part, "<li") {
			t.Errorf("%s: want one line that says %q:\n%s", name, test.want, part)
		}
		shows(t, body, `<section id="now">`)
	}
}

// The page and the document cannot drift apart unnoticed.
func TestTheRealStandingSaysWhatComesNext(t *testing.T) {
	t.Parallel()
	text, err := os.ReadFile("../../docs/standing.md")
	if err != nil {
		t.Fatal(err)
	}
	part := nextOf(t, changesWith(t, standingOf(t, string(text)))())
	if !strings.Contains(part, "<li>") {
		t.Errorf("Changes shows nothing of what comes next. docs/standing.md wants a section \"What Comes First\" "+
			"that holds one numbered list with at least one entry. Each entry has a short title in bold and then the "+
			"reason, as in \"1. **Title.** The reason\", and goes on in indented lines. The page says:\n%s", part)
	}
}
