// Package planning has Denden choose its next piece of work from the plan of a
// project. It starts nothing.
package planning

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"google.golang.org/protobuf/proto"

	planningv1 "github.com/davecarr1024/denden/gen/denden/planning/v1"
	proposalv1 "github.com/davecarr1024/denden/gen/denden/proposal/v1"
	"github.com/davecarr1024/denden/internal/contract"
	"github.com/davecarr1024/denden/internal/develop"
	"github.com/davecarr1024/denden/internal/model"
	"github.com/davecarr1024/denden/internal/propose"
	"github.com/davecarr1024/denden/internal/work"
	"github.com/davecarr1024/denden/internal/workspace"
)

const (
	version = "v1"
	// maxPart is the most bytes of every part but the text of a change.
	maxPart = 1000
	// minWords is the fewest bytes that can say what is decided.
	minWords = 20
	// maxFailures is how often work may fail that the same words decide on.
	maxFailures = 2
	// MaxRepairs is how many repairs of one finding may not help.
	MaxRepairs = 2
)

// The documents that decide what is built, and those that say how.
var (
	plans    = []string{"docs/standing.md", "docs/roadmap.md"}
	pickFrom = append([]string{"docs/decisions.md", ".denden/project.json"}, plans...)
	// rulesHeld are the tests that hold a patch to the files that its request names. They
	// stand in no guarded folder.
	rulesHeld = []string{"internal/develop/develop_test.go", "internal/develop/answer_test.go", "internal/develop/permitted_test.go"}
	wordAfter = []string{"AGENTS.md", ".denden/project.json", "docs/standing.md", "docs/design.md", "docs/developing.md", "docs/watching.md"}
)

// The contracts of choosing what comes next.
var (
	ChooseNext = contract.Must[*planningv1.ChooseNextRequest, *planningv1.Choice]("denden.planning.v1.PlanningService.ChooseNext").
			Promising(func(in *planningv1.ChooseNextRequest, out *planningv1.Choice) error {
			if (out.Pick.GetPiece() != nil) != (out.Change != nil) {
				return errors.New("a piece of work, and nothing else, has a request")
			}
			if err := decided(in.Record, out.Pick); err != nil || out.Change == nil {
				return err
			}
			return startable(in.Record, out.Change)
		})
	PickNext = contract.Must[*planningv1.PickNextRequest, *planningv1.Pick]("denden.planning.v1.PlanningService.PickNext").
			Promising(allowed)
	WordChange = contract.Must[*planningv1.WordChangeRequest, *proposalv1.Step]("denden.planning.v1.PlanningService.WordChange").
			Promising(worded)
)

func part(name, text string) error {
	if strings.TrimSpace(text) == "" || len(text) > maxPart {
		return fmt.Errorf("%s must have from 1 to %d bytes", name, maxPart)
	}
	return nil
}

// allowed checks that the plan decides on what was picked, and what decided checks.
func allowed(in *planningv1.PickNextRequest, out *planningv1.Pick) error {
	if err := decided(in.Record, out); err != nil || out.Piece == nil || out.Piece.Finding != "" {
		return err
	}
	if !slices.ContainsFunc(in.Project.GetDocuments(), func(d *proposalv1.Document) bool {
		return d.Path == out.Piece.Path && Quoted(out.Piece, d.Text)
	}) {
		return fmt.Errorf("%q does not have the words that are to decide on the work", out.Piece.Path)
	}
	return nil
}

// Quoted reports whether a document has the words that decide on a piece of work. A choice
// does not have the document, so whoever acts on one asks this again.
func Quoted(piece *planningv1.Piece, document string) bool {
	return strings.Contains(line(document), line(piece.GetWords()))
}

// decided checks that a pick names a part of the plan or a finding, on which work did not
// fail too often already.
func decided(record *planningv1.Record, out *planningv1.Pick) error {
	piece := out.GetPiece()
	if err := part("the reason", out.GetReason()); err != nil || piece == nil {
		return err
	}
	if err := part("the aim", piece.Aim); err != nil {
		return err
	}
	if piece.Finding != "" {
		return repairable(record, piece)
	}
	if err := part("the quote", piece.Words); err != nil {
		return err
	}
	words := line(piece.Words)
	if len(words) < minWords {
		return fmt.Errorf("the words that decide on the work need at least %d bytes", minWords)
	}
	if !slices.Contains(plans, piece.Path) {
		return fmt.Errorf("%q is no part of the plan", piece.Path)
	}
	failed := 0
	for _, w := range record.GetRecent() {
		before := line(w.DecidedBy)
		// A longer or shorter quote from the same place is the same.
		if w.State == planningv1.Work_STATE_FAILED && before != "" && (strings.Contains(before, words) || strings.Contains(words, before)) {
			failed++
		}
	}
	if failed >= maxFailures {
		return fmt.Errorf("work on these words of the plan failed %d times", failed)
	}
	return nil
}

