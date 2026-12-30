package project

import (
	"strings"
	"testing"

	"google.golang.org/protobuf/proto"

	denden "github.com/davecarr1024/denden"
	knowledgev1 "github.com/davecarr1024/denden/gen/denden/knowledge/v1"
	reviewv1 "github.com/davecarr1024/denden/gen/denden/review/v1"
)

// versions are the words of each version that reviews have used. Never change one: records
// name the version. New words get a new version, with a new line here.
var versions = map[int32]*reviewv1.ProjectInvariant{
	1: {
		Statement: "Each worker performs one bounded operation under its contract. Complex behavior comes from composing tasks through the execution layer.",
		Test:      "Trace a workflow from its request through its tasks. Check that orchestration, waiting, retries and handoffs are recorded by the execution layer. Look for a worker privately running a workflow or keeping progress only in memory.",
	},
}

func TestAVersionOfTheInvariantKeepsItsWords(t *testing.T) {
	t.Parallel()
	ref := Composition("DaveCarr1024/Denden")
	if ref.GetItem() != "project/davecarr1024/denden/invariants/atomic-workers" || !proto.Equal(Definition(), versions[ref.GetVersion()]) {
		t.Errorf("%v says %v, want the words of that version", ref, Definition())
	}
	if !proto.Equal(Invariant(ref), Definition()) {
		t.Errorf("%v is %v", ref, Invariant(ref))
	}
	if Composition("elsewhere/denden") != nil {
		t.Error("another project has this one's invariant")
	}
	later := &knowledgev1.Ref{Item: ref.Item, Version: ref.Version + 1}
	if !Newer(later) || Newer(ref) || Newer(nil) || Newer(&knowledgev1.Ref{Item: documents, Version: ref.Version + 1}) {
		t.Error("only a later version of this invariant is newer")
	}
	for _, other := range []*knowledgev1.Ref{nil, later, {Item: documents, Version: ref.Version}} {
		if got := Invariant(other); got != nil {
			t.Errorf("%v is %v", other, got)
		}
	}
}

func TestAProgramDoesNotStartWithoutItsInvariant(t *testing.T) {
	t.Parallel()
	whole := denden.Invariants
	one := strings.TrimSuffix(strings.TrimPrefix(strings.Join(strings.Fields(whole), " "), `{ "invariants": [ `), " ] }")
	for name, text := range map[string]string{
		"nothing":           "",
		"no rule":           `{"invariants": []}`,
		"a second rule":     `{"invariants": [` + one + "," + strings.Replace(one, atomicWorkers, "other", 1) + `]}`,
		"another rule":      strings.Replace(whole, atomicWorkers, "other", 1),
		"no version":        strings.Replace(whole, `"version": 1`, `"version": 0`, 1),
		"an unknown member": strings.Replace(whole, `"version"`, `"off": true, "version"`, 1),
		"no statement":      strings.Replace(whole, rule.Statement, " ", 1),
		"no test":           strings.Replace(whole, rule.Test, "", 1),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if text == whole {
				t.Fatal("the text is not broken")
			}
			defer func() {
				if recover() == nil {
					t.Error("the program starts")
				}
			}()
			must(parse(text))
		})
	}
	if got, err := parse(`{"invariants": [` + one + `]}`); err != nil || got != rule {
		t.Errorf("the rule on one line is %v, %v", got, err)
	}
}
