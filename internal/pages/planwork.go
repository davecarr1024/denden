package pages

// The map of the plan says which requests are at work now, and for which row. A
// change that Denden chose itself quotes the words of the plan that decide on it,
// and belongs to the row in which they stand. Nothing is guessed from a title.

import (
	"context"
	"slices"
	"strings"

	"connectrpc.com/connect"

	planningv1 "github.com/davecarr1024/denden/gen/denden/planning/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/develop"
	"github.com/davecarr1024/denden/internal/task"
)

// planRequest is a request that is not over, by its title on the world.
type planRequest struct{ ID, Name string }

// planQuote is a row of one of the tables as its document has it, with runs of
// white space taken as one.
type planQuote struct{ path, text string }

// spaced takes runs of white space as one, as a quote of a choice is checked.
func spaced(text string) string { return strings.Join(strings.Fields(text), " ") }

// rowOf is the place of the one row in which the words of a piece stand, or -1 if
// they stand in none or in more than one. A finding has no words.
func (b planBoard) rowOf(piece *planningv1.Piece) int {
	words, found := spaced(piece.GetWords()), -1
	if words == "" {
		return found
	}
	for i, row := range b.Rows {
		if slices.ContainsFunc(row.quoted, func(q planQuote) bool {
			return q.path == piece.GetPath() && strings.Contains(q.text, words)
		}) {
			if found >= 0 {
				return -1
			}
			found = i
		}
	}
	return found
}

// workOn puts each request that is not over in its row, and counts those that are
// not matched to one. If they cannot all be read in time, the board says that
// they are not known, and none of them.
func (p pages) workOn(ctx context.Context, board *planBoard) {
	ctx, cancel := context.WithTimeout(ctx, paceWait)
	defer cancel()
	rows, elsewhere, err := p.requestsNow(ctx, *board)
	if err != nil {
		// The error itself may hold an address.
		p.log.ErrorContext(ctx, "the requests at work could not be read", "code", connect.CodeOf(err))
		board.Unread = true
		return
	}
	for i := range board.Rows {
		board.Rows[i].Now = rows[i]
	}
	board.Elsewhere = elsewhere
}

// requestsNow reads the open requests as the overview does, so that each has the
// title that it has on the world.
func (p pages) requestsNow(ctx context.Context, board planBoard) (rows [][]planRequest, elsewhere int, err error) {
	listed, err := p.list(ctx, &taskv1.ListRequest{Roots: true, Progress: taskv1.Progress_PROGRESS_UNFINISHED})
	if err != nil {
		return nil, 0, err
	}
	rows = make([][]planRequest, len(board.Rows))
	for _, root := range listed.Tasks {
		if task.Final(root.State) {
			continue
		}
		r, _, err := p.request(ctx, root.Id, "")
		if err != nil {
			return nil, 0, err
		}
		if r.Ended { // Meanwhile.
			continue
		}
		at, err := p.chosenFor(ctx, board, r.Root.Task)
		switch {
		case err != nil:
			return nil, 0, err
		case at < 0:
			elsewhere++
		default:
			rows[at] = append(rows[at], planRequest{ID: r.ID, Name: r.name()})
		}
	}
	return rows, elsewhere, nil
}

// chosenFor is the place of the row that a request was chosen for, or -1. Only a
// change that Denden chose itself has a choice to read.
func (p pages) chosenFor(ctx context.Context, board planBoard, root *taskv1.Task) (int, error) {
	id, named := strings.CutSuffix(root.Id, choiceChange)
	if !named || !strings.HasPrefix(id, choicePrefix) || root.Contract != develop.DevelopChange.Name {
		return -1, nil
	}
	response, err := p.Tasks.Get(ctx, connect.NewRequest(&taskv1.GetRequest{Id: id}))
	switch {
	case connect.CodeOf(err) == connect.CodeNotFound: // Only named like one.
		return -1, nil
	case err != nil:
		return -1, err
	}
	choice := &planningv1.Choice{}
	// What returned no choice is only named like one.
	if response.Msg.GetTask().GetOutcome().GetValue().UnmarshalTo(choice) == nil {
		return board.rowOf(choice.GetPick().GetPiece()), nil
	}
	return -1, nil
}
