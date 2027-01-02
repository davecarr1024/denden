// Package upkeep asks whether what landed still fits the design, and whether the pieces of
// the plan are there. It changes nothing. The desk that takes requests from GitHub asks the
// first once a day, if enough has landed, and the second once a day. Nothing acts on either
// answer.
package upkeep

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	upkeepv1 "github.com/davecarr1024/denden/gen/denden/upkeep/v1"
	"github.com/davecarr1024/denden/internal/contract"
	"github.com/davecarr1024/denden/internal/model"
	"github.com/davecarr1024/denden/internal/work"
)

const (
	version = "v1"
	// judgeVersion is that of the judge, and changes with its prompt.
	judgeVersion = "v3"
	// maxPart is the most bytes of the evidence and of the repair of an answer.
	maxPart = 1000
	// maxFindings is how many answers may say that something is wrong.
	maxFindings = 3
)

// The contracts of asking whether the design still holds.
var (
	ReviewAlignment = contract.Must[*upkeepv1.ReviewAlignmentRequest, *upkeepv1.Alignment]("denden.upkeep.v1.UpkeepService.ReviewAlignment").
			Promising(func(_ *upkeepv1.ReviewAlignmentRequest, out *upkeepv1.Alignment) error { return formed(out) })
	GatherLandings = contract.Must[*upkeepv1.GatherLandingsRequest, *upkeepv1.Landings]("denden.upkeep.v1.UpkeepService.GatherLandings")
	JudgeAlignment = contract.Must[*upkeepv1.JudgeAlignmentRequest, *upkeepv1.Alignment]("denden.upkeep.v1.UpkeepService.JudgeAlignment").
			Promising(judged)
)

// sentenceEnd is where one sentence ends and the next begins.
var sentenceEnd = regexp.MustCompile("[.!?][\"')`]?\\s+[\"'(`]?\\p{Lu}")

// finds reports whether an answer says that something is wrong.
func finds(v upkeepv1.Answer_Verdict) bool {
	return v == upkeepv1.Answer_VERDICT_ONLY_MISSING || v == upkeepv1.Answer_VERDICT_BREAKS_THE_IDEA
}

func part(name, text string) error {
	if strings.TrimSpace(text) == "" || len(text) > maxPart {
		return fmt.Errorf("%s must have from 1 to %d bytes", name, maxPart)
	}
	return nil
}

// formed checks what can be checked of answers without what they are about.
func formed(out *upkeepv1.Alignment) error {
	found := 0
	for _, a := range out.Answers {
		switch {
		case finds(a.Verdict):
			found++
			if err := errors.Join(part("the evidence", a.Evidence), part("the smallest repair", a.Repair)); err != nil {
				return err
			}
			if len(sentenceEnd.FindAllString(a.Evidence, -1)) > 1 {
				return errors.New("the evidence has at most two sentences")
			}
		case a.Verdict != upkeepv1.Answer_VERDICT_HOLDS && a.Verdict != upkeepv1.Answer_VERDICT_CANNOT_TELL:
			return fmt.Errorf("%q has no verdict", a.Question)
		case a.Evidence != "" || a.File != "" || a.Repair != "":
			return fmt.Errorf("%q has nothing wrong, so it has no evidence, file or repair", a.Question)
		}
	}
	if found > maxFindings {
		return fmt.Errorf("at most %d answers may say that something is wrong, not %d", maxFindings, found)
	}
	return nil
}

// judged checks that every question is answered once, in order, from files that were shown.
func judged(in *upkeepv1.JudgeAlignmentRequest, out *upkeepv1.Alignment) error {
	questions := in.Landings.GetQuestions()
	if len(out.Answers) != len(questions) {
		return fmt.Errorf("there are %d questions and %d answers", len(questions), len(out.Answers))
	}
	for i, a := range out.Answers {
		if a.Question != questions[i].Holds {
			return fmt.Errorf("answer %d is to be about %q, not %q", i+1, questions[i].Holds, a.Question)
		}
		if finds(a.Verdict) && !slices.ContainsFunc(in.Landings.GetFiles(), func(f *upkeepv1.ShownFile) bool { return f.Path == a.File }) {
			return fmt.Errorf("the file %q was not shown", a.File)
		}
	}
	return formed(out)
}

// Review returns the program that composes a review out of the other two contracts.
func Review() work.Implementation { return work.Implement(ReviewAlignment, "plan", version, compose) }

func compose(ctx context.Context, t *work.Task, in *upkeepv1.ReviewAlignmentRequest) (work.Result[*upkeepv1.Alignment], error) {
	p := work.NewPlan(ctx, t)
	gathered := work.Step(p, "gather", GatherLandings, &upkeepv1.GatherLandingsRequest{Repository: in.Repository, Base: in.Base, Head: in.Head})
	answered := work.Step(p, "judge", JudgeAlignment, &upkeepv1.JudgeAlignmentRequest{}, work.Bind("landings", gathered))
	return work.HandOff(answered, p.Err)
}

// Judge returns how a model judges. Every provider can offer it, and the scheduler says
// which one does. The plan is the one that the model draws on.
func Judge(m model.Model, plan string) work.Implementation {
	return work.Implement(JudgeAlignment, m.Name(), judgeVersion, func(ctx context.Context, t *work.Task, in *upkeepv1.JudgeAlignmentRequest) (work.Result[*upkeepv1.Alignment], error) {
		a, err := model.Ask[reply](ctx, t, m, question(in.Landings), schema)
		if err != nil {
			return work.Result[*upkeepv1.Alignment]{}, err
		}
		out := a.alignment(in.Landings.GetQuestions())
		// Caught here, so that the failure says which model it was.
		if err := judged(in, out); err != nil {
			return work.Result[*upkeepv1.Alignment]{}, fmt.Errorf("%s: %w", m.Name(), err)
		}
		return work.Return(out)
	}).Costing(m.MaxMicrodollars()).OnQuota(plan).Registered()
}
