package pages

import (
	"cmp"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protopath"
	"google.golang.org/protobuf/reflect/protorange"
	"google.golang.org/protobuf/reflect/protoreflect"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	decisionv1 "github.com/davecarr1024/denden/gen/denden/decision/v1"
	knowledgev1 "github.com/davecarr1024/denden/gen/denden/knowledge/v1"
	planningv1 "github.com/davecarr1024/denden/gen/denden/planning/v1"
	proposalv1 "github.com/davecarr1024/denden/gen/denden/proposal/v1"
	reviewv1 "github.com/davecarr1024/denden/gen/denden/review/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	upkeepv1 "github.com/davecarr1024/denden/gen/denden/upkeep/v1"
	"github.com/davecarr1024/denden/internal/authority"
	"github.com/davecarr1024/denden/internal/develop"
	"github.com/davecarr1024/denden/internal/publish"
	"github.com/davecarr1024/denden/internal/workspace"
)

const (
	// toldRunes is how long the sentences of one line may be together. A first
	// sentence that is longer stands alone, and is cut only beyond headlineRunes
	// twice over.
	toldRunes = 200
	// mostFindings, mostDocuments and mostFiles are how many of them the
	// inspector names.
	mostFindings  = 3
	mostDocuments = 3
	mostFiles     = 3
	// unworded is said of a value that has no words here.
	unworded = "It has a result, which its task page shows."
)

// stepTold is what the inspector of the map says of a step that ended well: what
// came of it, and what it was given.
type stepTold struct {
	Lines []string
	Given string
	// Documents are those that it was given, and More counts the ones that are
	// not named.
	Documents []toldDocument
	More      int
}

// toldDocument is a document by name, with a link if the server holds it as an
// item.
type toldDocument struct{ Name, Link string }

// tellStep reads only what the page has read. It is nil for a step that did not
// end well or returned nothing. One that handed off says what its last step came
// to, if that has words. If it says what the request asked for, the line that
// said so before is dropped.
func tellStep(n *node) *stepTold {
	if n.State != taskv1.State_STATE_SUCCEEDED {
		return nil
	}
	if n.HandedOffTo != "" {
		return tellLast(n)
	}
	if n.Outcome.GetValue() == nil {
		return nil
	}
	lines, namedFindings := resultLines(n.Task)
	told := &stepTold{Lines: lines}
	told.given(n)
	// A repair that has named its findings does not say them twice.
	if namedFindings {
		told.Given = ""
	}
	return told
}

// tellLast says what the last of the steps that took over from this one came
// to. It is nil if that one was not read, did not end well, or has no words.
func tellLast(n *node) *stepTold {
	last := n
	for last.HandedOffTo != "" {
		next := find(last, last.HandedOffTo)
		if next == nil || next == last {
			return nil
		}
		last = next
	}
	if last.State != taskv1.State_STATE_SUCCEEDED || last.Outcome.GetValue() == nil {
		return nil
	}
	lines, _ := resultLines(last.Task)
	if lines[0] == unworded {
		return nil
	}
	return &stepTold{Lines: lines}
}

// inputOf reads the input of a task, and reports whether it is of this type.
func inputOf(t *taskv1.Task, into proto.Message) bool {
	return cmp.Or(t.CompleteInput, t.Input).UnmarshalTo(into) == nil
}

