package scheduler

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"

	"github.com/jackc/pgx/v5"
	"google.golang.org/protobuf/types/known/anypb"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
)

// stored is a value of a task that may be kept as pieces, with the field of the
// record that names them.
type stored struct {
	value  *anypb.Any
	pieces *[][]byte
}

// storedValues returns the values of a task that may be kept as pieces.
func storedValues(t *taskv1.Task) [3]stored {
	return [3]stored{
		{t.Input, &t.InputPieces},
		{t.CompleteInput, &t.CompleteInputPieces},
		{t.Outcome.GetValue(), &t.ValuePieces},
	}
}

// namesPieces tells whether a record as read lacks a value that is kept as pieces.
func namesPieces(t *taskv1.Task) bool {
	return len(t.InputPieces)+len(t.CompleteInputPieces)+len(t.ValuePieces) > 0
}

// hydrate puts back the values that the records of tasks name as pieces, so that
// no reader of a task sees a piece.
func hydrate(ctx context.Context, db querier, tasks []*taskv1.Task) error {
	var wanted [][]byte
	for _, t := range tasks {
		for _, v := range storedValues(t) {
			wanted = append(wanted, *v.pieces...)
		}
	}
	if len(wanted) == 0 {
		return nil
	}
	found := map[string][]byte{}
	rows, _ := db.Query(ctx, "SELECT hash, piece FROM pieces WHERE hash = ANY($1)", wanted)
	var hash, piece []byte
	if _, err := pgx.ForEachRow(rows, []any{&hash, &piece}, func() error {
		// A piece that is not what its name says is as good as lost.
		if sum := sha256.Sum256(piece); bytes.Equal(sum[:], hash) {
			found[string(hash)] = append([]byte(nil), piece...)
		}
		return nil
	}); err != nil {
		return fmt.Errorf("load pieces: %w", err)
	}
	for _, t := range tasks {
		for _, v := range storedValues(t) {
			if len(*v.pieces) == 0 {
				continue
			}
			if v.value == nil {
				return fmt.Errorf("the record of %s names pieces of a value that it lacks", t.Id)
			}
			for _, name := range *v.pieces {
				part, ok := found[string(name)]
				if !ok {
					return fmt.Errorf("a piece of %s is missing or damaged", t.Id)
				}
				v.value.Value = append(v.value.Value, part...)
			}
			*v.pieces = nil
		}
	}
	return nil
}
