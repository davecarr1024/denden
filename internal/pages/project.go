package pages

// The page Project is the project as a whole: a summary, the plan with its
// pieces, what lasts, and what all of it was read from. The plan and the
// requests are those that the world read, and the states of the pieces are added
// to that plan here.

import (
	"context"
	"encoding/json"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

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

func (p pages) project(ctx context.Context, r *http.Request) (page, error) {
	// The world's own reading, so that both pages count and place alike.
	made, err := p.world(ctx, r)
	if err != nil {
		return page{}, err
	}
	seen, _ := made.Content.(world)
	ctx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	file := "https://github.com/" + project.Repository + "/blob/main/"
	content := projectPage{Invariants: file + ".denden/invariants.json", AllDecision: file + decisionsPath}
	// Pages can be served without Knowledge.
	if p.Knowledge != nil {
		var planned []projectDocument
		if seen.Plan != nil {
			planned, content.Plan = seen.Plan.Edition, seen.Plan.Board
			content.Counted, content.Open, content.Unplaced, content.Unknown = true, seen.Open, seen.Unplaced, seen.Unknown
		} else {
			planned = p.documentsOf(ctx, orderPath, outsidePath)
			content.Plan = planFrom(planned[0], planned[1])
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
		rules = append(rules, "Set as the owner's to sign, with a passkey, a change of: "+strings.Join(set.Owner.Files, ", ")+".")
	}
	for _, a := range set.Approval {
		rules = append(rules, "Where "+a.Effect+", the step is “"+a.Step+"”, for: "+strings.Join(a.Files, ", ")+".")
	}
	return rules, ""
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
