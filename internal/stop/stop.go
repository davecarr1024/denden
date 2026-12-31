// Package stop lets whoever may act in Denden stop it from a phone, and only its owner start
// it again. It is apart from the pages, which Denden may change by itself.
package stop

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"html/template"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/davecarr1024/denden/internal/authority"
	"github.com/davecarr1024/denden/internal/build"
	"github.com/davecarr1024/denden/internal/passkey"
	"github.com/davecarr1024/denden/internal/propose"
	"github.com/davecarr1024/denden/internal/scheduler"
	"github.com/davecarr1024/denden/internal/show"
)

const (
	// Path is the page with the button, and where its form is sent.
	Path = "/stop"
	// StatePath answers a program that asks whether Denden is stopped.
	StatePath = "/stop/state"
	// HeldPath answers a program that asks whether one request is held.
	HeldPath = "/stop/held"
)

// Control holds whether Denden is stopped. The scheduler does.
type Control interface {
	Stopping(ctx context.Context) (scheduler.Stopping, error)
	Stop(ctx context.Context, by string) error
	Start(ctx context.Context, number int64, by string) error
}

// updatable is a Control that knows of updates.
type updatable interface {
	Updating(ctx context.Context) (bool, time.Time, error)
}

// holder is a Control that can also hold a single request.
type holder interface {
	Held(ctx context.Context, root string) (bool, error)
}

// Owner is how a start is recognized as the owner's: by a passkey, used on a page of the
// origin. Without keys, no page starts Denden.
type Owner struct {
	Origin string
	Keys   [][]byte
}

const (
	// byOwner is who a signed start is recorded as.
	byOwner = "the owner, with a passkey"
)

// Statement is the text that a start signs. It names one stop, so it starts nothing after
// a later one.
func Statement(now scheduler.Stopping) string {
	return fmt.Sprintf("Start Denden again\nThis ends stop %d, of %s", now.Number, now.At.UTC().Format(time.RFC3339Nano))
}

var page = template.Must(template.Must(template.New("stop").Funcs(template.FuncMap{
	"text": show.Visible, "tabs": func() []show.Tab { return show.Tabs },
}).Parse(propose.BoxTemplate + show.TabsTemplate + show.HeaderTemplate)).Parse(`<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>{{if .Stopped}}Stopped{{else}}Working{{end}} · Denden</title>
<link rel="stylesheet" href="/static/denden.css">
<script src="/static/page.js" defer></script>
<script src="/static/follow-alert.js" defer></script>
<script src="/static/passkey.js" defer></script>
<script src="/static/bar.js" defer></script>
</head>
<body>
{{template "header" .Header}}
<main>
<h1>Denden is {{if .Stopped}}stopped{{else}}working{{end}}</h1>
{{if .Updating}}<p role="status"><strong>Den is updating, and nothing runs now.</strong> A Stop is still taken: the update then gives up. A start has to wait.</p>
{{end}}
<p>{{if .Stopped}}No new work starts. What was running goes on to its end, and a landing already past its last check still finishes.{{if not (or .Refusal .Updating)}} You can still answer and cancel.{{end}}{{else}}Stopping starts no new work. What runs goes on to its end, and a landing already past its last check still finishes.{{end}}</p>
{{if .By}}<p class="why">{{if .Stopped}}Stopped{{else}}Started{{end}} by {{text .By}}, <time datetime="{{.At}}">{{.At}}</time>.</p>
{{end}}{{if .Refusal}}<p class="why">{{.Refusal}}</p>
{{else if not .Stopped}}<form method="post" action="/stop"><button name="to" value="stop">Stop</button></form>
{{else if not .Updating}}{{if .Statement}}<form method="post" action="/stop">
<input type="hidden" name="client_data"><input type="hidden" name="authenticator_data"><input type="hidden" name="signature">
<p class="why">Only the owner can start it again, with their <a href="/passkey">passkey</a>.</p>
<details><summary>What this signs</summary><pre id="statement">{{.Statement}}</pre></details>
<button name="to" value="start">Start again</button>
<div id="send-status" role="status"></div>
</form>
{{end}}<p class="why">{{if .Statement}}Without the passkey, run{{else}}To start it again, run{{end}} <code>{{.Command}}</code> on Den's machine.</p>
{{end}}{{with .You}}<p class="why">Den knows you as {{text .}}.</p>
{{end}}<p><a href="/execution">What runs now</a> · <a href="/acts">Who did what</a></p>
</main>
</body>
</html>
`))

