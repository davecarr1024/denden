// Package planning has Denden choose its next piece of work from the plan of a
// project. It starts nothing.
package planning

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"google.golang.org/protobuf/proto"

	planningv1 "github.com/davecarr1024/denden/gen/denden/planning/v1"
	proposalv1 "github.com/davecarr1024/denden/gen/denden/proposal/v1"
	"github.com/davecarr1024/denden/internal/contract"
	"github.com/davecarr1024/denden/internal/model"
	"github.com/davecarr1024/denden/internal/propose"
	"github.com/davecarr1024/denden/internal/work"
)

const (
	version = "v1"
	// maxPart is the most bytes of every part but the text of a change.
	maxPart = 1000
	// minWords is the fewest bytes that can say what is decided.
	minWords = 20
	// maxFailures is how often in a row work may fail before nothing but a wish to the
	// owner may follow. As often may work fail that the same words decide on.
	maxFailures = 3
	// maxOpen is how many of its changes may wait to be landed before Denden starts
	// nothing more.
	maxOpen = 3
	// wishPause is the least time between two proposals, so that the owner is not
	// asked all day.
	wishPause = 24 * time.Hour
	// shown is how much earlier work a choice looks at.
	shown = 25
)

// The documents that decide what is built, and those that say how.
var (
	plans     = []string{"docs/roadmap.md", "docs/v2.md"}
	pickFrom  = append([]string{"README.md", "docs/philosophy.md", ".denden/project.json"}, plans...)
	wordAfter = []string{"AGENTS.md", ".denden/project.json", "docs/design.md", "docs/developing.md", "docs/watching.md"}
)

// The contracts of choosing what comes next.
var (
	ChooseNext = contract.Must[*planningv1.ChooseNextRequest, *planningv1.Choice]("denden.planning.v1.PlanningService.ChooseNext").
			Promising(func(_ *planningv1.ChooseNextRequest, out *planningv1.Choice) error {
			if (out.Pick.GetPiece() != nil) != (out.Change != nil) {
				return errors.New("a piece of work, and nothing else, has a request")
			}
			return whole(out.Pick)
		})
	GatherRecord = contract.Must[*planningv1.GatherRecordRequest, *planningv1.Record]("denden.planning.v1.PlanningService.GatherRecord")
	PickNext     = contract.Must[*planningv1.PickNextRequest, *planningv1.Pick]("denden.planning.v1.PlanningService.PickNext").
			Promising(allowed)
	WordChange = contract.Must[*planningv1.WordChangeRequest, *proposalv1.Step]("denden.planning.v1.PlanningService.WordChange").
			Promising(worded)
)

// whole checks that a pick has all its parts.
func whole(out *planningv1.Pick) error {
	if err := part("the reason", out.GetReason()); err != nil {
		return err
	}
	switch next := out.Next.(type) {
	case *planningv1.Pick_Piece:
		return errors.Join(part("the aim", next.Piece.GetAim()), part("the quote", next.Piece.GetDecidedBy().GetWords()))
	case *planningv1.Pick_Wish:
		return part("the wish", next.Wish)
	case *planningv1.Pick_Nothing:
		return part("why there is nothing to do", next.Nothing)
	}
	return errors.New("a pick is a piece of work, a wish, or nothing")
}

func part(name, text string) error {
	if strings.TrimSpace(text) == "" || len(text) > maxPart {
		return fmt.Errorf("%s must have from 1 to %d bytes", name, maxPart)
	}
	return nil
}

// allowed checks that the plan decides on what was picked, and that it may follow
// what happened before.
func allowed(in *planningv1.PickNextRequest, out *planningv1.Pick) error {
	if err := whole(out); err != nil {
		return err
	}
	for _, up := range out.GivenUp {
		if !slices.ContainsFunc(in.Record.GetRecent(), func(w *planningv1.Work) bool {
			return w.Id == up.Id && w.State == planningv1.Work_STATE_FAILED
		}) {
			return fmt.Errorf("%q did not fail, so it cannot be given up", up.Id)
		}
		if err := part("the reason to give up "+up.Id, up.Reason); err != nil {
			return err
		}
	}
	if out.GetWish() != "" && !mayWish(in.Record) {
		return errors.New("the owner is not to be asked now")
	}
	if out.GetPiece() == nil {
		return nil
	}
	basis := out.GetPiece().DecidedBy
	words := line(basis.Words)
	switch {
	case len(words) < minWords:
		return fmt.Errorf("the words that decide on the work need at least %d bytes", minWords)
	case basis.Commit != in.Project.GetRepository().GetCommit() || !slices.Contains(plans, basis.Path) ||
		!slices.ContainsFunc(in.Project.GetDocuments(), func(d *proposalv1.Document) bool {
			return d.Path == basis.Path && strings.Contains(line(d.Text), words)
		}):
		return fmt.Errorf("the plan does not have the words that are to decide on the work in %q", basis.Path)
	}
	return stuck(in.Record.GetRecent(), words)
}

// line makes one line of a text, so that a quote may be wrapped elsewhere.
func line(text string) string { return strings.Join(strings.Fields(text), " ") }

// mayWish reports whether the owner may be asked about a new feature now.
func mayWish(record *planningv1.Record) bool {
	return !slices.ContainsFunc(record.GetRecent(), func(w *planningv1.Work) bool {
		switch w.State {
		case planningv1.Work_STATE_UNDECIDED:
			return true
		case planningv1.Work_STATE_APPROVED, planningv1.Work_STATE_DECLINED:
			return w.SubmittedAt.AsTime().After(record.ReadAt.AsTime().Add(-wishPause))
		}
		return false
	})
}

