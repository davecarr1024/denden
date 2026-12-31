package app

import (
	"bytes"
	"cmp"
	"context"
	"html/template"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/davecarr1024/denden/internal/show"
)

// updating reports whether an update holds Den still.
type updating func(context.Context) (bool, time.Time, error)

var heldPage = template.Must(template.New("held").Funcs(template.FuncMap{"text": show.Visible}).Parse(`<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>Den is updating · Denden</title>
<link rel="stylesheet" href="/static/denden.css">
</head>
<body>
<main>
<h1>Den is updating</h1>
<p>Nothing was taken. Send it again in a few minutes: what you wrote is kept on this page.</p>
{{with .Answer}}<p>It holds your answer: <strong>{{text .}}</strong>.</p>
{{end}}<form method="post" action="{{.Path}}">
{{range $name, $values := .Form}}{{range $values}}{{if eq $name "wish" "text"}}<textarea name="{{$name}}" rows="6">{{.}}</textarea>
<p>What you write here can become public on GitHub.</p>
{{else}}<input type="hidden" name="{{$name}}" value="{{.}}">
{{end}}{{end}}{{end}}<button>Send again{{with .Answer}}: {{text .}}{{end}}</button>
</form>
<p><a href="/">Back to Den</a></p>
</main>
</body>
</html>
`))

// answers are the buttons that a form can have been sent by, as the fields that they set
// and, where it is not the value itself, the words on them.
var answers = []string{"choice", "say"}

var buttons = map[string]string{"defer": "Not now", "more": "Tell me more", "text": ""}

// answerIn returns which button sent a form, if the page can say.
func answerIn(form url.Values) string {
	for _, field := range answers {
		if value := form.Get(field); value != "" {
			if words, known := buttons[value]; known {
				return words
			}
			return value
		}
	}
	return ""
}

// answer keeps what a handler answered, until it is clear that it can be passed on.
type answer struct {
	header http.Header
	status int
	body   bytes.Buffer
}

func (a *answer) Header() http.Header { return a.header }

func (a *answer) WriteHeader(status int) { a.status = cmp.Or(a.status, status) }

func (a *answer) Write(text []byte) (int, error) {
	a.status = cmp.Or(a.status, http.StatusOK)
	return a.body.Write(text)
}

// unlessUpdating refuses what a person sends while an update holds Den still, and gives it
// back to them to send again. The database refuses the writes by itself; this says why.
//
// Only what Den's own page sent comes back. The page that holds it is Den's, so sending it
// from there would pass for what the person wrote, whoever had written it.
func unlessUpdating(held updating, next http.Handler) http.Handler {
	// A failed look leaves it to the handler, which needs the database anyway.
	holds := func(ctx context.Context) bool {
		now, _, err := held(ctx)
		return err == nil && now
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Only a form can be given back as one.
		if r.Method != http.MethodPost || r.Header.Get("Sec-Fetch-Site") != "same-origin" ||
			!strings.HasPrefix(r.Header.Get("Content-Type"), "application/x-www-form-urlencoded") {
			next.ServeHTTP(w, r)
			return
		}
		if !holds(r.Context()) {
			taken := &answer{header: w.Header()}
			next.ServeHTTP(taken, r)
			// An update can begin while the handler is at work, which then fails.
			if taken.status < http.StatusBadRequest || !holds(r.Context()) {
				w.WriteHeader(cmp.Or(taken.status, http.StatusOK))
				// Only a failed write is left, and then nobody reads.
				_, _ = w.Write(taken.body.Bytes())
				return
			}
		}
		if r.PostForm == nil {
			r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
			if err := r.ParseForm(); err != nil {
				http.Error(w, "Den is updating, and could not read this. Go back, and send it again in a few minutes.", http.StatusServiceUnavailable)
				return
			}
		}
		give(w, r)
	})
}

// give answers with the page that holds what was sent.
func give(w http.ResponseWriter, r *http.Request) {
	for name, value := range map[string]string{
		"Content-Type":            "text/html; charset=utf-8",
		"Content-Security-Policy": "default-src 'none'; style-src 'self'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'",
		"X-Content-Type-Options":  "nosniff",
		"Referrer-Policy":         "same-origin",
		"Cache-Control":           "no-store",
	} {
		w.Header().Set(name, value)
	}
	w.WriteHeader(http.StatusServiceUnavailable)
	// The template takes these values, so only a failed write is left, which
	// means that the reader has gone and there is nobody to tell.
	_ = heldPage.Execute(w, struct {
		Path, Answer string
		Form         url.Values
	}{r.URL.Path, answerIn(r.PostForm), r.PostForm})
}