// resultLines says what came of a task, from the value that it returned. Of a
// value that has no words here, it says only that there is one. It reports
// whether the lines name the findings that a repair was for.
func resultLines(t *taskv1.Task) (lines []string, namedFindings bool) {
	// A value of an unknown type, or a damaged one, has no words.
	message, err := t.Outcome.GetValue().UnmarshalNew()
	if err != nil {
		message = nil
	}
	switch m := message.(type) {
	case *changev1.Patch:
		switch t.Contract {
		case develop.WriteChange.Name:
			lines = patchLines(m)
		case develop.FixChange.Name:
			lines, namedFindings = repairLines(t, m)
		case publish.UpdateChange.Name:
			lines = updateLines(t, m)
		}
	case *changev1.Head:
		if commit := m.Repository.GetCommit(); commit != "" {
			lines = []string{fmt.Sprintf("It published %.12s for GitHub's check.", commit)}
		}
	case *reviewv1.Material:
		if files := len(m.Files) + len(m.Unshown); files > 0 {
			said := fmt.Sprintf("It holds %d changed %s ready for review", files, plural(files, "file"))
			if len(m.Unshown) > 0 {
				said += fmt.Sprintf(", %d of them not in full", len(m.Unshown))
			}
			lines = []string{said + "."}
		}
	case *reviewv1.ProjectInvariant:
		in := &reviewv1.ReadInvariantRequest{}
		if inputOf(t, in) && in.Ref.GetItem() != "" {
			lines = []string{fmt.Sprintf("It holds the rule %s ready.", cutName(in.Ref.Item))}
		}
	case *reviewv1.Findings:
		lines = findingLines(m.Findings, mostFindings)
	case *reviewv1.ProjectReport:
		words := map[reviewv1.Verdict]string{
			reviewv1.Verdict_VERDICT_PASS:    "The rule holds",
			reviewv1.Verdict_VERDICT_FAIL:    "The rule is broken",
			reviewv1.Verdict_VERDICT_UNKNOWN: "It cannot be told whether the rule holds",
		}[m.Verdict]
		if words != "" {
			lines = []string{because(words, m.Evidence)}
			if found := m.Defects.GetFindings(); len(found) > 0 {
				// With the verdict above them, one fewer is named.
				lines = append(lines, findingLines(found, mostFindings-1)...)
			}
		}
	case *changev1.Checked:
		lines = checkedLines(m)
	case *changev1.Assessment:
		if m.Ordinary {
			lines = []string{"Ordinary: a rule may approve it."}
		} else {
			lines = []string{because("Not ordinary", m.Reasons...)}
		}
	case *changev1.Judgment:
		words := map[changev1.Judgment_Answer]string{
			changev1.Judgment_ANSWER_YES:    "Yes, it may land",
			changev1.Judgment_ANSWER_NO:     "No, it may not land",
			changev1.Judgment_ANSWER_UNSURE: "It cannot be told whether it may land",
		}[m.Answer]
		if words != "" {
			lines = []string{because(words, m.Reason)}
		}
	case *planningv1.Pick:
		lines = pickLines(m, "")
	case *planningv1.Choice:
		lines = pickLines(m.Pick, m.Change.GetTitle())
	case *decisionv1.Response:
		lines = []string{answerWords(t, m)}
	case *decisionv1.Approval:
		lines = []string{answerWords(t, m.Response)}
	case *changev1.Landing:
		lines = []string{because(capital(cameOf(t)), m.Reasons...)}
	case *upkeepv1.Alignment:
		lines = []string{alignmentWords(m.Answers)}
	}
	if len(lines) == 0 {
		return []string{unworded}, false
	}
	return lines, namedFindings
}

// alignmentWords says what a look at whether the design still holds found: how
// many findings, and the evidence of the first.
func alignmentWords(answers []*upkeepv1.Answer) string {
	var found []string
	untold := 0
	for _, a := range answers {
		switch a.Verdict {
		case upkeepv1.Answer_VERDICT_ONLY_MISSING, upkeepv1.Answer_VERDICT_BREAKS_THE_IDEA:
			found = append(found, a.Evidence)
		case upkeepv1.Answer_VERDICT_CANNOT_TELL:
			untold++
		}
	}
	switch {
	case len(found) == 1:
		return because("1 finding", found[0])
	case len(found) > 1:
		return because(fmt.Sprintf("%d findings, the first", len(found)), found[0])
	case untold > 0:
		// What could not be told was not found to hold.
		return fmt.Sprintf("It found nothing, and could not tell for %d of %d %s.",
			untold, len(answers), plural(len(answers), "question"))
	}
	return "It found nothing."
}

// checkedLines says what GitHub's check found.
func checkedLines(checked *changev1.Checked) []string {
	switch checked.GetResult() {
	case changev1.Checked_RESULT_PASSED:
		return []string{"GitHub's check passed."}
	case changev1.Checked_RESULT_FAILED:
		lines := []string{"GitHub's check failed."}
		// A reader is shown no log, and so no failure of it.
		if failures := publish.FailuresIn(checked.Log); len(failures) > 0 {
			lines = append(lines, "First: "+failureWords(failures[0])+".")
		}
		return lines
	}
	return nil
}

