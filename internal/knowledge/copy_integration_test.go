//go:build integration

package knowledge_test

import (
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/protobuf/types/known/anypb"

	knowledgev1 "github.com/davecarr1024/denden/gen/denden/knowledge/v1"
	"github.com/davecarr1024/denden/internal/knowledge"
	"github.com/davecarr1024/denden/internal/testkit/dbtest"
	"github.com/davecarr1024/denden/internal/testkit/knowledgetest"
	"github.com/davecarr1024/denden/internal/testkit/servertest"
)

// nothingSecret lets everything into a copy.
func nothingSecret([]byte) bool { return false }

// filled returns a store on a database of its own, with two items, one of them replaced.
func filled(t *testing.T) (knowledgetest.Store, *pgxpool.Pool) {
	t.Helper()
	pool := dbtest.New(t)
	store := knowledgetest.In(t, servertest.Start(t, dbtest.URL(pool)).Knowledge)
	store.Put(request("made-up", 0, "first <text> & ünïcode"))
	store.Put(request("made-up", 1, "second", link("about", "made-up/part"), link("about", "not/there/yet")))
	store.Put(request("made-up/part", 0, "part"))
	return store, pool
}

func copyTo(t *testing.T, pool *pgxpool.Pool, dir string, want int) {
	t.Helper()
	if got, err := knowledge.Copy(t.Context(), pool, dir, nothingSecret); err != nil || got != want {
		t.Fatalf("copied %d versions, %v; want %d", got, err, want)
	}
}

// rows returns all that Knowledge holds, as the database writes it.
func rows(t *testing.T, pool *pgxpool.Pool) string {
	t.Helper()
	var found string
	if err := pool.QueryRow(t.Context(), `SELECT concat(
		(SELECT string_agg(v::text, E'\n' ORDER BY v::text COLLATE "C") FROM versions v), E'\n',
		(SELECT string_agg(l::text, E'\n' ORDER BY l::text COLLATE "C") FROM links l))`).Scan(&found); err != nil {
		t.Fatal(err)
	}
	return found
}

func filesIn(t *testing.T, dir string) map[string]string {
	t.Helper()
	found := map[string]string{}
	err := filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		data, err := os.ReadFile(path)
		found[strings.TrimPrefix(path, dir+"/")] = string(data)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return found
}

func TestAnEmptyKnowledgeIsRestoredFromACopy(t *testing.T) {
	t.Parallel()
	store, original := filled(t)
	empty := request("made-up/empty", 0, "")
	empty.Value = &anypb.Any{TypeUrl: "type.googleapis.com/denden.knowledge.v1.Source"}
	store.Put(empty)
	// An item may have the name of a file.
	store.Put(request("contents.json", 0, "a file's name"))
	dir := t.TempDir()
	copyTo(t, original, dir, 5)
	fresh := dbtest.New(t)

	restored, err := knowledge.Restore(t.Context(), fresh, dir)

	if err != nil || restored != 5 {
		t.Fatalf("restored %d versions, %v; want 5", restored, err)
	}
	if got, want := rows(t, fresh), rows(t, original); got != want {
		t.Errorf("restored\n%s\nwant\n%s", got, want)
	}
	again := t.TempDir()
	copyTo(t, fresh, again, 5)
	if got, want := filesIn(t, again), filesIn(t, dir); !maps.Equal(got, want) {
		t.Errorf("a copy of what was restored is\n%v\nwant\n%v", got, want)
	}
	// Whoever wrote before goes on with the next version.
	later := knowledgetest.In(t, servertest.Start(t, dbtest.URL(fresh)).Knowledge)
	later.Expect("made-up", latest, "second")
	later.Put(request("made-up", 2, "third"))
	later.ExpectVersions("made-up", 3)
}

