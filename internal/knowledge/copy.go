package knowledge

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/davecarr1024/denden/internal/postgres"
)

// A copy is a directory with two files for each version of each item, and one that says
// what the whole holds. A version never changes, so a later copy into the same directory
// only adds files, and Git stores little for it. The names of items have no @, so no item
// can have the name of a file.
const (
	copyFormat   = 1
	contentsFile = "@contents"
	statedSuffix = ".json"  // everything about a version but its value
	valueSuffix  = ".value" // its value, byte for byte
	unfinished   = "@unfinished"
)

// contents says what a finished copy holds.
type contents struct {
	Format   int    `json:"format"`
	Versions int    `json:"versions"`
	SHA256   string `json:"sha256"`
}

// stated is what a copy says about one version, beside its value.
type stated struct {
	Item           string       `json:"item"`
	Version        int32        `json:"version"`
	Type           string       `json:"type"`
	SourceURI      string       `json:"sourceUri"`
	SourceRevision string       `json:"sourceRevision"`
	RecordedAt     time.Time    `json:"recordedAt"`
	Links          []statedLink `json:"links"`
}

type statedLink struct {
	Relation string `json:"relation"`
	Item     string `json:"item"`
}

// Copy writes everything that Knowledge holds at one moment into a directory, and returns how
// many versions that is. A directory with an earlier copy only gains what is new. Copy fails,
// and names the version, if a text holds what secret recognizes, or if the directory holds
// anything that Knowledge does not: it never replaces or removes a version.
func Copy(ctx context.Context, pool *pgxpool.Pool, dir string, secret func([]byte) bool) (int, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return 0, err
	}
	defer func() { _ = root.Close() }()
	copied := map[string]bool{}
	err = postgres.Read(ctx, pool, func(tx pgx.Tx, _ time.Time) error {
		// Query reports its own failure through the rows it returns.
		rows, _ := tx.Query(ctx, `
			SELECT v.item, v.version, v.type, v.value, v.source_uri, v.source_revision, v.recorded_at,
				ARRAY(SELECT relation FROM links l WHERE (l.item, l.version) = (v.item, v.version) ORDER BY relation COLLATE "C", target COLLATE "C"),
				ARRAY(SELECT target FROM links l WHERE (l.item, l.version) = (v.item, v.version) ORDER BY relation COLLATE "C", target COLLATE "C")
			FROM versions v`)
		var s stated
		var value []byte
		var relations, targets []string
		_, err := pgx.ForEachRow(rows, []any{&s.Item, &s.Version, &s.Type, &value, &s.SourceURI, &s.SourceRevision, &s.RecordedAt, &relations, &targets}, func() error {
			s.RecordedAt = s.RecordedAt.UTC()
			s.Links = make([]statedLink, len(relations))
			for i := range relations {
				s.Links[i] = statedLink{Relation: relations[i], Item: targets[i]}
			}
			statement := encode(s)
			if secret(statement) || secret(value) {
				return fmt.Errorf("%s holds what looks like a key or token, so nothing more is copied", versionName(s.Item, s.Version))
			}
			name := fileName(s.Item, s.Version)
			copied[name] = true
			return errors.Join(add(root, name+valueSuffix, value), add(root, name+statedSuffix, statement))
		})
		return err
	})
	if err != nil {
		return 0, fmt.Errorf("copy Knowledge: %w", err)
	}
	held, sum, err := readCopy(root, func(stated, []byte) error { return nil })
	if err != nil {
		return 0, err
	}
	for _, name := range held {
		if !copied[name] {
			return 0, fmt.Errorf("the copy has %s, which Knowledge does not: use an empty directory if that is right", name)
		}
	}
	return len(held), replace(root, contentsFile, encode(contents{Format: copyFormat, Versions: len(held), SHA256: sum}))
}

