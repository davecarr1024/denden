package upkeep

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"connectrpc.com/connect"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	upkeepv1 "github.com/davecarr1024/denden/gen/denden/upkeep/v1"
	"github.com/davecarr1024/denden/internal/project"
	"github.com/davecarr1024/denden/internal/work"
	"github.com/davecarr1024/denden/internal/workspace"
)

const (
	// roadmap is the document that has the pieces of the plan.
	roadmap = "docs/roadmap.md"
	// maxEvidence is the most bytes of the evidence of one piece, with the sources.
	maxEvidence = 60 << 10

	kindLine  = "Kind: "
	doneLine  = "Done when: "
	holdsLine = "Holds while: "
	seenLine  = "Seen: "

	// answering is what GatherPieces waits for while its repository cannot be reached.
	// The record of its attempts keeps it, so that how long that has lasted is read there.
	answering = "the project's repository to answer"
	// pause is how long one such wait lasts.
	pause = 5 * time.Minute
	// longestOutage is how long such waits go on before the error counts.
	longestOutage = 24 * time.Hour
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

func (r Repositories) gatherPieces(ctx context.Context, t *work.Task, in *upkeepv1.GatherPiecesRequest) (work.Result[*upkeepv1.Pieces], error) {
	pieces, err := r.readPlan(ctx, in)
	var refusal *workspace.Refusal
	switch {
	case errors.As(err, &refusal):
		return work.Result[*upkeepv1.Pieces]{}, &work.Failure{
			Reason: taskv1.Reason_REASON_NOT_POSSIBLE, Explanation: "the pieces of the plan cannot be read: " + refusal.Error(),
		}
	case errors.Is(err, workspace.ErrUnreachable):
		return work.Result[*upkeepv1.Pieces]{}, r.outlast(ctx, t.ID, err)
	case err != nil:
		return work.Result[*upkeepv1.Pieces]{}, err
	}
	return work.Return(pieces)
}

// outlast returns a postponement in the place of the error of a repository that could not
// be reached. After a day of them, or if the task cannot be read, it returns the error,
// which breaks the attempt, so that a lasting fault still ends the work.
func (r Repositories) outlast(ctx context.Context, id string, failed error) error {
	got, err := r.Tasks.Get(ctx, connect.NewRequest(&taskv1.GetRequest{Id: id}))
	if err != nil {
		return failed
	}
	since := time.Now()
	for _, attempt := range slices.Backward(got.Msg.Task.GetAttempts()) {
		// This attempt is still active. A broken one does not start the time again.
		if attempt.State == taskv1.AttemptState_ATTEMPT_STATE_ACTIVE || attempt.State == taskv1.AttemptState_ATTEMPT_STATE_FAILED {
			continue
		}
		if attempt.State != taskv1.AttemptState_ATTEMPT_STATE_POSTPONED || attempt.Explanation != answering {
			break
		}
		since = attempt.EndedAt.AsTime()
	}
	if time.Since(since) >= longestOutage {
		return fmt.Errorf("waited %s for %s: %w", longestOutage, answering, failed)
	}
	return &work.Postponement{Delay: pause, WaitingFor: answering}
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

// gathered returns the piece that a section of the roadmap is, with its evidence.
func gathered(read func(file string) (string, error), section project.Piece) (*upkeepv1.Piece, error) {
	kind, _, _ := strings.Cut(after(section.Text, kindLine)[0], "\n")
	shownBy := strings.Join(slices.Concat(after(section.Text, doneLine), after(section.Text, holdsLine)), "\n")
	piece := &upkeepv1.Piece{Name: section.Name, Heading: section.Heading, Kind: pieceKinds[strings.TrimSuffix(kind, ".")], ShownBy: shownBy}
	if piece.Name == "" || piece.Kind == upkeepv1.Piece_KIND_UNSPECIFIED {
		return nil, &workspace.Refusal{Path: roadmap, Reason: fmt.Sprintf(
			"has a piece %q without a name, or of a kind that is neither a development goal nor an operational goal", section.Heading)}
	}
	left := maxEvidence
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
