// Package note stores small records. It exists only to prove the platform and
// is removed when the Knowledge layer arrives.
package note

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"connectrpc.com/connect"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	platformv1 "github.com/davecarr1024/denden/gen/denden/platform/v1"
)

// Service implements NoteService on PostgreSQL. It keeps nothing in memory, so
// any copy can answer any request.
type Service struct {
	pool *pgxpool.Pool
	log  *slog.Logger
}

// NewService returns a note service that stores its notes through pool.
func NewService(pool *pgxpool.Pool, log *slog.Logger) *Service {
	return &Service{pool: pool, log: log}
}

// PutNote creates or replaces a note.
func (s *Service) PutNote(ctx context.Context, req *connect.Request[platformv1.PutNoteRequest]) (*connect.Response[platformv1.PutNoteResponse], error) {
	key, text := req.Msg.GetNote().GetKey(), req.Msg.GetNote().GetText()
	if err := check(key, text); err != nil {
		return nil, err
	}
	_, err := s.pool.Exec(ctx, `
		INSERT INTO notes (key, text) VALUES ($1, $2)
		ON CONFLICT (key) DO UPDATE SET text = excluded.text`, key, text)
	if err != nil {
		return nil, s.unavailable(ctx, "put note", err)
	}
	return connect.NewResponse(&platformv1.PutNoteResponse{}), nil
}

// GetNote returns one note.
func (s *Service) GetNote(ctx context.Context, req *connect.Request[platformv1.GetNoteRequest]) (*connect.Response[platformv1.GetNoteResponse], error) {
	key := req.Msg.GetKey()
	if err := check(key); err != nil {
		return nil, err
	}
	var text string
	err := s.pool.QueryRow(ctx, "SELECT text FROM notes WHERE key = $1", key).Scan(&text)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, connect.NewError(connect.CodeNotFound, fmt.Errorf("no note named %q", key))
	}
	if err != nil {
		return nil, s.unavailable(ctx, "get note", err)
	}
	return connect.NewResponse(&platformv1.GetNoteResponse{
		Note: &platformv1.Note{Key: key, Text: text},
	}), nil
}

// maxKeyBytes keeps keys well below what PostgreSQL can index.
const maxKeyBytes = 200

// check rejects what can never be stored: a key that is missing or too long, or
// a zero byte, which PostgreSQL does not allow in text.
func check(key string, texts ...string) error {
	if key == "" {
		return connect.NewError(connect.CodeInvalidArgument, errors.New("a note needs a key"))
	}
	if len(key) > maxKeyBytes {
		return connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("a key has at most %d bytes", maxKeyBytes))
	}
	for _, text := range append(texts, key) {
		if strings.ContainsRune(text, 0) {
			return connect.NewError(connect.CodeInvalidArgument, errors.New("a note cannot contain a zero byte"))
		}
	}
	return nil
}

// unavailable logs the real cause and tells the caller only that storage
// failed, because database errors can reveal internal details.
func (s *Service) unavailable(ctx context.Context, action string, err error) error {
	s.log.ErrorContext(ctx, "storage failed", "action", action, "error", err)
	return connect.NewError(connect.CodeUnavailable, errors.New("storage is unavailable"))
}
