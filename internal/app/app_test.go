package app_test

import (
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"connectrpc.com/connect"

	knowledgev1 "github.com/davecarr1024/denden/gen/denden/knowledge/v1"
	"github.com/davecarr1024/denden/gen/denden/knowledge/v1/knowledgev1connect"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	viewv1 "github.com/davecarr1024/denden/gen/denden/view/v1"
	"github.com/davecarr1024/denden/internal/app"
	"github.com/davecarr1024/denden/internal/config"
	"github.com/davecarr1024/denden/internal/httpserver"
	"github.com/davecarr1024/denden/internal/testkit/servertest"
)

const unreachable = "postgres://127.0.0.1:1/denden"

type env map[string]string

// run runs a command to its end and returns its exit code and output.
func run(t *testing.T, env env, args ...string) (int, *servertest.Logs) {
	t.Helper()
	logs := &servertest.Logs{}
	code := app.Run(t.Context(), args, environment(env), logs, logs)
	return code, logs
}

func TestUnknownCommandsPrintUsage(t *testing.T) {
	t.Parallel()
	for name, args := range map[string][]string{
		"no command":     nil,
		"unknown":        {"dance"},
		"extra argument": {"serve", "now"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			code, output := run(t, nil, args...)
			if code != 2 || !strings.HasPrefix(output.String(), "usage: denden <command>") {
				t.Errorf("exit code %d, output %q; want 2 and usage", code, output)
			}
		})
	}
}

func TestCommandFailuresAreLogged(t *testing.T) {
	t.Parallel()
	occupied, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = occupied.Close() })

	for _, test := range []struct {
		name, command string
		env           env
		want          string
	}{
		{"no settings", "serve", nil, "set DENDEN_DATABASE_URL"},
		{"no settings", "migrate", nil, "set DENDEN_DATABASE_URL"},
		{"malformed database URL", "serve", env{config.DatabaseURL: "postgres://%zz"}, "database URL is not valid"},
		{"malformed database URL", "migrate", env{config.DatabaseURL: "postgres://%zz"}, "database URL is not valid"},
		{"unreachable database", "migrate", env{config.DatabaseURL: unreachable}, "migrate:"},
		{"no settings", "preflight", nil, "set DENDEN_DATABASE_URL"},
		{"malformed database URL", "preflight", env{config.DatabaseURL: "postgres://%zz"}, "database URL is not valid"},
		{"no settings", "start", nil, "set DENDEN_DATABASE_URL"},
		{"malformed database URL", "start", env{config.DatabaseURL: "postgres://%zz"}, "database URL is not valid"},
		{"unreachable database", "start", env{config.DatabaseURL: unreachable}, "read whether work is stopped"},
		{"unreachable database", "preflight", env{config.DatabaseURL: unreachable}, "read unfinished tasks"},
		{"no settings", "sizes", nil, "set DENDEN_DATABASE_URL"},
		{"malformed database URL", "sizes", env{config.DatabaseURL: "postgres://%zz"}, "database URL is not valid"},
		{"unreachable database", "sizes", env{config.DatabaseURL: unreachable}, "read tasks"},
		{
			"address in use", "serve",
			env{config.DatabaseURL: unreachable, config.ListenAddr: occupied.Addr().String()},
			"listen:",
		},
		{
			"an unknown contract for a person", "serve",
			env{config.DatabaseURL: unreachable, config.HumanContracts: "no.such.Contract"},
			`read DENDEN_HUMAN_CONTRACTS: no contract named "no.such.Contract"`,
		},
		{"a public name without an entrance for people", "serve", env{config.DatabaseURL: unreachable, config.PublicName: "den.example"}, "set DENDEN_PEOPLE_ADDR"},
		{"an entrance without a port", "serve", env{config.DatabaseURL: unreachable, config.ListenAddr: "127.0.0.1:0", config.PeopleAddr: "entrance"}, "DENDEN_PEOPLE_ADDR must be"},
		{"an entrance that no name leads to", "serve", env{config.DatabaseURL: unreachable, config.ListenAddr: "127.0.0.1:0", config.PeopleAddr: "no such name:0"}, "DENDEN_PEOPLE_ADDR must be"},
		{"an entrance on another machine", "serve", env{config.DatabaseURL: unreachable, config.ListenAddr: "127.0.0.1:0", config.PeopleAddr: "192.0.2.1:0"}, "DENDEN_PEOPLE_ADDR must be"},
		{"no secret for workers", "serve", env{config.DatabaseURL: unreachable, config.WorkerSecret: ""}, "set DENDEN_WORKER_SECRET"},
		{"no settings", "work", nil, "set DENDEN_SERVER_URL"},
		{"no secret", "work", env{config.ServerURL: "http://127.0.0.1:1", config.WorkerSecret: ""}, "set DENDEN_WORKER_SECRET"},
		{"a user to run as that is not there", "work", env{config.ServerURL: "http://127.0.0.1:1", config.RunAs: "nobody-at-all"}, "there is no such user"},
		{"an unknown way to compare", "work", env{config.ServerURL: "http://127.0.0.1:1", config.Compare: "magic"}, "not \"magic\""},
		{"an unknown writer", "work", env{config.ServerURL: "http://127.0.0.1:1", config.Write: "magic"}, "not \"magic\""},
		{"address without a port", "healthcheck", env{config.ListenAddr: "localhost"}, "read listen address"},
		{"nothing listening", "healthcheck", env{config.ListenAddr: ":1"}, "ask for readiness"},
	} {
		t.Run(test.command+" with "+test.name, func(t *testing.T) {
			t.Parallel()
			code, logs := run(t, test.env, test.command)
			if code != 1 {
				t.Errorf("exit code = %d, want 1", code)
			}
			record := logs.Wait(t, "failed", servertest.Fields{"level": "ERROR", "command": test.command})
			if cause, _ := record["error"].(string); !strings.Contains(cause, test.want) {
				t.Errorf("logged %q, want %q", cause, test.want)
			}
		})
	}
}

