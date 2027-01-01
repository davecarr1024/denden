package pages

import (
	"cmp"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	reviewv1 "github.com/davecarr1024/denden/gen/denden/review/v1"
	"github.com/davecarr1024/denden/internal/decision"
	"github.com/davecarr1024/denden/internal/develop"
	"github.com/davecarr1024/denden/internal/judge"
	"github.com/davecarr1024/denden/internal/planning"
	"github.com/davecarr1024/denden/internal/project"
	"github.com/davecarr1024/denden/internal/propose"
	"github.com/davecarr1024/denden/internal/publish"
	"github.com/davecarr1024/denden/internal/review"
	"github.com/davecarr1024/denden/internal/show"
	alignment "github.com/davecarr1024/denden/internal/upkeep"
)

// mapWords are the words of the map where doingWords has none, or words that
// only read well beside what was asked for. They are apart from doingWords,
// whose entries also decide what the page of changes counts as a step.
var mapWords = map[string]string{
	develop.DevelopChange.Name:          "Planning the change",
	develop.WriteChange.Name:            "Writing the change",
	develop.FixChange.Name:              "Fixing the change",
	publish.PublishChange.Name:          "Publishing the change",
	publish.CheckChange.Name:            "Waiting for GitHub's check",
	publish.UpdateChange.Name:           "Bringing it up to main",
	publish.LandChange.Name:             "Landing the change",
	publish.AssessChange.Name:           "Reviewing",
	judge.JudgeChange.Name:              "Reviewing",
	judge.ExplainChange.Name:            "Explaining it for you",
	review.Prepare.Name:                 "Preparing the review",
	review.ReviewChange.Name:            "Reviewing",
	review.SecondOpinion.Name:           "Reviewing",
	review.AvailableOpinion.Name:        "Reviewing",
	review.AvailableProjectDefects.Name: "Reviewing",
	review.FindDefects.Name:             "Reviewing",
	review.FindProjectDefects.Name:      "Reviewing",
	review.ProjectFindings.Name:         "Reviewing",
	review.ReadInvariant.Name:           "Reading the rule",
	project.ReconcileDocuments.Name:     "Reading the documents into Knowledge",
	project.RecordHelp.Name:             "Recording who helped",
	publish.KeepLessons.Name:            "Keeping lessons",
	planning.ChooseNext.Name:            "Choosing what comes next",
	planning.PickNext.Name:              "Picking the next piece",
	planning.WordChange.Name:            "Wording the request",
	alignment.ReviewAlignment.Name:      "Asking whether the design still holds",
	alignment.GatherLandings.Name:       "Gathering what landed",
	alignment.JudgeAlignment.Name:       "Judging the questions of alignment",
	alignment.CheckPieces.Name:          "Asking which pieces of the plan are there",
	alignment.GatherPieces.Name:         "Gathering what shows each piece",
	alignment.JudgePiece.Name:           "Judging one piece of the plan",
	propose.Propose.Name:                "Planning the proposal",
	propose.GatherProject.Name:          "Reading the project",
	propose.ChooseParts.Name:            "Choosing what to read",
	propose.CutProject.Name:             "Leaving out the rest",
	propose.DraftProposal.Name:          "Drafting the proposal",
	propose.BriefProposal.Name:          "Writing the brief",
	propose.FollowUp.Name:               "Following up on your answer",
	decision.Decide.Name:                "Waiting for your decision",
}

// taskWords says in a few words what a task under a contract does.
func taskWords(contract string) string {
	words := cmp.Or(mapWords[contract], doingWords[contract])
	if words == "" {
		// The short name of a contract that neither table knows, in words.
		var b strings.Builder
		for i, r := range show.ShortName(contract) {
			if i > 0 && unicode.IsUpper(r) {
				b.WriteByte(' ')
				r = unicode.ToLower(r)
			}
			b.WriteRune(r)
		}
		words = cmp.Or(b.String(), "A task")
	}
	return strings.ToUpper(words[:1]) + words[1:]
}

// nameRunes is how much of a text names a request on the map.
const nameRunes = 80

// beginning is the first line of a text, cut at a word if it is long.
func beginning(text string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(text), "\n")
	line = strings.TrimSpace(line)
	runes := []rune(line)
	if len(runes) <= nameRunes {
		return line
	}
	// With the next character, to see whether a word ends at the limit.
	cut := string(runes[:nameRunes+1])
	if space := strings.LastIndexByte(cut, ' '); space > 0 {
		return strings.TrimRight(cut[:space], " ,;:.") + "…"
	}
	return string(runes[:nameRunes]) + "…"
}

