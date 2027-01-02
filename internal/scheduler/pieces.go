package scheduler

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"maps"
	"slices"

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

// split returns the record to store for a task, and adds to pieces those that the
// record names in place of a large value, by their SHA-256. The task is as
// before when split returns.
func split(t *taskv1.Task, pieces map[string][]byte) []byte {
	values := storedValues(t)
	// Taken before any is emptied, because two of them can be the same message.
	var whole [len(values)][]byte
	for i, v := range values {
		whole[i] = v.value.GetValue()
	}
	for i, v := range values {
		if len(whole[i]) <= pieceAbove {
			continue
		}
		for _, piece := range cut(whole[i]) {
			name := sha256.Sum256(piece)
			pieces[string(name[:])] = piece
			*v.pieces = append(*v.pieces, name[:])
		}
		v.value.Value = nil
	}
	record := encode(t)
	for i, v := range values {
		if *v.pieces != nil {
			v.value.Value, *v.pieces = whole[i], nil
		}
	}
	return record
}

// savePieces stores the pieces that are not stored yet. It writes them in the
// order of their names, so that two transactions that share some cannot each
// wait for the other.
func savePieces(ctx context.Context, tx pgx.Tx, pieces map[string][]byte) error {
	if len(pieces) == 0 {
		return nil
	}
	var names, parts [][]byte
	for _, name := range slices.Sorted(maps.Keys(pieces)) {
		names, parts = append(names, []byte(name)), append(parts, pieces[name])
	}
	if _, err := tx.Exec(ctx, `INSERT INTO pieces (hash, piece) SELECT * FROM unnest($1::bytea[], $2::bytea[])
		ON CONFLICT (hash) DO NOTHING`, names, parts); err != nil {
		return fmt.Errorf("save pieces: %w", err)
	}
	return nil
}
