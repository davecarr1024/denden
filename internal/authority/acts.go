package authority

import (
	"context"
	"fmt"
	"html/template"
	"log/slog"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// ActsPath is the page that lists what people did.
const ActsPath = "/acts"

// Act is something that a person did.
type Act struct {
	Who string
	// What is the call or the path of the form, and Subject what it was about, such as the
	// ID of a task, if anything.
	What, Subject string
	At            time.Time
}

// Recorder keeps an act that was taken.
type Recorder func(context.Context, Act)

// Acts keeps what people did. Nothing is changed or removed. The names stay in Den: they
// are not in the records of tasks, which can become public.
type Acts struct {
	Pool *pgxpool.Pool
	Log  *slog.Logger
}

// Record keeps an act. What was done stays done if that fails, so only the log says so.
func (a Acts) Record(ctx context.Context, act Act) {
	// Also if the person has closed the page by now.
	_, err := a.Pool.Exec(context.WithoutCancel(ctx), "INSERT INTO acts (who, what, subject, at) VALUES ($1, $2, $3, clock_timestamp())",
		clean(act.Who), clean(act.What), clean(act.Subject))
	if err != nil {
		a.Log.ErrorContext(ctx, "what a person did was not recorded", "what", act.What, "error", err)
	}
}

func (a Acts) latest(ctx context.Context) ([]Act, error) {
	rows, _ := a.Pool.Query(ctx, "SELECT who, what, subject, at FROM acts ORDER BY number DESC LIMIT 200")
	acts, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Act])
	if err != nil {
		return nil, fmt.Errorf("read what people did: %w", err)
	}
	return acts, nil
}

var actsPage = template.Must(template.New("acts").Parse(`<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>Who did what · Denden</title>
<link rel="stylesheet" href="/static/denden.css">
</head>
<body>
<header><a class="name" href="/">denden</a></header>
<main>
<h1>Who did what</h1>
<p>What people did here, latest first. <a href="/stop">Stop</a> has its own record, and requests from GitHub are on GitHub.</p>
{{if .}}<table>
<tr><th>When</th><th>Who</th><th>What</th><th>About</th></tr>
{{range .}}<tr><td>{{.At.UTC.Format "2006-01-02 15:04 UTC"}}</td><td>{{.Who}}</td><td>{{.What}}</td><td>{{.Subject}}</td></tr>
{{end}}</table>{{else}}<p>Nothing yet.</p>{{end}}
</main>
</body>
</html>
`))

// ServeHTTP shows the latest acts.
func (a Acts) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	acts, err := a.latest(r.Context())
	if err != nil {
		a.Log.WarnContext(r.Context(), "the acts could not be shown", "error", err)
		http.Error(w, "Denden cannot do this now.", http.StatusServiceUnavailable)
		return
	}
	for name, value := range map[string]string{
		"Content-Type":            "text/html; charset=utf-8",
		"Content-Security-Policy": "default-src 'none'; style-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'",
		"X-Content-Type-Options":  "nosniff",
		"Referrer-Policy":         "no-referrer",
		"Cache-Control":           "no-store",
	} {
		w.Header().Set(name, value)
	}
	_ = actsPage.Execute(w, acts) // Only a failed write is left, and then nobody reads.
}
