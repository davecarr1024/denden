package pages

// The pieces of the plan are what the roadmap says of them now. Their states come
// from the newest check that Denden started and that succeeded, and a verdict
// counts only for the words that it judged. Only the page Project reads them, as
// the world draws no pieces.

import (
	"context"
	"errors"
	"regexp"
	"slices"
	"strings"
	"sync"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	upkeepv1 "github.com/davecarr1024/denden/gen/denden/upkeep/v1"
	"github.com/davecarr1024/denden/internal/project"
	"github.com/davecarr1024/denden/internal/show"
	alignment "github.com/davecarr1024/denden/internal/upkeep"
)

const (
	// checkStart is how the names of the checks of the pieces that Denden starts begin.
	checkStart = "pieces-"
	// checksRead is how many of the latest checks are looked through.
	checksRead = 50
	dayShown   = "2 January 2006"
)

// pieceLink is a link of a title of the order to a section of the roadmap.
var pieceLink = regexp.MustCompile(`\]\((?:(?:\./)?roadmap\.md)?#([^)]+)\)`)

// pieceMark shows a state in a shape and in words.
// Shape names a drawing of the template "shape".
type pieceMark struct{ Shape, Words string }

var (
	notChecked = pieceMark{"not-checked", "not checked"}
	notKnown   = pieceMark{"not-known", "not known"}
	newState   = pieceMark{"new-state", "a state that this version does not know"}
	pieceMarks = map[upkeepv1.PieceVerdict_State]pieceMark{
		upkeepv1.PieceVerdict_STATE_NOT_STARTED:   {"not-started", "not started"},
		upkeepv1.PieceVerdict_STATE_PARTLY:        {"partly", "partly there"},
		upkeepv1.PieceVerdict_STATE_DONE:          {"done", "done"},
		upkeepv1.PieceVerdict_STATE_HOLDS:         {"holds", "holds"},
		upkeepv1.PieceVerdict_STATE_DOES_NOT_HOLD: {"broken", "does not hold"},
		upkeepv1.PieceVerdict_STATE_UNKNOWN:       notKnown,
	}
)

// planPiece is a piece of a row, as the document words it now.
type planPiece struct {
	Name, Title, Label, Says string
	Seen                     []string
	Mark                     pieceMark
	// Now is the verdict on these words, and Old one on other words.
	Now, Old *judgedPiece
	// OtherNotes says that the dated notes are not those that Now judged, and
	// Unfit that the kind does not fit the words, so that there is no verdict.
	OtherNotes, Unfit bool
}

// judgedPiece is what a check found of one piece.
type judgedPiece struct {
	as                          *upkeepv1.Piece
	seen                        []string
	Name                        string
	Mark                        pieceMark
	Why, Missing, Quote, Source string
	Shown, LeftOut              []string
	Day, Commit, Models         string
	// Reused says that the check took the verdict over from an earlier one. Day
	// is then that of the check. Day is "" where neither that nor an attempt of a
	// judge is recorded.
	Reused bool
}

// pieceCheck is the check that the states come from.
type pieceCheck struct {
	// Problem says why no check can be read, and Task is "" if there is none.
	Problem, Task string
	// None says that Denden has started no check, and Unsuccessful that none of
	// the latest that were looked through is one that it started and that
	// succeeded.
	None, Unsuccessful bool
	// Hidden says that none was found in a full list, so that an older check may
	// have succeeded. Day is that of the check.
	Hidden bool
	Day    string
	pieces map[string]*judgedPiece
}

// judgedCache keeps the last check that was read. A task that succeeded never
// changes, so it is read once.
type judgedCache struct {
	mu   sync.Mutex
	last pieceCheck
}

