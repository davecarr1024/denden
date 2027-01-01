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
	"github.com/davecarr1024/denden/internal/work"
)

const (
	// maxPieces is the most pieces of the plan that are judged at once.
	maxPieces = 12
	// maxQuote is the most bytes of the quote in a verdict.
	maxQuote = 300
)

// The contracts of asking whether the pieces of the plan are there.
var (
	CheckPieces = contract.Must[*upkeepv1.CheckPiecesRequest, *upkeepv1.PieceVerdicts]("denden.upkeep.v1.UpkeepService.CheckPieces").
			Promising(func(_ *upkeepv1.CheckPiecesRequest, out *upkeepv1.PieceVerdicts) error { return allSaid(out) })
	GatherPieces = contract.Must[*upkeepv1.GatherPiecesRequest, *upkeepv1.Pieces]("denden.upkeep.v1.UpkeepService.GatherPieces").
			Promising(func(_ *upkeepv1.GatherPiecesRequest, out *upkeepv1.Pieces) error { return bounded(out) })
	JudgePiece = contract.Must[*upkeepv1.JudgePieceRequest, *upkeepv1.PieceVerdict]("denden.upkeep.v1.UpkeepService.JudgePiece").
			Promising(weighed)
)

// statesOf are the states that fit each kind of piece.
var statesOf = map[upkeepv1.Piece_Kind][]upkeepv1.PieceVerdict_State{
	upkeepv1.Piece_KIND_DEVELOPMENT_GOAL: {
		upkeepv1.PieceVerdict_STATE_NOT_STARTED, upkeepv1.PieceVerdict_STATE_PARTLY,
		upkeepv1.PieceVerdict_STATE_DONE, upkeepv1.PieceVerdict_STATE_UNKNOWN,
	},
	upkeepv1.Piece_KIND_OPERATIONAL_GOAL: {
		upkeepv1.PieceVerdict_STATE_HOLDS, upkeepv1.PieceVerdict_STATE_DOES_NOT_HOLD,
		upkeepv1.PieceVerdict_STATE_UNKNOWN,
	},
}

// bounded checks gathered pieces, before a model is paid to judge each.
func bounded(out *upkeepv1.Pieces) error {
	if n := len(out.Pieces); n == 0 || n > maxPieces {
		return fmt.Errorf("there are from 1 to %d pieces, not %d", maxPieces, n)
	}
	for _, p := range out.Pieces {
		if p.Name == "" || statesOf[p.Kind] == nil {
			return fmt.Errorf("the piece %q has no name or no known kind", p.Heading)
		}
		size := len(p.ShownBy)
		for _, e := range p.Evidence {
			size += len(e.Source) + len(e.Text)
		}
		if size > maxEvidence {
			return fmt.Errorf("the words and the evidence of %q have more than %d bytes", p.Name, maxEvidence)
		}
	}
	return nil
}

// needsNoSource reports whether a state can be said without anything that shows it.
func needsNoSource(s upkeepv1.PieceVerdict_State) bool {
	return s == upkeepv1.PieceVerdict_STATE_NOT_STARTED || s == upkeepv1.PieceVerdict_STATE_UNKNOWN
}

// fulfilled reports whether a state leaves nothing missing.
func fulfilled(s upkeepv1.PieceVerdict_State) bool {
	return s == upkeepv1.PieceVerdict_STATE_DONE || s == upkeepv1.PieceVerdict_STATE_HOLDS
}

// brief checks a part of a verdict that has at most two sentences.
func brief(name, text string) error {
	if err := part(name, text); err != nil {
		return err
	}
	if len(sentenceEnd.FindAllString(text, -1)) > 1 {
		return fmt.Errorf("%s has at most two sentences", name)
	}
	return nil
}

