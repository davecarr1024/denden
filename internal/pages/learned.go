package pages

// The page Knowledge begins with what Denden learned lately. It is worked out
// from the stored versions of the project documents, by comparing each version
// that was checked against main with the one checked before it. Nothing is
// recorded, and no model is asked.

import (
	"context"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/anypb"
	"google.golang.org/protobuf/types/known/structpb"

	knowledgev1 "github.com/davecarr1024/denden/gen/denden/knowledge/v1"
	"github.com/davecarr1024/denden/internal/authority"
	"github.com/davecarr1024/denden/internal/project"
)

const (
	// learnWait is how long comparing versions may hold up the rest of the page.
	learnWait = time.Second
	// learnPairs is how many pairs of versions that are new to the server one
	// page compares at most.
	learnPairs = 4
	// learnShown is how many lines are shown at once. The others are folded.
	learnShown = 10
	// learnRunes is how much of the new text a line shows at most.
	learnRunes = 600
)

// The kinds of lines.
const (
	learnedRule    = "Changed rule"
	learnedFinding = "Finding from a review"
	learnedDoing   = "What Denden does"
)

// anchorLine is the line that gives the section below it a name that stays.
var anchorLine = regexp.MustCompile(`^<a name="([^"]*)"></a>$`)

// learnedKind says what a change of a document is, or "" if it gives no line.
func learnedKind(path string) string {
	switch {
	case path == "AGENTS.md" || path == ".denden/project.json":
		return learnedRule
	case path == "docs/design-reviews.md" || strings.HasPrefix(path, "docs/retrospective"):
		return learnedFinding
	case path == "docs/design.md" || path == "docs/watching.md":
		return learnedDoing
	}
	return ""
}

// learnedCache keeps the lines of each version that was compared. A version
// never changes, so each pair is compared once.
type learnedCache struct {
	// busy is held by the one reading that compares, the only one that adds to
	// what is kept. mu guards that, and is never held over a call.
	busy chan struct{}
	mu   sync.Mutex
	// lines are those of a version against the one checked before it.
	lines map[int32][]learnedLine
	// left are the versions that no line is worked out from.
	left map[int32]bool
}

// learnedLine is what one version changed in one document.
type learnedLine struct {
	// Key names it, so that it stays open when the page is read again.
	Key, Kind, Heading string
	// Others are the further headings, and Text is the start of what is new.
	Others, Text []string
	Day          string
	// Ref is the stored version, and Commit its address on GitHub, or "".
	Ref    *knowledgev1.Ref
	Commit string
}

type learnedDay struct {
	Day   string
	Lines []learnedLine
}

// learnedBoard is what the page says of what was learned.
type learnedBoard struct {
	// Problem says why there is nothing to show.
	Problem string
	// Partial says that older versions are not compared yet, and LeftOut that a
	// version could not be used.
	Partial, LeftOut bool
	// Latest are the days of the latest lines, and Older those of the Folded
	// others.
	Latest, Older []learnedDay
	Folded        int
}

// edition is what is read of a version of the documents to compare it.
type edition struct {
	version     int32
	day, commit string
	texts       map[string]string // Only of the documents that can give a line.
}

// learned compares the versions of the project documents, the latest first. A
// failure is something to say on the page.
func (p pages) learned(ctx context.Context) learnedBoard {
	if authority.Reader(ctx) { // Also what is kept from an earlier reading is not for them.
		return learnedBoard{Problem: "Only who may act here sees what the project documents say."}
	}
	ctx, cancel := context.WithTimeout(ctx, learnWait)
	defer cancel()
	unreadable := learnedBoard{Problem: "Denden cannot read the project documents now."}
	listed, err := p.Knowledge.ListItems(ctx, connect.NewRequest(&knowledgev1.ListItemsRequest{Prefix: project.Documents, Limit: 1}))
	if err != nil {
		return unreadable
	}
	items := listed.Msg.Items
	if len(items) == 0 || items[0].GetRef().GetItem() != project.Documents {
		return learnedBoard{Problem: "The project documents have not been synced yet."}
	}
	latest := items[0].Ref.Version
	unchecked := false
	// A reading whose time runs out while another compares shows what is kept.
	select {
	case p.learning.busy <- struct{}{}:
		unchecked, err = p.compare(ctx, latest, items[0].GetSource().GetRevision())
		<-p.learning.busy
		if err != nil {
			return unreadable
		}
	case <-ctx.Done():
	}
	if !unchecked {
		return p.learning.board(latest)
	}
	board := p.learning.board(latest - 1)
	board.LeftOut = true
	return board
}