// Restore fills an empty Knowledge from a finished copy, with the times at which each version
// was first recorded, and returns how many versions that is. It takes all of it or nothing.
func Restore(ctx context.Context, pool *pgxpool.Pool, dir string) (int, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return 0, err
	}
	defer func() { _ = root.Close() }()
	encoded, err := root.ReadFile(contentsFile)
	if err != nil {
		return 0, fmt.Errorf("this is no finished copy: %w", err)
	}
	var want contents
	if err := json.Unmarshal(encoded, &want); err != nil || want.Format != copyFormat {
		return 0, fmt.Errorf("%s is not of a format that this version reads", contentsFile)
	}
	err = pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		// Nobody may write a version while this one looks and fills.
		if _, err := tx.Exec(ctx, "LOCK TABLE versions IN EXCLUSIVE MODE"); err != nil {
			return err
		}
		var used bool
		if err := tx.QueryRow(ctx, "SELECT EXISTS (SELECT FROM versions)").Scan(&used); err != nil {
			return err
		}
		if used {
			return errors.New("there are versions already, and a copy only fills an empty Knowledge")
		}
		held, sum, err := readCopy(root, func(s stated, value []byte) error {
			relations, targets := make([]string, len(s.Links)), make([]string, len(s.Links))
			for i, link := range s.Links {
				relations[i], targets[i] = link.Relation, link.Item
			}
			_, err := tx.Exec(ctx, `
				WITH added AS (
					INSERT INTO versions (item, version, type, value, source_uri, source_revision, recorded_at)
					VALUES ($1, $2, $3, $4, $5, $6, $7)
				)
				INSERT INTO links (item, version, relation, target)
				SELECT $1, $2, link.relation, link.target FROM unnest($8::text[], $9::text[]) AS link (relation, target)`,
				s.Item, s.Version, s.Type, value, s.SourceURI, s.SourceRevision, s.RecordedAt, relations, targets)
			return err
		})
		if err == nil && (len(held) != want.Versions || sum != want.SHA256) {
			err = fmt.Errorf("the files are not those that %s describes: some are missing, added or changed", contentsFile)
		}
		return err
	})
	if err != nil {
		return 0, fmt.Errorf("restore Knowledge: %w", err)
	}
	return want.Versions, nil
}

// readCopy gives each version in a copy to use, and returns the names of all, in order, and a
// hash over all that they hold.
func readCopy(root *os.Root, use func(stated, []byte) error) ([]string, string, error) {
	var names []string
	unread := fs.WalkDir(root.FS(), ".", func(file string, _ fs.DirEntry, err error) error {
		if err == nil && strings.HasPrefix(path.Base(file), "@") && strings.HasSuffix(file, statedSuffix) {
			names = append(names, strings.TrimSuffix(file, statedSuffix))
		}
		return err
	})
	slices.Sort(names)
	whole := sha256.New()
	for _, name := range names {
		statement, stateErr := root.ReadFile(name + statedSuffix)
		value, valueErr := root.ReadFile(name + valueSuffix)
		if err := errors.Join(stateErr, valueErr); err != nil {
			return nil, "", err
		}
		var s stated
		if err := json.Unmarshal(statement, &s); err != nil || fileName(s.Item, s.Version) != name {
			return nil, "", fmt.Errorf("%s does not describe the version that it is named after", name+statedSuffix)
		}
		if err := use(s, value); err != nil {
			return nil, "", fmt.Errorf("%s: %w", name, err)
		}
		// The lengths keep two different copies from looking alike.
		_, _ = fmt.Fprintf(whole, "%d %d\n", len(statement), len(value))
		_, _ = whole.Write(statement)
		_, _ = whole.Write(value)
	}
	return names, hex.EncodeToString(whole.Sum(nil)), unread
}

// add writes a file that a copy does not have yet, and refuses to change one that it has.
func add(root *os.Root, name string, data []byte) error {
	held, err := root.ReadFile(name)
	switch {
	case err == nil && bytes.Equal(held, data):
		return nil
	case err == nil:
		return fmt.Errorf("the copy has another %s: a version never changes, so one of the two is wrong", name)
	case !errors.Is(err, fs.ErrNotExist):
		return err
	}
	return errors.Join(root.MkdirAll(path.Dir(name), 0o700), replace(root, name, data))
}

// replace writes a file whole or not at all, also if the machine stops in between.
func replace(root *os.Root, name string, data []byte) error {
	file, err := root.OpenFile(unfinished, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	_, err = file.Write(data)
	if err = errors.Join(err, file.Sync(), file.Close()); err == nil {
		err = root.Rename(unfinished, name)
	}
	return err
}

// encode writes what a copy says as JSON that is the same each time.
func encode(what any) []byte {
	// Strings, numbers and times within PostgreSQL's range of years can always be written.
	encoded, _ := json.MarshalIndent(what, "", "  ")
	return append(encoded, '\n')
}

func fileName(item string, version int32) string {
	return item + "/@" + strconv.Itoa(int(version))
}

func versionName(item string, version int32) string {
	return fmt.Sprintf("version %d of %s", version, item)
}