func TestALaterCopyOnlyAddsWhatIsNew(t *testing.T) {
	t.Parallel()
	store, pool := filled(t)
	dir := t.TempDir()
	copyTo(t, pool, dir, 3)
	before := filesIn(t, dir)
	copyTo(t, pool, dir, 3)
	if after := filesIn(t, dir); !maps.Equal(before, after) {
		t.Errorf("a second copy of the same changed\n%v\ninto\n%v", before, after)
	}
	store.Put(request("made-up/part", 1, "more"))

	copyTo(t, pool, dir, 4)

	after := filesIn(t, dir)
	var added []string
	for name := range after {
		if _, had := before[name]; !had {
			added = append(added, name)
		} else if name != "@contents" && after[name] != before[name] {
			t.Errorf("%s changed", name)
		}
	}
	slices.Sort(added)
	if want := []string{"made-up/part/@2.json", "made-up/part/@2.value"}; !slices.Equal(added, want) {
		t.Errorf("added %v, want %v", added, want)
	}
}

func TestACopyStopsAtWhatLooksLikeASecret(t *testing.T) {
	t.Parallel()
	for name, sent := range map[string]*knowledgev1.PutVersionRequest{
		"in the value":  request("leak", 0, "hunter2"),
		"in the source": {Item: "leak", Value: knowledgetest.Text("text"), Source: &knowledgev1.Source{Uri: "https://example.com/hunter2"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			store, pool := filled(t)
			store.Put(sent)
			dir := t.TempDir()

			_, err := knowledge.Copy(t.Context(), pool, dir, func(text []byte) bool { return strings.Contains(string(text), "hunter2") })

			if err == nil || !strings.Contains(err.Error(), "version 1 of leak holds what looks like a key") || strings.Contains(err.Error(), "hunter2") {
				t.Errorf("copy = %v, want the version named and not the secret", err)
			}
			for name, text := range filesIn(t, dir) {
				if name == "@contents" || strings.Contains(text, "hunter2") {
					t.Errorf("the copy has %s", name)
				}
			}
		})
	}
}

// The refusal is logged, so it does not repeat a name that is itself the secret.
func TestACopyDoesNotNameAnItemThatIsASecret(t *testing.T) {
	t.Parallel()
	store, pool := filled(t)
	store.Put(request("made-up/hunter2", 0, "text"))

	_, err := knowledge.Copy(t.Context(), pool, t.TempDir(), func(text []byte) bool { return strings.Contains(string(text), "hunter2") })

	if err == nil || !strings.Contains(err.Error(), "looks like a key or token") || strings.Contains(err.Error(), "hunter2") {
		t.Errorf("copy = %v, want a refusal without the name", err)
	}
}

func TestACopyIsFinishedOnlyWithAllThatWasRead(t *testing.T) {
	t.Parallel()
	_, pool := filled(t)
	for name, harm := range map[string]func(t *testing.T, dir, version string){
		"a version that went away": func(t *testing.T, dir, version string) { remove(t, dir, version+".json", version+".value") },
		"a value that changed":     func(t *testing.T, dir, version string) { change(t, dir, version+".value", []byte("other")) },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir, harmed := t.TempDir(), false
			// It is asked about each version before that is written, and so after the one before.
			meddle := func([]byte) bool {
				for file := range filesIn(t, dir) {
					if version, found := strings.CutSuffix(file, ".json"); found && !harmed {
						harm(t, dir, version)
						harmed = true
					}
				}
				return false
			}

			_, err := knowledge.Copy(t.Context(), pool, dir, meddle)

			if err == nil || !strings.Contains(err.Error(), "not those that were just written") {
				t.Errorf("copy = %v, want it refused", err)
			}
			if _, finished := filesIn(t, dir)["@contents"]; finished {
				t.Error("it says that it is finished")
			}
		})
	}
}

