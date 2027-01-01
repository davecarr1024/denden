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

func TestARuleKeepsItsWords(t *testing.T) {
	t.Parallel()
	// As above: new words get a new version and a new line here.
	words := map[string]Rule{
		"[rule: setbacks-wait@1]": {
			Statement: "A cause that can pass by itself, such as an outage, a used-up plan, a restart or a main branch that moved, makes work wait or go another way. It never ends the work, uses up its tries, or is stored as a lasting answer.",
			Test:      "For each call that can fail and each limit that the change adds or alters, ask what happens if it fails for ten minutes and then works. Look for an outage returned as an ordinary error, a missing answer read as none, and a record that is never corrected. A wait has to say what it waits for. A fault that does not pass must still end the work.",
		},
		"[rule: setbacks-wait@2]": {
			Statement: "A condition that can pass by itself, such as an outage, a used-up plan, a restart or a main branch that moved, is no permanent failure of the work. Recovery follows a policy that is written down: the work waits or goes another way, and uses a bounded amount of tries, money and other resources. If the policy is exhausted, the work ends and says honestly what did not pass and what was tried. Such a condition is never stored as a lasting answer about the work itself.",
			Test:      "For each call that can fail and each limit that the change adds or alters, ask what happens if it fails for ten minutes and then works, and what happens if it never works again. Look for an outage returned as an ordinary error, a missing answer read as none, a record that is never corrected, and tries that nothing bounds. A limit that ends the recovery has to outlast what it waits for when that takes its usual time, such as a release or the reset of a plan. That the time ran out excuses no limit that is shorter. A comment beside the limit is enough to write it down. The break is a limit that is too short or tries without one, never missing words alone. A wait that uses nothing up may last, if it says what it waits for and somebody can end it. A fault that does not pass must still end the work.",
		},
		"[rule: known-is-said@1]": {
			Statement: "What Denden says about its work follows from what is recorded. What is missing, partial or out of date is said to be so, and is never shown as zero, finished, failed or fine.",
			Test:      "For each statement that the change adds or alters on a page, in an alert, in a comment or in a stored record, name the record that it comes from. Ask what it says if the read fails, if only a part of a list was read, and if the record changes later. Look for two places that work out the same fact separately and can disagree.",
		},
	}
	for _, got := range Rules("DaveCarr1024/Denden") {
		if want := words[got.Mark]; got.Statement != want.Statement || got.Test != want.Test {
			t.Errorf("%s says %q and %q, want the words of that version", got.Mark, got.Statement, got.Test)
		}
	}
	if Rules("elsewhere/denden") != nil {
		t.Error("another project is asked about this one's rules")
	}
}

func TestABreakOfARuleHasTheRankOfTheRule(t *testing.T) {
	t.Parallel()
	const waits, said = reviewv1.Rank_RANK_BLOCKING, reviewv1.Rank_RANK_SHOULD_FIX
	for problem, want := range map[string]reviewv1.Rank{
		"[rule: setbacks-wait@1] It ends.":     waits,
		"\n **[rule: known-is-said@1]** It.":   said,
		"- `[rule: setbacks-wait@2]` It ends.": waits,
		"[rule: setback-wait@1] It ends.":      0,
		"It ends, see [rule: setbacks-wait@1]": 0,
		"":                                     0,
	} {
		if got, ruled := Ruled(problem); got != want || ruled != (want != 0) {
			t.Errorf("Ruled(%q) = %v, %t, want %v", problem, got, ruled, want)
		}
	}
}

func TestAProgramDoesNotStartWithoutItsInvariant(t *testing.T) {
	t.Parallel()
	whole := denden.Invariants
	const reviews = `"reviews": {"wanted": 2, "needed": 1}`
	_, one, _ := strings.Cut(strings.Join(strings.Fields(whole), " "), `"invariants": [ `)
	one, _, _ = strings.Cut(one, " ]")
	for name, text := range map[string]string{
		"nothing":            "",
		"no rule":            `{` + reviews + `, "invariants": []}`,
		"a second rule":      `{` + reviews + `, "invariants": [` + one + "," + strings.Replace(one, atomicWorkers, "other", 1) + `]}`,
		"no reviews":         `{"invariants": [` + one + `]}`,
		"none needed":        strings.Replace(whole, `"needed": 1`, `"needed": 0`, 1),
		"more than wanted":   strings.Replace(whole, `"wanted": 2`, `"wanted": 0`, 1),
		"three wanted":       strings.Replace(whole, `"wanted": 2`, `"wanted": 3`, 1),
		"another rule":       strings.Replace(whole, atomicWorkers, "other", 1),
		"no version":         strings.Replace(whole, `"version": 1`, `"version": 0`, 1),
		"an unknown member":  strings.Replace(whole, `"version"`, `"off": true, "version"`, 1),
		"no statement":       strings.Replace(whole, rule.Statement, " ", 1),
		"no test":            strings.Replace(whole, rule.Test, "", 1),
		"no such rank":       strings.Replace(whole, `"rank": "blocking"`, `"rank": "grave"`, 1),
		"a ranked one":       strings.Replace(whole, `"version": 1,`, `"version": 1, "rank": "minor",`, 1),
		"a nameless rule":    strings.Replace(whole, configured.Rules[0].Name, "", 1),
		"a rule named twice": strings.Replace(whole, configured.Rules[0].Name, atomicWorkers, 1),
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
	if got, err := parse(`{` + reviews + `, "invariants": [` + one + `]}`); err != nil || got.Invariants[0] != rule {
		t.Errorf("the rule on one line is %v, %v", got, err)
	}
}

func TestOnlyThisProjectLandsWithOneReview(t *testing.T) {
	t.Parallel()
	if wanted, needed := Reviews("DaveCarr1024/Denden"); wanted != 2 || needed != 1 {
		t.Errorf("this project wants %d and needs %d", wanted, needed)
	}
	if wanted, needed := Reviews("elsewhere/denden"); wanted != 2 || needed != 2 {
		t.Errorf("another project wants %d and needs %d", wanted, needed)
	}
}