func TestBadDatabaseURLsAreNeverLogged(t *testing.T) {
	t.Parallel()
	const secret = "hunter2"
	for _, url := range []string{
		secret,
		"host=db password = " + secret + " port=x",
		"postgres://user:" + secret + "@db:port/%zz",
	} {
		for _, command := range []string{"serve", "migrate"} {
			code, logs := run(t, env{config.DatabaseURL: url}, command)
			if code != 1 || strings.Contains(logs.String(), secret) {
				t.Errorf("%s with %q: exit code %d, logs %s; want 1 and no secret", command, url, code, logs)
			}
		}
	}
}

func TestHealthcheckAsksWhereTheServiceListens(t *testing.T) {
	t.Parallel()
	for listen, configured := range map[string]string{
		"[::1]:0":     "",
		"127.0.0.1:0": "",
		"0.0.0.0:0":   "0.0.0.0",
		":0":          "",
	} {
		listener, err := net.Listen("tcp", listen)
		if err != nil {
			t.Fatal(err)
		}
		service := &http.Server{Handler: http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})}
		go func() { _ = service.Serve(listener) }()
		t.Cleanup(func() { _ = service.Close() })

		addr := listener.Addr().String()
		if configured != "" || listen == ":0" {
			_, port, _ := net.SplitHostPort(addr)
			addr = net.JoinHostPort(configured, port)
		}
		if code, logs := run(t, env{config.ListenAddr: addr}, "healthcheck"); code != 0 {
			t.Errorf("health check of %s = %d, want 0; logs:\n%s", addr, code, logs)
		}
	}
}

