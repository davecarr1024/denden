package upkeep

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	upkeepv1 "github.com/davecarr1024/denden/gen/denden/upkeep/v1"
	"github.com/davecarr1024/denden/internal/project"
	"github.com/davecarr1024/denden/internal/work"
	"github.com/davecarr1024/denden/internal/workspace"
)

const (
	// roadmap is the document that has the pieces of the plan.
	roadmap = "docs/roadmap.md"
	// maxEvidence is the most bytes of the evidence of one piece, with the sources and with
	// what would show the piece.
	maxEvidence = 60 << 10

	kindLine  = "Kind: "
	doneLine  = "Done when: "
	holdsLine = "Holds while: "
	seenLine  = "Seen: "
)

// markers begin the lines of a piece that say something of their own.
var markers = []string{kindLine, doneLine, holdsLine, seenLine, "Serves: "}

var pieceKinds = map[string]upkeepv1.Piece_Kind{
	"development goal": upkeepv1.Piece_KIND_DEVELOPMENT_GOAL,
	"operational goal": upkeepv1.Piece_KIND_OPERATIONAL_GOAL,
}

// Cut returns the program that reads the pieces of the plan and what shows each.
func Cut(r Repositories) work.Implementation {
	return work.Implement(GatherPieces, "git", version, r.gatherPieces)
}

func (r Repositories) gatherPieces(ctx context.Context, _ *work.Task, in *upkeepv1.GatherPiecesRequest) (work.Result[*upkeepv1.Pieces], error) {
	pieces, err := r.readPlan(ctx, in)
	var refusal *workspace.Refusal
	switch {
	case errors.As(err, &refusal):
		return work.Result[*upkeepv1.Pieces]{}, &work.Failure{
			Reason: taskv1.Reason_REASON_NOT_POSSIBLE, Explanation: "the pieces of the plan cannot be read: " + refusal.Error(),
		}
	case err != nil:
		return work.Result[*upkeepv1.Pieces]{}, err
	}
	return work.Return(pieces)
}

func (r Repositories) readPlan(ctx context.Context, in *upkeepv1.GatherPiecesRequest) (pieces *upkeepv1.Pieces, err error) {
	w, err := workspace.Open(ctx, workspace.Source{Repository: in.Repository, Base: in.Commit, Head: in.Commit, LocalRepositories: r.Local})
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, w.Close()) }()
	// A document that is not there reads as empty, so it has no section.
	return cutPieces(func(file string) (string, error) {
		text, _, err := w.File(ctx, in.Commit, file, maxDocument)
		return text, err
	})
}

// cutPieces returns the sections of the roadmap that say their kind.
func cutPieces(read func(file string) (string, error)) (*upkeepv1.Pieces, error) {
	text, err := read(roadmap)
	if err != nil {
		return nil, err
	}
	sections := slices.DeleteFunc(project.Pieces(roadmap, text), func(s project.Piece) bool {
		return len(after(s.Text, kindLine)) == 0
	})
	// Counted before any link is followed, so that a plan that is refused costs no more.
	if n := len(sections); n == 0 || n > maxPieces {
		return nil, &workspace.Refusal{Path: roadmap, Reason: fmt.Sprintf("has %d pieces of the plan, and from 1 to %d are judged", n, maxPieces)}
	}
	out := &upkeepv1.Pieces{}
	for _, section := range sections {
		piece, err := gathered(read, section)
		if err != nil {
			return nil, err
		}
		out.Pieces = append(out.Pieces, piece)
	}
	return out, nil
}

// after returns what follows the marker on each line that begins with it, with the lines
// that go on from there.
func after(text, marker string) (all []string) {
	on := false
	for line := range strings.Lines(text) {
		line = strings.TrimRight(line, " \t\r\n")
		switch {
		case strings.HasPrefix(line, marker):
			all, on = append(all, strings.TrimPrefix(line, marker)), true
		case line == "" || slices.ContainsFunc(markers, func(m string) bool { return strings.HasPrefix(line, m) }):
			on = false
		case on:
			all[len(all)-1] += "\n" + line
		}
	}
	return all
}