// compare compares a few pairs of versions that are not compared yet, the latest
// first. It reports whether the latest is not checked against main. Want of time
// is no failure, because the next page reads on.
func (p pages) compare(ctx context.Context, latest int32, revision string) (unchecked bool, failure error) {
	cache := p.learning
	late := func(err error) bool {
		return ctx.Err() != nil || connect.CodeOf(err) == connect.CodeDeadlineExceeded
	}
	version, pairs := latest, 0
	// The latest version may not be checked yet. That is asked before it is read,
	// and asked again by the next page.
	if _, compared := cache.lines[latest]; !compared {
		checked, err := project.Reconciled(ctx, p.Tasks, revision, latest)
		switch {
		case err != nil && late(err):
			return false, nil
		case err != nil:
			return false, err
		case !checked:
			unchecked = true
			version--
		}
	}
	// newer waits for the version before it, to be compared with it.
	var newer *edition
	for ; version > 0; version-- {
		if cache.left[version] {
			continue
		}
		_, compared := cache.lines[version]
		if newer == nil {
			if compared {
				continue
			}
			if pairs == learnPairs {
				break
			}
		}
		older, err := p.edition(ctx, version)
		if err != nil {
			if !late(err) {
				return false, err
			}
			break
		}
		if older == nil {
			cache.mu.Lock()
			cache.left[version] = true
			cache.mu.Unlock()
			continue
		}
		if newer != nil {
			cache.keep(newer.version, learnedFrom(older, newer))
			newer, pairs = nil, pairs+1
			if compared {
				continue
			}
			// The first version is kept for nothing to be compared, at no cost.
			if pairs == learnPairs && version > 1 {
				break
			}
		}
		newer = older
	}
	if version == 0 && newer != nil {
		// The first version has nothing to be compared with.
		cache.keep(newer.version, nil)
	}
	return unchecked, nil
}

func (c *learnedCache) keep(version int32, lines []learnedLine) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.lines[version] = lines
}

// board is what is kept of the versions up to the latest.
func (c *learnedCache) board(latest int32) learnedBoard {
	c.mu.Lock()
	defer c.mu.Unlock()
	var board learnedBoard
	var lines []learnedLine
	for version := latest; version > 0; version-- {
		kept, compared := c.lines[version]
		switch {
		case c.left[version]:
			board.LeftOut = true
		case !compared:
			board.Partial = true
		default:
			lines = append(lines, kept...)
		}
	}
	board.Latest = byDay(lines[:min(len(lines), learnShown)])
	if len(lines) > learnShown {
		board.Older, board.Folded = byDay(lines[learnShown:]), len(lines)-learnShown
	}
	return board
}

// edition reads a version. It returns nil without an error if the version was
// not checked against main, or is in a form that this program does not know.
func (p pages) edition(ctx context.Context, version int32) (*edition, error) {
	got, err := p.Knowledge.GetVersion(ctx, connect.NewRequest(&knowledgev1.GetVersionRequest{Item: project.Documents, Version: version}))
	if err != nil {
		return nil, err
	}
	read := got.Msg.GetVersion()
	revision := read.GetSource().GetRevision()
	checked, err := project.Reconciled(ctx, p.Tasks, revision, version)
	if err != nil {
		return nil, err
	}
	documents := &structpb.Struct{}
	if !checked || !unpacks(read.GetValue(), documents) {
		return nil, nil
	}
	made := &edition{version: version, day: read.GetRecordedAt().AsTime().UTC().Format(time.DateOnly), texts: map[string]string{}}
	if commitName.MatchString(revision) {
		made.commit = "https://github.com/" + project.Repository + "/commit/" + revision
	}
	for path, value := range documents.Fields {
		if learnedKind(path) != "" {
			made.texts[path] = strings.ReplaceAll(value.GetStringValue(), "\r\n", "\n")
		}
	}
	return made, nil
}

// unpacks reports whether a value is of the form of what it is read into.
func unpacks(value *anypb.Any, into *structpb.Struct) bool { return value.UnmarshalTo(into) == nil }

// commitName is the whole name of a commit, which may be part of an address.
var commitName = regexp.MustCompile(`^[0-9a-f]{40}$`)

func byDay(lines []learnedLine) []learnedDay {
	var days []learnedDay
	for _, line := range lines {
		if len(days) == 0 || days[len(days)-1].Day != line.Day {
			days = append(days, learnedDay{Day: line.Day})
		}
		days[len(days)-1].Lines = append(days[len(days)-1].Lines, line)
	}
	return days
}

