package project

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/go-json-experiment/json"
	"google.golang.org/protobuf/proto"

	denden "github.com/davecarr1024/denden"
	knowledgev1 "github.com/davecarr1024/denden/gen/denden/knowledge/v1"
	reviewv1 "github.com/davecarr1024/denden/gen/denden/review/v1"
)

// atomicWorkers is the invariant that a review asks about.
const atomicWorkers = "atomic-workers"

// invariant is a rule of the project, as its configuration holds it. New words are a new
// version, because records of reviews name the version that they used.
type invariant struct {
	Name      string `json:"name"`
	Version   int32  `json:"version"`
	Statement string `json:"statement"`
	Test      string `json:"test"`
	// Rank is that of each finding that a rule is broken. Only a rule has one.
	Rank string `json:"rank"`
}

// reviews is how many reviews the project wants of a change, and how many it needs to land
// it. A review after the first counts only if another provider gave it.
type reviews struct {
	Wanted int `json:"wanted"`
	Needed int `json:"needed"`
}

type configuration struct {
	Reviews    reviews     `json:"reviews"`
	Invariants []invariant `json:"invariants"`
	// Rules are asked about beside the invariant. A break of one is a finding.
	Rules []invariant `json:"rules"`
}

// The settings come from the commit that this program was built from, so a proposed change
// cannot choose what it is judged by. A program without them does not start, because it
// would review without them. They are not in .denden/project.json, which an older program
// reads from main and refuses whole for a name that it does not know.
var (
	configured = must(parse(denden.Invariants))
	rule       = configured.Invariants[0]
)

func must(c configuration, err error) configuration {
	if err != nil {
		panic(err)
	}
	return c
}

// ranks are what a break of a rule may count as. A minor one holds nothing up, which is how
// a rule is tried out.
var ranks = map[string]reviewv1.Rank{
	"minor": reviewv1.Rank_RANK_MINOR, "should fix": reviewv1.Rank_RANK_SHOULD_FIX, "blocking": reviewv1.Rank_RANK_BLOCKING,
}

// Reviews returns how many reviews of a change a repository wants and needs. Without a
// setting of its own it needs both.
func Reviews(name string) (wanted, needed int) {
	if !strings.EqualFold(name, repository) {
		return 2, 2
	}
	return configured.Reviews.Wanted, configured.Reviews.Needed
}

// parse accepts only what reviews use. A second rule in the file would look as if it were in
// force, and nobody would check it.
func parse(text string) (configuration, error) {
	var file configuration
	if err := json.Unmarshal([]byte(text), &file, json.RejectUnknownMembers(true)); err != nil {
		return configuration{}, errors.New("the project's invariants cannot be read")
	}
	if len(file.Invariants) != 1 || file.Invariants[0].Name != atomicWorkers {
		return configuration{}, errors.New("reviews know one invariant, " + atomicWorkers)
	}
	if file.Invariants[0].Rank != "" || slices.ContainsFunc(file.Rules, func(r invariant) bool { return ranks[r.Rank] == 0 }) {
		return configuration{}, errors.New("a rule needs a known rank, and the invariant has none")
	}
	names := map[string]bool{}
	for _, one := range slices.Concat(file.Invariants, file.Rules) {
		if one.Version < 1 || strings.TrimSpace(one.Name) == "" || strings.TrimSpace(one.Statement) == "" || strings.TrimSpace(one.Test) == "" {
			return configuration{}, errors.New("an invariant needs a name, a version, a statement and a test")
		}
		if names[one.Name] {
			return configuration{}, errors.New("two invariants have one name")
		}
		names[one.Name] = true
	}
	if n := file.Reviews; n.Needed < 1 || n.Needed > n.Wanted || n.Wanted > 2 {
		return configuration{}, errors.New("a change needs one or two reviews, and no more than are wanted")
	}
	return file, nil
}

// Composition names the version of the invariant that this program reviews a repository's
// changes against, or nothing if the repository has none. The name has the form of a
// Knowledge item, where the rule was once kept, so that older reviews still count.
func Composition(name string) *knowledgev1.Ref {
	if !strings.EqualFold(name, repository) {
		return nil
	}
	return &knowledgev1.Ref{Item: prefix + "invariants/" + rule.Name, Version: rule.Version}
}

// Definition is what that version says.
func Definition() *reviewv1.ProjectInvariant {
	return &reviewv1.ProjectInvariant{Statement: rule.Statement, Test: rule.Test}
}

// ruled begins the mark of every rule.
const ruled = "[rule: "

// Ruled returns the rank of a finding that a rule is broken, by the mark that begins it,
// whatever rank the model gave. It is false for any other finding, also for one whose mark
// names no rule, so that a mistyped name hides nothing. A model may put a space or Markdown
// before the mark.
func Ruled(problem string) (reviewv1.Rank, bool) {
	marked, found := strings.CutPrefix(strings.TrimLeft(problem, " \t\r\n*_`#>-"), ruled)
	if !found {
		return 0, false
	}
	name, _, _ := strings.Cut(marked, "@")
	for _, one := range configured.Rules {
		if one.Name == name {
			return ranks[one.Rank], true
		}
	}
	return 0, false
}

// Rule is what reviews ask about beside the invariant.
type Rule struct {
	// Mark begins each finding about the rule, and names its version.
	Mark, Statement, Test string
	// Blocks says that a break stops a landing.
	Blocks bool
}

// Rules returns the rules that a repository's reviews ask about.
func Rules(name string) []Rule {
	if !strings.EqualFold(name, repository) {
		return nil
	}
	var all []Rule
	for _, one := range configured.Rules {
		all = append(all, Rule{fmt.Sprintf("%s%s@%d]", ruled, one.Name, one.Version), one.Statement, one.Test, one.Rank == "blocking"})
	}
	return all
}

// Newer reports whether a version of the invariant is one that only a later program knows.
func Newer(ref *knowledgev1.Ref) bool {
	known := Composition(repository)
	return ref.GetItem() == known.Item && ref.GetVersion() > known.Version
}

// Invariant returns what a version of an invariant says, or nothing if it is not the one
// that this program knows.
func Invariant(ref *knowledgev1.Ref) *reviewv1.ProjectInvariant {
	if !proto.Equal(ref, Composition(repository)) {
		return nil
	}
	return Definition()
}
