package pages

// The page Knowledge begins with what Denden learned lately. It is worked out
// from the stored versions of the project documents, by comparing each version
// that was checked against main with the one checked before it. Nothing is
// recorded, and no model is asked. recurring.go has what stands below it.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/anypb"
	"google.golang.org/protobuf/types/known/structpb"

	knowledgev1 "github.com/davecarr1024/denden/gen/denden/knowledge/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/gen/denden/task/v1/taskv1connect"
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
	// learnRunes is how much of the new text an opened line shows at most.
	learnRunes = 600
	// headlineRunes is how long a line is at most, and valueRunes a value of a
	// setting that is shown.
	headlineRunes = 160
	valueRunes    = 60
)

// The kinds of lines.
const (
	learnedRule    = "Changed rule"
	learnedFinding = "Finding from a review"
	learnedDoing   = "What Denden does"
)

// learnedSettings is the document whose changes are told setting by setting.
const learnedSettings = ".denden/project.json"

// anchorLine is the line that gives the section below it a name that stays.
var anchorLine = regexp.MustCompile(`^<a name="([^"]*)"></a>$`)

// learnedKind says what a change of a document is, or "" if it gives no line.
func learnedKind(path string) string {
	switch {
	case path == "AGENTS.md" || path == learnedSettings:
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
	// held is what was read of versions that are not done with, so that none is
	// read again while it waits. Only who holds busy uses it.
	held map[int32]*edition
}

// learnedLine is what one version changed in one document.
type learnedLine struct {
	// Key names it, so that it stays open when the page is read again.
	Key, Kind, Heading string
	// Said is what is new, or what was taken out if Gone says so.
	Said string
	Gone bool
	// Others are the further headings, Further counts them or the further
	// settings, and Text is the start of what is new or gone.
	Others, Text []string
	Further      int
	Day          string
	// Ref is the stored version, and Commit its address on GitHub, or "". Rest
	// is the version that holds what Text leaves out, or nil.
	Ref, Rest *knowledgev1.Ref
	Commit    string
	// earlier says that what Rest is for is in the version before. whole is all
	// that the line tells, also what it does not show.
	earlier bool
	whole   string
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
	version               int32
	revision, day, commit string
	// checked says that it was checked against main.
	checked bool
	// texts are only of the documents that can give a line, or nil if the
	// version is in a form that this program does not know.
	texts map[string]string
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
	unchecked, missing := false, false
	// A reading whose time runs out while another compares shows what is kept.
	select {
	case p.learning.busy <- struct{}{}:
		unchecked, missing, err = p.compare(ctx, latest, items[0].GetSource().GetRevision())
		<-p.learning.busy
		if err != nil {
			return unreadable
		}
	case <-ctx.Done():
	}
	upTo := latest
	if unchecked {
		upTo--
	}
	board := p.learning.board(upTo)
	board.LeftOut = board.LeftOut || unchecked || missing
	return board
}

// compare compares a few pairs of versions that are not compared yet, the latest
// first. It reports whether the latest is not checked against main, and whether
// a version could not be read, which the next page asks for again. Want of time
// is no failure, because the next page reads on.
func (p pages) compare(ctx context.Context, latest int32, revision string) (unchecked, missing bool, failure error) {
	cache := p.learning
	late := func(err error) bool {
		return ctx.Err() != nil || connect.CodeOf(err) == connect.CodeDeadlineExceeded
	}
	version, pairs, failed := latest, 0, 0
	// The latest version may not be checked yet. That is asked before it is read,
	// and asked again by the next page.
	if _, compared := cache.lines[latest]; !compared {
		checked, err := project.Reconciled(ctx, p.Tasks, revision, latest)
		switch {
		case err != nil && late(err):
			return false, false, nil
		case err != nil:
			return false, false, err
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
			if late(err) {
				break
			}
			// What is newer is compared once this one can be read and its check
			// has ended.
			newer = nil
			if errors.Is(err, errPending) {
				continue
			}
			missing = true
			if failed++; failed == learnPairs {
				break
			}
			continue
		}
		if older == nil {
			cache.mu.Lock()
			cache.left[version] = true
			cache.mu.Unlock()
			delete(cache.held, version)
			continue
		}
		if newer != nil {
			cache.keep(newer.version, learnedFrom(older, newer))
			newer, pairs = nil, pairs+1
			if compared {
				// Its lines are kept, so it is done with.
				delete(cache.held, version)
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
	return unchecked, missing, nil
}

// keep keeps the lines of a version, which is then done with. Only who holds
// busy calls it.
func (c *learnedCache) keep(version int32, lines []learnedLine) {
	delete(c.held, version)
	c.mu.Lock()
	defer c.mu.Unlock()
	c.lines[version] = lines
}

// board is what is kept of the versions up to the latest. Lines that would read
// the same, closed and opened, are one, with the later day.
func (c *learnedCache) board(latest int32) learnedBoard {
	c.mu.Lock()
	defer c.mu.Unlock()
	type reading struct {
		said, kind, heading, others, whole string
		further                            int
	}
	var board learnedBoard
	var lines []learnedLine
	read := map[reading]bool{}
	for version := latest; version > 0; version-- {
		kept, compared := c.lines[version]
		switch {
		case c.left[version]:
			board.LeftOut = true
		case !compared:
			board.Partial = true
		default:
			for _, line := range kept {
				as := reading{line.Said, line.Kind, line.Heading, strings.Join(line.Others, "\n"), line.whole, line.Further}
				if !read[as] {
					read[as] = true
					lines = append(lines, line)
				}
			}
		}
	}
	board.Latest = byDay(lines[:min(len(lines), learnShown)])
	if len(lines) > learnShown {
		board.Older, board.Folded = byDay(lines[learnShown:]), len(lines)-learnShown
	}
	return board
}

// errPending says that the check of a version has not ended.
var errPending = errors.New("the check of this version has not ended")

// openChecks notes whether a task that is asked for has no outcome yet.
type openChecks struct {
	taskv1connect.TaskServiceClient
	open bool
}

func (c *openChecks) Get(ctx context.Context, r *connect.Request[taskv1.GetRequest]) (*connect.Response[taskv1.GetResponse], error) {
	got, err := c.TaskServiceClient.Get(ctx, r)
	if err == nil && got.Msg.GetTask().GetOutcome() == nil {
		c.open = true
	}
	return got, err
}

// edition returns a version, which it reads unless it is held. It returns nil
// without an error if the version was not checked against main, or is in a form
// that this program does not know, and errPending if its check may still
// confirm it. Only who holds busy calls it.
func (p pages) edition(ctx context.Context, version int32) (*edition, error) {
	read, held := p.learning.held[version]
	if !held {
		got, err := p.Knowledge.GetVersion(ctx, connect.NewRequest(&knowledgev1.GetVersionRequest{Item: project.Documents, Version: version}))
		if err != nil {
			return nil, err
		}
		read = editionOf(version, got.Msg.GetVersion())
		p.learning.held[version] = read
	}
	if !read.checked {
		checks := &openChecks{TaskServiceClient: p.Tasks}
		checked, err := project.Reconciled(ctx, checks, read.revision, version)
		if err != nil {
			return nil, err
		}
		if !checked && checks.open {
			return nil, errPending
		}
		if !checked {
			return nil, nil
		}
		read.checked = true
	}
	if read.texts == nil {
		return nil, nil
	}
	return read, nil
}

// editionOf is what is held of a version that was read.
func editionOf(version int32, read *knowledgev1.Version) *edition {
	revision := read.GetSource().GetRevision()
	made := &edition{version: version, revision: revision, day: read.GetRecordedAt().AsTime().UTC().Format(time.DateOnly)}
	if commitName.MatchString(revision) {
		made.commit = "https://github.com/" + project.Repository + "/commit/" + revision
	}
	documents := &structpb.Struct{}
	if !unpacks(read.GetValue(), documents) {
		return made
	}
	made.texts = map[string]string{}
	for path, value := range documents.Fields {
		if learnedKind(path) != "" {
			made.texts[path] = strings.ReplaceAll(value.GetStringValue(), "\r\n", "\n")
		}
	}
	return made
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
	// The names that stay of what Denden did, in whichever document it stood.
	named := map[string]bool{}
	for path, text := range older.texts {
		if learnedKind(path) != learnedDoing {
			continue
		}
		for _, section := range sectionsOf(path, text) {
			if section.anchor != "" {
				named[section.anchor] = true
			}
		}
	}
	var lines []learnedLine
	for _, path := range paths {
		kind := learnedKind(path)
		before, after := sectionsOf(path, older.texts[path]), sectionsOf(path, newer.texts[path])
		if slices.EqualFunc(before, after, sameSection) {
			continue
		}
		changed := changedSections(before, after, kind == learnedDoing)
		// What Denden does is only read from sections that are new.
		if kind == learnedDoing {
			changed = slices.DeleteFunc(changed, func(section documentSection) bool {
				return section.title == "" || named[section.anchor]
			})
		}
		// A finding that is gone or moved is none, but such a rule is a change.
		if kind != learnedRule && len(changed) == 0 {
			continue
		}
		line := learnedLine{
			Key:  fmt.Sprintf("learned %d %s", newer.version, path),
			Kind: kind, Heading: path, Day: newer.day, Commit: newer.commit,
			Ref: &knowledgev1.Ref{Item: project.Documents, Version: newer.version},
		}
		if !line.tellSettings(path, older.texts[path], newer.texts[path]) {
			line.tell(path, before, after, changed)
		}
		if line.earlier && line.Rest != nil {
			line.Rest = &knowledgev1.Ref{Item: project.Documents, Version: older.version}
		}
		lines = append(lines, line)
	}
	return lines
}

// passage is what is told of a paragraph, item, row or block of code, sentence by
// sentence, and the heading that it is below.
type passage struct {
	title     string
	sentences []string
	// all are the sentences of the whole text, of which sentences may be a part.
	all []string
}

// together returns the sentences, one of one or two words with what follows it
// in its text. What was taken out goes on only with what was taken out too.
func (p passage) together(gone bool) []string {
	text := p.all
	if gone || text == nil {
		text = p.sentences
	}
	left, open := p.sentences, false
	var told []string
	for _, sentence := range text {
		picked := len(left) > 0 && left[0] == sentence
		if picked {
			left = left[1:]
		}
		switch {
		case open:
			told[len(told)-1] += " " + sentence
		case picked:
			told = append(told, sentence)
		default:
			continue
		}
		open = len(strings.Fields(sentence)) < 3
	}
	return told
}

// tell says what is new in the changed sections of a document, or else what was
// taken out of it, or else what now stands below another heading or once more.
func (line *learnedLine) tell(path string, before, after, changed []documentSection) {
	var headings []string
	for _, section := range changed {
		if section.title != "" {
			headings = append(headings, plain(section.title))
		}
	}
	said, moved := newIn(path, changed, before), false
	if len(said) == 0 && line.Kind != learnedDoing {
		said = takenFrom(path, before, after)
		line.Gone = len(said) > 0
		if !line.Gone {
			said, _ = unplaced(path, after, before)
			moved = len(said) > 0
		}
	}
	line.earlier = line.Gone
	for i, one := range said {
		said[i].sentences = one.together(line.Gone)
	}
	for _, one := range said {
		line.whole += one.title + "\n" + strings.Join(one.sentences, "\n") + "\n"
	}
	switch {
	case len(said) == 0:
		line.Said = "Only the order or layout changed"
	case moved:
		line.Said = "Now here: " + cutWords(said[0].sentences[0], headlineRunes)
	case line.Gone:
		line.Said = "Taken out: " + cutWords(said[0].sentences[0], headlineRunes)
	default:
		line.Said = cutWords(said[0].sentences[0], headlineRunes)
	}
	// The heading of what is told comes first. What stands before the first
	// heading is in the document as a whole.
	if len(said) > 0 && said[0].title != "" {
		title := plain(said[0].title)
		if at := slices.Index(headings, title); at >= 0 {
			headings = slices.Delete(headings, at, at+1)
		}
		headings = slices.Insert(headings, 0, title)
	}
	if len(headings) > 0 && (len(said) == 0 || said[0].title != "") {
		line.Heading, headings = headings[0], headings[1:]
	}
	line.Others, line.Further = headings, len(headings)
	shown, cut := shownText(said)
	shown, led := beforeList(shown)
	line.Text = joined(shown)
	if cut || led {
		line.Rest = line.Ref
	}
}

// beforeList ends a text before a sentence at its end that leads to a list, or
// to whatever else is not shown. It reports whether it left one out.
func beforeList(shown [][]string) ([][]string, bool) {
	led := false
	for len(shown) > 0 {
		last := shown[len(shown)-1]
		if !strings.HasSuffix(last[len(last)-1], ":") {
			break
		}
		led = true
		if len(last) > 1 {
			shown[len(shown)-1] = last[:len(last)-1]
		} else {
			shown = shown[:len(shown)-1]
		}
	}
	return shown, led
}

// joined is each passage as one text.
func joined(shown [][]string) []string {
	var text []string
	for _, sentences := range shown {
		text = append(text, strings.Join(sentences, " "))
	}
	return text
}

// passagesOf returns all that the sections say.
func passagesOf(path string, sections []documentSection) []passage {
	var said []passage
	for _, section := range sections {
		for _, text := range textsOf(path, section) {
			sentences := sentencesOf(path, text)
			said = append(said, passage{section.title, sentences, slices.Clone(sentences)})
		}
	}
	return said
}

// keeping returns the sentences that keep picks, which it is asked in order.
func keeping(said []passage, keep func(title, sentence string) bool) []passage {
	var kept []passage
	for _, one := range said {
		sentences := slices.DeleteFunc(one.sentences, func(sentence string) bool { return !keep(one.title, sentence) })
		if len(sentences) > 0 {
			kept = append(kept, passage{one.title, sentences, one.all})
		}
	}
	return kept
}

// newIn returns what the sections say that the other version says nowhere. If
// that is no text, it is their headings that the other version does not have.
func newIn(path string, sections, other []documentSection) []passage {
	known := map[string]bool{}
	for _, one := range passagesOf(path, other) {
		for _, sentence := range one.sentences {
			known[sentence] = true
		}
	}
	said := keeping(passagesOf(path, sections), func(_, sentence string) bool { return !known[sentence] })
	if len(said) > 0 {
		return said
	}
	return headingsNewIn(sections, other)
}

// unplaced returns what the sections say more often below a heading than the
// other version does, and how often each sentence of the other version is left
// without a match below its heading.
func unplaced(path string, sections, other []documentSection) (left []passage, spare map[string]int) {
	type place struct{ title, sentence string }
	here := map[place]int{}
	spare = map[string]int{}
	for _, one := range passagesOf(path, other) {
		for _, sentence := range one.sentences {
			here[place{one.title, sentence}]++
			spare[sentence]++
		}
	}
	left = keeping(passagesOf(path, sections), func(title, sentence string) bool {
		if at := (place{title, sentence}); here[at] > 0 {
			here[at]--
			spare[sentence]--
			return false
		}
		return true
	})
	return left, spare
}

// takenFrom returns what the earlier sections say more often than the later
// ones, or else the headings that are gone.
func takenFrom(path string, before, after []documentSection) []passage {
	left, spare := unplaced(path, before, after)
	gone := keeping(left, func(_, sentence string) bool {
		if spare[sentence] > 0 {
			spare[sentence]--
			return false
		}
		return true
	})
	if len(gone) > 0 {
		return gone
	}
	return headingsNewIn(before, after)
}

// headingsNewIn returns the headings that the other version does not have.
func headingsNewIn(sections, other []documentSection) []passage {
	titles := map[string]bool{}
	for _, section := range other {
		titles[section.title] = true
	}
	var said []passage
	for _, section := range sections {
		if section.title != "" && !titles[section.title] {
			said = append(said, passage{title: section.title, sentences: []string{strings.ReplaceAll(plain(section.title), "`", "")}})
		}
	}
	return said
}

// sentenceEnd is where a sentence may end.
var sentenceEnd = regexp.MustCompile(`[.!?]["'”’)\]]*\s+`)

// sentencesOf cuts a text of Markdown into its sentences. A line of another
// document is one as it is. No sentence ends before a small letter, as in
// "e.g. this".
func sentencesOf(path, text string) []string {
	if !strings.HasSuffix(path, ".md") {
		return []string{text}
	}
	text = strings.Join(strings.Fields(strings.ReplaceAll(text, "`", "")), " ")
	var sentences []string
	start := 0
	for _, end := range sentenceEnd.FindAllStringIndex(text, -1) {
		if next, _ := utf8.DecodeRuneInString(text[end[1]:]); unicode.IsLower(next) {
			continue
		}
		sentences = append(sentences, strings.TrimSpace(text[start:end[1]]))
		start = end[1]
	}
	if rest := text[start:]; rest != "" {
		sentences = append(sentences, rest)
	}
	return sentences
}

// cutWords cuts a text that is longer than the limit, at a word if it has one.
func cutWords(text string, limit int) string {
	runes := []rune(text)
	if len(runes) <= limit {
		return text
	}
	start := string(runes[:limit])
	if at := strings.LastIndex(start, " "); at > 0 && runes[limit] != ' ' {
		start = start[:at]
	}
	return strings.TrimSpace(start) + "…"
}

// shownText is the start of the passages, up to the end of a sentence, and
// whether something is left out. Only a first sentence that is too long on its
// own is cut, at a word.
func shownText(said []passage) (shown [][]string, cut bool) {
	room := learnRunes
	for _, one := range said {
		var fits []string
		for _, sentence := range one.sentences {
			size := utf8.RuneCountInString(sentence)
			if size > room {
				if room == learnRunes {
					fits = append(fits, cutWords(sentence, room))
				}
				cut = true
				break
			}
			room -= size
			fits = append(fits, sentence)
		}
		if len(fits) > 0 {
			shown = append(shown, fits)
		}
		if cut {
			break
		}
	}
	return shown, cut
}

// tellSettings says which settings changed. It reports false for another
// document, and for one that is no object of JSON in either version.
func (line *learnedLine) tellSettings(path, before, after string) bool {
	if path != learnedSettings {
		return false
	}
	old, readOld := settingsOf(before)
	current, readCurrent := settingsOf(after)
	if !readOld || !readCurrent {
		return false
	}
	changes := settingChanges("", old, current)
	if len(changes) == 0 {
		line.Said = "Only the order or layout changed"
		return true
	}
	var said []passage
	var was, is bool
	for _, change := range changes {
		said = append(said, passage{sentences: []string{change.said}})
		line.whole += change.whole + "\n"
		was, is = was || change.hiddenWas, is || change.hiddenIs
	}
	line.Said, line.Further = cutWords(changes[0].said, headlineRunes), len(changes)-1
	shown, cut := shownText(said)
	line.Text = joined(shown)
	if cut || was || is {
		line.Rest = line.Ref
	}
	// The one link leads to the version before only if all that is left out is there.
	line.earlier = was && !is && !cut
	return true
}

// settingsOf reads the settings of a version. One without the file has none.
func settingsOf(text string) (map[string]any, bool) {
	read := map[string]any{}
	if text == "" {
		return read, true
	}
	decoder := json.NewDecoder(strings.NewReader(text))
	decoder.UseNumber()
	return read, json.Valid([]byte(text)) && decoder.Decode(&read) == nil
}

// noSetting stands for a setting that a version does not have.
type noSetting struct{}

// learnedSetting is what is said of one setting, and whether something of an old
// or a new value of it is left unsaid. whole says it with the values as they are.
type learnedSetting struct {
	said, whole         string
	hiddenWas, hiddenIs bool
}

func settingOf(group map[string]any, key string) any {
	if value, ok := group[key]; ok {
		return value
	}
	return noSetting{}
}

// settingChanges tells what differs between two values of a setting. A group is
// told setting by setting, and a list by what was added and taken out.
func settingChanges(name string, before, after any) []learnedSetting {
	_, added := before.(noSetting)
	_, gone := after.(noSetting)
	old, wasGroup := before.(map[string]any)
	current, isGroup := after.(map[string]any)
	if (wasGroup && (isGroup || gone) || isGroup && added) && len(old)+len(current) > 0 {
		keys := slices.AppendSeq(slices.Collect(maps.Keys(old)), maps.Keys(current))
		slices.Sort(keys)
		var changes []learnedSetting
		for _, key := range slices.Compact(keys) {
			below := key
			if name != "" {
				below = name + ", " + key
			}
			changes = append(changes, settingChanges(below, settingOf(old, key), settingOf(current, key))...)
		}
		return changes
	}
	oldList, wasList := before.([]any)
	list, isList := after.([]any)
	if (wasList && (isList || gone) || isList && added) && len(oldList)+len(list) > 0 {
		return listChanges(name, oldList, list)
	}
	if !added && !gone && written(before) == written(after) {
		return nil
	}
	from, hiddenFrom := settingWords(before)
	to, hiddenTo := settingWords(after)
	said := name + ": from " + from + " to " + to
	if from == tooLong && to == tooLong {
		said = name + ": changed, too long to show"
	}
	switch {
	case added:
		return []learnedSetting{{said: name + ": new, " + to, whole: name + ": new, " + written(after), hiddenIs: hiddenTo}}
	case gone:
		return []learnedSetting{{said: name + ": gone, was " + from, whole: name + ": gone, was " + written(before), hiddenWas: hiddenFrom}}
	}
	return []learnedSetting{{
		said:      said,
		whole:     name + ": from " + written(before) + " to " + written(after),
		hiddenWas: hiddenFrom, hiddenIs: hiddenTo,
	}}
}

// listChanges tells what was added to a list and taken out of it. Where as many
// groups were added as taken out, they are taken for changed ones, and told
// setting by setting, with their place in the list.
func listChanges(name string, before, after []any) []learnedSetting {
	added, taken := without(after, before), without(before, after)
	notGroup := func(value any) bool {
		_, group := value.(map[string]any)
		return !group
	}
	if len(added) == len(taken) && !slices.ContainsFunc(added, notGroup) && !slices.ContainsFunc(taken, notGroup) {
		var changes []learnedSetting
		for i, value := range added {
			place := 1 + slices.IndexFunc(after, func(other any) bool { return written(other) == written(value) })
			changes = append(changes, settingChanges(fmt.Sprintf("%s, %d", name, place), taken[i], value)...)
		}
		return changes
	}
	var parts []string
	var hiddenWas, hiddenIs bool
	for _, side := range []struct {
		verb   string
		values []any
		hidden *bool
	}{{"added", added, &hiddenIs}, {"taken out", taken, &hiddenWas}} {
		var said []string
		unsaid := 0
		for _, value := range side.values {
			one, more := settingValue(value)
			*side.hidden = *side.hidden || more
			if one == "" {
				unsaid++
			} else {
				said = append(said, one)
			}
		}
		switch {
		case len(said) > 0 && unsaid > 0:
			parts = append(parts, fmt.Sprintf("%s %s and %d more", side.verb, strings.Join(said, ", "), unsaid))
		case len(said) > 0:
			parts = append(parts, side.verb+" "+strings.Join(said, ", "))
		case unsaid == 1:
			parts = append(parts, "1 entry "+side.verb)
		case unsaid > 1:
			parts = append(parts, fmt.Sprintf("%d entries %s", unsaid, side.verb))
		}
	}
	return []learnedSetting{{
		said:      name + ": " + strings.Join(parts, "; "),
		whole:     name + ": added " + written(added) + "; taken out " + written(taken),
		hiddenWas: hiddenWas, hiddenIs: hiddenIs,
	}}
}

// without returns the values that the other list does not have, as often as it
// does not have them.
func without(values, other []any) []any {
	had := map[string]int{}
	for _, value := range other {
		had[written(value)]++
	}
	var rest []any
	for _, value := range values {
		if as := written(value); had[as] > 0 {
			had[as]--
		} else {
			rest = append(rest, value)
		}
	}
	return rest
}

// written is a value as JSON, which was read as it.
func written(value any) string {
	encoded, _ := json.Marshal(value)
	return string(encoded)
}

// tooLong stands for a single value that is not shown.
const tooLong = "a value too long to show"

// settingWords is a value as it is shown, or words for one that cannot be.
func settingWords(value any) (string, bool) {
	said, more := settingValue(value)
	if said == "" {
		said = tooLong
		if _, group := value.(map[string]any); group {
			said = "a group of settings"
		}
	}
	return said, more
}

// settingValue is a value as it is shown, or "" if it is too long or a group
// with nothing to name it by, and whether something of it is left unsaid. A
// group is named by a part that a person would name it by.
func settingValue(value any) (string, bool) {
	if group, ok := value.(map[string]any); ok && len(group) > 0 {
		for _, key := range []string{"name", "title", "effect"} {
			if name, _ := group[key].(string); name != "" && utf8.RuneCountInString(name) <= valueRunes {
				return "“" + name + "”", len(group) > 1
			}
		}
		return "", true
	}
	said, isText := value.(string)
	if !isText || said == "" {
		said = written(value)
	}
	if utf8.RuneCountInString(said) > valueRunes {
		return "", true
	}
	return said, false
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
