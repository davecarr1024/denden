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

	"github.com/davecarr1024/denden/internal/build"
	"github.com/davecarr1024/denden/internal/propose"
	"github.com/davecarr1024/denden/internal/show"
)

// ActsPath is the page that lists what people did.
const ActsPath = "/acts"

// recordLimit is how long a person waits for the record of what was done.
const recordLimit = 3 * time.Second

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
	// Needs reads what needs the owner, for the bar of the page, if anything does.
	Needs show.ReadNeeds
	// Updating says whether an update holds Den still, if anything does.
	Updating func(context.Context) (bool, time.Time, error)
}

// Record keeps an act. What was done stays done if that fails, so only the log says so.
func (a Acts) Record(ctx context.Context, act Act) {
	// Also if the person has closed the page by now, but not for as long as it takes.
	limited, cancel := context.WithTimeout(context.WithoutCancel(ctx), recordLimit)
	defer cancel()
	_, err := a.Pool.Exec(limited, "INSERT INTO acts (who, what, subject, at) VALUES ($1, $2, $3, clock_timestamp())",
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

var actsPage = template.Must(template.Must(template.New("acts").Funcs(template.FuncMap{
	"text": show.Visible, "tabs": func() []show.Tab { return show.Tabs },
}).Parse(propose.BoxTemplate + show.TabsTemplate + show.HeaderTemplate)).Parse(`<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>Who did what · Denden</title>
<link rel="stylesheet" href="/static/denden.css">
<script src="/static/page.js" defer></script>
<script src="/static/follow-alert.js" defer></script>
<script src="/static/bar.js" defer></script>
</head>
<body>
{{template "header" .Header}}
<main>
<h1>Who did what</h1>
{{if .Updating}}<p role="status"><strong>Den is updating.</strong> You can read. What you send now comes back to you, except Stop.</p>
{{end}}<p>What people did here, latest first. <a href="/stop">Stop</a> has its own record, and requests from GitHub are on GitHub.</p>
{{if .Acts}}<table>
<tr><th>When</th><th>Who</th><th>What</th><th>About</th></tr>
{{range .Acts}}<tr><td>{{$at := .At.UTC.Format "2006-01-02T15:04:05Z07:00"}}<time datetime="{{$at}}">{{$at}}</time></td><td>{{text .Who}}</td><td>{{text .What}}</td><td>{{text .Subject}}</td></tr>
{{end}}</table>{{else if .Reader}}<p>Only who may act here sees this.</p>{{else}}<p>Nothing yet.</p>{{end}}
</main>
</body>
</html>
`))

// ServeHTTP shows the latest acts.
func (a Acts) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	var acts []Act
	var err error
	reads := Reader(r.Context())
	if !reads {
		acts, err = a.latest(r.Context())
	}
	if err != nil {
		a.Log.WarnContext(r.Context(), "the acts could not be shown", "error", err)
		http.Error(w, "Denden cannot do this now.", http.StatusServiceUnavailable)
		return
	}
	for name, value := range map[string]string{
		"Content-Type":            "text/html; charset=utf-8",
		"Content-Security-Policy": "default-src 'none'; style-src 'self'; script-src 'self'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'",
		"X-Content-Type-Options":  "nosniff",
		"Referrer-Policy":         "no-referrer",
		"Cache-Control":           "no-store",
	} {
		w.Header().Set(name, value)
	}
	shown := struct {
		Acts             []Act
		Reader, Updating bool
		Header           show.Header
	}{Acts: acts, Reader: reads, Header: show.Header{Here: "Who did what", Needs: a.Needs.Now(r.Context())}}
	if a.Updating != nil {
		shown.Updating, _, _ = a.Updating(r.Context())
	}
	// As on the other pages: a proposal is about the commit that the server was built from.
	if build.Commit() != build.Unknown {
		shown.Header.RequestKey = propose.NewWishKey()
		shown.Header.From = propose.PageAt(ActsPath)
	}
	_ = actsPage.Execute(w, shown) // Only a failed write is left, and then nobody reads.
}