// learnedFrom returns the lines of a version against the one before it, one for
// each document at most.
func learnedFrom(older, newer *edition) []learnedLine {
	paths := slices.Collect(maps.Keys(newer.texts))
	for path := range older.texts {
		if _, kept := newer.texts[path]; !kept {
			paths = append(paths, path)
		}
	}
	slices.Sort(paths)
	var lines []learnedLine
	for _, path := range paths {
		kind := learnedKind(path)
		before, after := sectionsOf(path, older.texts[path]), sectionsOf(path, newer.texts[path])
		if slices.EqualFunc(before, after, sameSection) {
			continue
		}
		changed := changedSections(before, after, kind == learnedDoing)
		// A finding that is gone or moved is none, but such a rule is a change.
		if kind == learnedFinding && len(changed) == 0 {
			continue
		}
		var headings []string
		for _, section := range changed {
			if section.title != "" {
				headings = append(headings, plain(section.title))
			}
		}
		// What Denden does is only read from sections that are new.
		if kind == learnedDoing && len(headings) == 0 {
			continue
		}
		line := learnedLine{
			Key:  fmt.Sprintf("learned %d %s", newer.version, path),
			Kind: kind, Heading: path, Day: newer.day, Commit: newer.commit,
			Ref:  &knowledgev1.Ref{Item: project.Documents, Version: newer.version},
			Text: newText(path, before, changed),
		}
		if len(headings) > 0 {
			line.Heading, line.Others = headings[0], headings[1:]
		}
		lines = append(lines, line)
	}
	return lines
}

// documentSection is a heading of a document with the lines below it, up to the
// next heading. What stands before the first heading has no title.
type documentSection struct {
	anchor, title string
	lines         []string
	// words are the lines without their layout, to compare them.
	words string
}

func sameSection(a, b documentSection) bool { return a.title == b.title && a.words == b.words }

// sectionsOf cuts a document at its headings. Only Markdown has any, and none
// inside a block of code.
func sectionsOf(path, text string) []documentSection {
	if text == "" {
		return nil
	}
	sections := []documentSection{{}}
	anchor, fenced := "", false
	for _, line := range strings.Split(text, "\n") {
		if fences(line) {
			fenced = !fenced
		}
		if !fenced && strings.HasSuffix(path, ".md") {
			if found := anchorLine.FindStringSubmatch(strings.TrimSpace(line)); found != nil {
				anchor = found[1]
				continue
			}
			if depth, title := headingOf(line); depth > 0 {
				sections = append(sections, documentSection{anchor: anchor, title: title})
				anchor = ""
				continue
			}
		}
		last := &sections[len(sections)-1]
		last.lines = append(last.lines, line)
	}
	for i := range sections {
		sections[i].words = strings.Join(strings.Fields(strings.Join(sections[i].lines, "\n")), " ")
	}
	// Nothing before the first heading is no section.
	if sections[0].words == "" {
		sections = sections[1:]
	}
	return sections
}

// changedSections returns the sections that are new, or also those whose text
// changed unless only new ones are asked for. A section is found again by its
// title and text, or else by the name that stays, or else by its title.
func changedSections(before, after []documentSection, onlyNew bool) []documentSection {
	used := make([]bool, len(before))
	found := make([]int, len(after)) // One more than the place in before, or 0.
	for _, same := range []func(a, b documentSection) bool{
		sameSection,
		func(a, b documentSection) bool { return a.anchor != "" && a.anchor == b.anchor },
		func(a, b documentSection) bool { return a.title == b.title },
	} {
		for i, section := range after {
			if found[i] != 0 {
				continue
			}
			for j := range before {
				if !used[j] && same(before[j], section) {
					used[j], found[i] = true, j+1
					break
				}
			}
		}
	}
	var changed []documentSection
	for i, section := range after {
		j := found[i] - 1
		if j < 0 || !onlyNew && !sameSection(before[j], section) {
			changed = append(changed, section)
		}
	}
	return changed
}

// textsOf are the paragraphs, items and rows of a section, without the marks of
// Markdown, or the lines of a document that is none.
func textsOf(path string, section documentSection) []string {
	var texts []string
	if !strings.HasSuffix(path, ".md") {
		for _, line := range section.lines {
			if said := strings.TrimSpace(line); said != "" {
				texts = append(texts, said)
			}
		}
		return texts
	}
	for _, entry := range entriesOf(section.lines) {
		texts = append(texts, entry.Text)
	}
	return texts
}

// newText is the start of what the changed sections say and the document did
// not say before.
func newText(path string, before, changed []documentSection) []string {
	old := map[string]bool{}
	for _, section := range before {
		for _, text := range textsOf(path, section) {
			old[text] = true
		}
	}
	var said []string
	room := learnRunes
	for _, section := range changed {
		for _, text := range textsOf(path, section) {
			if old[text] || room <= 0 {
				continue
			}
			runes := []rune(text)
			if len(runes) > room {
				text = string(runes[:room]) + "…"
			}
			room -= len(runes)
			said = append(said, text)
		}
	}
	return said
}