// repairLines says what a repair was for, and which files of the change it
// changed. It names no file if it cannot read both differences, as for a reader,
// who is shown neither, or if one of them is missing, and says so. It reports
// whether it named the findings.
//
// The verdict on a conflict with main is made without GitHub, and only the log
// and the difference tell it apart. A reader is shown neither, so of a failed
// verdict a reader is not told who gave it.
func repairLines(t *taskv1.Task, patch *changev1.Patch) (lines []string, namedFindings bool) {
	in := &changev1.FixChangeRequest{}
	if !inputOf(t, in) {
		return nil, false
	}
	switch n := len(in.Findings); {
	case develop.HoldsConflict(in.Patch, in.Checked):
		lines = []string{"It was for a conflict with main."}
	case in.Checked.GetResult() == changev1.Checked_RESULT_FAILED && in.Checked.GetLog() == authority.Hidden:
		lines = []string{"The head before it did not pass."}
	case in.Checked.GetResult() == changev1.Checked_RESULT_FAILED:
		lines = checkedLines(in.Checked)
		// Not the words of the step that checks, which are of the head it checked.
		lines[0] = "It was for GitHub's failed check."
	case n == 1:
		lines, namedFindings = []string{because("For 1 finding", in.Findings[0].Problem)}, true
	case n > 1:
		lines, namedFindings = []string{because(fmt.Sprintf("For %d findings, the first", n), in.Findings[0].Problem)}, true
	}
	before, after := fileParts(in.Patch.GetDiff()), fileParts(patch.Diff)
	if len(before) == 0 || len(after) == 0 {
		return append(lines, "What it changed could not be compared."), namedFindings
	}
	var changed []string
	for name, part := range after {
		if before[name] != part {
			changed = append(changed, name)
		}
	}
	for name := range before {
		if _, kept := after[name]; !kept {
			changed = append(changed, name)
		}
	}
	if len(changed) == 0 {
		return append(lines, "It changed nothing."), namedFindings
	}
	slices.Sort(changed)
	named := changed[:min(len(changed), mostFiles)]
	for i, name := range named {
		named[i] = cutName(name)
	}
	said := "It changed " + strings.Join(named, ", ")
	if more := len(changed) - len(named); more > 0 {
		said += fmt.Sprintf(" and %d more", more)
	}
	return append(lines, said+"."), namedFindings
}

// hunkHeader begins a hunk, and says how many lines it has before and after. A
// count of one is left out.
var hunkHeader = regexp.MustCompile(`^@@ -\d+(?:,(\d+))? \+\d+(?:,(\d+))? @@`)

// wholeHunks reports whether each hunk of a difference has the lines that it
// declares, no fewer and no more.
func wholeHunks(diff string) bool {
	before, after, inside := 0, 0, false
	count := func(said string) int {
		// One that is too large gives the largest number, which no hunk fills.
		n, _ := strconv.Atoi(cmp.Or(said, "1"))
		return n
	}
	for line := range strings.Lines(diff) {
		next := strings.HasPrefix(line, "diff ")
		at := hunkHeader.FindStringSubmatch(line)
		// A new hunk or file begins only when the last hunk is full.
		if (next || at != nil) && (before != 0 || after != 0) {
			return false
		}
		switch {
		case next:
			inside = false
			continue
		case at != nil:
			before, after, inside = count(at[1]), count(at[2]), true
			continue
		case !inside || line[0] == '\\':
			continue
		}
		if line[0] == ' ' || line[0] == '-' {
			before--
		}
		if line[0] == ' ' || line[0] == '+' {
			after--
		}
		if !strings.ContainsRune(" +-", rune(line[0])) || before < 0 || after < 0 {
			return false
		}
	}
	return before == 0 && after == 0
}

// fileParts is the part of a difference for each of its files. It is empty for
// no difference, for a text that is not one, and for one with a hunk that is not
// whole.
func fileParts(diff string) map[string]string {
	names := workspace.Paths([]byte(diff))
	if len(names) == 0 || !wholeHunks(diff) {
		return nil
	}
	parts := map[string]string{}
	// There is one piece for each name, since Paths read the same headers.
	for i, part := range strings.Split("\n"+diff, "\ndiff --git ")[1:] {
		// Only the last part of a difference still ends its last line.
		parts[names[i]] += "diff --git " + strings.TrimRight(part, "\n") + "\n"
	}
	return parts
}

