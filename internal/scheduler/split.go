package scheduler

import (
	"context"
	"crypto/sha256"
	"fmt"
	"maps"
	"slices"

	"github.com/jackc/pgx/v5"
	"google.golang.org/protobuf/types/known/anypb"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
)

// A value larger than pieceAbove is stored as pieces of smallest to largest
// bytes, about 20 KB on average. Records say which pieces they hold, so other
// numbers would only store equal parts twice.
const (
	pieceAbove    = 16 << 10
	smallestPiece = 4 << 10
	largestPiece  = 64 << 10
	// A cut falls where these bits of the rolling hash are zero.
	cutBits = uint64(1<<14-1) << 50
)

// gear is a fixed random number for each byte, for the rolling hash.
var gear = func() (numbers [256]uint64) {
	for i := range numbers {
		sum := sha256.Sum256([]byte{byte(i)})
		for _, b := range sum[:8] {
			numbers[i] = numbers[i]<<8 | uint64(b)
		}
	}
	return numbers
}()

// cut divides a value where its content says, so that a value that holds another
// one, at whatever place, shares most of its pieces with it.
func cut(value []byte) [][]byte {
	var pieces [][]byte
	for len(value) > 0 {
		end := min(len(value), largestPiece)
		var hash uint64
		for i := smallestPiece; i < end; i++ {
			if hash = hash<<1 + gear[value[i]]; hash&cutBits == 0 {
				end = i + 1
			}
		}
		pieces, value = append(pieces, value[:end]), value[end:]
	}
	return pieces
}

// split returns the record to store for a task, and adds to pieces those that the
// record names in place of a large value, by their SHA-256. The task is as
// before when split returns.
func split(t *taskv1.Task, pieces map[string][]byte) []byte {
	input, complete, outcome := t.Input, t.CompleteInput, t.Outcome
	defer func() {
		t.Input, t.CompleteInput, t.Outcome = input, complete, outcome
		t.InputPieces, t.CompleteInputPieces, t.ValuePieces = nil, nil, nil
	}()
	take := func(value *anypb.Any, names *[][]byte) *anypb.Any {
		if len(value.GetValue()) <= pieceAbove {
			return value
		}
		for _, piece := range cut(value.Value) {
			name := sha256.Sum256(piece)
			pieces[string(name[:])] = piece
			*names = append(*names, name[:])
		}
		return &anypb.Any{TypeUrl: value.TypeUrl}
	}
	t.Input = take(input, &t.InputPieces)
	t.CompleteInput = take(complete, &t.CompleteInputPieces)
	if value := take(outcome.GetValue(), &t.ValuePieces); value != outcome.GetValue() {
		t.Outcome = &taskv1.Outcome{Kind: &taskv1.Outcome_Value{Value: value}}
	}
	return encode(t)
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
