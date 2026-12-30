package project

import (
	"errors"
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

// rule comes from the commit that this program was built from, so a proposed change cannot
// choose what it is judged by. A program without the rule does not start, because it would
// review without it.
var rule = must(parse(denden.Invariants))

func must(i invariant, err error) invariant {
	if err != nil {
		panic(err)
	}
	return i
}

// parse accepts only what reviews use. A second rule in the file would look as if it were in
// force, and nobody would check it.
func parse(text string) (invariant, error) {
	var file struct {
		Invariants []invariant `json:"invariants"`
	}
	if err := json.Unmarshal([]byte(text), &file, json.RejectUnknownMembers(true)); err != nil {
		return invariant{}, errors.New("the project's invariants cannot be read")
	}
	if len(file.Invariants) != 1 || file.Invariants[0].Name != atomicWorkers {
		return invariant{}, errors.New("reviews know one invariant, " + atomicWorkers)
	}
	only := file.Invariants[0]
	if only.Version < 1 || strings.TrimSpace(only.Statement) == "" || strings.TrimSpace(only.Test) == "" {
		return invariant{}, errors.New("an invariant needs a version, a statement and a test")
	}
	return only, nil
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