// What nobody has checked would be sent along.
func TestACopyLeavesWhatItDoesNotKnow(t *testing.T) {
	t.Parallel()
	_, pool := filled(t)
	for name, want := range map[string]string{
		"README.md":         "README.md, which is no part of a copy",
		"made-up/@9.value":  "made-up/@9.value, which is no part of a copy",
		"made-up/@contents": "made-up/@contents, which is no part of a copy",
	} {
		dir := t.TempDir()
		copyTo(t, pool, dir, 3)
		change(t, dir, name, nil)
		if _, err := knowledge.Copy(t.Context(), pool, dir, nothingSecret); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: copy = %v, want %q", name, err, want)
		}
	}
	dir := t.TempDir()
	const later = `{"format": 2}`
	change(t, dir, "@contents", []byte(later))
	if _, err := knowledge.Copy(t.Context(), pool, dir, nothingSecret); err == nil || !strings.Contains(err.Error(), "not of a format") {
		t.Errorf("a copy of a later version: %v", err)
	}
	if after := filesIn(t, dir); len(after) != 1 || after["@contents"] != later {
		t.Errorf("the copy of a later version became %v", after)
	}
}

// change does one thing to a file of a copy.
func change(t *testing.T, dir, name string, data []byte) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), data, 0o600); err != nil {
		t.Fatal(err)
	}
}

func remove(t *testing.T, dir string, names ...string) {
	t.Helper()
	for _, name := range names {
		if err := os.RemoveAll(filepath.Join(dir, name)); err != nil {
			t.Fatal(err)
		}
	}
}

func TestADamagedCopyRestoresNothing(t *testing.T) {
	t.Parallel()
	_, pool := filled(t)
	for name, test := range map[string]struct {
		damage func(t *testing.T, dir string)
		want   string
	}{
		"not finished":      {func(t *testing.T, dir string) { remove(t, dir, "@contents") }, "no finished copy"},
		"not JSON":          {func(t *testing.T, dir string) { change(t, dir, "@contents", []byte("{")) }, "not of a format"},
		"a later format":    {func(t *testing.T, dir string) { change(t, dir, "@contents", []byte(`{"format": 2}`)) }, "not of a format"},
		"a missing version": {func(t *testing.T, dir string) { remove(t, dir, "made-up/@1.json", "made-up/@1.value") }, "missing, added or changed"},
		"a value alone":     {func(t *testing.T, dir string) { remove(t, dir, "made-up/@1.json") }, "made-up/@1.value, which is no part of a copy"},
		"a value beside a folder": {func(t *testing.T, dir string) {
			remove(t, dir, "made-up/@1.json")
			if err := os.Mkdir(filepath.Join(dir, "made-up/@1.json"), 0o700); err != nil {
				t.Fatal(err)
			}
		}, "made-up/@1.value, which is no part of a copy"},
		"a missing value": {func(t *testing.T, dir string) { remove(t, dir, "made-up/@1.value") }, "no such file"},
		"a changed value": {func(t *testing.T, dir string) { change(t, dir, "made-up/@1.value", []byte("x")) }, "missing, added or changed"},
		"a wrong name": {func(t *testing.T, dir string) {
			change(t, dir, "made-up/@1.json", []byte(`{"item": "other", "version": 1}`))
		}, "does not describe"},
		"a broken version": {func(t *testing.T, dir string) { change(t, dir, "made-up/@1.json", []byte(`{`)) }, "does not describe"},
		"an unusable version": {func(t *testing.T, dir string) {
			change(t, dir, "made-up/@0.json", []byte(`{"item": "made-up", "version": 0}`))
			change(t, dir, "made-up/@0.value", nil)
		}, "made-up/@0: "},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir, fresh := t.TempDir(), dbtest.New(t)
			copyTo(t, pool, dir, 3)
			test.damage(t, dir)

			_, err := knowledge.Restore(t.Context(), fresh, dir)

			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Errorf("restore = %v, want %q", err, test.want)
			}
			if got := rows(t, fresh); strings.TrimSpace(got) != "" {
				t.Errorf("a refused restore left\n%s", got)
			}
			// All but what only the database refuses.
			if _, err := knowledge.Check(dir); name != "an unusable version" && (err == nil || !strings.Contains(err.Error(), test.want)) {
				t.Errorf("check = %v, want %q", err, test.want)
			}
		})
	}
}