// updateLines says which commit a change was brought up to, and whether its
// added and removed lines differ after it, or that this could not be compared.
func updateLines(t *taskv1.Task, patch *changev1.Patch) []string {
	commit := patch.GetRequest().GetRepository().GetCommit()
	if commit == "" {
		return nil
	}
	lines := []string{fmt.Sprintf("It was brought up to %.12s on main.", commit)}
	in := &changev1.UpdateChangeRequest{}
	var before map[string]string
	if inputOf(t, in) {
		before = fileParts(in.Patch.GetDiff())
	}
	after := fileParts(patch.Diff)
	if len(before) == 0 || len(after) == 0 {
		return append(lines, "What it changed could not be compared.")
	}
	headersBefore, editsBefore := changeItself(before)
	headersAfter, editsAfter := changeItself(after)
	switch {
	case !maps.Equal(editsBefore, editsAfter):
		return append(lines, "The added and removed lines differ after it.")
	case !maps.Equal(headersBefore, headersAfter):
		return append(lines, "The added and removed lines are the same after it.",
			"What it does to a file besides them differs, such as its mode.")
	}
	return append(lines, "The added and removed lines are the same after it.")
}

// changeItself is the parts of a difference without what moves with the commit
// that it is made on: the hashes of the files, the places of the hunks, and the
// lines around those that are added or taken out. Of each file it gives the
// headers, such as its mode, apart from the edits, so that the order of the
// files is no difference. A file without edits has none.
func changeItself(parts map[string]string) (headers, edits map[string]string) {
	headers, edits = map[string]string{}, map[string]string{}
	for name, part := range parts {
		header, edit := headersAndEdits(part)
		headers[name] = header
		if edit != "" {
			edits[name] = edit
		}
	}
	return headers, edits
}

// headersAndEdits takes the part of one file apart. That a line which is added
// or taken out ends without a newline is among the edits.
func headersAndEdits(diff string) (headers, edits string) {
	var header, kept strings.Builder
	inside, edited := false, false
	for line := range strings.Lines(diff) {
		switch {
		case strings.HasPrefix(line, "diff "):
			inside = false
		case strings.HasPrefix(line, "@@ "):
			inside = true
			continue
		case inside && line[0] == '\\' && edited:
			// It says of the line before it that no newline ends it.
		case inside && line[0] != '+' && line[0] != '-':
			edited = false
			continue
		case !inside && strings.HasPrefix(line, "index "):
			continue
		}
		edited = line[0] == '+' || line[0] == '-'
		if inside {
			kept.WriteString(line)
		} else {
			header.WriteString(line)
		}
	}
	return header.String(), kept.String()
}

// patchLines says what a writer made of a change.
func patchLines(patch *changev1.Patch) []string {
	var lines []string
	if title := beginning(patch.Title); title != "" {
		lines = append(lines, title)
	}
	if why := firstSentences(patch.Explanation, 2); why != "" {
		lines = append(lines, why)
	}
	if files := len(workspace.Paths([]byte(patch.Diff))); files > 0 {
		added, removed := diffLines(patch.Diff)
		lines = append(lines, fmt.Sprintf("%d %s, %d %s added and %d taken out.",
			files, plural(files, "file"), added, plural(added, "line"), removed))
	}
	return lines
}

// diffLines counts the lines that a difference adds and takes out, as landing
// counts them.
func diffLines(diff string) (added, removed int) {
	inside := false
	for line := range strings.Lines(diff) {
		switch {
		case strings.HasPrefix(line, "diff "):
			inside = false
		case strings.HasPrefix(line, "@@ "):
			inside = true
		case inside && line[0] == '+':
			added++
		case inside && line[0] == '-':
			removed++
		}
	}
	return added, removed
}

