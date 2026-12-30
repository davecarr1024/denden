//go:build integration

package scheduler_test

import (
	"context"
	"slices"
	"strings"
	"sync"
	"testing"

	"connectrpc.com/connect"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/protobuf/proto"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/testkit/dbtest"
	tt "github.com/davecarr1024/denden/internal/testkit/tasktest"
)

// fetches notes whose records a server fetches for its readings.
type fetches struct {
	mu  sync.Mutex
	ids []string
}

// TraceQueryStart implements pgx.QueryTracer.
func (f *fetches) TraceQueryStart(ctx context.Context, _ *pgx.Conn, data pgx.TraceQueryStartData) context.Context {
	if strings.Contains(data.SQL, "SELECT id, record FROM tasks") {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.ids = append(f.ids, data.Args[0].([]string)...)
	}
	return ctx
}

// TraceQueryEnd implements pgx.QueryTracer.
func (*fetches) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

// expect checks which records were fetched since the last call.
func (f *fetches) expect(t *testing.T, want ...string) {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	slices.Sort(f.ids)
	if !slices.Equal(f.ids, want) {
		t.Errorf("fetched %q, want %q", f.ids, want)
	}
	f.ids = nil
}

// watching returns another scheduler on the same database, and what it fetches.
func watching(t *testing.T, pool *pgxpool.Pool, settings map[string]string) (server, *fetches) {
	t.Helper()
	noted := &fetches{}
	config := pool.Config()
	config.ConnConfig.Tracer = noted
	for name, value := range settings {
		config.ConnConfig.RuntimeParams[name] = value
	}
	watched, err := pgxpool.NewWithConfig(context.Background(), config)
	if err != nil {
		t.Fatalf("open a watched pool: %v", err)
	}
	t.Cleanup(watched.Close)
	return serve(t, watched, lease), noted
}

func (s server) listed(request *taskv1.ListRequest) []*taskv1.Task {
	s.t.Helper()
	response, err := s.List(s.t.Context(), connect.NewRequest(request))
	if err != nil {
		s.t.Fatalf("list {%v}: %v", request, err)
	}
	return response.Msg.Tasks
}

func TestASecondReadingFetchesNoRecordAgain(t *testing.T) {
	t.Parallel()
	left, _ := start(t)
	left.submit("b", tt.Look("rail"))
	left.submit("a", tt.Look("sea"))
	reader, noted := watching(t, left.pool, nil)

	first := reader.listed(&taskv1.ListRequest{Roots: true})
	noted.expect(t, "a", "b")
	again := reader.listed(&taskv1.ListRequest{Roots: true})
	reader.get("a")
	reader.listed(&taskv1.ListRequest{Root: "b"})
	noted.expect(t)

	same := func(a, b *taskv1.Task) bool { return proto.Equal(a, b) }
	if !slices.EqualFunc(first, again, same) || len(again) != 2 || again[0].Id != "b" {
		t.Errorf("read {%v} and then {%v}, want b and a both times", first, again)
	}
	if got := reader.list(&taskv1.ListRequest{Roots: true, Limit: 1}); !slices.Equal(got, []string{"b"}) {
		t.Errorf("listed %q, want only the oldest", got)
	}
}

func TestATaskChangedByAnotherServerIsReadAnew(t *testing.T) {
	t.Parallel()
	left, right := start(t)
	left.submit("job", tt.Look("rail"))
	left.submit("other", tt.Look("sea"))
	reader, noted := watching(t, left.pool, nil)
	reader.listed(&taskv1.ListRequest{Roots: true})
	noted.expect(t, "job", "other")

	if err := right.tryCancel("job"); err != nil {
		t.Fatal(err)
	}

	got := reader.listed(&taskv1.ListRequest{Roots: true})
	noted.expect(t, "job")
	if len(got) != 2 || got[0].State != taskv1.State_STATE_CANCELLED || got[1].Id != "other" {
		t.Errorf("read {%v}, want the cancelled job and the other", got)
	}
}

func TestACallerWhoChangesAnAnswerChangesNoLaterOne(t *testing.T) {
	t.Parallel()
	left, _ := start(t)
	left.submit("job", tt.Look("rail"))
	first := left.get("job")
	want := proto.CloneOf(first)

	// Once as fetched, and once as kept.
	for _, answer := range []*taskv1.Task{first, left.get("job")} {
		answer.Id = "changed"
		answer.Input.Value[0]++
		if got := left.get("job"); !proto.Equal(got, want) {
			t.Errorf("read {%v}, want {%v}", got, want)
		}
	}
}

