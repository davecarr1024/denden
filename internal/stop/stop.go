// Package stop lets the owner stop Denden from a phone, and start it again. It
// is apart from the pages, which Denden may change by itself.
package stop

import (
	"context"
	"errors"
	"fmt"
	"html/template"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"github.com/davecarr1024/denden/internal/build"
	"github.com/davecarr1024/denden/internal/propose"
)

const (
	// Path is the page with the button, and where its form is sent.
	Path = "/stop"
	// StatePath answers a program that asks whether Denden is stopped.
	StatePath = "/stop/state"
)

// Control holds whether Denden is stopped. The scheduler does.
type Control interface {
	Stopped(ctx context.Context) (bool, error)
	SetStopped(ctx context.Context, stopped bool) error
}

var page = template.Must(template.Must(template.New("stop").Parse(propose.BoxTemplate)).Parse(`<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>{{if .Stopped}}Stopped{{else}}Working{{end}} · Denden</title>
<link rel="stylesheet" href="/static/denden.css">
</head>
<body>
<header><a class="name" href="/">denden</a>{{with .RequestKey}}{{template "request-box" .}}{{end}}</header>
<main>
<h1>Denden is {{if .Stopped}}stopped{{else}}working{{end}}</h1>
<p>{{if .Stopped}}No new work starts. What was running goes on to its end, and a landing already past its last check still finishes. You can still answer and cancel.{{else}}Stopping starts no new work. What runs goes on to its end, and a landing already past its last check still finishes.{{end}}</p>
<form method="post" action="/stop"><button name="to" value="{{if .Stopped}}start{{else}}stop{{end}}">{{if .Stopped}}Start again{{else}}Stop{{end}}</button></form>
<p><a href="/execution">What runs now</a></p>
</main>
</body>
</html>
`))

// Handler serves Path and StatePath.
func Handler(control Control, log *slog.Logger) http.Handler {
	h := handler{control: control, log: log}
	mux := http.NewServeMux()
	mux.HandleFunc("GET "+Path, h.show)
	mux.HandleFunc("POST "+Path, h.set)
	mux.HandleFunc("GET "+StatePath, h.state)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for name, value := range map[string]string{
			"Content-Security-Policy": "default-src 'none'; style-src 'self'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'",
			"X-Content-Type-Options":  "nosniff",
			"Referrer-Policy":         "no-referrer",
			"Cache-Control":           "no-store",
		} {
			w.Header().Set(name, value)
		}
		mux.ServeHTTP(w, r)
	})
}

type handler struct {
	control Control
	log     *slog.Logger
}

func (h handler) unavailable(w http.ResponseWriter, r *http.Request, err error) {
	h.log.WarnContext(r.Context(), "stop: a request failed", "error", err)
	http.Error(w, "Denden cannot do this now. Ask for the page again before you rely on it.", http.StatusServiceUnavailable)
}

func (h handler) show(w http.ResponseWriter, r *http.Request) {
	stopped, err := h.control.Stopped(r.Context())
	if err != nil {
		h.unavailable(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	// The template takes these values, so only a failed write is left, which
	// means that the reader has gone and there is nobody to tell.
	shown := struct {
		Stopped    bool
		RequestKey string
	}{Stopped: stopped}
	// As on the other pages: a proposal is about the commit that the server was built from.
	if build.Commit() != build.Unknown {
		shown.RequestKey = propose.NewWishKey()
	}
	_ = page.Execute(w, shown)
}

func (h handler) set(w http.ResponseWriter, r *http.Request) {
	// A browser says where a form was, as for a decision.
	if r.Header.Get("Sec-Fetch-Site") != "same-origin" {
		http.Error(w, "Stop or start on Denden's own page, over https or on its machine.", http.StatusForbidden)
		return
	}
	to := r.PostFormValue("to")
	if to != "stop" && to != "start" {
		http.Error(w, "Say stop or start.", http.StatusBadRequest)
		return
	}
	if err := h.control.SetStopped(r.Context(), to == "stop"); err != nil {
		h.unavailable(w, r, err)
		return
	}
	h.log.InfoContext(r.Context(), "stop: the owner's page was used", "to", to)
	http.Redirect(w, r, Path, http.StatusSeeOther)
}

func (h handler) state(w http.ResponseWriter, r *http.Request) {
	stopped, err := h.control.Stopped(r.Context())
	if err != nil {
		h.unavailable(w, r, err)
		return
	}
	_, _ = io.WriteString(w, strconv.FormatBool(stopped))
}

// Ask returns a way to ask a server whether it is stopped. An answer that says
// neither is an error, so that nobody goes on because of it. No error names the
// server, whose address can hold a password.
func Ask(client *http.Client, server string) func(context.Context) (bool, error) {
	failed := errors.New("ask whether Denden is stopped: the server could not be asked")
	return func(ctx context.Context) (bool, error) {
		request, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimSuffix(server, "/")+StatePath, nil)
		if err != nil {
			return false, failed
		}
		response, err := client.Do(request)
		if err != nil {
			return false, failed
		}
		defer func() { _ = response.Body.Close() }()
		body, err := io.ReadAll(io.LimitReader(response.Body, 16))
		if err != nil || response.StatusCode != http.StatusOK || (string(body) != "true" && string(body) != "false") {
			return false, fmt.Errorf("ask whether Denden is stopped: the server answered %d", response.StatusCode)
		}
		return string(body) == "true", nil
	}
}