// findingLines says how many findings there are, and the first of them.
func findingLines(findings []*reviewv1.Finding, most int) []string {
	n := len(findings)
	if n == 0 {
		return []string{"Nothing was found."}
	}
	var lines []string
	if n <= most {
		lines = append(lines, fmt.Sprintf("%d %s:", n, plural(n, "finding")))
	}
	for _, f := range findings[:min(n, most)] {
		said := capital(rankWord(f.Rank))
		if f.File != "" {
			said += ", " + cutName(f.File)
		}
		lines = append(lines, said+": "+firstSentences(f.Problem, 1))
	}
	if n > most {
		lines = append(lines, fmt.Sprintf("And %d more, %d findings in all.", n-most, n))
	}
	return lines
}

// pickLines says what was chosen to be done next, and why.
func pickLines(pick *planningv1.Pick, title string) []string {
	if pick == nil {
		return nil
	}
	words := "Nothing to do now"
	switch {
	case title != "":
		words = "Chose “" + beginning(title) + "”"
	case pick.Piece != nil:
		words = "Picked “" + strings.TrimRight(firstSentences(pick.Piece.Aim, 1), ".") + "”"
	}
	return []string{because(words, pick.Reason)}
}

// because makes one sentence of a result and the first of its reasons.
func because(words string, reasons ...string) string {
	var said []string
	for _, reason := range reasons {
		if first := firstSentences(reason, 1); first != "" {
			said = append(said, first)
		}
	}
	if len(said) > 0 {
		words += keptFrom(said)
	}
	if strings.HasSuffix(words, "…") || strings.ContainsAny(words[len(words)-1:], ".!?") {
		return words
	}
	return words + "."
}

// firstSentences is the start of a text, up to the end of a sentence.
func firstSentences(text string, most int) string {
	sentences := sentencesOf(".md", text)
	var said []string
	size := 0
	for _, sentence := range sentences[:min(len(sentences), most)] {
		if size += utf8.RuneCountInString(sentence); size > toldRunes && len(said) > 0 {
			break
		}
		said = append(said, sentence)
	}
	return cutWords(strings.Join(said, " "), 2*headlineRunes)
}

func capital(said string) string { return strings.ToUpper(said[:1]) + said[1:] }

// given takes from the input of a step the finding or the request that it was
// given, in its first words, and the documents. Of several findings it says how
// many, and the first.
func (told *stepTold) given(n *node) {
	input, err := cmp.Or(n.CompleteInput, n.Input).UnmarshalNew()
	if err != nil {
		return
	}
	var finding, request, commit, question string
	findings := 0
	first := func(said *string, text string) {
		if *said == "" {
			*said = beginning(text)
		}
	}
	seen := map[toldDocument]bool{}
	add := func(d toldDocument) {
		if d.Name != "" && !seen[d] {
			seen[d] = true
			told.Documents = append(told.Documents, d)
		}
	}
	// In a stable order, so that every reading says the same. The walk fails only
	// if this function does.
	_ = protorange.Options{Stable: true}.Range(input.ProtoReflect(), func(at protopath.Values) error {
		found, ok := at.Index(-1).Value.Interface().(protoreflect.Message)
		if !ok {
			return nil
		}
		switch m := found.Interface().(type) {
		case *reviewv1.Finding:
			findings++
			first(&finding, m.Problem)
		case *changev1.ChangeRequest:
			first(&request, m.Text)
		case *proposalv1.ProposeRequest:
			first(&request, m.Wish)
		case *reviewv1.Material:
			if count := len(m.Commits); count > 0 {
				first(&commit, m.Commits[count-1].Message)
			}
			for _, rule := range m.Rules {
				add(toldDocument{Name: rule.Path})
			}
		case *proposalv1.Document:
			add(toldDocument{Name: m.Path})
		case *knowledgev1.Ref:
			if m.Item != "" {
				add(toldDocument{Name: m.Item, Link: itemLink(m)})
			}
		case *decisionv1.Brief:
			first(&question, m.Title)
		}
		return nil
	}, nil)
	switch {
	case finding != "" && findings > 1:
		told.Given = fmt.Sprintf("Given %d findings, the first: %s", findings, finding)
	case finding != "":
		told.Given = "Given the finding: " + finding
	case request != "":
		told.Given, n.Asked = "Given the request: "+request, ""
	case commit != "":
		told.Given = "Given the commit: " + commit
	case question != "":
		told.Given = "Given the question: " + question
	}
	if more := len(told.Documents) - mostDocuments; more > 0 {
		told.Documents, told.More = told.Documents[:mostDocuments], more
	}
}