func TestWhatIsKeptHasALimit(t *testing.T) {
	t.Parallel()
	left, _ := start(t)
	for _, key := range []string{"a", "b", "c"} {
		left.submit(key, tt.Look(key))
	}
	var all int
	if err := left.pool.QueryRow(t.Context(), "SELECT sum(octet_length(record)) FROM tasks").Scan(&all); err != nil {
		t.Fatal(err)
	}
	reader, noted := watching(t, left.pool, nil)
	reader.KeepAtMost(all - 1)

	for _, id := range []string{"a", "b", "a", "c"} {
		reader.get(id)
	}
	noted.expect(t, "a", "b", "c")
	if kept := reader.KeptBytes(); kept == 0 || kept >= all {
		t.Errorf("keeps %d bytes, want some, but fewer than %d", kept, all)
	}
	// The one used longest ago is gone, and no other.
	reader.get("a")
	reader.get("c")
	noted.expect(t)
	reader.get("b")
	noted.expect(t, "b")

	small, noted := watching(t, left.pool, nil)
	small.KeepAtMost(1)
	small.get("a")
	small.get("a")
	noted.expect(t, "a", "a")
	if kept := small.KeptBytes(); kept != 0 {
		t.Errorf("keeps %d bytes of a record that is over the limit", kept)
	}
}

func TestAListOfEverythingKeepsNothing(t *testing.T) {
	t.Parallel()
	left, right := start(t)
	left.submit("job", tt.Look("rail"))
	left.submit("other", tt.Look("sea"))
	reader, noted := watching(t, left.pool, nil)
	reader.get("job")
	noted.expect(t, "job")
	kept := reader.KeptBytes()

	for _, request := range []*taskv1.ListRequest{
		{}, {State: taskv1.State_STATE_READY}, {LastChangedFirst: true, Limit: 2000},
	} {
		if got := reader.listed(request); len(got) != 2 {
			t.Errorf("listed {%v}, want both tasks", got)
		}
	}
	noted.expect(t)
	if got := reader.KeptBytes(); got != kept {
		t.Errorf("keeps %d bytes, want %d as before", got, kept)
	}
	reader.get("job")
	noted.expect(t)
	reader.get("other")
	noted.expect(t, "other")

	// Nor does it show what is kept.
	if err := right.tryCancel("job"); err != nil {
		t.Fatal(err)
	}
	if got := reader.listed(&taskv1.ListRequest{}); got[0].State != taskv1.State_STATE_CANCELLED {
		t.Errorf("listed {%v}, want the job cancelled", got[0])
	}
}

// A test cannot start PostgreSQL anew, so its server asks a function of the
// test for the time of the start.
func TestARecordFromBeforeANewStartOfPostgreSQLIsNotFound(t *testing.T) {
	t.Parallel()
	left, _ := start(t)
	left.submit("job", tt.Look("rail"))
	startedAt := func(day string) {
		t.Helper()
		if _, err := left.pool.Exec(t.Context(), `CREATE OR REPLACE FUNCTION public.pg_postmaster_start_time()
			RETURNS timestamptz LANGUAGE sql AS $$ SELECT timestamptz '`+day+`' $$`); err != nil {
			t.Fatal(err)
		}
	}
	startedAt("2000-01-01")
	reader, noted := watching(t, left.pool, map[string]string{"search_path": "public, pg_catalog"})
	reader.get("job")
	reader.get("job")
	noted.expect(t, "job")

	startedAt("2000-01-02")

	reader.get("job")
	noted.expect(t, "job")
}

func TestReadingsAtTheSameTimeAgree(t *testing.T) {
	t.Parallel()
	left, _ := start(t)
	keys := []string{"a", "b", "c", "d"}
	for _, key := range keys {
		left.submit(key, tt.Look(key))
	}
	reader, _ := watching(t, left.pool, nil)
	reader.KeepAtMost(300) // Small, so that records are dropped meanwhile.

	var readings sync.WaitGroup
	for range 8 {
		readings.Go(func() {
			for range 10 {
				response, err := reader.List(t.Context(), connect.NewRequest(&taskv1.ListRequest{Roots: true}))
				if err != nil {
					t.Error(err)
					return
				}
				var ids []string
				for _, read := range response.Msg.Tasks {
					ids = append(ids, read.Id)
				}
				if !slices.Equal(ids, keys) {
					t.Errorf("read %q, want %q", ids, keys)
				}
			}
		})
	}
	readings.Wait()

	if kept := reader.KeptBytes(); kept > 300 {
		t.Errorf("keeps %d bytes, want at most 300", kept)
	}
}

func TestAReadingThatFailsKeepsNothing(t *testing.T) {
	t.Parallel()
	left, _ := start(t)
	left.submit("job", tt.Look("rail"))
	request := connect.NewRequest(&taskv1.GetRequest{Id: "job"})
	for _, statement := range []string{"SELECT id, xmin FROM tasks", "SELECT id, record FROM tasks"} {
		broken := serve(t, dbtest.Breaking(t, left.pool, statement), lease)
		_, err := broken.Get(t.Context(), request)
		broken.expectHiddenFailure("get", err, "load tasks", "canceled")
	}

	if _, err := left.pool.Exec(t.Context(), `UPDATE tasks SET record = '\xff'`); err != nil {
		t.Fatal(err)
	}
	_, err := left.Get(t.Context(), request)

	left.expectHiddenFailure("get", err, "load tasks")
	if kept := left.KeptBytes(); kept != 0 {
		t.Errorf("keeps %d bytes of a record that cannot be read", kept)
	}
}