// addPieces gives each row the pieces of the section that its title links to.
func (p pages) addPieces(ctx context.Context, board *planBoard, roadmap projectDocument) pieceCheck {
	broken := false
	for i := range board.Rows {
		switch row := &board.Rows[i]; {
		case !row.ordered: // Without the order, no title says where the pieces are.
		case row.section == "":
			row.Unbroken = true
		default:
			section := namedSection(roadmap.Text, row.section)
			row.Pieces = alignment.WrittenPieces(section)
			row.Unbroken = section != "" && len(row.Pieces) == 0
			broken = broken || len(row.Pieces) > 0
		}
	}
	// Without a piece there is nothing to ask for.
	if !broken {
		return pieceCheck{}
	}
	check := p.lastCheck(ctx)
	for i := range board.Rows {
		row := &board.Rows[i]
		for _, written := range row.Pieces {
			row.Shown = append(row.Shown, shownPiece(written, check))
		}
	}
	return check
}

func shownPiece(written alignment.Written, check pieceCheck) planPiece {
	now := written.Piece
	piece := planPiece{Name: now.Name, Title: unmarked(now.Heading), Label: "Done when", Says: unmarked(now.ShownBy), Mark: notChecked}
	if now.Kind == upkeepv1.Piece_KIND_OPERATIONAL_GOAL {
		piece.Label = "Holds while"
	}
	for _, seen := range written.Seen {
		piece.Seen = append(piece.Seen, unmarked(seen))
	}
	judged := check.pieces[now.Name]
	switch {
	case written.Unfit:
		piece.Unfit = true
	case check.Problem != "" || check.Hidden:
		piece.Mark = notKnown
	case judged == nil:
	case judged.as.GetHeading() == now.Heading && judged.as.GetKind() == now.Kind && judged.as.GetShownBy() == now.ShownBy:
		piece.Now, piece.Mark = judged, judged.Mark
		// Where a note did not fit what the judge was given, a difference says
		// nothing of the notes.
		piece.OtherNotes = !slices.Contains(judged.LeftOut, orderPath+"#"+now.Name) && !slices.Equal(judged.seen, written.Seen)
	default:
		piece.Old = judged
	}
	return piece
}

func unmarked(text string) string { return strings.ReplaceAll(plain(text), "`", "") }

// namedSection is the section with this name, with the sections below it.
func namedSection(text, name string) string {
	var found strings.Builder
	level, named, fenced := 0, false, false
	for line := range strings.Lines(text) {
		if fences(line) {
			fenced = !fenced
		}
		depth, _ := headingOf(strings.TrimRight(line, "\n"))
		switch {
		case fenced:
		case strings.TrimSpace(line) == `<a name="`+name+`"></a>`:
			named = true
		case depth == 0:
		case level > 0 && depth <= level:
			return found.String()
		case level == 0 && named:
			level = depth
		}
		if named {
			found.WriteString(line)
		}
	}
	return found.String()
}

// lastCheck reads the newest check that Denden started and that succeeded.
func (p pages) lastCheck(ctx context.Context) pieceCheck {
	unread := func(err error) pieceCheck {
		// The error itself may hold an address.
		p.log.ErrorContext(ctx, "the check of the pieces could not be read", "code", connect.CodeOf(err))
		return pieceCheck{Problem: "The checks of the pieces cannot be read now."}
	}
	listed, err := p.list(ctx, &taskv1.ListRequest{Roots: true, LastChangedFirst: true, Limit: checksRead, IdPrefix: checkStart})
	if err != nil {
		return unread(err)
	}
	// doubted is the newest that succeeded and may be of this repository, as its
	// input cannot be read.
	var newest, doubted *taskv1.Task
	later := func(t, than *taskv1.Task) bool {
		return than == nil || t.SubmittedAt.AsTime().After(than.SubmittedAt.AsTime())
	}
	started := false
	for _, t := range listed.Tasks {
		if t.Contract != alignment.CheckPieces.Name || t.Origin.GetKind() != "denden" {
			continue
		}
		asked, best := &upkeepv1.CheckPiecesRequest{}, &newest
		if t.Input.UnmarshalTo(asked) != nil {
			best = &doubted
		} else if asked.Repository != project.Repository {
			continue
		}
		started = true
		if t.State == taskv1.State_STATE_SUCCEEDED && later(t, *best) {
			*best = t
		}
	}
	if doubted != nil && later(doubted, newest) {
		return unread(errors.New("the input of a check cannot be read"))
	}
	if newest == nil {
		// A full list may have left an older check of Denden out.
		full := len(listed.Tasks) >= checksRead
		none := !started && !full
		return pieceCheck{None: none, Unsuccessful: !none, Hidden: full}
	}
	p.judged.mu.Lock()
	kept := p.judged.last
	p.judged.mu.Unlock()
	if kept.Task == newest.Id {
		return kept
	}
	tree, err := p.list(ctx, &taskv1.ListRequest{Root: newest.Id})
	if err != nil {
		return unread(err)
	}
	check, err := checkFrom(newest, tree.Tasks)
	if err != nil {
		return unread(err)
	}
	p.judged.mu.Lock()
	p.judged.last = check
	p.judged.mu.Unlock()
	return check
}

