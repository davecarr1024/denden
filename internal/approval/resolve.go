package approval

import (
	"fmt"
	"slices"
)

// Change is what a program read from a commit.
type Change struct {
	Files []string
	// Found is what the change does besides touching files.
	Found []Need
}

// Reviews are the independent judgments of a change: how many, and by how many providers.
type Reviews struct {
	Judgments int `json:"judgments"`
	Providers int `json:"providers"`
}

// thorough is what a change needs unless a rule may approve it and a policy asks for less.
var thorough = Reviews{Judgments: 2, Providers: 2}

// Kind says what has to happen before a problem goes away. No retry helps with any.
type Kind string

// The kinds of problem.
const (
	// Invalid rules have to be repaired.
	Invalid Kind = "invalid"
	// Unauthorized is what nobody has permitted.
	Unauthorized Kind = "unauthorized"
	// Contradictory rules cannot all be met, so one has to change.
	Contradictory Kind = "contradictory"
)

// Problem is why no approval lets Denden land a change.
type Problem struct {
	Kind Kind
	Why  string
}

func (p Problem) String() string { return string(p.Kind) + ": " + p.Why }

// Resolved is what the rules ask of one change. With a problem in it, it permits nothing.
type Resolved struct {
	Standards Standards
	Needs     []Need
	Reviews   Reviews
	Problems  []Problem
}

// Resolve works out what one change needs. The text is that of File where the change
// began, if it is there, so a change of the rules is never judged by itself. The same
// input always gives the same result.
func Resolve(text string, found bool, change Change) Resolved {
	standards, valid := Parse(text)
	r := Resolved{Needs: slices.Clone(change.Found), Reviews: thorough}
	switch {
	case !found:
		return r.with(Unauthorized, "the project has no "+File)
	case !valid:
		return r.with(Invalid, File+" is not a valid setting")
	}
	r.Standards = standards
	if standards.Landing.By != denden {
		r = r.with(Unauthorized, "the project has a person land every change")
	}
	for _, p := range standards.Policies {
		if p.Reviews != nil && p.Reviews.Providers > p.Reviews.Judgments {
			r = r.with(Contradictory, fmt.Sprintf("the policy %q wants %d providers for %d review", p.Effect, p.Reviews.Providers, p.Reviews.Judgments))
		}
	}
	for _, name := range change.Files {
		need := standards.ForFile(name)
		need.Why = name + ": " + need.Why
		r.Needs = append(r.Needs, need)
	}
	if !slices.ContainsFunc(r.Needs, func(need Need) bool { return need.Step > Rule }) {
		r.Reviews = standards.reviews(change.Files)
	}
	if len(standards.Owner.Keys) > 0 && r.For(Owner) {
		for _, name := range change.Files {
			if !lists(standards.Owner.Files, name) {
				r = r.with(Unauthorized, "no signed yes may cover "+name)
			}
		}
	}
	return r
}

func (r Resolved) with(kind Kind, why string) Resolved {
	r.Problems = append(r.Problems, Problem{kind, why})
	return r
}

// For reports whether anything of the change needs exactly this step.
func (r Resolved) For(step Step) bool {
	return slices.ContainsFunc(r.Needs, func(need Need) bool { return need.Step == step })
}

// reviews returns the most that any policy asks for any of the files. A policy that says
// nothing about reviews asks for all of them.
func (s Standards) reviews(files []string) (most Reviews) {
	for _, p := range s.Policies {
		if !slices.ContainsFunc(files, func(name string) bool { return lists(p.Files, name) }) {
			continue
		}
		asked := thorough
		if p.Reviews != nil {
			asked = *p.Reviews
		}
		most = Reviews{max(most.Judgments, asked.Judgments), max(most.Providers, asked.Providers)}
	}
	if most == (Reviews{}) {
		return thorough
	}
	return most
}
