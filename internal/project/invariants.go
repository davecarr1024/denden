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
	// Trial are rules that reviews try out. A break of one is noted and holds nothing up.
	Trial []invariant `json:"trial"`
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
	names := map[string]bool{}
	for _, one := range slices.Concat(file.Invariants, file.Trial) {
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

// onTrial begins the mark of every rule on trial.
const onTrial = "[on trial: "

// OnTrial reports whether a finding is about a rule on trial, by the mark that begins it.
// A model may put a space or Markdown before the mark.
func OnTrial(problem string) bool {
	return strings.HasPrefix(strings.TrimLeft(problem, " \t\r\n*_`#>-"), onTrial)
}

// Trial is a rule that reviews try out before it is in force.
type Trial struct {
	// Mark begins each finding about the rule, and names its version.
	Mark, Statement, Test string
}

// Trials returns the rules that a repository's reviews try out.
func Trials(name string) []Trial {
	if !strings.EqualFold(name, repository) {
		return nil
	}
	var on []Trial
	for _, one := range configured.Trial {
		on = append(on, Trial{fmt.Sprintf("%s%s@%d]", onTrial, one.Name, one.Version), one.Statement, one.Test})
	}
	return on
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
