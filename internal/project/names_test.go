package project

import (
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"unicode"
)

// named lists the documents whose sections all have a name that stays.
var named = []string{"docs/decisions.md", "docs/design.md", "docs/developing.md", "docs/roadmap.md", "docs/standing.md", "docs/watching.md"}

var (
	headingLine = regexp.MustCompile(`^#{1,6}\s+(.+?)\s*#*$`)
	nameLine    = regexp.MustCompile(`^<a name="([a-z0-9]+(?:-[a-z0-9]+)*)"></a>$`)
	fenceLine   = regexp.MustCompile("^ {0,3}(```|~~~)")
	codeSpan    = regexp.MustCompile("`[^`]*`")
	linkTarget  = regexp.MustCompile(`\]\(([^()\s]+)\)`)
)

// wrongNames says what is wrong with the names and links of documents, by their path.
// exists reports whether the repository has a file that is not among them.
func wrongNames(documents map[string]string, named []string, exists func(string) bool) []string {
	var wrong []string
	report := func(name string, line int, format string, about ...any) {
		wrong = append(wrong, fmt.Sprintf("%s:%d: ", name, line)+fmt.Sprintf(format, about...))
	}
	type link struct {
		from   string
		line   int
		target string
	}
	var links []link
	places := map[string]map[string]bool{}
	taken := map[string]string{}
	for _, name := range slices.Sorted(maps.Keys(documents)) {
		stays := slices.Contains(named, name)
		places[name] = map[string]bool{}
		used := map[string]bool{}
		fenced, titled, before := false, false, ""
		for i, line := range strings.Split(documents[name], "\n") {
			line = strings.TrimSuffix(line, "\r")
			last := before
			before = line
			if fenceLine.MatchString(line) {
				fenced = !fenced
			}
			if fenced {
				continue
			}
			if given := nameLine.FindStringSubmatch(line); given != nil {
				if other, twice := taken[given[1]]; twice {
					report(name, i+1, "%s has the name %q already, and a name is given once in all documents", other, given[1])
				}
				taken[given[1]] = fmt.Sprintf("%s:%d", name, i+1)
				places[name][given[1]] = true
			}
			if title := headingLine.FindStringSubmatch(line); title != nil {
				anchor := githubAnchor(title[1], used)
				switch {
				case !stays:
					places[name][anchor] = true
				case !titled:
				case !nameLine.MatchString(last):
					report(name, i+1, "give %q a name that stays, on a line of its own right above it: <a name=%q></a>", title[1], anchor)
				}
				titled = true
			}
			for _, found := range linkTarget.FindAllStringSubmatch(codeSpan.ReplaceAllString(line, ""), -1) {
				links = append(links, link{name, i + 1, found[1]})
			}
		}
	}
	for _, l := range links {
		file, place, _ := strings.Cut(l.target, "#")
		if strings.Contains(file, ":") {
			continue
		}
		to := l.from
		if file != "" {
			to = path.Join(path.Dir(l.from), file)
		}
		known, document := places[to]
		switch {
		case !document && !exists(to):
			report(l.from, l.line, "the link to %s leads to no file", l.target)
		case document && place != "" && !known[place] && slices.Contains(named, to):
			report(l.from, l.line, "the link to %s needs the name above a heading of %s", l.target, to)
		case document && place != "" && !known[place]:
			report(l.from, l.line, "the link to %s leads to no heading", l.target)
		}
	}
	return wrong
}

// githubAnchor is the place in a page that GitHub makes of a heading.
func githubAnchor(title string, used map[string]bool) string {
	title = strings.ReplaceAll(regexp.MustCompile(`\[([^\]]*)\]\([^)]*\)`).ReplaceAllString(title, "$1"), "`", "")
	anchor := strings.Map(func(r rune) rune {
		switch {
		case unicode.IsLetter(r), unicode.IsDigit(r), r == '-', r == '_':
			return unicode.ToLower(r)
		case r == ' ':
			return '-'
		}
		return -1
	}, title)
	free := anchor
	for n := 1; used[free]; n++ {
		free = anchor + "-" + strconv.Itoa(n)
	}
	used[free] = true
	return free
}

