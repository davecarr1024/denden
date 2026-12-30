package app

import (
	"context"
	"html/template"
	"net/http"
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
<form method="post" action="{{.Path}}">
{{range $name, $values := .Form}}{{range $values}}{{if eq $name "wish" "text"}}<textarea name="{{$name}}" rows="6">{{.}}</textarea>
{{else}}<input type="hidden" name="{{$name}}" value="{{.}}">
{{end}}{{end}}{{end}}<button>Send again</button>
</form>
<p><a href="/">Back to Den</a></p>
</main>
</body>
</html>
`))

// unlessUpdating refuses what a person sends while an update holds Den still, and gives it
// back to them to send again. The database refuses the writes by itself; this says why.
func unlessUpdating(held updating, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// A failed look leaves it to the handler, which needs the database anyway.
		if now, _, err := held(r.Context()); err != nil || !now || r.Method != http.MethodPost {
			next.ServeHTTP(w, r)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
		if err := r.ParseForm(); err != nil {
			http.Error(w, "Den is updating, and could not read this. Go back, and send it again in a few minutes.", http.StatusServiceUnavailable)
			return
		}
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
			Path string
			Form map[string][]string
		}{r.URL.Path, r.PostForm})
	})
}
