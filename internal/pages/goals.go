package pages

// The top of the page of changes says how Denden is doing against its goal. All
// that it says of the goal is read from the roadmap, as the project documents
// hold it: there is no second list of goals here.

import (
	"context"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/structpb"

	knowledgev1 "github.com/davecarr1024/denden/gen/denden/knowledge/v1"
	"github.com/davecarr1024/denden/internal/project"
)

const (
	// roadmapWait is how long reading the roadmap may hold up the list below it.
	roadmapWait = 2 * time.Second
	// roadmapBytes is the longest roadmap that is shown.
	roadmapBytes = 256 << 10
	// summaryRunes is how much of a longer entry is shown before it is opened.
	summaryRunes = 140
)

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
	// Statuses are what the roadmap itself states about the proof run.
	Statuses []goalStatus
	Missing  []string
	Goal     []goalEntry
	Firm     []goalEntry
	Run      []goalEntry
}

type goalStatus struct{ Name, Status string }

// goalEntry is a paragraph, an item of a list, or a row of a table.
type goalEntry struct {
	Text string
	// Summary is the start of a text that has to be opened to be read whole.
	Summary string
	// Sign says that the entry is one that evidence could be recorded for.
	Sign bool
}

// goalCache keeps what was read of the latest version that was checked against
// its source. A version never changes, so a page that asks again and again
// does not fetch it again.
type goalCache struct {
	mu   sync.Mutex
	last goalReading
}

// goals reads the roadmap. A failure is something to say on the page, and
// never keeps the rest of the page from being shown.
func (p pages) goals(ctx context.Context) goalReading {
	ctx, cancel := context.WithTimeout(ctx, roadmapWait)
	defer cancel()
	unreadable := goalReading{Problem: "Denden cannot read the project documents now."}
	listed, err := p.Knowledge.ListItems(ctx, connect.NewRequest(&knowledgev1.ListItemsRequest{Prefix: project.Documents, Limit: 1}))
	if err != nil {
		return unreadable
	}
	items := listed.Msg.Items
	if len(items) == 0 || items[0].GetRef().GetItem() != project.Documents {
		return goalReading{Problem: "The project documents have not been synced yet."}
	}
	version, revision := items[0].Ref.Version, items[0].GetSource().GetRevision()
	p.roadmap.mu.Lock()
	last := p.roadmap.last
	p.roadmap.mu.Unlock()
	if last.Version == version && last.Revision == revision {
		return last
	}
	// The latest version may be an edit by hand, which is not what docs/roadmap.md
	// says at its revision.
	checked, err := project.Reconciled(ctx, p.Tasks, revision, version)
	if err != nil {
		return unreadable
	}
	if !checked {
		return goalReading{Problem: "Denden has no record that it checked the latest project documents against main, so nothing of them is shown."}
	}
	got, err := p.Knowledge.GetVersion(ctx, connect.NewRequest(&knowledgev1.GetVersionRequest{Item: project.Documents, Version: version}))
	if err != nil {
		return unreadable
	}
	read := readingOf(got.Msg.GetVersion())
	read.Version, read.Revision = version, revision
	p.roadmap.mu.Lock()
	p.roadmap.last = read
	p.roadmap.mu.Unlock()
	return read
}

func readingOf(version *knowledgev1.Version) goalReading {
	documents := &structpb.Struct{}
	if version.GetValue().UnmarshalTo(documents) != nil {
		return goalReading{Problem: "The project documents are in a form that this program does not know."}
	}
	text := documents.Fields["docs/roadmap.md"].GetStringValue()
	switch {
	case text == "":
		return goalReading{Problem: "The project documents hold no docs/roadmap.md."}
	case len(text) > roadmapBytes:
		return goalReading{Problem: "docs/roadmap.md is too large to show here."}
	}
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	read := goalReading{Statuses: statedStatuses(lines)}
	section := func(name string, whole bool) []goalEntry {
		found, ok := roadmapSection(lines, name, whole)
		if !ok {
			read.Missing = append(read.Missing, name)
		}
		return entriesOf(found)
	}
	// The goal has the other sections below it, so it ends at the first of them.
	read.Goal = section("The Goal", false)
	read.Firm = section("What Stays Firm", true)
	read.Run = section("The Proof Run", true)
	// The first paragraph of the goal says whether it is open. Show it whole.
	if len(read.Goal) > 0 {
		read.Goal[0].Summary = ""
	}
	return read
}

// roadmapSection returns the lines below a heading, up to the next heading that
// is not below it. A section that is not whole ends at any heading.
func roadmapSection(lines []string, name string, whole bool) ([]string, bool) {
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
		if level > 0 {
			found = append(found, line)
		}
	}
	return found, level > 0
}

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

// statedStatuses finds what a table with a Status column says of a row that
// links to the proof run.
func statedStatuses(lines []string) []goalStatus {
	var statuses []goalStatus
	fenced := false
	for i := 0; i < len(lines); i++ {
		if fences(lines[i]) {
			fenced = !fenced
		}
		rows, next := tableAt(lines, i)
		if fenced || next == i {
			continue
		}
		i = next - 1
		for n := 1; n < len(rows); n++ {
			column := slices.Index(rows[0], "Status")
			if column > 0 && column < len(rows[n]) && rows[n][column] != "" && strings.Contains(rows[n][0], "](#the-proof-run)") {
				statuses = append(statuses, goalStatus{Name: plain(rows[n][0]), Status: plain(rows[n][column])})
			}
		}
	}
	return statuses
}

// plain takes the marks of links and emphasis out of a text. The page shows
// it as text, and follows no link of it.
func plain(text string) string {
	text = markdownLink.ReplaceAllString(text, "$1")
	return markedEmphasis.ReplaceAllString(strings.ReplaceAll(text, "**", ""), "$1")
}