// checkFrom puts together what a check gathered and what it found.
func checkFrom(root *taskv1.Task, tree []*taskv1.Task) (pieceCheck, error) {
	asked, verdicts, gathered := &upkeepv1.CheckPiecesRequest{}, &upkeepv1.PieceVerdicts{}, &upkeepv1.Pieces{}
	step := slices.IndexFunc(tree, func(t *taskv1.Task) bool { return t.Contract == alignment.GatherPieces.Name })
	if step < 0 {
		return pieceCheck{}, errors.New("the check has no step that gathered")
	}
	err := errors.Join(root.Input.UnmarshalTo(asked), root.GetOutcome().GetValue().UnmarshalTo(verdicts),
		tree[step].GetOutcome().GetValue().UnmarshalTo(gathered))
	if err != nil {
		return pieceCheck{}, err
	}
	// The model and the day of a verdict are those of the attempt that gave it. A
	// verdict that was reused has none in this check, and its step says so.
	models, ended, reused := map[string]string{}, map[string]*timestamppb.Timestamp{}, map[string]bool{}
	for _, t := range tree {
		verdict := &upkeepv1.PieceVerdict{}
		if t.Contract != alignment.JudgePiece.Name || t.GetOutcome().GetValue().UnmarshalTo(verdict) != nil {
			continue
		}
		reused[verdict.Name] = t.ReusedView != 0
		if len(t.Attempts) == 0 {
			continue
		}
		last := t.Attempts[len(t.Attempts)-1]
		ended[verdict.Name] = last.EndedAt
		if len(last.Models) > 0 {
			models[verdict.Name] = show.Models(last)
		}
	}
	check := pieceCheck{Task: root.Id, Day: root.SubmittedAt.AsTime().UTC().Format(dayShown), pieces: map[string]*judgedPiece{}}
	for _, v := range verdicts.Verdicts {
		at := slices.IndexFunc(gathered.Pieces, func(g *upkeepv1.Piece) bool { return g.Name == v.Name })
		mark, known := pieceMarks[v.State]
		if at < 0 {
			continue
		}
		if !known {
			mark = newState
		}
		day := ended[v.Name]
		if reused[v.Name] {
			day = root.SubmittedAt
		}
		on := ""
		if day != nil {
			on = day.AsTime().UTC().Format(dayShown)
		}
		judged := &judgedPiece{as: gathered.Pieces[at], Name: v.Name, Mark: mark, Why: v.Why, Missing: v.Missing, Quote: v.Quote, Source: v.Source,
			LeftOut: gathered.Pieces[at].LeftOut, Day: on, Commit: asked.Commit, Models: models[v.Name], Reused: reused[v.Name]}
		for _, e := range gathered.Pieces[at].Evidence {
			if note, dated := strings.CutPrefix(e.Text, "Seen: "); dated && e.Source == orderPath+"#"+v.Name {
				judged.seen = append(judged.seen, note)
			}
			if !slices.Contains(judged.Shown, e.Source) {
				judged.Shown = append(judged.Shown, e.Source)
			}
		}
		check.pieces[v.Name] = judged
	}
	return check, nil
}