// Handler serves Path and StatePath, and HeldPath if the control can hold a request.
// The command is what a person runs on the server's machine to start it without a passkey,
// and needs reads what needs the owner, if anything does.
func Handler(control Control, owner Owner, command string, needs show.ReadNeeds, log *slog.Logger) http.Handler {
	h := handler{control: control, owner: owner, command: command, needs: needs, log: log}
	mux := http.NewServeMux()
	mux.HandleFunc("GET "+Path, h.show)
	mux.HandleFunc("POST "+Path, h.set)
	mux.HandleFunc("GET "+StatePath, h.state)
	if holds, can := control.(holder); can {
		mux.HandleFunc("GET "+HeldPath, h.held(holds))
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for name, value := range map[string]string{
			"Content-Security-Policy": "default-src 'none'; style-src 'self'; script-src 'self'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'",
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
	owner   Owner
	command string
	needs   show.ReadNeeds
	log     *slog.Logger
}

func (h handler) unavailable(w http.ResponseWriter, r *http.Request, err error) {
	h.log.WarnContext(r.Context(), "stop: a request failed", "error", err)
	http.Error(w, "Denden cannot do this now. Ask for the page again before you rely on it.", http.StatusServiceUnavailable)
}

func (h handler) show(w http.ResponseWriter, r *http.Request) {
	now, err := h.control.Stopping(r.Context())
	if err != nil {
		h.unavailable(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	// The template takes these values, so only a failed write is left, which
	// means that the reader has gone and there is nobody to tell.
	shown := struct {
		Stopped, Updating               bool
		By, At, Statement, Command, You string
		// Refusal says why who reads this can neither stop nor start it.
		Refusal string
		Header  show.Header
	}{Stopped: now.Stopped, By: now.By, At: now.At.UTC().Format(time.RFC3339), Command: h.command,
		Header: show.Header{Tab: "stop", Here: "Stop", Needs: h.needs.Now(r.Context())}}
	shown.You, shown.Refusal = reader(r)
	if shown.By != "" && authority.Reader(r.Context()) {
		shown.By = authority.Hidden
	}
	if u, can := h.control.(updatable); can {
		shown.Updating, _, _ = u.Updating(r.Context())
	}
	if len(h.owner.Keys) > 0 {
		shown.Statement = Statement(now)
	}
	// As on the other pages: a proposal is about the commit that the server was built from.
	if build.Commit() != build.Unknown {
		shown.Header.RequestKey = propose.NewWishKey()
		shown.Header.From = propose.PageAt(Path)
	}
	_ = page.Execute(w, shown)
}

// reader returns who sent a request, and why they may only read, if so.
func reader(r *http.Request) (who, refusal string) {
	who, acts := authority.Person(r.Context())
	if !acts {
		refusal = authority.Refusal(who)
	}
	return who, refusal
}

func (h handler) set(w http.ResponseWriter, r *http.Request) {
	// A browser says where a form was, as for a decision.
	if r.Header.Get("Sec-Fetch-Site") != "same-origin" {
		http.Error(w, "Stop or start on Denden's own page, over https or on its machine.", http.StatusForbidden)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	var err error
	// Workers only ask whether it is stopped.
	who, refusal := reader(r)
	if refusal != "" {
		http.Error(w, refusal, http.StatusForbidden)
		return
	}
	to := r.PostFormValue("to")
	switch to {
	case "stop":
		err = h.control.Stop(r.Context(), who)
	case "start":
		who = byOwner
		err = h.start(r)
	default:
		http.Error(w, "Say stop or start.", http.StatusBadRequest)
		return
	}
	switch {
	case errors.Is(err, errUnsigned):
		h.log.WarnContext(r.Context(), "stop: a start was refused", "error", err)
		http.Error(w, "Only the owner's passkey starts Denden again. Load the page again, and use it there.", http.StatusForbidden)
		return
	case errors.Is(err, scheduler.ErrMoved):
		http.Error(w, "Denden was stopped or started since you loaded the page. Load it again.", http.StatusConflict)
		return
	case err != nil:
		h.unavailable(w, r, err)
		return
	}
	// Without the name, because logs travel further than the record.
	h.log.InfoContext(r.Context(), "stop: the page was used", "to", to, "owner", who == byOwner)
	http.Redirect(w, r, Path, http.StatusSeeOther)
}

// errUnsigned means that a start did not come with the owner's signature for this stop.
var errUnsigned = errors.New("no signature of the owner for this stop")

// start starts Denden if the owner signed that for the stop that holds now.
func (h handler) start(r *http.Request) error {
	now, err := h.control.Stopping(r.Context())
	if err != nil {
		return err
	}
	signature, err := passkey.FromForm(r)
	if err != nil {
		return fmt.Errorf("%w: %w", errUnsigned, err)
	}
	challenge := sha256.Sum256([]byte(Statement(now)))
	if err := passkey.Verify(signature, challenge[:], h.owner.Origin, h.owner.Keys); err != nil {
		return fmt.Errorf("%w: %w", errUnsigned, err)
	}
	return h.control.Start(r.Context(), now.Number, byOwner)
}

func (h handler) state(w http.ResponseWriter, r *http.Request) {
	now, err := h.control.Stopping(r.Context())
	if err != nil {
		h.unavailable(w, r, err)
		return
	}
	_, _ = io.WriteString(w, strconv.FormatBool(now.Stopped))
}

func (h handler) held(control holder) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		held, err := control.Held(r.Context(), r.URL.Query().Get("request"))
		if err != nil {
			h.unavailable(w, r, err)
			return
		}
		_, _ = io.WriteString(w, strconv.FormatBool(held))
	}
}

// Ask returns a way to ask a server whether it is stopped. An answer that says
// neither is an error, so that nobody goes on because of it. No error names the
// server, whose address can hold a password.
func Ask(client *http.Client, server string) func(context.Context) (bool, error) {
	return func(ctx context.Context) (bool, error) {
		stopped, _, err := yesOrNo(ctx, client, server, StatePath, "ask whether Denden is stopped")
		return stopped, err
	}
}

// AskHeld returns a way to ask a server whether the request with a root task is held,
// in the manner of Ask. A server from before holds does not have the question. The
// request then counts as held, so that whoever asks waits for a server that knows.
func AskHeld(client *http.Client, server string) func(context.Context, string) (bool, error) {
	return func(ctx context.Context, root string) (bool, error) {
		held, status, err := askHeld(ctx, client, server, root)
		if status == http.StatusNotFound {
			return true, nil
		}
		return held, err
	}
}

// AskHeldOrFail is as AskHeld, for whoever would not wait for a held request but start
// something beside it. A server that does not have the question is an error.
func AskHeldOrFail(client *http.Client, server string) func(context.Context, string) (bool, error) {
	return func(ctx context.Context, root string) (bool, error) {
		held, _, err := askHeld(ctx, client, server, root)
		return held, err
	}
}

func askHeld(ctx context.Context, client *http.Client, server, root string) (bool, int, error) {
	return yesOrNo(ctx, client, server, HeldPath+"?request="+url.QueryEscape(root), "ask whether a request is held")
}

// yesOrNo asks a server a question that it answers with true or false. It also returns
// the status of the answer, or 0 if there was none.
func yesOrNo(ctx context.Context, client *http.Client, server, path, what string) (bool, int, error) {
	failed := errors.New(what + ": the server could not be asked")
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimSuffix(server, "/")+path, nil)
	if err != nil {
		return false, 0, failed
	}
	response, err := client.Do(request)
	if err != nil {
		return false, 0, failed
	}
	defer func() { _ = response.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(response.Body, 16))
	if err != nil || response.StatusCode != http.StatusOK || (string(body) != "true" && string(body) != "false") {
		return false, response.StatusCode, fmt.Errorf("%s: the server answered %d", what, response.StatusCode)
	}
	return string(body) == "true", response.StatusCode, nil
}
