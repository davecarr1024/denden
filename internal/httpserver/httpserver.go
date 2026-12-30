// Package httpserver serves HTTP with the behavior every Denden service needs:
// health, readiness, request logs, and a clean stop.
package httpserver

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
)

// Paths of the health endpoints.
const (
	// LivePath answers whether the process is running. It ignores the
	// database, because restarting a service does not repair its database.
	LivePath = "/livez"
	// ReadyPath answers whether the service can do useful work now.
	ReadyPath = "/readyz"
)

const (
	defaultGrace          = 10 * time.Second
	defaultReceiveTimeout = 30 * time.Second
	readinessTimeout      = 2 * time.Second
	// slow is how long an answer takes that is worth a line in the log.
	slow = time.Second
)

// Server is an HTTP server that has not started yet.
type Server struct {
	// Grace is how long a stopping server waits for running requests.
	Grace time.Duration
	// ReceiveTimeout is how long a client may take to send a whole request. It
	// keeps stalled clients from holding connections open for nothing.
	ReceiveTimeout time.Duration
	// Names are the host names, besides localhost, under which clients reach
	// the server. It refuses requests that name another one. Otherwise a website
	// could give its own name the address of this machine, and have a visitor's
	// browser read everything here. An address in numbers cannot be misused so.
	Names []string
	// Answered, if there is one, hears of every answer to what Handle added: the pattern
	// that the request matched, the status code, and how long it took. Set it before Handle.
	Answered func(route string, status int, took time.Duration)

	log *slog.Logger
	mux *http.ServeMux
}

// New returns a server whose readiness is decided by ready.
func New(log *slog.Logger, ready func(context.Context) error) *Server {
	s := &Server{Grace: defaultGrace, ReceiveTimeout: defaultReceiveTimeout, log: log, mux: http.NewServeMux()}
	s.mux.HandleFunc("GET "+LivePath, func(w http.ResponseWriter, _ *http.Request) {
		reply(w, http.StatusOK, "live")
	})
	s.mux.HandleFunc("GET "+ReadyPath, func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), readinessTimeout)
		defer cancel()
		if err := ready(ctx); err != nil {
			log.WarnContext(ctx, "not ready", "error", err)
			reply(w, http.StatusServiceUnavailable, "not ready")
			return
		}
		reply(w, http.StatusOK, "ready")
	})
	return s
}

// Handle adds a handler for a path or path prefix.
func (s *Server) Handle(pattern string, handler http.Handler) {
	if s.Answered == nil {
		s.mux.Handle(pattern, handler)
		return
	}
	s.mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		recorder := &StatusRecorder{ResponseWriter: w, Status: http.StatusOK}
		handler.ServeHTTP(recorder, r)
		// A handler that has patterns of its own has put the one that matched here.
		s.Answered(r.Pattern, recorder.Status, time.Since(start))
	})
}

// Door is where requests come in. Through, if there is one, sees them first.
type Door struct {
	Listener net.Listener
	Through  func(http.Handler) http.Handler
}

type doorKey struct{}

// Serve answers requests from every door until ctx ends, then lets running requests finish.
func (s *Server) Serve(ctx context.Context, doors ...Door) error {
	// Clients that speak gRPC need HTTP/2, here without encryption.
	protocols := &http.Protocols{}
	protocols.SetHTTP1(true)
	protocols.SetUnencryptedHTTP2(true)
	behind := map[net.Listener]http.Handler{}
	for _, door := range doors {
		behind[door.Listener] = s.mux
		if door.Through != nil {
			behind[door.Listener] = door.Through(s.mux)
		}
	}
	server := &http.Server{
		Handler: s.logRequests(s.checkHost(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			r.Context().Value(doorKey{}).(http.Handler).ServeHTTP(w, r)
		}))),
		ReadTimeout: s.ReceiveTimeout,
		ErrorLog:    slog.NewLogLogger(s.log.Handler(), slog.LevelError),
		Protocols:   protocols,
		BaseContext: func(l net.Listener) context.Context {
			return context.WithValue(context.Background(), doorKey{}, behind[l])
		},
	}
	failed := make(chan error, len(doors))
	for _, door := range doors {
		s.log.InfoContext(ctx, "listening", "addr", door.Listener.Addr().String())
		go func() { failed <- server.Serve(door.Listener) }()
	}

	select {
	case err := <-failed:
		_ = server.Close() // The other doors too.
		return fmt.Errorf("serve: %w", err)
	case <-ctx.Done():
	}

	s.log.InfoContext(ctx, "stopping")
	graceCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), s.Grace)
	defer cancel()
	if err := server.Shutdown(graceCtx); err != nil {
		// Closing the connections cancels the requests that are still running,
		// so that they release what the caller is about to close.
		_ = server.Close()
		return fmt.Errorf("requests still running after %s: %w", s.Grace, err)
	}
	s.log.InfoContext(ctx, "stopped")
	return nil
}

func (s *Server) checkHost(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host := (&url.URL{Host: r.Host}).Hostname()
		if net.ParseIP(host) == nil && !strings.EqualFold(host, "localhost") && !slices.ContainsFunc(s.Names, func(name string) bool { return strings.EqualFold(name, host) }) {
			reply(w, http.StatusMisdirectedRequest, "this server does not go by that name")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		recorder := &StatusRecorder{ResponseWriter: w, Status: http.StatusOK}
		// Deferred, so that a request whose handler panics is logged too. The
		// panic itself goes on to net/http, which logs it and drops the
		// connection.
		finished := false
		defer func() {
			if !finished {
				recorder.Status = http.StatusInternalServerError
			}
			took, level := time.Since(start), slog.LevelInfo
			if recorder.Status < http.StatusBadRequest && took < slow {
				level = slog.LevelDebug // Workers ask several times a second, and Answered counts it.
			}
			s.log.Log(r.Context(), level, "request",
				"method", r.Method, "path", r.URL.Path,
				"status", recorder.Status, "duration", took)
		}()
		next.ServeHTTP(recorder, r)
		finished = true
	})
}

// StatusRecorder remembers the status code of an answer. As for the
// client, the first one counts, and writing a body without one means 200.
type StatusRecorder struct {
	http.ResponseWriter
	// Status starts as 200, which a body without a status means.
	Status int
	sent   bool
}

// WriteHeader implements http.ResponseWriter.
func (r *StatusRecorder) WriteHeader(status int) {
	if !r.sent {
		r.Status = status
		r.sent = status >= http.StatusOK // Before that, it only announces more.
	}
	r.ResponseWriter.WriteHeader(status)
}

// Write implements http.ResponseWriter.
func (r *StatusRecorder) Write(body []byte) (int, error) {
	r.sent = true
	return r.ResponseWriter.Write(body)
}

// Unwrap lets http.ResponseController reach the real writer.
func (r *StatusRecorder) Unwrap() http.ResponseWriter { return r.ResponseWriter }

func reply(w http.ResponseWriter, status int, text string) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(status)
	// A failed write means the caller has gone, and there is nobody to tell.
	_, _ = fmt.Fprintln(w, text)
}
