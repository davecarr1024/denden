// Package knowledge is the versioned store of what the system knows.
package knowledge

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"slices"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/anypb"
	"google.golang.org/protobuf/types/known/timestamppb"

	knowledgev1 "github.com/davecarr1024/denden/gen/denden/knowledge/v1"
	"github.com/davecarr1024/denden/internal/postgres"
	"github.com/davecarr1024/denden/internal/rpcerr"
	"github.com/davecarr1024/denden/internal/value"
)

// maxNameLength keeps names of items and relations small enough to index.
const maxNameLength = 200

var (
	itemName     = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]*(/[a-z0-9][a-z0-9._-]*)*$`)
	relationName = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)
)

// Service implements KnowledgeService on PostgreSQL.
type Service struct {
	pool *pgxpool.Pool
	log  *slog.Logger
}

// NewService returns a knowledge service that stores its items through pool.
func NewService(pool *pgxpool.Pool, log *slog.Logger) *Service {
	return &Service{pool: pool, log: log}
}

// PutVersion adds the next version of an item.
func (s *Service) PutVersion(ctx context.Context, req *connect.Request[knowledgev1.PutVersionRequest]) (*connect.Response[knowledgev1.PutVersionResponse], error) {
	wanted, err := parsePut(req.Msg)
	if err != nil {
		return nil, err
	}
	added, err := s.insert(ctx, wanted)
	if err != nil {
		return nil, rpcerr.Storage(ctx, s.log, "put version", err)
	}
	if !added {
		// Either another writer got there first, or this is a repeat of a
		// request whose answer was lost.
		existing, err := s.read(ctx, wanted.Ref.Item, wanted.Ref.Version)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return nil, rpcerr.Storage(ctx, s.log, "compare versions", err)
		}
		if !sameStatement(existing, wanted) {
			return nil, connect.NewError(connect.CodeAborted,
				fmt.Errorf("%s is not at version %d: read it again before replacing it", wanted.Ref.Item, req.Msg.Replaces))
		}
	}
	return connect.NewResponse(&knowledgev1.PutVersionResponse{Ref: wanted.Ref}), nil
}

// insert adds a version if it directly follows the latest one. Two writers can
// both see the same latest version, and then the primary key admits only one.
func (s *Service) insert(ctx context.Context, v *knowledgev1.Version) (bool, error) {
	relations, targets := make([]string, len(v.Links)), make([]string, len(v.Links))
	for i, link := range v.Links {
		relations[i], targets[i] = link.Relation, link.Item
	}
	var added bool
	err := s.pool.QueryRow(ctx, `
		WITH added AS (
			INSERT INTO versions (item, version, type, value, source_uri, source_revision)
			SELECT $1, $2, $3, $4, $5, $6
			WHERE $2 = 1 + (SELECT coalesce(max(version), 0) FROM versions WHERE item = $1)
			ON CONFLICT DO NOTHING
			RETURNING item, version
		), linked AS (
			INSERT INTO links (item, version, relation, target)
			SELECT added.item, added.version, link.relation, link.target
			FROM added, unnest($7::text[], $8::text[]) AS link (relation, target)
		)
		SELECT EXISTS (SELECT FROM added)`,
		v.Ref.Item, v.Ref.Version, typeName(v.Value), value.ToStored(v.Value), v.Source.Uri, v.Source.Revision,
		relations, targets).Scan(&added)
	return added, err
}

// GetVersion returns one version, or the latest.
func (s *Service) GetVersion(ctx context.Context, req *connect.Request[knowledgev1.GetVersionRequest]) (*connect.Response[knowledgev1.GetVersionResponse], error) {
	if err := checkItem(req.Msg.Item); err != nil {
		return nil, err
	}
	v, err := s.read(ctx, req.Msg.Item, req.Msg.Version)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, notFound(req.Msg.Item, req.Msg.Version)
	}
	if err != nil {
		return nil, rpcerr.Storage(ctx, s.log, "get version", err)
	}
	return connect.NewResponse(&knowledgev1.GetVersionResponse{Version: v}), nil
}

// read returns one version, or the latest if version is 0.
// Links are sorted byte by byte, as compareLinks sorts them.
func (s *Service) read(ctx context.Context, item string, version int32) (*knowledgev1.Version, error) {
	v := &knowledgev1.Version{Ref: &knowledgev1.Ref{Item: item}, Source: &knowledgev1.Source{}}
	var kind string
	var encoded []byte
	var recorded time.Time
	var relations, targets []string
	err := s.pool.QueryRow(ctx, `
		SELECT v.version, v.type, v.value, v.source_uri, v.source_revision, v.recorded_at,
			ARRAY(SELECT relation FROM links l WHERE (l.item, l.version) = (v.item, v.version) ORDER BY relation COLLATE "C", target COLLATE "C"),
			ARRAY(SELECT target FROM links l WHERE (l.item, l.version) = (v.item, v.version) ORDER BY relation COLLATE "C", target COLLATE "C")
		FROM versions v
		WHERE v.item = $1 AND ($2 = 0 OR v.version = $2)
		ORDER BY v.version DESC LIMIT 1`, item, version).
		Scan(&v.Ref.Version, &kind, &encoded, &v.Source.Uri, &v.Source.Revision, &recorded, &relations, &targets)
	if err != nil {
		return nil, err
	}
	v.Value = value.FromStored(kind, encoded)
	v.RecordedAt = timestamppb.New(recorded)
	for i := range relations {
		v.Links = append(v.Links, &knowledgev1.Link{Relation: relations[i], Item: targets[i]})
	}
	return v, nil
}

// ListVersions returns the history of an item, newest first.
func (s *Service) ListVersions(ctx context.Context, req *connect.Request[knowledgev1.ListVersionsRequest]) (*connect.Response[knowledgev1.ListVersionsResponse], error) {
	if err := checkItem(req.Msg.Item); err != nil {
		return nil, err
	}
	response := &knowledgev1.ListVersionsResponse{}
	err := postgres.Read(ctx, s.pool, func(tx pgx.Tx, at time.Time) (err error) {
		response.ReadAt = timestamppb.New(at)
		response.Versions, err = summaries(ctx, tx, `
			SELECT item, version, type, source_uri, source_revision, recorded_at
			FROM versions WHERE item = $1 ORDER BY version DESC`, req.Msg.Item)
		return err
	})
	if err != nil {
		return nil, rpcerr.Storage(ctx, s.log, "list versions", err)
	}
	if len(response.Versions) == 0 {
		return nil, notFound(req.Msg.Item, 0)
	}
	return connect.NewResponse(response), nil
}

// ListItems returns the latest version of each matching item, by name.
func (s *Service) ListItems(ctx context.Context, req *connect.Request[knowledgev1.ListItemsRequest]) (*connect.Response[knowledgev1.ListItemsResponse], error) {
	link := req.Msg.GetLink()
	if err := value.CheckText("the filter", req.Msg.Prefix, req.Msg.Type, link.GetItem(), link.GetRelation()); err != nil {
		return nil, rpcerr.Invalid("%w", err)
	}
	if req.Msg.Limit < 0 {
		return nil, rpcerr.Invalid("the limit must not be negative")
	}
	const matching = `
		FROM latest_versions v
		WHERE starts_with(item, $1)
			AND ($2 = '' OR type = $2)
			AND (($3 = '' AND $4 = '') OR EXISTS (
				SELECT FROM links l
				WHERE (l.item, l.version) = (v.item, v.version)
					AND ($3 = '' OR l.target = $3) AND ($4 = '' OR l.relation = $4)))`
	filter := []any{req.Msg.Prefix, req.Msg.Type, link.GetItem(), link.GetRelation()}
	response := &knowledgev1.ListItemsResponse{}
	err := postgres.Read(ctx, s.pool, func(tx pgx.Tx, at time.Time) (err error) {
		response.ReadAt = timestamppb.New(at)
		response.Items, err = summaries(ctx, tx, `
			SELECT item, version, type, source_uri, source_revision, recorded_at`+matching+`
			ORDER BY item COLLATE "C" LIMIT nullif($5::integer, 0)`, append(slices.Clone(filter), req.Msg.Limit)...)
		return errors.Join(err, tx.QueryRow(ctx, "SELECT count(*)"+matching, filter...).Scan(&response.Total))
	})
	if err != nil {
		return nil, rpcerr.Storage(ctx, s.log, "list items", err)
	}
	return connect.NewResponse(response), nil
}

func summaries(ctx context.Context, tx pgx.Tx, sql string, args ...any) ([]*knowledgev1.VersionSummary, error) {
	// Query reports its own failure through the rows it returns.
	rows, _ := tx.Query(ctx, sql, args...)
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (*knowledgev1.VersionSummary, error) {
		v := &knowledgev1.VersionSummary{Ref: &knowledgev1.Ref{}, Source: &knowledgev1.Source{}}
		var recorded time.Time
		err := row.Scan(&v.Ref.Item, &v.Ref.Version, &v.Type, &v.Source.Uri, &v.Source.Revision, &recorded)
		v.RecordedAt = timestamppb.New(recorded)
		return v, err
	})
}

// parsePut checks a request and returns the version it asks for.
func parsePut(req *knowledgev1.PutVersionRequest) (*knowledgev1.Version, error) {
	if err := checkItem(req.Item); err != nil {
		return nil, err
	}
	if req.Replaces < 0 {
		return nil, rpcerr.Invalid("a version cannot be negative")
	}
	if req.GetSource().GetUri() == "" {
		return nil, rpcerr.Invalid("a version needs a source")
	}
	if err := value.CheckText("the source", req.Source.Uri, req.Source.Revision); err != nil {
		return nil, rpcerr.Invalid("%w", err)
	}
	canonical, err := value.Canonical(req.Value)
	if err != nil {
		return nil, rpcerr.Invalid("%w", err)
	}
	links := slices.Clone(req.Links)
	for _, link := range links {
		if len(link.GetRelation()) > maxNameLength || !relationName.MatchString(link.GetRelation()) {
			return nil, rpcerr.Invalid("%q is not a relation name", link.GetRelation())
		}
		if err := checkItem(link.GetItem()); err != nil {
			return nil, err
		}
	}
	// Order and repetition carry no meaning, so they must not make two equal
	// requests look different.
	slices.SortFunc(links, compareLinks)
	links = slices.CompactFunc(links, func(a, b *knowledgev1.Link) bool { return compareLinks(a, b) == 0 })
	return &knowledgev1.Version{
		Ref:   &knowledgev1.Ref{Item: req.Item, Version: req.Replaces + 1},
		Value: canonical,
		// A copy leaves out fields this program does not know. They are not
		// stored, so a repeated request would seem to differ by them.
		Source: &knowledgev1.Source{Uri: req.Source.Uri, Revision: req.Source.Revision},
		Links:  links,
	}, nil
}

func checkItem(name string) error {
	if len(name) > maxNameLength || !itemName.MatchString(name) {
		return rpcerr.Invalid("%q is not an item name: use a lower-case path like repository/denden/facts", name)
	}
	return nil
}

func compareLinks(a, b *knowledgev1.Link) int {
	if c := strings.Compare(a.Relation, b.Relation); c != 0 {
		return c
	}
	return strings.Compare(a.Item, b.Item)
}

// sameStatement reports whether two versions say the same thing from the same
// source.
func sameStatement(a, b *knowledgev1.Version) bool {
	return a != nil && proto.Equal(a.Ref, b.Ref) && proto.Equal(a.Source, b.Source) &&
		typeName(a.Value) == typeName(b.Value) && bytes.Equal(a.Value.Value, b.Value.Value) &&
		slices.EqualFunc(a.Links, b.Links, func(x, y *knowledgev1.Link) bool { return compareLinks(x, y) == 0 })
}

func typeName(v *anypb.Any) string { return string(v.MessageName()) }

func notFound(item string, version int32) error {
	if version == 0 {
		return connect.NewError(connect.CodeNotFound, fmt.Errorf("no item named %q", item))
	}
	return connect.NewError(connect.CodeNotFound, fmt.Errorf("%q has no version %d", item, version))
}
