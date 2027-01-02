//go:build integration

package scheduler_test

import (
	"crypto/sha256"
	"testing"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/proto"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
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
