// Package app is the denden command line. It lives outside main so that tests
// can run whole commands in-process.
package app

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"time"

	"connectrpc.com/connect"

	"github.com/davecarr1024/denden/gen/denden/platform/v1/platformv1connect"
	"github.com/davecarr1024/denden/internal/config"
	"github.com/davecarr1024/denden/internal/httpserver"
	"github.com/davecarr1024/denden/internal/note"
	"github.com/davecarr1024/denden/internal/postgres"
)

const usage = `usage: denden <command>

commands:
  serve        run the service
  migrate      bring the database schema up to date
  healthcheck  ask the local service whether it is ready
`

const (
	healthcheckTimeout = 3 * time.Second
	// maxRequestBytes bounds what a caller can make the server hold in memory.
	maxRequestBytes = 4 << 20
)

// Run executes one command and returns its exit code: 0 for success, 1 for
// failure, and 2 for a command it does not know. Logs go to out as JSON.
func Run(ctx context.Context, args []string, getenv func(string) string, out io.Writer) int {
	commands := map[string]func(context.Context, func(string) string, *slog.Logger) error{
		"serve":       serve,
		"migrate":     migrate,
		"healthcheck": healthcheck,
	}
	if len(args) != 1 || commands[args[0]] == nil {
		_, _ = io.WriteString(out, usage)
		return 2
	}
	log := slog.New(slog.NewJSONHandler(out, nil)).With("command", args[0])
	if err := commands[args[0]](ctx, getenv, log); err != nil {
		log.ErrorContext(ctx, "failed", "error", err)
		return 1
	}
	return 0
}

func serve(ctx context.Context, getenv func(string) string, log *slog.Logger) error {
	cfg, err := config.Load(getenv)
	if err != nil {
		return err
	}
	pool, err := postgres.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()

	server := httpserver.New(log, func(ctx context.Context) error { return postgres.Ready(ctx, pool) })
	server.Handle(platformv1connect.NewNoteServiceHandler(note.NewService(pool, log), connect.WithReadMaxBytes(maxRequestBytes)))

	listener, err := net.Listen("tcp", cfg.ListenAddr)
	if err != nil {
		return fmt.Errorf("listen: %w", err)
	}
	return server.Serve(ctx, listener)
}

func migrate(ctx context.Context, getenv func(string) string, log *slog.Logger) error {
	cfg, err := config.Load(getenv)
	if err != nil {
		return err
	}
	pool, err := postgres.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()

	applied, err := postgres.Migrate(ctx, pool, postgres.Migrations())
	if err != nil {
		return err
	}
	for _, m := range applied {
		log.InfoContext(ctx, "applied migration", "name", m.Name)
	}
	log.InfoContext(ctx, "schema is up to date")
	return nil
}

// healthcheck lets a container without a shell or curl check itself.
func healthcheck(_ context.Context, getenv func(string) string, _ *slog.Logger) error {
	host, port, err := net.SplitHostPort(config.LoadListenAddr(getenv))
	if err != nil {
		return fmt.Errorf("read listen address: %w", err)
	}
	if ip := net.ParseIP(host); host == "" || (ip != nil && ip.IsUnspecified()) {
		host = "localhost" // The service listens on every address.
	}
	client := http.Client{Timeout: healthcheckTimeout}
	response, err := client.Get("http://" + net.JoinHostPort(host, port) + httpserver.ReadyPath)
	if err != nil {
		return fmt.Errorf("ask for readiness: %w", err)
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("service is not ready: %s", response.Status)
	}
	return nil
}
