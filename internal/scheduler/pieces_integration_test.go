//go:build integration

package scheduler_test

import (
	"crypto/sha256"
	"strconv"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/proto"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	testingv1 "github.com/davecarr1024/denden/gen/denden/testing/v1"
	tt "github.com/davecarr1024/denden/internal/testkit/tasktest"
)

// keepInPieces cuts the input of a stored task in two and stores it that way.
func keepInPieces(t *testing.T, left server, id string) {
	t.Helper()
	rewrite(t, left.pool, id, func(stored *taskv1.Task) {
		value := stored.Input.Value
		for _, piece := range [][]byte{value[:2], value[2:]} {
			name := sha256.Sum256(piece)
			if _, err := left.pool.Exec(t.Context(), "INSERT INTO pieces (hash, piece) VALUES ($1, $2) ON CONFLICT DO NOTHING", name[:], piece); err != nil {
				t.Fatal(err)
			}
			stored.InputPieces = append(stored.InputPieces, name[:])
		}
		stored.Input.Value = nil
	})
}

func TestAReaderGetsAValueThatIsKeptInPiecesWhole(t *testing.T) {
	t.Parallel()
	left, _ := start(t)
	left.submit("one", tt.Look("rail"))
	want := left.get("one").Input
	keepInPieces(t, left, "one")
	// The second reading comes from what the server keeps.
	for range 2 {
		if got := left.get("one"); !proto.Equal(got.Input, want) || len(got.InputPieces) != 0 {
			t.Errorf("read %v and %d pieces, want %v", got.Input, len(got.InputPieces), want)
		}
	}
	claimed, err := left.tryClaim("ann", offer(look))
	if err != nil || !proto.Equal(claimed.Task.Input, want) {
		t.Errorf("a worker got %v, %v, want %v", claimed.Task.GetInput(), err, want)
	}
}

func TestATaskWhosePiecesCannotBeReadIsNotReadInPart(t *testing.T) {
	t.Parallel()
	for name, harm := range map[string]func(t *testing.T, left server){
		"a lost piece": func(t *testing.T, left server) {
			if _, err := left.pool.Exec(t.Context(), "DELETE FROM pieces"); err != nil {
				t.Fatal(err)
			}
		},
		"a damaged piece": func(t *testing.T, left server) {
			if _, err := left.pool.Exec(t.Context(), `UPDATE pieces SET piece = piece || '\x00'`); err != nil {
				t.Fatal(err)
			}
		},
		"no table": func(t *testing.T, left server) {
			if _, err := left.pool.Exec(t.Context(), "DROP TABLE pieces"); err != nil {
				t.Fatal(err)
			}
		},
		"no value": func(t *testing.T, left server) {
			rewrite(t, left.pool, "one", func(stored *taskv1.Task) { stored.Input = nil })
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			left, _ := start(t)
			left.submit("one", tt.Look("rail"))
			keepInPieces(t, left, "one")
			harm(t, left)
			_, err := left.Get(t.Context(), connect.NewRequest(&taskv1.GetRequest{Id: "one"}))
			if connect.CodeOf(err) != connect.CodeUnavailable {
				t.Errorf("get = %v, want that storage is unavailable", err)
			}
			if _, err := left.tryClaim("ann", offer(look)); err == nil {
				t.Error("a worker got the task")
			}
		})
	}
}

// words returns text that does not repeat itself, of the given length.
func words(length int) string {
	var text strings.Builder
	for i := 0; text.Len() < length; i++ {
		text.WriteString(strconv.Itoa(i*i) + " ")
	}
	return text.String()[:length]
}

func TestLargeValuesAreStoredOnce(t *testing.T) {
	t.Parallel()
	left, _ := start(t)
	stored := func() (records, pieces int) {
		t.Helper()
		if err := left.pool.QueryRow(t.Context(), `SELECT (SELECT sum(octet_length(record)) FROM tasks),
			(SELECT coalesce(sum(octet_length(piece)), 0) FROM pieces)`).Scan(&records, &pieces); err != nil {
			t.Fatal(err)
		}
		return records, pieces
	}
	long := words(400_000)
	left.submit("one", tt.Look(long))
	records, pieces := stored()
	if records > 20_000 || pieces < 400_000 || pieces > 500_000 {
		t.Errorf("one input of 400 KB, held as input and filled-in input, made records of %d bytes and pieces of %d", records, pieces)
	}
	// Another task whose input holds the first one shares most of it.
	left.submit("two", tt.Look("before "+long))
	if _, both := stored(); both-pieces > 100_000 {
		t.Errorf("a second input that holds the first added %d bytes of pieces", both-pieces)
	}
	claimed, err := left.tryClaim("ann", offer(look))
	if err != nil || !proto.Equal(claimed.Task.CompleteInput, tt.Pack(&testingv1.LookRequest{Topic: long})) {
		t.Errorf("a worker did not get the whole input: %v", err)
	}
	// A result is kept the same way, and read back whole.
	result := words(300_000) + " at the end"
	before, _ := stored()
	left.finish(claimed.Lease, note(result))
	if got := left.get("one").Outcome.GetValue(); !proto.Equal(got, tt.Pack(tt.Note(result))) {
		t.Errorf("the result of %d bytes came back as another one of %d", len(result), len(got.GetValue()))
	}
	if records, _ := stored(); records > before+20_000 {
		t.Errorf("the result made the records grow from %d to %d bytes", before, records)
	}
}

func TestATaskIsNotStoredWithoutItsPieces(t *testing.T) {
	t.Parallel()
	left, _ := start(t)
	if _, err := left.pool.Exec(t.Context(), "DROP TABLE pieces"); err != nil {
		t.Fatal(err)
	}
	_, err := left.trySubmit(tt.Look(words(40_000)).Request("one", nil))
	if connect.CodeOf(err) != connect.CodeUnavailable {
		t.Errorf("submit = %v, want that storage is unavailable", err)
	}
}