func TestSectionsHaveNamesThatStayAndLinksLeadSomewhere(t *testing.T) {
	t.Parallel()
	repository := os.DirFS("../..")
	documents := map[string]string{}
	for _, pattern := range []string{"*.md", "docs/*.md"} {
		names, err := fs.Glob(repository, pattern)
		if err != nil {
			t.Fatal(err)
		}
		for _, name := range names {
			text, err := fs.ReadFile(repository, name)
			if err != nil {
				t.Fatal(err)
			}
			documents[name] = string(text)
		}
	}
	for _, name := range named {
		if documents[name] == "" {
			t.Errorf("%s is to have names and is not there", name)
		}
	}
	for _, wrong := range wrongNames(documents, named, func(name string) bool {
		_, err := fs.Stat(repository, name)
		return err == nil
	}) {
		t.Error(wrong)
	}
}

func TestWhatIsWrongWithNamesAndLinks(t *testing.T) {
	t.Parallel()
	const good = "# Title\n\nText\n\n<a name=\"first\"></a>\n## Called Otherwise Now\n\nSee [it](#first) and [that](b.md#some-part).\n"
	other := "# Other\n\n## Some `Part`\n\n## Some Part\n\n[one](a.md#first) [two](#some-part-1) [three](../main.go) [out](https://example.com/#x) `[not](one)`\n\n```\n# No heading\n[no link](nowhere.md)\n```\n"
	for name, test := range map[string]struct {
		a, b string
		want []string
	}{
		"all is well":            {good, other, nil},
		"no name":                {good + "## New One\n", other, []string{`docs/a.md:9: give "New One" a name that stays, on a line of its own right above it: <a name="new-one"></a>`}},
		"a name elsewhere":       {good + "<a name=\"new\"></a>\n\n## New One\n", other, []string{`docs/a.md:11: give "New One"`}},
		"a name given twice":     {good + "<a name=\"first\"></a>\n## New One\n", other, []string{`docs/a.md:9: docs/a.md:5 has the name "first" already`}},
		"given in another":       {good, other + "<a name=\"first\"></a>\n", []string{`docs/b.md:13: docs/a.md:5 has the name "first" already`}},
		"by its heading":         {good + "[it](#called-otherwise-now)\n", other, []string{"docs/a.md:9: the link to #called-otherwise-now needs the name above a heading of docs/a.md"}},
		"no such heading":        {good, other + "[gone](#gone)\n", []string{"docs/b.md:13: the link to #gone leads to no heading"}},
		"no such file":           {good, other + "[gone](gone.go)\n", []string{"docs/b.md:13: the link to gone.go leads to no file"}},
		"a renamed section":      {strings.Replace(good, "Called Otherwise Now", "Again", 1), other, nil},
		"a section without name": {strings.Replace(good, "<a name=\"first\"></a>\n", "", 1), "", []string{`docs/a.md:5: give "Called Otherwise Now"`, "docs/a.md:7: the link to #first", "docs/a.md:7: the link to b.md#some-part"}},
	} {
		got := wrongNames(map[string]string{"docs/a.md": test.a, "docs/b.md": test.b}, []string{"docs/a.md"}, func(name string) bool { return name == "main.go" })
		if !slices.EqualFunc(got, test.want, strings.HasPrefix) {
			t.Errorf("%s: %q, want %q", name, got, test.want)
		}
	}
}

// A review is shown the sections that name what its change touches. So each package stands in
// one of them, and what they name is there.
func TestSectionsNameTheirCode(t *testing.T) {
	t.Parallel()
	var code strings.Builder
	for _, name := range []string{"docs/design.md", "docs/developing.md", "docs/watching.md"} {
		text, err := os.ReadFile("../../" + name)
		if err != nil {
			t.Fatal(err)
		}
		for line := range strings.Lines(string(text)) {
			if !strings.HasPrefix(line, "Code: ") {
				continue
			}
			code.WriteString(line)
			for _, span := range codeSpan.FindAllString(line, -1) {
				if _, err := os.Stat("../../" + strings.Trim(span, "`")); err != nil {
					t.Errorf("%s names code that is not there: %s", name, span)
				}
			}
		}
	}
	packages, err := os.ReadDir("..")
	if err != nil {
		t.Fatal(err)
	}
	// These hold a few lines that every part uses, and the tests' own tools.
	small := []string{"build", "rpcerr", "strictjson", "testkit"}
	for _, entry := range packages {
		if entry.IsDir() && !slices.Contains(small, entry.Name()) && !strings.Contains(code.String(), "`internal/"+entry.Name()+"`") {
			t.Errorf("name internal/%s in a line \"Code:\" at the end of the section of docs/design.md that describes it", entry.Name())
		}
	}
}

