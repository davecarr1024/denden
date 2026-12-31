package pages

import (
	"cmp"
	"fmt"
	"strings"
	"unicode/utf8"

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
	"github.com/davecarr1024/denden/internal/develop"
	"github.com/davecarr1024/denden/internal/publish"
	"github.com/davecarr1024/denden/internal/workspace"
)

const (
	// toldRunes is how long the sentences of one line may be together. A first
	// sentence that is longer stands alone, and is cut only beyond headlineRunes
	// twice over.
	toldRunes = 200
	// mostFindings and mostDocuments are how many of them the inspector names.
	mostFindings  = 3
	mostDocuments = 3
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

// tellStep reads only what the task holds. It is nil for one that did not end
// well, returned nothing, or handed off, whose value is that of another task. If
// it says what the request asked for, the line that said so before is dropped.
func tellStep(n *node) *stepTold {
	if n.State != taskv1.State_STATE_SUCCEEDED || n.HandedOffTo != "" || n.Outcome.GetValue() == nil {
		return nil
	}
	told := &stepTold{Lines: resultLines(n.Task)}
	told.given(n)
	return told
}

// resultLines says what came of a task, from the value that it returned. Of a
// value that has no words here, it says only that there is one.
func resultLines(t *taskv1.Task) []string {
	var lines []string
	// A value of an unknown type, or a damaged one, has no words.
	message, err := t.Outcome.GetValue().UnmarshalNew()
	if err != nil {
		message = nil
	}
	switch m := message.(type) {
	case *changev1.Patch:
		if t.Contract == develop.WriteChange.Name || t.Contract == develop.FixChange.Name {
			lines = patchLines(m)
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
		switch m.Result {
		case changev1.Checked_RESULT_PASSED:
			lines = []string{"GitHub's check passed."}
		case changev1.Checked_RESULT_FAILED:
			lines = []string{"GitHub's check failed."}
			// A reader is shown no log, and so no failure of it.
			if failures := publish.FailuresIn(m.Log); len(failures) > 0 {
				lines = append(lines, "First: "+failureWords(failures[0])+".")
			}
		}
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
		return []string{unworded}
	}
	return lines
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

// patchLines says what a writer or a repair made of a change.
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
