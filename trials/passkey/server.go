package main

import (
	"crypto/rand"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io"
	"net"
	"net/http"
	"os"
	"sync"
	"time"
)

//go:embed page.html page.js page.css
var files embed.FS

var page = template.Must(template.ParseFS(files, "page.html"))

// trial serves the page, and keeps what the browser returns in one file.
type trial struct {
	origin, path string
	out          io.Writer

	mu        sync.Mutex
	record    record
	statement string // of the attempt that began last, or empty
}

func serve(addr, path string, out io.Writer) error {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return err
	}
	// A passkey needs a name. Without HTTPS, browsers accept only this one.
	if host != "localhost" {
		return fmt.Errorf("the address must be localhost:PORT, and not %q", addr)
	}
	t := &trial{origin: "http://" + addr, path: path, out: out}
	// Another file at this path stops the trial here, and is not overwritten.
	t.record, err = readRecord(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	t.say("Open %s in Chrome. Stop with Ctrl-C.", t.origin)
	server := &http.Server{Handler: t.handler(), ReadHeaderTimeout: 10 * time.Second}
	return server.Serve(listener)
}

// say tells the person at the terminal. Nothing depends on it.
func (t *trial) say(format string, args ...any) { _, _ = fmt.Fprintf(t.out, format+"\n", args...) }

// text is the sample to approve, in the spirit of docs/v2.md: what asks, the
// question, and the exact answer. The attempt stands for the name of a task.
func (t *trial) text(attempt string) string {
	return "Denden trial approval, version 1\n" +
		"server: " + t.origin + "\n" +
		"attempt: " + attempt + "\n" +
		"question: Does signing with a passkey work on this laptop?\n" +
		`answer: {"decision":"yes"}`
}

func (t *trial) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", t.show)
	mux.Handle("GET /page.js", http.FileServerFS(files))
	mux.Handle("GET /page.css", http.FileServerFS(files))
	mux.HandleFunc("POST /key", t.enrol)
	mux.HandleFunc("POST /attempt", t.begin)
	mux.HandleFunc("POST /approval", t.approve)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Other websites can reach this server through the browser.
		if "http://"+r.Host != t.origin || r.Method == http.MethodPost && r.Header.Get("Origin") != t.origin {
			http.Error(w, "this page is only at "+t.origin, http.StatusForbidden)
			return
		}
		w.Header().Set("Content-Security-Policy",
			"default-src 'none'; script-src 'self'; style-src 'self'; connect-src 'self'; frame-ancestors 'none'")
		w.Header().Set("Cache-Control", "no-store")
		mux.ServeHTTP(w, r)
	})
}

func (t *trial) show(w http.ResponseWriter, _ *http.Request) {
	t.mu.Lock()
	defer t.mu.Unlock()
	data := struct{ Statement, CredentialID, Fingerprint string }{Statement: t.text("(different for every approval)")}
	if len(t.record.Key.SPKI) > 0 {
		id, _ := json.Marshal(t.record.Key.CredentialID) // Bytes always have a form.
		data.CredentialID = string(id[1 : len(id)-1])
		data.Fingerprint = t.record.Key.fingerprint()
	}
	if err := page.Execute(w, data); err != nil {
		t.say("show the page: %v", err)
	}
}

func (t *trial) enrol(w http.ResponseWriter, r *http.Request) {
	var key publicKey
	if !receive(w, r, &key) {
		return
	}
	if _, err := key.ecdsa(); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if len(t.record.Key.SPKI) != 0 {
		http.Error(w, "this trial already has a passkey", http.StatusConflict)
		return
	}
	if !t.keep(w, record{Key: key}) {
		return
	}
	t.answer(w, "Enrolled. The fingerprint of the public key is\n"+key.fingerprint())
}

// begin answers with a text that was never signed before. It drops the approval of
// the attempt before, so that the file never holds an older one than the last.
func (t *trial) begin(w http.ResponseWriter, _ *http.Request) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if !t.keep(w, record{Key: t.record.Key}) {
		return
	}
	t.statement = t.text(time.Now().UTC().Format("2006-01-02 15:04:05 UTC, ") + rand.Text()[:6])
	_, _ = io.WriteString(w, t.statement)
}

func (t *trial) approve(w http.ResponseWriter, r *http.Request) {
	var a approval
	if !receive(w, r, &a) {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.statement == "" || a.Statement != t.statement {
		http.Error(w, "this is not the text of the last attempt", http.StatusBadRequest)
		return
	}
	// A refused one is kept too, because the trial wants to know why.
	if !t.keep(w, record{Key: t.record.Key, Approval: &a}) {
		return
	}
	report, err := t.record.check(expected{t.origin, "localhost", t.record.Key.fingerprint()})
	if err != nil {
		t.answer(w, "REFUSED: "+err.Error())
		return
	}
	t.answer(w, "VALID\n"+report)
}

// receive reads a request, or answers that it cannot.
func receive(w http.ResponseWriter, r *http.Request, into any) bool {
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10))
	decoder.DisallowUnknownFields() // Only what is known to be public is written.
	if err := decoder.Decode(into); err != nil {
		http.Error(w, "read the browser's answer: "+err.Error(), http.StatusBadRequest)
		return false
	}
	return true
}

// keep writes the file, or answers that it cannot.
func (t *trial) keep(w http.ResponseWriter, r record) bool {
	if err := r.write(t.path); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return false
	}
	t.record = r
	return true
}

// answer tells the person the same in the browser and in the terminal.
func (t *trial) answer(w http.ResponseWriter, text string) {
	t.say("\n%s", text)
	_, _ = fmt.Fprintln(w, text)
}