func TestOnlyAnEmptyKnowledgeIsFilled(t *testing.T) {
	t.Parallel()
	_, pool := filled(t)
	dir, before := t.TempDir(), rows(t, pool)
	copyTo(t, pool, dir, 3)

	_, err := knowledge.Restore(t.Context(), pool, dir)

	if err == nil || !strings.Contains(err.Error(), "there are versions already") {
		t.Errorf("restore = %v, want it refused", err)
	}
	if after := rows(t, pool); after != before {
		t.Errorf("a refused restore left\n%s\nwant\n%s", after, before)
	}
}

// Den could have been restored to an earlier day, or be another one.
func TestACopyNeverLosesWhatItHas(t *testing.T) {
	t.Parallel()
	_, pool := filled(t)
	other := dbtest.New(t)
	store := knowledgetest.In(t, servertest.Start(t, dbtest.URL(other)).Knowledge)
	for _, step := range []struct {
		put  *knowledgev1.PutVersionRequest
		want string
	}{
		{nil, "the copy has made-up/@1, which Knowledge does not"},
		{request("made-up", 0, "something else"), "the copy has another made-up/@1"},
	} {
		if step.put != nil {
			store.Put(step.put)
		}
		dir := t.TempDir()
		copyTo(t, pool, dir, 3)
		before := filesIn(t, dir)

		_, err := knowledge.Copy(t.Context(), other, dir, nothingSecret)

		if err == nil || !strings.Contains(err.Error(), step.want) {
			t.Errorf("copy = %v, want %q", err, step.want)
		}
		if got := knowledge.ProblemOf(err); got != knowledge.VersionsLost {
			t.Errorf("the problem is %q", got)
		}
		if after := filesIn(t, dir); !maps.Equal(before, after) {
			t.Errorf("the copy became\n%v\nwant\n%v", after, before)
		}
	}
}

func TestACopySaysWhatItCannotReadOrWrite(t *testing.T) {
	t.Parallel()
	_, pool := filled(t)
	expect := func(what, want string, err error) {
		t.Helper()
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %q", what, err, want)
		}
	}
	missing := filepath.Join(t.TempDir(), "missing")
	_, err := knowledge.Copy(t.Context(), pool, missing, nothingSecret)
	expect("copy to no directory", "missing", err)
	_, err = knowledge.Restore(t.Context(), pool, missing)
	expect("restore from no directory", "missing", err)
	_, err = knowledge.Check(missing)
	expect("check of no directory", "missing", err)

	for name, block := range map[string]string{
		"a file in place of a directory":         "made-up",
		"a directory in place of a value":        "made-up/@1.value/x",
		"a directory in place of the unfinished": "@unfinished/x",
	} {
		dir := t.TempDir()
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, block)), 0o700); err != nil {
			t.Fatal(err)
		}
		change(t, dir, block, nil)
		_, err := knowledge.Copy(t.Context(), pool, dir, nothingSecret)
		expect(name, "directory", err)
	}

	dir := t.TempDir()
	copyTo(t, pool, dir, 3)
	change(t, dir, "made-up/@9.json", []byte("{"))
	_, err = knowledge.Copy(t.Context(), pool, dir, nothingSecret)
	expect("a strange file", "no such file", err)

	_, err = knowledge.Copy(t.Context(), dbtest.Breaking(t, pool, "FROM versions v"), t.TempDir(), nothingSecret)
	expect("copy without the database", "copy Knowledge: ", err)
	remove(t, dir, "made-up/@9.json")
	for _, text := range []string{"LOCK TABLE", "SELECT EXISTS", "INSERT INTO versions"} {
		_, err = knowledge.Restore(t.Context(), dbtest.Breaking(t, dbtest.New(t), text), dir)
		expect("restore with a broken "+text, "restore Knowledge: ", err)
	}
}
