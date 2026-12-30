// Package trouble notices states that are wrong, and keeps each as a case while
// it lasts.
package trouble

import (
	"context"
	"fmt"
	"html/template"
	"log/slog"
	"net/http"
	"time"

	"connectrpc.com/connect"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/gen/denden/task/v1/taskv1connect"
)

const (
	// Path is the page that lists the cases.
	Path = "/trouble"
	// Prefix starts the name of a case that is to be told.
	Prefix = "trouble:"
	// looked bounds the tasks that one look reads, the latest changed first.
	looked = 2000
	// gap is how long a case may be missing and still have lasted. A task that is
	// taken and soon waits again has not moved.
	gap = "3 minutes"
	// forgotten is how long a case must be gone before it can be told again.
	forgotten = "30 minutes"
)

// Service finds and keeps the cases.
type Service struct {
	pool    *pgxpool.Pool
	tasks   taskv1connect.TaskServiceClient
	stopped func(context.Context) (bool, error)
	log     *slog.Logger
}

// New returns a service that looks at the tasks.
func New(pool *pgxpool.Pool, tasks taskv1connect.TaskServiceClient, stopped func(context.Context) (bool, error), log *slog.Logger) *Service {
	return &Service{pool: pool, tasks: tasks, stopped: stopped, log: log}
}

// Watch looks again and again until ctx ends. A failure stops nothing else.
func (s *Service) Watch(ctx context.Context, every time.Duration) {
	ticker := time.NewTicker(every)
	defer ticker.Stop()
	for {
		if err := s.Look(ctx); err != nil && ctx.Err() == nil {
			s.log.WarnContext(ctx, "trouble: a look failed", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// Look finds what is wrong now, and forgets what has been gone for a while.
func (s *Service) Look(ctx context.Context) error {
	stopped, err := s.stopped(ctx)
	if err != nil {
		return err
	}
	var tasks []*taskv1.Task
	var now time.Time
	seen := map[string]bool{}
	for _, which := range []*taskv1.ListRequest{
		{LastChangedFirst: true, Limit: looked},
		{State: taskv1.State_STATE_READY}, // One can wait for long with nothing changing.
	} {
		listed, err := s.tasks.List(ctx, connect.NewRequest(which))
		if err != nil {
			return fmt.Errorf("list tasks: %w", err)
		}
		now = listed.Msg.ReadAt.AsTime()
		for _, t := range listed.Msg.Tasks {
			if !seen[t.Id] {
				seen[t.Id] = true
				tasks = append(tasks, t)
			}
		}
	}
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		for _, c := range Find(tasks, now, stopped) {
			if _, err := tx.Exec(ctx, `
				INSERT INTO troubles (key, title, task, hold, found_at, since, seen_at)
				VALUES ($1, $2, $3, make_interval(secs => $4), $5, $5, $5)
				ON CONFLICT (key) DO UPDATE SET title = excluded.title, task = excluded.task, seen_at = excluded.seen_at,
					since = CASE WHEN excluded.seen_at - troubles.seen_at > $6::interval THEN excluded.seen_at ELSE troubles.since END`,
				c.Key, c.Title, c.Task, c.Hold.Seconds(), now, gap); err != nil {
				return fmt.Errorf("keep a case: %w", err)
			}
		}
		if _, err := tx.Exec(ctx, "DELETE FROM troubles WHERE seen_at < $1::timestamptz - $2::interval", now, forgotten); err != nil {
			return fmt.Errorf("forget old cases: %w", err)
		}
		return nil
	})
}

// open selects the cases that have lasted and are still found.
const open = `SELECT key, title, task, found_at FROM troubles
	WHERE seen_at - since >= hold AND seen_at > now() - $1::interval
	ORDER BY found_at DESC, key`

type row struct {
	Key, Title, Task string
	FoundAt          time.Time
}

func (s *Service) rows(ctx context.Context) ([]row, error) {
	// Query reports its own failure through the rows it returns.
	found, _ := s.pool.Query(ctx, open, gap)
	rows, err := pgx.CollectRows(found, pgx.RowToStructByPos[row])
	if err != nil {
		return nil, fmt.Errorf("read the cases: %w", err)
	}
	return rows, nil
}

// ToTell names the cases that are to be told about. A name stands for one time that
// a case happened, so whoever tells each name once tells each case once.
func (s *Service) ToTell(ctx context.Context) ([]string, error) {
	rows, err := s.rows(ctx)
	var names []string
	for _, r := range rows {
		names = append(names, fmt.Sprintf("%s%s@%d", Prefix, r.Key, r.FoundAt.Unix()))
	}
	return names, err
}

var page = template.Must(template.New("trouble").Parse(`<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta http-equiv="refresh" content="60">
<title>Trouble · Denden</title>
<link rel="stylesheet" href="/static/denden.css">
</head>
<body>
<header><a class="name" href="/">denden</a></header>
<main>
<h1>What is wrong</h1>
{{range .}}<p>{{.Title}}<br><a href="/task?id={{.Task}}">{{.Task}}</a></p>
{{else}}<p class="none">Nothing that Denden notices.</p>{{end}}
</main>
</body>
</html>
`))

// ServeHTTP shows the cases.
func (s *Service) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	rows, err := s.rows(r.Context())
	if err != nil {
		s.log.WarnContext(r.Context(), "trouble: the page failed", "error", err)
		http.Error(w, "Denden cannot do this now.", http.StatusServiceUnavailable)
		return
	}
	for name, value := range map[string]string{
		"Content-Security-Policy": "default-src 'none'; style-src 'self'; base-uri 'none'; frame-ancestors 'none'",
		"Content-Type":            "text/html; charset=utf-8",
		"X-Content-Type-Options":  "nosniff",
		"Referrer-Policy":         "no-referrer",
		"Cache-Control":           "no-store",
	} {
		w.Header().Set(name, value)
	}
	// The template takes these values, so only a failed write is left.
	_ = page.Execute(w, rows)
}