// Written is a piece of the plan as a text of the roadmap has it now.
type Written struct {
	// Piece has its name, heading, kind and what would show it, as a check reads them.
	Piece *upkeepv1.Piece
	// Seen are its dated observations.
	Seen []string
	// Unfit says that a check would refuse it: it has no name or no known kind,
	// or not the one line that fits its kind.
	Unfit bool
}

// oneFittingLine says whether a piece has the one line that fits its kind. What
// is done one day does not say while what it holds, and the other way around.
func oneFittingLine(kind upkeepv1.Piece_Kind, done, holds []string) bool {
	right, wrong := done, holds
	if kind == upkeepv1.Piece_KIND_OPERATIONAL_GOAL {
		right, wrong = holds, done
	}
	return len(right) == 1 && len(wrong) == 0
}

// WrittenPieces returns the sections of a text that say their kind.
func WrittenPieces(text string) []Written {
	var all []Written
	for _, section := range project.Pieces(roadmap, text) {
		if len(after(section.Text, kindLine)) > 0 {
			piece, done, holds := worded(section)
			unfit := piece.Name == "" || piece.Kind == upkeepv1.Piece_KIND_UNSPECIFIED || !oneFittingLine(piece.Kind, done, holds)
			all = append(all, Written{Piece: piece, Seen: after(section.Text, seenLine), Unfit: unfit})
		}
	}
	return all
}

// worded returns what the own words of a piece say of it.
func worded(section project.Piece) (piece *upkeepv1.Piece, done, holds []string) {
	kind, _, _ := strings.Cut(after(section.Text, kindLine)[0], "\n")
	done, holds = after(section.Text, doneLine), after(section.Text, holdsLine)
	return &upkeepv1.Piece{Name: section.Name, Heading: section.Heading, Kind: pieceKinds[strings.TrimSuffix(kind, ".")],
		ShownBy: strings.Join(slices.Concat(done, holds), "\n")}, done, holds
}

// gathered returns the piece that a section of the roadmap is, with its evidence.
func gathered(read func(file string) (string, error), section project.Piece) (*upkeepv1.Piece, error) {
	piece, done, holds := worded(section)
	shownBy := piece.ShownBy
	if piece.Name == "" || piece.Kind == upkeepv1.Piece_KIND_UNSPECIFIED {
		return nil, &workspace.Refusal{Path: roadmap, Reason: fmt.Sprintf(
			"has a piece %q without a name, or of a kind that is neither a development goal nor an operational goal", section.Heading)}
	}
	if !oneFittingLine(piece.Kind, done, holds) {
		return nil, &workspace.Refusal{Path: roadmap, Reason: fmt.Sprintf(
			"has a piece %q without the one line that fits its kind: %q of a development goal, %q of an operational goal",
			piece.Name, strings.TrimSpace(doneLine), strings.TrimSpace(holdsLine))}
	}
	left := maxEvidence - len(shownBy)
	if left < 0 {
		return nil, &workspace.Refusal{Path: roadmap, Reason: fmt.Sprintf("has a piece %q whose own words take more than %d bytes", piece.Name, maxEvidence)}
	}
	add := func(source, text string) {
		switch size := len(source) + len(text); {
		case size <= left:
			left -= size
			piece.Evidence = append(piece.Evidence, &upkeepv1.Evidence{Source: source, Text: text})
		case !slices.Contains(piece.LeftOut, source):
			piece.LeftOut = append(piece.LeftOut, source)
		}
	}
	for _, seen := range after(section.Text, seenLine) {
		add(roadmap+"#"+piece.Name, seenLine+seen)
	}
	var links []project.Link
	for _, s := range project.Pieces(roadmap, shownBy) {
		for _, l := range s.Links {
			if !slices.Contains(links, l) {
				links = append(links, l)
			}
		}
	}
	for _, l := range links {
		// Only a document of the repository has sections.
		if !strings.HasSuffix(l.Path, ".md") || strings.HasPrefix(l.Path, "../") {
			continue
		}
		text, err := read(l.Path)
		if err != nil {
			return nil, err
		}
		for _, s := range project.Pieces(l.Path, text) {
			if s.Name == l.Name {
				add(l.Path+"#"+l.Name, s.Text)
			}
		}
	}
	return piece, nil
}
