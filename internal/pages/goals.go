package pages

// The page Bootstrap says how Denden is doing against its goal. All
// that it says of the goal is read from the roadmap, as the project documents
// hold it: there is no second list of goals here.

import (
	"context"
	"regexp"
	"strings"
)

// summaryRunes is how much of a longer entry is shown before it is opened.
const summaryRunes = 140

var (
	listMarker     = regexp.MustCompile(`^\s*([-*+]|[0-9]+\.)\s+`)
	markdownLink   = regexp.MustCompile(`\[([^\]]*)\]\([^)]*\)`)
	markedEmphasis = regexp.MustCompile(`\*([^*]+)\*`)
)

// goalReading is what one version of the project documents says of the goal.
type goalReading struct {
	// Problem says why nothing of the roadmap is shown.
	Problem  string
	Version  int32
	Revision string
	Missing  []string
	Goal     []goalEntry
	Firm     []goalEntry
	Run      []goalEntry
}

// goalEntry is a paragraph, an item of a list, or a row of a table.
type goalEntry struct {
	Text string
	// Summary is the start of a text that has to be opened to be read whole.
	Summary string
	// Sign says that the entry is one that evidence could be recorded for.
	Sign bool
}

// goals reads the roadmap.
func (p pages) goals(ctx context.Context) goalReading {
	return goalsOf(p.document(ctx, orderPath))
}

// goalsOf reads what one edition of the roadmap says of the goal.
func goalsOf(document projectDocument) goalReading {
	read := goalReading{Problem: document.Problem, Version: document.Version, Revision: document.Revision}
	if read.Problem != "" {
		return read
	}
	lines := strings.Split(document.Text, "\n")
	section := func(name string, whole bool) []goalEntry {
		found, ok := sectionOf(lines, name, whole)
		if !ok {
			read.Missing = append(read.Missing, name)
		}
		return entriesOf(found)
	}
	// The goal has the other sections below it, so it ends at the first of them.
	read.Goal = section("The Goal", false)
	read.Firm = section("What Stays Firm", true)
	read.Run = section("Days Without A Session", true)
	// The first paragraph of the goal says whether it is open. Show it whole.
	if len(read.Goal) > 0 {
		read.Goal[0].Summary = ""
	}
	return read
}

// sectionOf returns the lines below a heading, up to the next heading that
// is not below it. A section that is not whole ends at any heading.
func sectionOf(lines []string, name string, whole bool) ([]string, bool) {
	var found []string
	level, fenced := 0, false
	for _, line := range lines {
		if fences(line) {
			fenced = !fenced
		}
		depth, title := headingOf(line)
		switch {
		case fenced || depth == 0:
		case level > 0 && (!whole || depth <= level):
			return found, true
		case level == 0 && strings.EqualFold(title, name):
			level = depth
			continue
		}
		// The name of the section that comes next is not for the page.
		if level > 0 && (fenced || !sectionName.MatchString(line)) {
			found = append(found, line)
		}
	}
	return found, level > 0
}

var sectionName = regexp.MustCompile(`^<a name="[^"]+"></a>\s*$`)

// fences reports whether a line starts or ends an example.
func fences(line string) bool {
	return strings.HasPrefix(strings.TrimSpace(line), "```")
}

func headingOf(line string) (int, string) {
	rest := strings.TrimLeft(line, "#")
	if rest == line || !strings.HasPrefix(rest, " ") {
		return 0, ""
	}
	return len(line) - len(rest), strings.TrimSpace(rest)
}

func entriesOf(lines []string) []goalEntry {
	var entries []goalEntry
	var words []string
	item := false
	add := func(text string, sign bool) {
		entry := goalEntry{Text: text, Sign: sign}
		if runes := []rune(text); len(runes) > summaryRunes {
			entry.Summary = string(runes[:summaryRunes]) + "…"
		}
		entries = append(entries, entry)
	}
	end := func() {
		if len(words) > 0 {
			add(plain(strings.Join(words, " ")), item)
		}
		words, item = nil, false
	}
	for i := 0; i < len(lines); i++ {
		line := strings.TrimSpace(lines[i])
		depth, title := headingOf(line)
		switch marker := listMarker.FindString(lines[i]); {
		case line == "":
			end()
		case fences(line):
			end()
			// An example is shown as it is written, and holds no sign.
			var example []string
			for i++; i < len(lines) && !fences(lines[i]); i++ {
				if said := strings.TrimSpace(lines[i]); said != "" {
					example = append(example, said)
				}
			}
			if len(example) > 0 {
				add(strings.Join(example, " "), false)
			}
		case depth > 0:
			end()
			add(plain(title), false)
		case strings.HasPrefix(line, "|"):
			end()
			rows, next := tableAt(lines, i)
			for n := 1; n < len(rows); n++ {
				var said []string
				for column := 1; column < min(len(rows[0]), len(rows[n])); column++ {
					said = append(said, plain(rows[0][column])+": "+plain(rows[n][column]))
				}
				// A measure and its threshold stay in view together.
				entries = append(entries, goalEntry{Text: plain(rows[n][0]) + " — " + strings.Join(said, "; "), Sign: true})
			}
			i = next - 1
		case marker != "":
			end()
			words, item = []string{strings.TrimSpace(lines[i][len(marker):])}, true
		default:
			words = append(words, line)
		}
	}
	end()
	return entries
}

// tableAt returns the cells of the table that starts at a line, without the
// line under its head, and the line after the table.
func tableAt(lines []string, start int) ([][]string, int) {
	var rows [][]string
	end := start
	for ; end < len(lines) && strings.HasPrefix(strings.TrimSpace(lines[end]), "|"); end++ {
		line := strings.TrimSpace(lines[end])
		if strings.Trim(line, "|-: ") == "" {
			continue
		}
		cells := strings.Split(strings.Trim(line, "|"), "|")
		for i := range cells {
			cells[i] = strings.TrimSpace(cells[i])
		}
		rows = append(rows, cells)
	}
	return rows, end
}

// plain takes the marks of links and emphasis out of a text. The page shows
// it as text, and follows no link of it.
func plain(text string) string {
	text = markdownLink.ReplaceAllString(text, "$1")
	return markedEmphasis.ReplaceAllString(strings.ReplaceAll(text, "**", ""), "$1")
}