func TestHealthcheckRepeatsWhatTheServiceSays(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name         string
		status, code int
	}{
		{"ready", http.StatusOK, 0},
		{"not ready", http.StatusServiceUnavailable, 1},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			mux := http.NewServeMux()
			mux.HandleFunc(httpserver.ReadyPath, func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(test.status)
			})
			service := httptest.NewServer(mux)
			defer service.Close()

			code, logs := run(t, env{config.ListenAddr: service.Listener.Addr().String()}, "healthcheck")

			if code != test.code {
				t.Errorf("exit code = %d, want %d; logs:\n%s", code, test.code, logs)
			}
		})
	}
}

func TestServeRefusesHugeRequests(t *testing.T) {
	t.Parallel()
	server := servertest.Start(t, unreachable)
	huge := strings.Repeat("x", 5<<20)
	_, knowledgeErr := server.Knowledge.GetVersion(t.Context(), connect.NewRequest(&knowledgev1.GetVersionRequest{Item: huge}))
	_, viewsErr := server.Views.ListViews(t.Context(), connect.NewRequest(&viewv1.ListViewsRequest{Contract: huge}))
	_, tasksErr := server.Tasks.Get(t.Context(), connect.NewRequest(&taskv1.GetRequest{Id: huge}))
	for service, err := range map[string]error{"knowledge": knowledgeErr, "views": viewsErr, "tasks": tasksErr} {
		if connect.CodeOf(err) != connect.CodeResourceExhausted {
			t.Errorf("5 MiB sent to %s = %v, want resource exhausted", service, err)
		}
	}
}

func TestServeTakesWishes(t *testing.T) {
	t.Parallel()
	server := servertest.Start(t, unreachable)
	request, err := http.NewRequestWithContext(t.Context(), http.MethodPost, server.URL+"/wish", strings.NewReader("wish=more"))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	request.Header.Set("Sec-Fetch-Site", "same-origin")
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = response.Body.Close() }()
	// Tests are built without a commit, so it says that before it looks at anything else.
	said, err := io.ReadAll(response.Body)
	if err != nil || response.StatusCode != http.StatusBadRequest || !strings.Contains(string(said), "which commit") {
		t.Errorf("a wish gave %d %q %v", response.StatusCode, said, err)
	}
}

func TestJSONWithUnknownFieldsIsRefused(t *testing.T) {
	t.Parallel()
	server := servertest.Start(t, unreachable)
	const source = `"@type": "type.googleapis.com/denden.knowledge.v1.Source", "uri": "x"`
	for _, contentType := range []string{"application/json", "application/json; charset=utf-8"} {
		for value, want := range map[string]int{
			source:                         http.StatusServiceUnavailable, // It gets as far as the missing database.
			source + `, "revison": "typo"`: http.StatusBadRequest,
		} {
			body := `{"item": "a", "value": {` + value + `}, "source": {"uri": "https://example.com"}}`
			request, err := http.NewRequestWithContext(t.Context(), http.MethodPost,
				server.URL+knowledgev1connect.KnowledgeServicePutVersionProcedure, strings.NewReader(body))
			if err != nil {
				t.Fatal(err)
			}
			request.Header.Set("Content-Type", contentType)
			request.Header.Set("Authorization", "Bearer "+servertest.Secret)
			response, err := http.DefaultClient.Do(request)
			if err != nil {
				t.Fatal(err)
			}
			_ = response.Body.Close()
			if response.StatusCode != want {
				t.Errorf("%s as %s = %d, want %d", body, contentType, response.StatusCode, want)
			}
		}
	}
}

func TestServeStaysUpButUnreadyWithoutItsDatabase(t *testing.T) {
	t.Parallel()
	server := servertest.Start(t, unreachable)
	if status, _ := servertest.Get(t, server.URL+httpserver.LivePath); status != http.StatusOK {
		t.Errorf("live = %d, want 200", status)
	}
	if status, _ := servertest.Get(t, server.URL+httpserver.ReadyPath); status != http.StatusServiceUnavailable {
		t.Errorf("ready = %d, want 503", status)
	}
	if code := server.Stop(); code != 0 {
		t.Errorf("exit code = %d, want 0", code)
	}
}
