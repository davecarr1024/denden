package dbtest

import (
	"context"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/davecarr1024/denden/internal/testkit/eventually"
)

const pauseLimit = 30 * time.Second

// Another returns a second pool on the same database, as another server would
// have. It is closed when the test ends.
func Another(t testing.TB, pool *pgxpool.Pool) *pgxpool.Pool {
	t.Helper()
	return traced(t, pool, nil)
}

// Breaking returns a second pool on the same database, on which every statement
// that contains the text fails. Beginning and ending a transaction are the
// statements "begin" and "commit".
func Breaking(t testing.TB, pool *pgxpool.Pool, text string) *pgxpool.Pool {
	t.Helper()
	return traced(t, pool, breaker(text))
}

// Counting returns a second pool on the same database, and how many statements
// that contain the text have started on it.
func Counting(t testing.TB, pool *pgxpool.Pool, text string) (*pgxpool.Pool, func() int) {
	t.Helper()
	c := &counter{text: text}
	return traced(t, pool, c), func() int { return int(c.started.Load()) }
}

// Pausing returns a second pool on the same database. The first statement on it
// that contains the text is followed by a pause, during which its transaction
// keeps its locks. The pause ends with the test, if not before.
func Pausing(t testing.TB, pool *pgxpool.Pool, text string) (*pgxpool.Pool, *Pause) {
	t.Helper()
	p := &Pause{t: t, text: text, reached: make(chan struct{}), ended: make(chan struct{})}
	paused := traced(t, pool, p)
	// This runs before the pool is closed, which waits for its connections.
	t.Cleanup(p.End)
	return paused, p
}

func traced(t testing.TB, pool *pgxpool.Pool, tracer pgx.QueryTracer) *pgxpool.Pool {
	t.Helper()
	config := pool.Config()
	config.ConnConfig.Tracer = tracer
	second, err := pgxpool.NewWithConfig(context.Background(), config)
	if err != nil {
		t.Fatalf("open a second pool: %v", err)
	}
	t.Cleanup(second.Close)
	return second
}

// breaker is the text of the statements to break.
type breaker string

// TraceQueryStart implements pgx.QueryTracer.
func (b breaker) TraceQueryStart(ctx context.Context, _ *pgx.Conn, data pgx.TraceQueryStartData) context.Context {
	if !strings.Contains(data.SQL, string(b)) {
		return ctx
	}
	ended, end := context.WithCancel(ctx)
	end()
	return ended
}

// TraceQueryEnd implements pgx.QueryTracer.
func (breaker) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

// Pause holds up one statement, so that a test can act at that moment.
type Pause struct {
	t       testing.TB
	text    string
	used    atomic.Bool
	reached chan struct{}
	ended   chan struct{}
	end     sync.Once
}

// Wait returns once the statement has run and the pause has begun.
func (p *Pause) Wait() {
	p.t.Helper()
	eventually.Receive(p.t, pauseLimit, "a pause after "+p.text, p.reached)
}

// End lets the paused code continue. Ending twice is harmless.
func (p *Pause) End() { p.end.Do(func() { close(p.ended) }) }

type pauseHere struct{}

// TraceQueryStart implements pgx.QueryTracer.
func (p *Pause) TraceQueryStart(ctx context.Context, _ *pgx.Conn, data pgx.TraceQueryStartData) context.Context {
	return context.WithValue(ctx, pauseHere{}, strings.Contains(data.SQL, p.text))
}

// TraceQueryEnd implements pgx.QueryTracer.
func (p *Pause) TraceQueryEnd(ctx context.Context, _ *pgx.Conn, _ pgx.TraceQueryEndData) {
	if ctx.Value(pauseHere{}) == true && p.used.CompareAndSwap(false, true) {
		close(p.reached)
		<-p.ended
	}
}

type counter struct {
	text    string
	started atomic.Int32
}

// TraceQueryStart implements pgx.QueryTracer.
func (c *counter) TraceQueryStart(ctx context.Context, _ *pgx.Conn, data pgx.TraceQueryStartData) context.Context {
	if strings.Contains(data.SQL, c.text) {
		c.started.Add(1)
	}
	return ctx
}

// TraceQueryEnd implements pgx.QueryTracer.
func (*counter) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}