// said checks what can be checked of a verdict without the piece that it is about.
func said(v *upkeepv1.PieceVerdict) error {
	if v.State == upkeepv1.PieceVerdict_STATE_UNSPECIFIED || upkeepv1.PieceVerdict_State_name[int32(v.State)] == "" {
		return fmt.Errorf("%q has no state", v.Name)
	}
	if err := brief("why", v.Why); err != nil {
		return err
	}
	switch {
	case len(v.Quote) > maxQuote:
		return fmt.Errorf("a quote has at most %d bytes", maxQuote)
	case !needsNoSource(v.State) && (v.Source == "" || strings.TrimSpace(v.Quote) == ""):
		return fmt.Errorf("%q needs a source and a quote from it", v.Name)
	case !fulfilled(v.State):
		return brief("what is missing", v.Missing)
	case v.Missing != "":
		return fmt.Errorf("%q is fulfilled, so nothing is missing", v.Name)
	}
	return nil
}

func allSaid(out *upkeepv1.PieceVerdicts) error {
	if n := len(out.Verdicts); n == 0 || n > maxPieces {
		return fmt.Errorf("there are from 1 to %d verdicts, not %d", maxPieces, n)
	}
	var errs []error
	for _, v := range out.Verdicts {
		if v.Name == "" {
			errs = append(errs, errors.New("a verdict names no piece"))
		}
		errs = append(errs, said(v))
	}
	return errors.Join(errs...)
}

// words returns a text with every stretch of white space as one space.
func words(text string) string { return strings.Join(strings.Fields(text), " ") }

// These are where a quote begins or ends with a part of a word.
var (
	beginsInWord = regexp.MustCompile(`^[\pL\pN]`)
	endsInWord   = regexp.MustCompile(`[\pL\pN]$`)
)

// stands reports whether a quote stands in a text and neither begins nor ends within a word.
func stands(quote, text string) bool {
	pattern := regexp.QuoteMeta(quote)
	if beginsInWord.MatchString(quote) {
		pattern = `(?:^|[^\pL\pN])` + pattern
	}
	if endsInWord.MatchString(quote) {
		pattern += `(?:[^\pL\pN]|$)`
	}
	return regexp.MustCompile(pattern).MatchString(text)
}

// weighed checks a verdict against the piece and the evidence that were shown.
func weighed(in *upkeepv1.JudgePieceRequest, out *upkeepv1.PieceVerdict) error {
	piece := in.Piece
	if out.Name != piece.GetName() {
		return fmt.Errorf("the verdict is to be about %q, not %q", piece.GetName(), out.Name)
	}
	if !slices.Contains(statesOf[piece.GetKind()], out.State) {
		return fmt.Errorf("the state %s does not fit the kind of %q", out.State, out.Name)
	}
	if out.Source != "" || out.Quote != "" {
		shown, quoted := false, false
		for _, e := range piece.GetEvidence() {
			if e.Source == out.Source {
				shown = true
				quoted = quoted || stands(words(out.Quote), words(e.Text))
			}
		}
		switch {
		case !shown:
			return fmt.Errorf("the source %q was not shown", out.Source)
		case !quoted:
			return fmt.Errorf("the quote does not stand in %q", out.Source)
		}
	}
	return said(out)
}

// Check returns the program that composes a check of the pieces out of the other two
// contracts.
func Check() work.Implementation {
	return work.Implement(CheckPieces, "plan", version, checkPieces)
}

func checkPieces(ctx context.Context, t *work.Task, in *upkeepv1.CheckPiecesRequest) (work.Result[*upkeepv1.PieceVerdicts], error) {
	var none work.Result[*upkeepv1.PieceVerdicts]
	p := work.NewPlan(ctx, t)
	gathered := work.Step(p, "gather", GatherPieces, &upkeepv1.GatherPiecesRequest{Repository: in.Repository, Commit: in.Commit})
	found, err := work.Outcome(p, gathered)
	if err != nil {
		return none, err
	}
	asked := make([]work.Handle[*upkeepv1.PieceVerdict], 0, len(found.Pieces))
	for i, piece := range found.Pieces {
		asked = append(asked, work.Step(p, fmt.Sprintf("judge-%d", i+1), JudgePiece, &upkeepv1.JudgePieceRequest{Piece: piece}))
	}
	out := &upkeepv1.PieceVerdicts{}
	for _, one := range asked {
		verdict, err := work.Outcome(p, one)
		if err != nil {
			return none, err
		}
		out.Verdicts = append(out.Verdicts, verdict)
	}
	return work.Return(out)
}