// stuck says why no more work is to be tried like this. Only a success ends a row of
// failures, so what nobody can do does not use up the plans.
func stuck(recent []*planningv1.Work, words string) error {
	all, same := 0, 0
	allEnded, sameEnded := false, false
	for _, w := range recent {
		alike := line(w.DecidedBy.GetWords()) == words
		switch w.State {
		case planningv1.Work_STATE_LANDED, planningv1.Work_STATE_OPEN:
			allEnded, sameEnded = true, sameEnded || alike
		case planningv1.Work_STATE_FAILED, planningv1.Work_STATE_GIVEN_UP:
			if !allEnded {
				all++
			}
			if alike && !sameEnded {
				same++
			}
		}
	}
	switch {
	case all >= maxFailures:
		return fmt.Errorf("the last %d requests failed, so the owner has to be asked", all)
	case same >= maxFailures:
		return fmt.Errorf("work on these words of the plan failed %d times, so the owner has to be asked", same)
	}
	return nil
}

// worded checks that a request can be started, and does not repeat or cross what was
// asked for already.
func worded(in *planningv1.WordChangeRequest, out *proposalv1.Step) error {
	switch {
	case part("the title", out.Title) != nil || strings.ContainsAny(out.Title, "\r\n"):
		return errors.New("the change needs a title of one line")
	case strings.TrimSpace(out.Text) == "" || len(out.Text) > propose.MaxText:
		return fmt.Errorf("the text of the change must have from 1 to %d bytes", propose.MaxText)
	}
	for _, w := range in.Record.GetRecent() {
		if title, _, _ := strings.Cut(w.Text, "\n"); line(title) == line(out.Title) {
			return fmt.Errorf("%s asked for this under the same title", w.Id)
		}
	}
	for _, pull := range in.Record.GetOpen() {
		for _, path := range out.MayChange {
			if slices.Contains(pull.Files, path) {
				return fmt.Errorf("the open pull request %d changes %q already", pull.Number, path)
			}
		}
	}
	return nil
}

// Choose returns the program that composes a choice out of the other contracts.
func Choose() work.Implementation { return work.Implement(ChooseNext, "plan", version, choose) }

func choose(ctx context.Context, t *work.Task, in *planningv1.ChooseNextRequest) (work.Result[*planningv1.Choice], error) {
	none := work.Result[*planningv1.Choice]{}
	p := work.NewPlan(ctx, t)
	gather := func(key string, documents []string) work.Handle[*proposalv1.Project] {
		return work.Step(p, key, propose.GatherProject, &proposalv1.GatherProjectRequest{Repository: in.Repository, Documents: documents})
	}
	recorded := work.Step(p, "record", GatherRecord, &planningv1.GatherRecordRequest{Repository: in.Repository, Most: shown})
	record, err := work.Outcome(p, recorded)
	if err != nil {
		return none, err
	}
	if n := waiting(record); n >= maxOpen {
		why := fmt.Sprintf("%d changes wait to be landed.", n)
		return work.Return(&planningv1.Choice{Pick: &planningv1.Pick{Reason: why, Next: &planningv1.Pick_Nothing{Nothing: why}}})
	}
	picked := work.Step(p, "pick", PickNext, &planningv1.PickNextRequest{},
		work.Bind("project", gather("plan", pickFrom)), work.Bind("record", recorded))
	pick, err := work.Outcome(p, picked)
	if err != nil {
		return none, err
	}
	if pick.GetPiece() == nil {
		return work.Return(&planningv1.Choice{Pick: pick})
	}
	step, err := work.Outcome(p, work.Step(p, "word", WordChange, &planningv1.WordChangeRequest{Piece: pick.GetPiece()},
		work.Bind("project", gather("rules", wordAfter)), work.Bind("record", recorded)))
	if err != nil {
		return none, err
	}
	return work.Return(&planningv1.Choice{Pick: pick, Change: step})
}

// waiting counts the changes that wait to be landed.
func waiting(record *planningv1.Record) (n int) {
	for _, w := range record.Recent {
		if w.State == planningv1.Work_STATE_OPEN {
			n++
		}
	}
	return n
}

// Thinking returns how a model picks, and words a request. Every provider can offer
// both, and the scheduler says which one does. The plan is the one that the model draws
// on, or "" if it bills money.
func Thinking(m model.Model, plan string) []work.Implementation {
	offers := []work.Implementation{
		work.Implement(PickNext, m.Name(), version,
			func(ctx context.Context, t *work.Task, in *planningv1.PickNextRequest) (work.Result[*planningv1.Pick], error) {
				return ask(ctx, t, m, pickQuestion(in), pickSchema, in, allowed,
					func(a pickAnswer) *planningv1.Pick { return a.pick(in.Project.GetRepository().GetCommit()) })
			}),
		work.Implement(WordChange, m.Name(), version,
			func(ctx context.Context, t *work.Task, in *planningv1.WordChangeRequest) (work.Result[*proposalv1.Step], error) {
				return ask(ctx, t, m, wordQuestion(in), wordSchema, in, worded, wordAnswer.step)
			}),
	}
	for i := range offers {
		offers[i] = offers[i].Costing(m.MaxMicrodollars()).OnQuota(plan)
		if plan != "" {
			offers[i] = offers[i].Registered()
		}
	}
	return offers
}

// ask asks a model, and checks the answer here too, so that a failure says which model
// it was.
func ask[A any, In, Out proto.Message](ctx context.Context, t *work.Task, m model.Model, question, schema string,
	in In, check func(In, Out) error, read func(A) Out,
) (work.Result[Out], error) {
	a, err := model.Ask[A](ctx, t, m, question, schema)
	if err != nil {
		return work.Result[Out]{}, err
	}
	out := read(a)
	if err := check(in, out); err != nil {
		return work.Result[Out]{}, fmt.Errorf("%s: %w", m.Name(), err)
	}
	return work.Return(out)
}
