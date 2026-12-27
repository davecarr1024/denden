//go:build integration

package note_test

import (
	"strings"
	"testing"

	"connectrpc.com/connect"
	"github.com/jackc/pgx/v5/pgxpool"

	platformv1 "github.com/davecarr1024/denden/gen/denden/platform/v1"
	"github.com/davecarr1024/denden/internal/note"
	"github.com/davecarr1024/denden/internal/testkit/dbtest"
	"github.com/davecarr1024/denden/internal/testkit/servertest"
)

// notes calls a service with plain strings.
type notes struct {
	t       *testing.T
	service *note.Service
	logs    *servertest.Logs
}

func open(t *testing.T, pool *pgxpool.Pool) notes {
	logs := &servertest.Logs{}
	return notes{t: t, service: note.NewService(pool, logs.Logger()), logs: logs}
}

func (n notes) put(key, text string) error {
	_, err := n.service.PutNote(n.t.Context(), connect.NewRequest(&platformv1.PutNoteRequest{
		Note: &platformv1.Note{Key: key, Text: text},
	}))
	return err
}

func (n notes) get(key string) (string, error) {
	response, err := n.service.GetNote(n.t.Context(), connect.NewRequest(&platformv1.GetNoteRequest{Key: key}))
	if err != nil {
		return "", err
	}
	if got := response.Msg.GetNote().GetKey(); got != key {
		n.t.Errorf("asked for note %q and got %q", key, got)
	}
	return response.Msg.GetNote().GetText(), nil
}

func (n notes) mustPut(key, text string) {
	n.t.Helper()
	if err := n.put(key, text); err != nil {
		n.t.Fatalf("put %q: %v", key, err)
	}
}

func (n notes) expect(key, want string) {
	n.t.Helper()
	if got, err := n.get(key); err != nil || got != want {
		n.t.Errorf("note %q = %q, %v; want %q", key, got, err, want)
	}
}

func TestNotesKeepTheirText(t *testing.T) {
	t.Parallel()
	n := open(t, dbtest.New(t))
	n.mustPut("a", "first")
	n.mustPut("b", "")
	n.expect("a", "first")
	n.expect("b", "")
}

func TestPutReplacesOnlyTheNamedNote(t *testing.T) {
	t.Parallel()
	n := open(t, dbtest.New(t))
	n.mustPut("a", "old")
	n.mustPut("b", "other")
	n.mustPut("a", "new")
	n.expect("a", "new")
	n.expect("b", "other")
}

func TestServicesShareNotesThroughTheDatabase(t *testing.T) {
	t.Parallel()
	pool := dbtest.New(t)
	writer, reader := open(t, pool), open(t, pool)
	writer.mustPut("a", "shared")
	reader.expect("a", "shared")
}

func TestMissingNoteIsNotFound(t *testing.T) {
	t.Parallel()
	_, err := open(t, dbtest.New(t)).get("absent")
	if connect.CodeOf(err) != connect.CodeNotFound || !strings.Contains(err.Error(), "absent") {
		t.Errorf("get = %v, want not found naming the key", err)
	}
}

// operations are the calls that must treat bad keys and broken storage alike.
var operations = map[string]func(n notes, key string) error{
	"put note": func(n notes, key string) error { return n.put(key, "text") },
	"get note": func(n notes, key string) error { _, err := n.get(key); return err },
}

func TestKeyIsRequired(t *testing.T) {
	t.Parallel()
	for name, call := range operations {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if err := call(open(t, dbtest.New(t)), ""); connect.CodeOf(err) != connect.CodeInvalidArgument {
				t.Errorf("error = %v, want invalid argument", err)
			}
		})
	}
}

func TestKeysHaveALimit(t *testing.T) {
	t.Parallel()
	n := open(t, dbtest.New(t))
	longest := strings.Repeat("k", 200)
	n.mustPut(longest, "fits")
	n.expect(longest, "fits")
	for name, call := range operations {
		if err := call(n, longest+"k"); connect.CodeOf(err) != connect.CodeInvalidArgument {
			t.Errorf("%s with 201 bytes = %v, want invalid argument", name, err)
		}
	}
}

func TestZeroBytesAreRejected(t *testing.T) {
	t.Parallel()
	n := open(t, dbtest.New(t))
	_, getErr := n.get("a\x00b")
	for name, err := range map[string]error{
		"put key":  n.put("a\x00b", "text"),
		"put text": n.put("key", "a\x00b"),
		"get key":  getErr,
	} {
		if connect.CodeOf(err) != connect.CodeInvalidArgument {
			t.Errorf("%s with a zero byte = %v, want invalid argument", name, err)
		}
	}
}

func TestStorageFailureIsLoggedButNotRevealed(t *testing.T) {
	t.Parallel()
	for name, call := range operations {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			withoutTables := open(t, dbtest.Empty(t))

			err := call(withoutTables, "a")

			if connect.CodeOf(err) != connect.CodeUnavailable || err.Error() != "unavailable: storage is unavailable" {
				t.Errorf("error = %v, want only that storage is unavailable", err)
			}
			record := withoutTables.logs.Wait(t, "storage failed", servertest.Fields{"action": name})
			if cause, _ := record["error"].(string); !strings.Contains(cause, `relation "notes" does not exist`) {
				t.Errorf("logged cause %q, want the database error", cause)
			}
		})
	}
}
