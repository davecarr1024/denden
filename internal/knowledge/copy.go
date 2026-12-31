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
	"maps"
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
//
// A copy that is cut off after it has added something leaves a directory that Restore refuses
// until the next copy finishes. So whoever sends copies keeps each finished one, as
// scripts/den.sh does in Git. Only one may work in a directory at a time: scripts/den.sh has a
// lock for that.
func Copy(ctx context.Context, pool *pgxpool.Pool, dir string, secret func([]byte) bool) (int, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return 0, err
	}
	defer func() { _ = root.Close() }()
	// Another version's copy is not to be replaced.
	if _, err := readContents(root); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return 0, err
	}
	copied := map[string]string{}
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
			if secret([]byte(s.Item)) {
				return refusal{SecretFound, errors.New("the name of an item holds what looks like a key or token, so nothing more is copied")}
			}
			statement := encode(s)
			if secret(statement) || secret(value) {
				return refusal{SecretFound, fmt.Errorf("%s holds what looks like a key or token, so nothing more is copied", versionName(s.Item, s.Version))}
			}
			name := fileName(s.Item, s.Version)
			copied[name] = digest(statement, value)
			return errors.Join(add(root, name+valueSuffix, value), add(root, name+statedSuffix, statement))
		})
		return err
	})
	if err != nil {
		return 0, fmt.Errorf("copy Knowledge: %w", err)
	}
	held, err := readCopy(root, func(stated, []byte) error { return nil })
	if err != nil {
		return 0, err
	}
	for _, name := range slices.Sorted(maps.Keys(held)) {
		if copied[name] == "" {
			return 0, refusal{VersionsLost, fmt.Errorf("the copy has %s, which Knowledge does not: use an empty directory if that is right", name)}
		}
	}
	if !maps.Equal(held, copied) {
		return 0, errors.New("the files are not those that were just written: something else changes the directory")
	}
	return len(copied), replace(root, contentsFile, encode(contentsOf(copied)))
}

// Restore fills an empty Knowledge from a finished copy, with the times at which each version
// was first recorded, and returns how many versions that is. It takes all of it or nothing.
func Restore(ctx context.Context, pool *pgxpool.Pool, dir string) (int, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return 0, err
	}
	defer func() { _ = root.Close() }()
	var want int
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
		var err error
		want, err = readWhole(root, func(s stated, value []byte) error {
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
		return err
	})
	if err != nil {
		return 0, fmt.Errorf("restore Knowledge: %w", err)
	}
	return want, nil
}

// Check returns how many versions a finished copy holds, if it is whole and this version could
// restore from it.
func Check(dir string) (int, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return 0, err
	}
	defer func() { _ = root.Close() }()
	return readWhole(root, func(stated, []byte) error { return nil })
}

// readWhole gives each version of a finished copy to use, and returns how many there are. It
// fails unless the files are all that the copy says it holds.
func readWhole(root *os.Root, use func(stated, []byte) error) (int, error) {
	want, err := readContents(root)
	if err != nil {
		return 0, fmt.Errorf("this is no finished copy: %w", err)
	}
	held, err := readCopy(root, use)
	if err == nil && contentsOf(held) != want {
		err = refusal{PlaceChanged, fmt.Errorf("the files are not those that %s describes: some are missing, added or changed", contentsFile)}
	}
	return len(held), err
}

// readContents reads what a finished copy holds, if this version knows its format.
func readContents(root *os.Root) (contents, error) {
	encoded, err := root.ReadFile(contentsFile)
	if err != nil {
		return contents{}, err
	}
	var held contents
	if err := json.Unmarshal(encoded, &held); err != nil || held.Format != copyFormat {
		return contents{}, refusal{PlaceChanged, fmt.Errorf("%s is not of a format that this version reads", contentsFile)}
	}
	return held, nil
}

// contentsOf sums up versions, given the digest of each by the name of its files.
func contentsOf(versions map[string]string) contents {
	whole := sha256.New()
	for _, name := range slices.Sorted(maps.Keys(versions)) {
		_, _ = fmt.Fprintln(whole, name, versions[name])
	}
	return contents{Format: copyFormat, Versions: len(versions), SHA256: hex.EncodeToString(whole.Sum(nil))}
}

func digest(statement, value []byte) string {
	whole := sha256.New()
	// The length keeps two different versions from looking alike.
	_, _ = fmt.Fprintln(whole, len(statement))
	_, _ = whole.Write(statement)
	_, _ = whole.Write(value)
	return hex.EncodeToString(whole.Sum(nil))
}

// readCopy gives each version in a copy to use, and returns the digest of each by the name of
// its files. It refuses a file that is no part of a copy, which nobody has checked.
func readCopy(root *os.Root, use func(stated, []byte) error) (map[string]string, error) {
	versions := map[string]string{}
	err := fs.WalkDir(root.FS(), ".", func(file string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || file == contentsFile || file == unfinished {
			return err
		}
		name, isStatement := strings.CutSuffix(file, statedSuffix)
		if !isStatement || !entry.Type().IsRegular() {
			name, isValue := strings.CutSuffix(file, valueSuffix)
			beside, err := root.Lstat(name + statedSuffix)
			// A folder there is no statement, and then nobody would read this.
			if !isValue || !entry.Type().IsRegular() || err != nil || !beside.Mode().IsRegular() {
				return refusal{PlaceChanged, fmt.Errorf("the directory has %s, which is no part of a copy", file)}
			}
			return nil // It is read with its statement.
		}
		statement, stateErr := root.ReadFile(file)
		value, valueErr := root.ReadFile(name + valueSuffix)
		if err := errors.Join(stateErr, valueErr); err != nil {
			return err
		}
		var s stated
		if err := json.Unmarshal(statement, &s); err != nil || fileName(s.Item, s.Version) != name {
			return refusal{PlaceChanged, fmt.Errorf("%s does not describe the version that it is named after", file)}
		}
		if err := use(s, value); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		versions[name] = digest(statement, value)
		return nil
	})
	return versions, err
}

// add writes a file that a copy does not have yet, and refuses to change one that it has.
func add(root *os.Root, name string, data []byte) error {
	held, err := root.ReadFile(name)
	switch {
	case err == nil && bytes.Equal(held, data):
		return nil
	case err == nil:
		return refusal{VersionsLost, fmt.Errorf("the copy has another %s: a version never changes, so one of the two is wrong", name)}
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
