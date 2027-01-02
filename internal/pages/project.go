package pages

// The page Project is the project as a whole: a summary, the plan with its
// pieces, what lasts, and what all of it was read from. The plan is read and the
// requests are placed in it as on the world, and the states of the pieces are
// added to that plan here.

import (
	"cmp"
	"context"
	"encoding/json"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/davecarr1024/denden/internal/authority"
	"github.com/davecarr1024/denden/internal/project"
)

const (
	configPath    = ".denden/project.json"
	decisionsPath = "docs/decisions.md"
	// decisionsShown is how many of the latest decisions are listed.
	decisionsShown = 10
)

var decidedOn = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}-[0-9]{2}$`)

type projectPage struct {
	// Goal is the first sentence of the goal.
	Goal  string
	Goals goalReading
	Plan  planBoard
	Check pieceCheck
	// Counted says that the requests were placed in the plan.
	Counted                 bool
	Open, Unplaced, Unknown int
	// Uncounted says that the requests could not be read, and NoDocuments that
	// there is no Knowledge to read documents from.
	Uncounted, NoDocuments bool
	// Standing says in words how the pieces stand, and is "" without any.
	Standing string
	// Judged counts the pieces that the check judged as they are written now.
	Judged int
	// Rules are the approvals and limits in plain words.
	Rules                   []string
	RulesProblem            string
	Decisions               []latestDecision
	DecisionsProblem        string
	Config                  projectDocument
	Invariants, AllDecision string
	// Behind are the documents that the page shows.
	Behind []shownDocument
}

// shownDocument is a document in the edition that the page shows.
type shownDocument struct {
	Path string
	projectDocument
}

type latestDecision struct{ Text, On string }

// project reads only what the page shows, so that it stands where something
// that only the world shows cannot be read.
func (p pages) project(ctx context.Context, _ *http.Request) (page, error) {
	made, shown, err := p.requests(ctx)
	unread := err != nil
	if unread {
		// The error itself may hold an address.
		p.log.ErrorContext(ctx, "the requests could not be read", "code", connect.CodeOf(err))
		made = page{Title: "Denden", ReadAt: timestamppb.Now()}
	}
	// Those that have ended are not counted, so they are not looked at.
	now := world{Regions: shown.Unfinished}
	for i := range now.Regions {
		now.Regions[i].keepLive()
		now.Regions[i].findKnown()
	}
	now.named()
	file := "https://github.com/" + project.Repository + "/blob/main/"
	content := projectPage{Invariants: file + ".denden/invariants.json", AllDecision: file + decisionsPath, Uncounted: unread}
	// Pages can be served without Knowledge.
	if p.Knowledge == nil {
		content.NoDocuments = true
	} else {
		var planned []projectDocument
		// Placing has a second of its own, so that a slow choice takes nothing
		// from what is read after it.
		placing, placed := context.WithTimeout(ctx, time.Second)
		content.Plan, planned, _ = p.placedPlan(placing, &now)
		placed()
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, time.Second)
		defer cancel()
		// A reader is told nothing of the plan, and so nothing of places in it.
		if !unread && !authority.Reader(ctx) {
			content.Counted, content.Open, content.Unplaced, content.Unknown = true, now.Open, now.Unplaced, now.Unknown
		}
		lasting := p.documentsOf(ctx, configPath, decisionsPath)
		content.Goals = goalsOf(planned[0])
		if len(content.Goals.Goal) > 0 {
			if sentences := sentencesOf(".md", content.Goals.Goal[0].Text); len(sentences) > 0 {
				content.Goal = sentences[0]
			}
		}
		content.Config = lasting[0]
		content.Rules, content.RulesProblem = rulesOf(lasting[0])
		content.Decisions, content.DecisionsProblem = decisionsOf(lasting[1])
		paths := []string{orderPath, outsidePath, configPath, decisionsPath}
		for i, document := range slices.Concat(planned, lasting) {
			if document.Problem == "" {
				content.Behind = append(content.Behind, shownDocument{paths[i], document})
			}
		}
		content.Check = p.addPieces(ctx, &content.Plan, planned[0])
		content.Standing, content.Judged = piecesStanding(content.Plan.Rows)
	}
	made.Name, made.Content = "project", content
	made.Title = strings.TrimSuffix(made.Title, " · World") + " · Project"
	return made, nil
}

// rulesOf says the approvals and limits of the configuration in plain words.
func rulesOf(config projectDocument) ([]string, string) {
	if config.Problem != "" {
		return nil, config.Problem
	}
	var set struct {
		Landing struct {
			By     string `json:"by"`
			Judged bool   `json:"judged"`
		} `json:"landing"`
		Planning struct {
			Daily int `json:"daily"`
		} `json:"planning"`
		Owner struct {
			Files []string `json:"files"`
		} `json:"owner"`
		Approval []struct {
			Effect string   `json:"effect"`
			Step   string   `json:"step"`
			Files  []string `json:"files"`
		} `json:"approval"`
	}
	if json.Unmarshal([]byte(config.Text), &set) != nil {
		return nil, configPath + " cannot be read as settings."
	}
	rules := []string{"A person lands every change."}
	if set.Landing.By == "denden" {
		rules[0] = "Denden is set to land its own ordinary changes."
	}
	if set.Landing.Judged {
		rules = append(rules, "What would need a model or a person is first put to a model that did not write it.")
	}
	if set.Planning.Daily > 0 {
		rules = append(rules, "Denden may start "+strconv.Itoa(set.Planning.Daily)+" "+plural(set.Planning.Daily, "change")+" of its own a day.")
	}
	if len(set.Owner.Files) > 0 {
		rules = append(rules, "With a passkey, a signed yes of the owner can land a change of: "+strings.Join(set.Owner.Files, ", ")+
			". These are not all the files that need a yes.")
	}
	for _, a := range set.Approval {
		rules = append(rules, "Where "+a.Effect+", the step is at least “"+a.Step+"”, for: "+strings.Join(a.Files, ", ")+".")
	}
	if len(set.Approval) > 0 {
		rules = append(rules, "Such a step is the least that a file needs: the highest that matches it counts, and the code may ask for more.")
	}
	return rules, ""
}

// standingSaid words the marks that do not follow "is" or "are" as they are.
var standingSaid = map[string]string{
	"holds": "holding", "does not hold": "not holding", newState.Words: "in a state that this version does not know",
}

// piecesStanding counts the pieces by their states, each piece once,
// and those of them that have a verdict on the words they have now.
func piecesStanding(rows []planRow) (string, int) {
	judged := 0
	counted, seen := map[string]int{}, map[[3]string]bool{}
	for _, row := range rows {
		for _, piece := range row.Shown {
			// Pieces without a name differ by their words.
			if key := [3]string{piece.Name, piece.Title, piece.Says}; !seen[key] {
				seen[key] = true
				counted[piece.Mark.Words]++
				if piece.Now != nil {
					judged++
				}
			}
		}
	}
	var parts []string
	for _, words := range []string{"done", "holds", "partly there", "does not hold", "not started", "not checked", "not known", newState.Words} {
		n := counted[words]
		if n == 0 {
			continue
		}
		said := cmp.Or(standingSaid[words], words)
		if len(parts) == 0 {
			said = map[bool]string{true: "is ", false: "are "}[n == 1] + said
		}
		parts = append(parts, strconv.Itoa(n)+" "+said)
	}
	if len(parts) == 0 {
		return "", 0
	}
	all := parts[len(parts)-1]
	if len(parts) > 1 {
		all = strings.Join(parts[:len(parts)-1], ", ") + " and " + all
	}
	return "Of " + strconv.Itoa(len(seen)) + " " + plural(len(seen), "piece") + " " + all, judged
}

// decisionsOf returns the latest decisions of the tables of docs/decisions.md.
func decisionsOf(document projectDocument) ([]latestDecision, string) {
	if document.Problem != "" {
		return nil, document.Problem
	}
	var all []latestDecision
	lines := strings.Split(document.Text, "\n")
	for i := 0; i < len(lines); i++ {
		if !strings.HasPrefix(strings.TrimSpace(lines[i]), "|") {
			continue
		}
		rows, next := tableAt(lines, i)
		for _, row := range rows {
			if len(row) == 2 && decidedOn.MatchString(row[1]) {
				all = append(all, latestDecision{unmarked(row[0]), row[1]})
			}
		}
		i = next - 1
	}
	if len(all) == 0 {
		return nil, decisionsPath + " has no table of decisions."
	}
	slices.SortStableFunc(all, func(a, b latestDecision) int { return strings.Compare(b.On, a.On) })
	return all[:min(len(all), decisionsShown)], ""
}