// repairable checks that a piece repairs a finding, and that not too many repairs of it did
// not help. One on main did not either, if the finding is still there.
func repairable(record *planningv1.Record, piece *planningv1.Piece) error {
	if piece.Path != "" || piece.Words != "" {
		return errors.New("a piece of work that repairs a finding quotes no document")
	}
	if !slices.ContainsFunc(record.GetFindings(), func(f *planningv1.Finding) bool { return f.Id == piece.Finding }) {
		return fmt.Errorf("there is no finding %q", piece.Finding)
	}
	if tried := len(Repairs(record, piece.Finding)); tried >= MaxRepairs {
		return fmt.Errorf("%d repairs of this finding did not help", tried)
	}
	return nil
}

// Repairs returns the changes that were to repair a finding.
func Repairs(record *planningv1.Record, finding string) (all []*planningv1.Work) {
	for _, w := range record.GetRecent() {
		if w.Finding == finding {
			all = append(all, w)
		}
	}
	return all
}

// line makes one line of a text, so that a quote may be wrapped elsewhere.
func line(text string) string { return strings.Join(strings.Fields(text), " ") }

func worded(in *planningv1.WordChangeRequest, out *proposalv1.Step) error {
	return startable(in.Record, out)
}

// startable checks that a request can be started, and does not repeat an earlier one.
func startable(record *planningv1.Record, out *proposalv1.Step) error {
	if err := part("the title", out.Title); err != nil || strings.ContainsAny(out.Title, "\r\n") {
		return errors.Join(errors.New("the change needs a title of one line"), err)
	}
	if strings.TrimSpace(out.Text) == "" || len(out.Text) > propose.MaxText {
		return fmt.Errorf("the text of the change must have from 1 to %d bytes", propose.MaxText)
	}
	if err := develop.Permitted(out.MayChange); err != nil {
		return err
	}
	for _, path := range out.MayChange {
		if slices.Contains(rulesHeld, path) || slices.ContainsFunc(workspace.Guarded(), func(folder string) bool { return strings.HasPrefix(path, folder) }) {
			return fmt.Errorf("%q is guarded, so Denden does not ask by itself to change it", path)
		}
	}
	for _, w := range record.GetRecent() {
		if title, _, _ := strings.Cut(w.Text, "\n"); line(title) == line(out.Title) {
			return fmt.Errorf("%s asked for this under the same title", w.Id)
		}
	}
	return nil
}

// Choose returns the program that composes a choice out of the other contracts.
func Choose() work.Implementation { return work.Implement(ChooseNext, "plan", version, choose) }

func choose(ctx context.Context, t *work.Task, in *planningv1.ChooseNextRequest) (work.Result[*planningv1.Choice], error) {
	none := work.Result[*planningv1.Choice]{}
	p := work.NewPlan(ctx, t)
	gather := func(key string, documents []string) work.Binding {
		return work.Bind("project", work.Step(p, key, propose.GatherProject, &proposalv1.GatherProjectRequest{Repository: in.Repository, Documents: documents}))
	}
	pick, err := work.Outcome(p, work.Step(p, "pick", PickNext, &planningv1.PickNextRequest{Record: in.Record}, gather("plan", pickFrom)))
	if err != nil {
		return none, err
	}
	if pick.Piece == nil {
		return work.Return(&planningv1.Choice{Pick: pick})
	}
	change, err := work.Outcome(p, work.Step(p, "word", WordChange,
		&planningv1.WordChangeRequest{Record: in.Record, Piece: pick.Piece}, gather("rules", wordAfter)))
	if err != nil {
		return none, err
	}
	return work.Return(&planningv1.Choice{Pick: pick, Change: change})
}

// Pick returns how a model picks. Every provider can offer it, and the scheduler says
// which one does. The plan is the one that the model draws on.
func Pick(m model.Model, plan string) work.Implementation {
	return thinking(PickNext, m, plan, pickQuestion, pickSchema, allowed, pickAnswer.pick)
}

// Word returns how a model words a request, and is otherwise like Pick.
func Word(m model.Model, plan string) work.Implementation {
	return thinking(WordChange, m, plan, wordQuestion, wordSchema, worded, wordAnswer.step)
}

func thinking[A any, In, Out proto.Message](c contract.Contract[In, Out], m model.Model, plan string,
	question func(In) string, schema string, check func(In, Out) error, read func(A) Out,
) work.Implementation {
	return work.Implement(c, m.Name(), version, func(ctx context.Context, t *work.Task, in In) (work.Result[Out], error) {
		a, err := model.Ask[A](ctx, t, m, question(in), schema)
		if err != nil {
			return work.Result[Out]{}, err
		}
		out := read(a)
		// Caught here, so that the failure says which model it was.
		if err := check(in, out); err != nil {
			return work.Result[Out]{}, fmt.Errorf("%s: %w", m.Name(), err)
		}
		return work.Return(out)
	}).Costing(m.MaxMicrodollars()).OnQuota(plan).Registered()
}