// formedPiece says what is wrong with the lines of a piece of the plan, which a section is if
// it has a line "Kind:".
func formedPiece(p Piece) []string {
	lines := map[string][]string{}
	for line := range strings.Lines(p.Text) {
		for _, key := range []string{"Kind", "Done when", "Holds while", "Serves"} {
			if value, is := strings.CutPrefix(strings.TrimSpace(line), key+": "); is {
				lines[key] = append(lines[key], value)
			}
		}
	}
	var wrong []string
	shown, other := "Done when", "Holds while"
	switch kind := strings.Join(lines["Kind"], " "); kind {
	case "":
		return nil
	case "development goal.":
	case "operational goal.":
		shown, other = other, shown
	default:
		wrong = append(wrong, "its kind is to be a development goal or an operational goal, not "+strconv.Quote(kind))
	}
	if len(lines[shown]) != 1 || len(lines[other]) != 0 {
		wrong = append(wrong, fmt.Sprintf("it needs one line %q and none %q", shown+":", other+":"))
	}
	if len(lines["Serves"]) != 1 || !pieceLink.MatchString(lines["Serves"][0]) {
		wrong = append(wrong, `it needs one line "Serves:" with a link to a section`)
	}
	return wrong
}

// What the plan holds says which of the goals that last it serves. A goal is a section of the
// roadmap with a line "Purpose:".
func TestThePlanServesTheLastingGoals(t *testing.T) {
	t.Parallel()
	text, err := os.ReadFile("../../docs/roadmap.md")
	if err != nil {
		t.Fatal(err)
	}
	var goals, serving []string
	for _, piece := range Pieces("docs/roadmap.md", string(text)) {
		for line := range strings.Lines(piece.Text) {
			switch {
			case strings.HasPrefix(line, "Purpose: "):
				goals = append(goals, "(#"+piece.Name+")")
			case strings.HasPrefix(line, "Serves: "):
				serving = append(serving, line)
			case piece.Name == "the-order" && strings.HasPrefix(line, "| ") && line[2] >= '1' && line[2] <= '9':
				cells := strings.Split(strings.TrimSpace(line), " | ")
				serving = append(serving, cells[len(cells)-1])
			}
		}
	}
	if len(goals) != 7 || len(serving) < 7 {
		t.Fatalf("%d lasting goals and %d parts that serve one", len(goals), len(serving))
	}
	for _, line := range serving {
		links := regexp.MustCompile(`\([^)]*\)`).FindAllString(line, -1)
		if len(links) == 0 {
			t.Errorf("%q names no goal", line)
		}
		for _, link := range links {
			if !slices.Contains(goals, link) {
				t.Errorf("%q serves %s, which is no lasting goal", line, link)
			}
		}
	}
}

func TestPiecesOfThePlanSayWhatWouldShowThem(t *testing.T) {
	t.Parallel()
	text, err := os.ReadFile("../../docs/roadmap.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, piece := range Pieces("docs/roadmap.md", string(text)) {
		for _, wrong := range formedPiece(piece) {
			t.Errorf("%q in docs/roadmap.md: %s", piece.Heading, wrong)
		}
	}
	const serves = "\n\nServes: [it](#it).\n"
	for text, want := range map[string]int{
		"No piece of the plan.\n":                                            0,
		"Kind: development goal.\n\nDone when: it runs." + serves:            0,
		"Kind: operational goal.\n\nHolds while: it runs." + serves:          0,
		"Kind: operational goal.\n\nDone when: it runs." + serves:            1,
		"Kind: development goal.\n\nDone when: it runs.\n\nServes: me.\n":    1,
		"Kind: development goal.\n\nDone when: a.\n\nDone when: b." + serves: 1,
		"Kind: wish.\n\nHolds while: it runs.\n":                             3,
	} {
		if got := formedPiece(Piece{Text: text}); len(got) != want {
			t.Errorf("%q: %q, want %d", text, got, want)
		}
	}
}