// stepKey is the end of the key of a step of a proposal.
var stepKey = regexp.MustCompile(`-step-[0-9]+$`)

// name says what a request is about: what it reviews if it is only a review, else
// the title of its change once one is written, else how its text begins, else
// what its task does. The text of a step of a proposal begins with the title of
// the step, which stays its name.
func (r *request) name() string {
	if r.Root.Task.Contract == review.ReviewChange.Name {
		if title := r.reviewed(); title != "" {
			return title
		}
	}
	asked := beginning(textOf(r.Root.Task))
	if asked != "" && stepKey.MatchString(r.ID) {
		return asked
	}
	for _, n := range slices.Backward(r.All) { // A later patch has the later title.
		patch := &changev1.Patch{}
		if n.Outcome.GetValue().UnmarshalTo(patch) != nil {
			continue
		}
		if title := beginning(patch.Title); title != "" {
			return title
		}
	}
	return cmp.Or(asked, r.Root.Name)
}

// reviewed says what a review is of: the message of its newest commit once the
// review is prepared, else its head. It is "" if the reading has neither.
func (r *request) reviewed() string {
	for _, n := range r.All {
		material := &reviewv1.Material{}
		if n.Outcome.GetValue().UnmarshalTo(material) != nil || len(material.Commits) == 0 {
			continue
		}
		count := len(material.Commits)
		switch title := beginning(material.Commits[count-1].Message); {
		case title == "":
		case count == 1:
			return "Review: " + title
		default:
			return fmt.Sprintf("Review of %d commits: %s", count, title)
		}
	}
	asked := &reviewv1.ReviewChangeRequest{}
	input := cmp.Or(r.Root.CompleteInput, r.Root.Input)
	if input.UnmarshalTo(asked) != nil || asked.Change.GetHead() == "" {
		return ""
	}
	head := asked.Change.Head
	return "Review of " + head[:min(len(head), 7)]
}

// Waits says in a few words what a task that waits for a person asks.
func (n *node) Waits() string {
	if q, ok := questionOf(n.Task); ok {
		return q.Brief.GetTitle()
	}
	return n.Name
}

// named names the requests of the map, and marks the names that two share, so
// that a screen reader can tell them apart.
func (w *world) named() {
	requests, tasks := map[string]int{}, map[string]int{}
	for i := range w.Regions {
		r := &w.Regions[i]
		if !r.Live { // The map does not show it, so it needs no name.
			continue
		}
		r.Name = r.name()
		requests[r.Name]++
		for _, n := range r.All {
			n.Of = r.Name
			if n.Visible {
				tasks[n.Name]++
			}
		}
	}
	for i := range w.Regions {
		r := &w.Regions[i]
		r.Twin = requests[r.Name] > 1
		for _, n := range r.All {
			n.Twin = tasks[n.Name] > 1
		}
	}
	waits := map[[2]string]int{}
	for _, n := range w.First() {
		waits[[2]string{n.Waits(), n.Of}]++
	}
	for _, n := range w.First() {
		n.Alike = waits[[2]string{n.Waits(), n.Of}] > 1
	}
}

// Glance says in one line how things are, if the reading is complete and new.
func (w world) Glance() string {
	said := "No request is being worked on."
	switch {
	case w.Working == 1:
		said = "1 request is being worked on."
	case w.Working > 1:
		said = fmt.Sprintf("%d requests are being worked on.", w.Working)
	}
	// Work that only waits may be held for long, so nothing says that all is well.
	well := w.Idle == 0 && !w.Unwell
	switch {
	case w.Idle == 1:
		said += " 1 request waits, and nothing of it runs."
	case w.Idle > 1:
		said += fmt.Sprintf(" %d requests wait, and nothing of them runs.", w.Idle)
	}
	switch {
	case w.OnHold == 1:
		said += " 1 request is held."
	case w.OnHold > 1:
		said += fmt.Sprintf(" %d requests are held.", w.OnHold)
	}
	if w.Failed > 0 {
		said += fmt.Sprintf(" Something has failed in %d %s.", w.Failed, plural(w.Failed, "request"))
		well = false
	}
	if n := len(w.Asks); n > 0 {
		waits := "questions wait"
		if n == 1 {
			waits = "question waits"
		}
		said += fmt.Sprintf(" %d %s for you.", n, waits)
		well = false
	}
	if well {
		said += " All is well."
	}
	if w.Unsure {
		said += " Whether anything is in trouble is not known."
	}
	return said
}
