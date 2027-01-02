//go:build cluster

// Package home_test proves scripts/den.sh with real containers: that Den is
// backed up, restored, and upgraded without losing anything.
package home_test

import (
	"bytes"
	"crypto/rand"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/anypb"

	driftv1 "github.com/davecarr1024/denden/gen/denden/drift/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/gen/denden/task/v1/taskv1connect"

	"github.com/davecarr1024/denden/internal/authority"
	"github.com/davecarr1024/denden/internal/config"
	"github.com/davecarr1024/denden/internal/testkit/eventually"
	"github.com/davecarr1024/denden/internal/testkit/servertest"
)

// home is a Den of its own, run from a copy of this checkout.
type home struct {
	t       *testing.T
	source  string
	dir     string
	project string
	port    string
	path    string // Where to look for programs first.
	env     []string
}

// in returns the same Den for a subtest.
func (h *home) in(t *testing.T) *home {
	subtest := *h
	subtest.t = t
	return &subtest
}

// backup returns the newest backup.
func (h *home) backup() string {
	h.t.Helper()
	backups, err := filepath.Glob(filepath.Join(h.dir, "home", "backups", "*"))
	if err != nil {
		h.t.Fatal(err)
	}
	return backups[len(backups)-1]
}

func newHome(t *testing.T, source string) *home {
	t.Helper()
	h := &home{
		t: t, source: source, dir: t.TempDir(), port: freePort(t),
		project: "denden-test-" + os.Getenv("DENDEN_TEST_RUN") + "-home-" + strings.ToLower(rand.Text()[:8]),
	}
	t.Cleanup(func() {
		for _, project := range []string{h.project, h.project + "-copy"} {
			h.docker("compose", "--project-name", project, "down", "--remove-orphans")
		}
		for _, volume := range h.volumes() {
			h.docker("volume", "rm", volume)
		}
		versions, _ := filepath.Glob(filepath.Join(h.dir, "home", "versions", "*.yaml"))
		for _, version := range versions {
			// Another Den of this test may have removed it.
			_, _ = try("", nil, "docker", "image", "rm", "denden:home-"+strings.TrimSuffix(filepath.Base(version), ".yaml"))
		}
	})
	return h
}

// copySource commits this checkout as it is now, also what is not committed yet,
// to a new repository.
func copySource(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	run(t, "", nil, "bash", "-c", `cd "$(git rev-parse --show-toplevel)" &&
		git ls-files --cached --others --exclude-standard -z | while IFS= read -r -d '' file; do
			[ ! -e "$file" ] || printf '%s\0' "$file"
		done | tar --null --files-from - --create | tar --extract --directory "$0"`, dir)
	run(t, dir, nil, "git", "init", "--quiet")
	commit(t, dir)
	return dir
}

// copyRepository returns another repository with the same commits.
func copyRepository(t *testing.T, source string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "copy")
	run(t, "", nil, "git", "clone", "--quiet", source, dir)
	return dir
}

// commit stores every change in a repository and returns its name.
func commit(t *testing.T, dir string) string {
	t.Helper()
	run(t, dir, nil, "git", "add", "--all")
	run(t, dir, nil, "git", "-c", "user.name=test", "-c", "user.email=test@example.com", "commit", "--quiet", "--message", "test")
	return strings.TrimSpace(run(t, dir, nil, "git", "rev-parse", "HEAD"))
}

// addMigration writes the migration that follows the real ones.
func addMigration(t *testing.T, dir, sql string) {
	t.Helper()
	existing, err := filepath.Glob(filepath.Join(dir, "internal/postgres/migrations/*.sql"))
	if err != nil {
		t.Fatal(err)
	}
	name := fmt.Sprintf("%04d_test.sql", len(existing)+1)
	if err := os.WriteFile(filepath.Join(filepath.Dir(existing[0]), name), []byte(sql), 0o600); err != nil {
		t.Fatal(err)
	}
}

func freePort(t *testing.T) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = listener.Close() }()
	return strconv.Itoa(listener.Addr().(*net.TCPAddr).Port)
}

func try(dir string, env []string, name string, args ...string) (string, error) {
	command := exec.Command(name, args...)
	command.Dir, command.Env = dir, append(os.Environ(), env...)
	out := &bytes.Buffer{}
	command.Stdout, command.Stderr = out, out
	err := command.Run()
	return out.String(), err
}

func run(t *testing.T, dir string, env []string, name string, args ...string) string {
	t.Helper()
	out, err := try(dir, env, name, args...)
	if err != nil {
		t.Fatalf("%s %q: %v\n%s", name, args, err, out)
	}
	return out
}

func (h *home) docker(args ...string) string {
	h.t.Helper()
	return run(h.t, "", nil, "docker", args...)
}

func (h *home) volumes() []string {
	h.t.Helper()
	return strings.Fields(h.docker("volume", "ls", "--quiet", "--filter", "name=^"+h.project+"-"))
}

func (h *home) program() string { return filepath.Join(h.dir, "bin", "denden") }

func (h *home) try(script string, args ...string) (string, error) {
	return try(h.source, append([]string{
		"PATH=" + h.path + os.Getenv("PATH"),
		// A value in the owner's shell must not relabel Den.
		"DENDEN_INSTANCE=Other", "DENDEN_HOME_PROJECT=" + h.project, "DENDEN_HOME_PORT=" + h.port,
		"DENDEN_HOME_DIR=" + filepath.Join(h.dir, "home"), "DENDEN_HOME_PROGRAM=" + h.program(),
	}, h.env...), script, args...)
}

func (h *home) script(args ...string) string {
	h.t.Helper()
	out, err := h.try("scripts/den.sh", args...)
	if err != nil {
		h.t.Fatalf("den.sh %q: %v\n%s", args, err, out)
	}
	return out
}

// refused runs a command that must fail, and say why.
func (h *home) refused(why string, args ...string) string {
	h.t.Helper()
	out, err := h.try("scripts/den.sh", args...)
	h.path = ""
	h.t.Logf("den.sh %q:\n%s", args, out)
	if err == nil || !strings.Contains(out, why) {
		h.t.Fatalf("den.sh %q = %v, want it to fail with %q", args, err, why)
	}
	return out
}

// denden runs the installed program, as a person would.
func (h *home) denden(args ...string) string {
	h.t.Helper()
	return run(h.t, h.dir, []string{"DENDEN_SERVER_URL=http://localhost:" + h.port}, h.program(), args...)
}

// tasks returns a client that submits as a person whom Den knows by name.
func (h *home) tasks() taskv1connect.TaskServiceClient {
	return taskv1connect.NewTaskServiceClient(&http.Client{Transport: authority.As("ann", http.DefaultTransport)}, "http://localhost:"+h.port)
}

// ask submits a drift check of projects that do not exist.
func (h *home) ask(key string) {
	h.t.Helper()
	input, err := anypb.New(&driftv1.CheckDriftRequest{
		Record:   &driftv1.Repository{Name: "nobody/record", Commit: strings.Repeat("a", 40)},
		Projects: []*driftv1.Repository{{Name: "nobody/project", Commit: strings.Repeat("b", 40)}},
	})
	if err != nil {
		h.t.Fatal(err)
	}
	tasks := h.tasks()
	if _, err := tasks.Submit(h.t.Context(), connect.NewRequest(&taskv1.SubmitRequest{
		Key: key, Contract: "denden.drift.v1.DriftService.CheckDrift", ContractVersion: 1, Input: input,
	})); err != nil {
		h.t.Fatalf("submit: %v", err)
	}
}

func (h *home) sql(statement string) string {
	h.t.Helper()
	return h.docker("exec", h.project+"-postgres-1", "psql", "--username", "denden", "--no-align", "--tuples-only", "--command", statement)
}

func (h *home) expectVersion(commit string) {
	h.t.Helper()
	for _, service := range []string{"server", "worker", "postgres"} {
		container := h.project + "-" + service + "-1"
		got := h.docker("inspect", "--format", "{{.HostConfig.RestartPolicy.Name}}", container)
		if strings.TrimSpace(got) != "always" {
			h.t.Errorf("%s restart policy is %q, want always", service, got)
		}
	}
	image := h.docker("inspect", "--format", "{{.Config.Image}}", h.project+"-server-1")
	if got, want := strings.TrimSpace(image), "denden:home-"+commit; got != want {
		h.t.Fatalf("the server runs %q, want %q", got, want)
	}
	h.expectCommit(commit)
	status, body := servertest.Get(h.t, "http://localhost:"+h.port+"/")
	if status != http.StatusOK || !strings.Contains(body, " · Den</title>") {
		h.t.Errorf("expected the Den overview, got %d:\n%s", status, body)
	}
	if got := h.denden("tasks"); !strings.Contains(got, "asked") || !strings.Contains(got, "using http://localhost:"+h.port) {
		h.t.Fatalf("Den lost its task, or does not say who answered:\n%s", got)
	}
	if left := h.docker("ps", "--all", "--quiet", "--filter", "label=com.docker.compose.project="+h.project+"-copy"); left != "" {
		h.t.Errorf("the copy is still there: %s", left)
	}
}

// expectCommit gives Den's worker a small task, and expects the stored attempt to
// name the commit that was archived for the worker's image.
func (h *home) expectCommit(commit string) {
	h.t.Helper()
	// A text of its own, so that no earlier result is reused.
	key := "commit-" + strings.ToLower(rand.Text()[:8])
	input, err := anypb.New(&driftv1.CompareRequest{Claims: &driftv1.Claims{
		Claims: []*driftv1.Claim{{Project: "nobody/project", Heading: "Commit", Text: key}},
	}})
	if err != nil {
		h.t.Fatal(err)
	}
	tasks := h.tasks()
	if _, err := tasks.Submit(h.t.Context(), connect.NewRequest(&taskv1.SubmitRequest{
		Key: key, Contract: "denden.drift.v1.DriftService.Compare", ContractVersion: 1, Input: input,
	})); err != nil {
		h.t.Fatalf("submit: %v", err)
	}
	var task *taskv1.Task
	eventually.Within(h.t, time.Minute, "the worker to complete a task", func() error {
		response, err := tasks.Get(h.t.Context(), connect.NewRequest(&taskv1.GetRequest{Id: key}))
		if err != nil {
			return err
		}
		if task = response.Msg.Task; task.State != taskv1.State_STATE_SUCCEEDED {
			return fmt.Errorf("the task is %s", task.State)
		}
		return nil
	})
	if len(task.Attempts) != 1 || task.Attempts[0].Build != commit {
		h.t.Fatalf("the attempts are %v, want one by a worker built from %s", task.Attempts, commit)
	}
}

// expectNames asks for the overview under each host name, as a proxy that passes
// the name on would.
func (h *home) expectNames(want map[string]int) {
	h.t.Helper()
	for name, status := range want {
		request, err := http.NewRequestWithContext(h.t.Context(), http.MethodGet, "http://localhost:"+h.port+"/", nil)
		if err != nil {
			h.t.Fatal(err)
		}
		request.Host = name
		response, err := http.DefaultClient.Do(request)
		if err != nil {
			h.t.Fatal(err)
		}
		_ = response.Body.Close()
		if response.StatusCode != status {
			h.t.Errorf("asked for as %s, Den answered %d, want %d", name, response.StatusCode, status)
		}
	}
}

// expectPeople sends an empty request as each of them, which only a person is told about.
func (h *home) expectPeople(want map[string]int) {
	h.t.Helper()
	for login, status := range want {
		request, err := http.NewRequestWithContext(h.t.Context(), http.MethodPost, "http://localhost:"+h.port+"/wish", http.NoBody)
		if err != nil {
			h.t.Fatal(err)
		}
		request.Header.Set("Sec-Fetch-Site", "same-origin")
		request.Header.Set("Tailscale-User-Login", login)
		response, err := http.DefaultClient.Do(request)
		if err != nil {
			h.t.Fatal(err)
		}
		_ = response.Body.Close()
		if response.StatusCode != status {
			h.t.Errorf("a request of %q gave %d, want %d", login, response.StatusCode, status)
		}
	}
}

// Starting a Den takes long, so one does it, and then five go through
// everything at once: that one is set up and upgraded, and four are made from its
// backup. The upgrades of one all fail on the copy, those of another only at home, one
// goes back to the version before, and one is upgraded without moving its data. What
// the others do not need stands in a part of its own, so that they do not wait for it.
// They mostly wait for Docker, so side by side they take little more than one.
func TestDenKeepsEverything(t *testing.T) {
	t.Parallel()
	source := copySource(t)
	first := strings.TrimSpace(run(t, source, nil, "git", "rev-parse", "HEAD"))
	h, restored := newHome(t, source), newHome(t, copyRepository(t, source))
	broken, inPlace := newHome(t, copyRepository(t, source)), newHome(t, copyRepository(t, source))
	atHome := newHome(t, copyRepository(t, source))
	h.refused("there is no Den yet", "backup")
	h.behindProxy()
	// Nobody could act there, so nothing starts before somebody is named.
	h.stub("tailscale", "echo '{}'\n")
	h.refused("Tailscale does not say whose machine this is", "up", first)
	h.behindProxy()
	started := h.script("up", first)
	h.path = ""
	if !strings.Contains(started, "http://localhost:"+h.port) || strings.Contains(started, "owner@example.com") {
		t.Errorf("up does not say where Den is, or says who its owner is:\n%s", started)
	}
	h.expectPeople(map[string]int{"owner@example.com": http.StatusBadRequest, "eve@example.com": http.StatusForbidden, "": http.StatusForbidden})
	h.ask("asked")
	// A backup scheduled under the old name must find the same installation.
	out, err := h.try("scripts/home.sh", "backup")
	if err != nil {
		t.Fatalf("back up through home.sh: %v\n%s", err, out)
	}
	lines := strings.Split(strings.TrimSpace(out), "\n")
	backup := lines[len(lines)-1]

	t.Run("restored", func(t *testing.T) {
		t.Parallel()
		h := restored.in(t)
		h.script("restore", backup)
		h.expectVersion(first)
		h.failOnTheCopy(first)

		// Damaged data is a reason to restore, so it must not prevent that.
		h.sql("DROP TABLE transitions, tasks, trees CASCADE")
		h.sql("DROP SCHEMA public CASCADE")
		h.behindProxy()
		h.script("restore", backup)
		h.path = ""
		h.expectVersion(first)
		// The backup does not say who may act, so the restore asks Tailscale.
		h.expectPeople(map[string]int{"owner@example.com": http.StatusBadRequest, "eve@example.com": http.StatusForbidden})
		h.sendsItsKnowledgeAway()
	})
	t.Run("broken", func(t *testing.T) {
		t.Parallel()
		h := broken.in(t)
		h.script("restore", backup)
		// A version of its own, so that no other Den here removes its image.
		addMigration(t, h.source, "CREATE TABLE later (a integer)")
		next := commit(t, h.source)
		h.script("up", next)
		h.goBack(first, next, backup)
		h.expectVersion(first)
	})
	t.Run("in place", func(t *testing.T) {
		t.Parallel()
		h := inPlace.in(t)
		h.script("restore", backup)
		// A backup holds no login, and an upgrade in place has to keep the writer.
		h.signsIn()
		same := h.takesOverInPlace(first)
		h.expectWriter(same)
	})
	t.Run("at home", func(t *testing.T) {
		t.Parallel()
		h := atHome.in(t)
		h.script("restore", backup)
		// It has a writer, so that each of these upgrades has one to stop.
		h.signsIn()
		h.failAtHome(first)
	})
	t.Run("upgraded", func(t *testing.T) {
		t.Parallel()
		h := h.in(t)
		h.refused("say their logins", "people", "eve")
		h.script("people", "owner@example.com,bob@github")
		h.expectPeople(map[string]int{"owner@example.com": http.StatusBadRequest, "bob@github": http.StatusBadRequest, "eve@example.com": http.StatusForbidden})
		if out := h.script("people"); strings.TrimSpace(out) != "owner@example.com,bob@github" {
			t.Errorf("the people are %q", out)
		}
		h.script("stop")
		h.script("start-again")
		h.expectNames(map[string]int{"den.example.ts.net": http.StatusOK, "other.example.ts.net": http.StatusMisdirectedRequest})
		// Without it, Den would send no alerts.
		if env := h.docker("inspect", "--format", "{{json .Config.Env}}", h.project+"-server-1"); !strings.Contains(env, `"DENDEN_PUBLIC_NAME=den.example.ts.net"`) {
			// Not what it has instead, because the workers' secret is among it.
			t.Error("the server does not know its public name")
		}
		// The address is asked for, kept on the machine, and given to the server alone.
		if out, err := h.try("bash", "-c", `echo "https://127.0.0.1:1/ping?from=den" | scripts/den.sh heartbeat`); err != nil {
			t.Fatalf("set the heartbeat: %v\n%s", err, out)
		}
		if env := h.docker("inspect", "--format", "{{json .Config.Env}}", h.project+"-server-1"); !strings.Contains(env, `"DENDEN_HEARTBEAT_URL=https://127.0.0.1:1/ping?from=den"`) {
			t.Error("the server does not have the heartbeat address")
		}
		if out, err := h.try("bash", "-c", `echo http://watcher.example | scripts/den.sh heartbeat`); err == nil || !strings.Contains(out, "not an https address") {
			t.Errorf("an address that is not of https: %v\n%s", err, out)
		}
		// Input that ends with nothing to read erases nothing.
		if out, err := h.try("bash", "-c", `scripts/den.sh heartbeat </dev/null`); err == nil || !strings.Contains(out, "stays as it was") {
			t.Errorf("closed input: %v\n%s", err, out)
		}
		// Restart the server while the database and worker keep running.
		// The stored question must still be there when the server is ready.
		h.docker("restart", h.project+"-server-1")
		eventually.Within(t, time.Minute, "Den to answer after its server restarts", func() error {
			if state := strings.TrimSpace(h.docker("inspect", "--format", "{{.State.Health.Status}}", h.project+"-server-1")); state != "healthy" {
				return fmt.Errorf("server is %s", state)
			}
			return nil
		})
		h.expectVersion(first)
		h.startsAWriter(first)
		h.expectSecret()
		h.hidesItsSecret()
		h.replacesItsSecret()
		addMigration(t, h.source, "CREATE TABLE more (a integer)")
		next := commit(t, h.source)
		// Den stays as it is while a private worker cannot finish.
		h.stub("docker", `case "$*" in *" stop "*writer*) exit 1 ;; esac
PATH="${PATH#*:}" exec docker "$@"
`)
		h.refused("a private worker did not finish", "up", next)
		h.expectVersion(first)
		// A Stop pressed while the new version is tried holds, and the update gives up.
		h.stub("docker", `case "$*" in *"-copy "*" migrate preflight"*)
	curl -s --noproxy localhost -o /dev/null -H 'Sec-Fetch-Site: same-origin' -H 'Tailscale-User-Login: owner@example.com' -d to=stop "http://localhost:$DENDEN_HOME_PORT/stop" ;;
esac
PATH="${PATH#*:}" exec docker "$@"
`)
		h.refused("Den was used meanwhile", "up", next)
		if _, state := servertest.Get(t, "http://localhost:"+h.port+"/stop/state"); state != "true" {
			t.Errorf("a Stop during an update that failed did not hold: stopped = %q", state)
		}
		h.script("start-again")
		h.expectVersion(first)
		// A run that was cut off leaves the database held still, until thaw.
		h.sql("ALTER DATABASE denden SET denden.frozen_at = '2000-01-01T00:00:00Z'")
		h.sql("ALTER DATABASE denden SET default_transaction_read_only = on")
		h.script("thaw")
		if got := strings.TrimSpace(h.sql("SHOW default_transaction_read_only")); got != "off" {
			t.Errorf("thaw left Den read-only: %q", got)
		}
		h.expectVersion(first)
		h.stub("docker", `echo "$*" >>"$DENDEN_HOME_DIR/calls"
case "$*" in *"-copy "*" migrate preflight"*)
	page="$(curl -s --noproxy localhost -w ' %{http_code}' "http://localhost:$DENDEN_HOME_PORT/overview")"
	case "$page" in *"Den is updating"*" 200") echo "200 read-only" >>"$DENDEN_HOME_DIR/during" ;;
	*) echo "${page##* }" >>"$DENDEN_HOME_DIR/during" ;; esac ;;
esac
PATH="${PATH#*:}" exec docker "$@"
`)
		h.script("up", next)
		h.path = ""
		times, err := os.ReadFile(filepath.Join(h.dir, "home", "times"))
		if err != nil || !regexp.MustCompile(`^build \d+s\nwait \d+s\nbackup \d+s\nrestore \d+s\ncompare \d+s\ndrill \d+s\nswitch \d+s\n$`).Match(times) {
			t.Errorf("the parts of the upgrade are not noted: %q, %v", times, err)
		}
		sizes, err := os.ReadFile(filepath.Join(h.dir, "home", "sizes"))
		said := `^backup [0-9.]+[KMG], database [0-9]+ [kMG]B; largest: (\w+ [0-9]+ [kMG]B(, )?){3}(; waited: cpu [0-9]+% mem [0-9]+% io [0-9]+%)?\n$`
		if err != nil || !regexp.MustCompile(said).Match(sizes) {
			t.Errorf("the sizes of the data are not noted: %q, %v", sizes, err)
		}
		kinds, err := os.ReadFile(filepath.Join(h.dir, "home", "kinds"))
		if err != nil || !regexp.MustCompile(`^tasks [0-9]+MB, [0-9]+MB of it in a day, pieces [0-9]+MB; most: .*\n$`).Match(kinds) {
			t.Errorf("what the tasks hold is not noted: %q, %v", kinds, err)
		}
		calls, err := os.ReadFile(filepath.Join(h.dir, "home", "calls"))
		if err != nil {
			t.Fatal(err)
		}
		// What the writer does was paid for, and it needs the server to finish.
		stops := stopped(string(calls))
		// The server goes on showing Den while the rest is stopped and it is tried
		// on a copy, and goes only for the switch.
		if len(stops) < 2 || !slices.Contains(stops[0], "writer") || !slices.Contains(stops[0], "reviewer") ||
			slices.Contains(slices.Concat(stops...), "server") {
			t.Errorf("the private workers are not stopped first, or the server is stopped:\n%s", calls)
		}
		during, err := os.ReadFile(filepath.Join(h.dir, "home", "during"))
		if err != nil || !strings.Contains(string(during), "200 read-only") {
			t.Errorf("Den was not read while it was tried on a copy: %q, %v", during, err)
		}
		h.expectVersion(next)
		h.sql("SELECT * FROM more")
		h.script("up", next) // Starting the same version again changes nothing.
		h.expectVersion(next)
		h.expectWriter(next)
		h.expectSecret()
		h.buildsAgain(next)
		full := h.try
		if out, err := full("bash", "-c", `DENDEN_HOME_ROOM_MB=999999999 scripts/den.sh up "$0"`, h.newerCommit()); err == nil ||
			!strings.Contains(out, "not enough room on the disk") {
			h.t.Errorf("up on a full disk: %v\n%s", err, out)
		}
		h.expectVersion(next)
		h.script("restore", backup)
		h.expectVersion(first)
		h.expectWriter(first)
		h.signsInToCodex()
		h.script("logout", "claude")
		h.script("up")
		if left := h.docker("ps", "--all", "--quiet", "--filter", "name=^"+h.project+"-writer-"); left != "" {
			t.Errorf("a writer is left without a login: %s", left)
		}
	})
}

// newerCommit returns a commit that follows the one that Den runs.
func (h *home) newerCommit() string {
	h.t.Helper()
	if err := os.WriteFile(filepath.Join(h.source, "NEWER"), []byte("newer"), 0o600); err != nil {
		h.t.Fatal(err)
	}
	return commit(h.t, h.source)
}

// takesOverInPlace upgrades to a version that keeps the data as it is, which never
// holds Den still, and returns it. One that does not start gives way to the one before.
func (h *home) takesOverInPlace(old string) string {
	h.t.Helper()
	change := func(text string) string {
		if err := os.WriteFile(filepath.Join(h.source, "CHANGED"), []byte(text), 0o600); err != nil {
			h.t.Fatal(err)
		}
		return commit(h.t, h.source)
	}
	broken := change("one")
	h.stub("docker", "TARGET="+broken+`
case "$*" in *"--project-name $DENDEN_HOME_PROJECT "*" up "*server) if [ "$DENDEN_IMAGE" = "denden:home-$TARGET" ]; then exit 1; fi ;; esac
PATH="${PATH#*:}" exec docker "$@"
`)
	h.refused("goes back to", "up", broken)
	h.expectVersion(old)

	// So does one whose pages fail once it has taken over.
	bad := change("pages fail")
	h.stub("curl", "BAD="+bad+`
case "$*" in *"//localhost:$DENDEN_HOME_PORT/trouble")
	# Only the new version fails, not the one that Den ran before.
	case "$(docker inspect --format '{{.Config.Image}}' "$DENDEN_HOME_PROJECT-server-1")" in
	*"$BAD") printf 503; exit 0 ;;
	esac ;;
esac
PATH="${PATH#*:}" exec curl "$@"
`)
	h.refused("its page /trouble does not load", "up", bad)
	h.expectVersion(old)
	if env := h.docker("inspect", "--format", "{{json .Config.Env}}", h.project+"-server-1"); !strings.Contains(env, "DENDEN_WENT_BACK="+bad[:12]+" /trouble") {
		h.t.Errorf("Den is not told what it did not keep: %s", env)
	}

	// Work that the version cannot do, and that comes after the first
	// look, is still seen before it takes over.
	late := change("late")
	h.stub("docker", `case "$*" in *"--project-name $DENDEN_HOME_PROJECT "*" stop server")
	PATH="${PATH#*:}" docker exec "$DENDEN_HOME_PROJECT-postgres-1" psql --username denden --command "
		INSERT INTO trees VALUES ('late-work');
		INSERT INTO tasks (id, root, state, contract, contract_version, human, stalled, record)
		VALUES ('late-work', 'late-work', 1, 'gone.Contract', 3, false, false, '')" ;;
esac
PATH="${PATH#*:}" exec docker "$@"
`)
	h.refused("late-work needs version 3 of gone.Contract", "up", late)
	h.expectVersion(old)
	h.sql("DELETE FROM tasks WHERE id = 'late-work'; DELETE FROM trees WHERE root = 'late-work'")

	next := change("two")
	volumes := h.volumes()
	// No copy is made, and Den is not held still.
	h.stub("docker", `case "$*" in *"-copy "*) echo copy >>"$DENDEN_HOME_DIR/during" ;;
*" stop worker")
	curl -s --noproxy localhost "http://localhost:$DENDEN_HOME_PORT/overview" | grep -c "Den is updating" >>"$DENDEN_HOME_DIR/during" ;;
esac
PATH="${PATH#*:}" exec docker "$@"
`)
	h.script("up", next)
	h.expectVersion(next)
	times, err := os.ReadFile(filepath.Join(h.dir, "home", "times"))
	if err != nil || !regexp.MustCompile(`(?m)^away \d+s\nswitch \d+s$`).Match(times) {
		h.t.Errorf("how long the pages were away is not noted: %q, %v", times, err)
	}
	during, err := os.ReadFile(filepath.Join(h.dir, "home", "during"))
	if err != nil || strings.TrimSpace(string(during)) != "0" {
		h.t.Errorf("a version that keeps its data was tried on a copy, or Den was held still: %q, %v", during, err)
	}
	if got := h.volumes(); !slices.Equal(got, volumes) {
		h.t.Errorf("the data moved: %q, was %q", got, volumes)
	}

	// A page that failed already does not hold up an unrelated repair.
	repair := change("three")
	h.stub("curl", `case "$*" in */trouble) printf 503; exit 0 ;; esac
PATH="${PATH#*:}" exec curl "$@"
`)
	h.script("up", repair)
	h.expectVersion(repair)
	return repair
}

// stopped returns the services of each call that stops some, in their order.
func stopped(calls string) [][]string {
	var stops [][]string
	for line := range strings.Lines(calls) {
		if _, services, found := strings.Cut(line, " stop "); found {
			stops = append(stops, strings.Fields(services))
		}
	}
	return stops
}

const login = "sk-ant-oat01-test-only"

// signsInToCodex starts the reviewer and takes it away again. A stand-in answers
// for Codex, which would ask OpenAI, so no account is needed.
func (h *home) signsInToCodex() {
	h.t.Helper()
	signsInWith := func(account string) {
		h.stub("docker", `case "$*" in
*" --entrypoint codex "*"login status") echo "$*" >>"$DENDEN_HOME_DIR/codex-calls"; echo "Logged in using `+account+`" >&2 ;;
*" --entrypoint codex "*) echo "$*" >>"$DENDEN_HOME_DIR/codex-calls" ;;
*) PATH="${PATH#*:}" exec docker "$@" ;;
esac
`)
	}
	signsInWith("an API key")
	h.refused("not a login of a ChatGPT plan", "login", "codex")
	calls, err := os.ReadFile(filepath.Join(h.dir, "home", "codex-calls"))
	if err != nil || !strings.Contains(string(calls), "reviewer logout\n") {
		h.t.Errorf("a refused login is left where it is: %v\n%s", err, calls)
	}
	for call := range strings.Lines(string(calls)) {
		if !strings.Contains(call, " --env DENDEN_WORKER_SECRET= ") {
			h.t.Errorf("Codex gets the workers' secret in %s", call)
		}
	}
	signsInWith("ChatGPT")
	h.script("login", "codex")
	h.path = ""
	reviewers := func() string {
		return h.docker("ps", "--quiet", "--filter", "name=^"+h.project+"-reviewer-")
	}
	if reviewers() == "" {
		h.t.Error("no reviewer runs after a login")
	}

	h.script("logout", "codex")

	if left := reviewers(); left != "" {
		h.t.Errorf("a reviewer is left without a login: %s", left)
	}
	if left := h.docker("volume", "ls", "--quiet", "--filter", "name=^"+h.project+"-codex-login"); left != "" {
		h.t.Errorf("the login is left in %s", left)
	}
}

// give offers Den a token of a Claude plan.
func (h *home) give(token string) (string, error) {
	return h.try("bash", "-c", `printf '%s\n' "$0" | scripts/den.sh login claude`, token)
}

// signsIn gives Den a login that it takes, and a budget for each month.
func (h *home) signsIn() {
	h.t.Helper()
	out, err := h.give(login + strings.Repeat("x", 90))
	if err != nil || strings.Contains(out, login) {
		h.t.Fatalf("login = %v, and must not show the token:\n%s", err, out)
	}
	h.script("budget", "12.50")
}

// startsAWriter gives Den a login, which no server ever sees because there is
// nothing to write, and a budget for each month.
func (h *home) startsAWriter(commit string) {
	h.t.Helper()
	h.refused("say whose login", "login")
	h.refused("say whose login", "login", "nobody")
	h.refused("say how many dollars", "budget", "lots")
	if out, err := h.give("sk-ant-api03-" + strings.Repeat("x", 90)); err == nil || !strings.Contains(out, "not a whole token of a Claude plan") {
		h.t.Fatalf("a key that bills money gave %v:\n%s", err, out)
	}
	h.signsIn()
	h.expectWriter(commit)
	h.refused("say how many writers", "writers", "0")
	h.expectWriters(2)
	h.script("writers", "1")
	h.expectWriters(1)
	h.script("writers", "2")
	h.expectWriters(2)
}

// expectWriters expects that many writers to run.
func (h *home) expectWriters(n int) {
	h.t.Helper()
	got := strings.Fields(h.docker("ps", "--all", "--quiet", "--filter", "name=^"+h.project+"-writer-"))
	if len(got) != n {
		h.t.Errorf("Den has %d writers, want %d", len(got), n)
	}
}

// expectWriter expects that Den still has its writer, the login of that alone, and
// its budget.
func (h *home) expectWriter(commit string) {
	h.t.Helper()
	inspect := func(service, format string) string {
		return h.docker("inspect", "--format", format, h.project+"-"+service+"-1")
	}
	const settings = "{{json .Config.Env}}"
	got := strings.TrimSpace(inspect("writer", "{{.Config.Image}} {{.State.Running}} {{.HostConfig.RestartPolicy.Name}}"))
	if want := "denden:home-" + commit + "-claude true always"; got != want {
		h.t.Errorf("the writer is %q, want %q", got, want)
	}
	if env := inspect("writer", settings); !strings.Contains(env, login) || !strings.Contains(env, "DENDEN_WRITE=claude") {
		h.t.Error("the writer does not have its login and its job")
	}
	for service, reaches := range map[string]bool{"server": true, "worker": false, "writer": false} {
		if got := strings.Contains(inspect(service, "{{json .NetworkSettings.Networks}}"), h.project+"_database"); got != reaches {
			h.t.Errorf("the %s is on the database's network: %v, want %v", service, got, reaches)
		}
	}
	for _, service := range []string{"server", "worker"} {
		if strings.Contains(inspect(service, settings), login) {
			h.t.Errorf("the %s has the writer's login", service)
		}
	}
	if env := inspect("server", settings); !strings.Contains(env, `"DENDEN_MONTHLY_BUDGET=12.50"`) {
		h.t.Error("the server lost its budget")
	}
}

// secret returns what Den's workers show its server.
func (h *home) secret() string {
	h.t.Helper()
	file := filepath.Join(h.dir, "home", "worker-secret")
	info, err := os.Stat(file)
	if err != nil {
		h.t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		h.t.Errorf("others can use the secret's file: %v", info.Mode())
	}
	secret, err := os.ReadFile(file)
	if err != nil || len(secret) != 65 {
		h.t.Fatalf("the secret has %d bytes with its newline, want 65: %v", len(secret), err)
	}
	return strings.TrimSpace(string(secret))
}

// expectSecret expects that each of Den's workers has a secret of its kind, that only the
// server has the one they are made from, and that only a worker does a worker's job.
func (h *home) expectSecret() {
	h.t.Helper()
	secret := h.secret()
	for service, secret := range map[string]string{
		"server": secret, "worker": authority.SecretOf("worker", secret), "writer": authority.SecretOf("writer", secret),
	} {
		env := h.docker("inspect", "--format", "{{json .Config.Env}}", h.project+"-"+service+"-1")
		if !strings.Contains(env, `"DENDEN_WORKER_SECRET=`+secret+`"`) {
			h.t.Errorf("the %s does not have the secret of its kind", service)
		}
		if service != "server" && strings.Contains(env, h.secret()) {
			h.t.Errorf("the %s has the server's secret", service)
		}
	}
	claim := func(options ...connect.ClientOption) error {
		_, err := taskv1connect.NewTaskServiceClient(http.DefaultClient, "http://localhost:"+h.port, options...).
			Claim(h.t.Context(), connect.NewRequest(&taskv1.ClaimRequest{}))
		return err
	}
	for name, options := range map[string][]connect.ClientOption{"nobody": nil, "a developer": {authority.Show(config.DevelopmentSecret)}} {
		if err := claim(options...); connect.CodeOf(err) != connect.CodeUnauthenticated {
			h.t.Errorf("a claim as %s = %v, want a refusal", name, err)
		}
	}
	// It offers nothing, so it gets nothing to do.
	if err := claim(authority.Show(secret)); err != nil {
		h.t.Errorf("a claim with the secret = %v, want it let through", err)
	}
}

// hidesItsSecret expects that what the writer starts, such as a model's program,
// cannot find out the secret.
func (h *home) hidesItsSecret() {
	h.t.Helper()
	writer := h.project + "-writer-1"
	// The first is Docker's init, and the other one the worker.
	seen := h.docker("exec", "--user", "node", "--env", "DENDEN_WORKER_SECRET=", writer, "sh", "-c", `
for process in /proc/[0-9]*; do
	if [ "$process" = "/proc/$$" ]; then continue; fi
	if ! name="$(tr '\0' ' ' <"$process/cmdline")"; then continue; fi
	case "$name" in "/denden work "* | *" -- /denden work "*) ;; *) continue ;; esac
	owner="$(sed -n 's/^Uid:\t\([0-9]*\).*/\1/p' "$process/status")"
	if cat "$process/environ" >/dev/null 2>&1; then can=open; else can=closed; fi
	echo "$owner $can"
done`)
	if lines := strings.Fields(seen); !slices.Equal(lines, []string{"0", "closed", "1000", "closed"}) {
		h.t.Errorf("a program of the writer's user finds the processes and their settings %q, want both closed", lines)
	}
}

// replacesItsSecret expects a new secret after somebody removed it, and that the
// writer still hears a stop and ends well.
func (h *home) replacesItsSecret() {
	h.t.Helper()
	old, writer := h.secret(), h.project+"-writer-1"
	h.docker("stop", "--time", "30", writer)
	if code := strings.TrimSpace(h.docker("inspect", "--format", "{{.State.ExitCode}}", writer)); code != "0" {
		h.t.Errorf("a writer that is told to stop exits with %s, want 0", code)
	}
	if err := os.Remove(filepath.Join(h.dir, "home", "worker-secret")); err != nil {
		h.t.Fatal(err)
	}
	out := h.script("up")
	if h.secret() == old || strings.Contains(out, h.secret()) {
		h.t.Error("the secret is the old one, or den.sh shows it")
	}
	h.expectSecret()
}

// buildsAgain replaces the image of Den's version by one as an older script built
// it, without its label and commit. It serves while it cannot be built again, and
// is built again as soon as it can.
func (h *home) buildsAgain(commit string) {
	h.t.Helper()
	run(h.t, h.source, nil, "bash", "-c", `git archive "$0" | docker build --quiet --tag "denden:home-$0" -`, commit)
	h.stub("docker", `case "$1" in build) exit 1 ;; esac
PATH="${PATH#*:}" exec docker "$@"
`)
	if out := h.script("up"); !strings.Contains(out, "commit is unknown") {
		h.t.Errorf("up does not say that the image lacks its commit:\n%s", out)
	}
	h.script("backup")
	h.path = ""
	h.script("up")
	h.expectVersion(commit)
}

// failOnTheCopy tries upgrades that must not touch Den.
func (h *home) failOnTheCopy(old string) {
	h.t.Helper()
	h.script("backup")
	run(h.t, h.backup(), nil, "sed", "-i", "/^transitions|/d", "contents")
	// An earlier run was cut short.
	h.docker("volume", "create", h.project+"-half")
	if err := os.WriteFile(filepath.Join(h.dir, "home", "unfinished"), []byte(h.project+"-half\n"), 0o600); err != nil {
		h.t.Fatal(err)
	}
	h.refused("the copy differs from the backup", "check") // It takes the newest.
	if left := h.volumes(); len(left) != 1 {
		h.t.Errorf("volumes are %q, want only the one of Den", left)
	}
	if err := os.Truncate(filepath.Join(h.backup(), "database"), 2000); err != nil {
		h.t.Fatal(err)
	}
	h.refused("cannot be restored", "check")
	// The owner is told until a backup can be restored again.
	told := func() string {
		return h.docker("inspect", "--format", "{{json .Config.Env}}", h.project+"-server-1")
	}
	if env := told(); !strings.Contains(env, "DENDEN_UNPROVEN=2") {
		h.t.Errorf("Den is not told that its backup is of no use: %s", env)
	}
	h.script("backup")
	h.script("check")
	if env := told(); !strings.Contains(env, `"DENDEN_UNPROVEN="`) {
		h.t.Errorf("Den still says that its backup is of no use: %s", env)
	}

	// A version that keeps its data outside the volume.
	run(h.t, h.source, nil, "sed", "-i", "s/postgres-data:/renamed-data:/", "compose.yaml")
	h.refused("keeps its data outside", "up", commit(h.t, h.source))
	h.expectVersion(old)

	for _, test := range []struct{ migration, stuck, why string }{
		{"CREATE TABLE more (a integer); SELECT * FROM nowhere", "", `relation \"nowhere\" does not exist`},
		{"UPDATE tasks SET human = NOT human", "", "the copy differs from the backup"},
		{"CREATE TABLE more (a integer)", `INSERT INTO trees VALUES ('stuck');
			INSERT INTO tasks (id, root, state, contract, contract_version, human, stalled, record)
			VALUES ('stuck', 'stuck', 1, 'gone.Contract', 3, false, false, '')`, "stuck needs version 3 of gone.Contract"},
	} {
		if test.stuck != "" {
			h.sql(test.stuck)
		}
		run(h.t, h.source, nil, "git", "reset", "--quiet", "--hard", old)
		addMigration(h.t, h.source, test.migration)

		out := h.refused(test.why, "up", commit(h.t, h.source))
		// Unfinished work is seen before anything is touched.
		if test.stuck != "" && (!strings.Contains(out, "waits for it") || strings.Contains(out, "backed up")) {
			h.t.Errorf("unfinished work did not hold the upgrade up at once:\n%s", out)
		}

		h.expectVersion(old)
		if got := strings.TrimSpace(h.sql("SELECT count(*) > 0, to_regclass('more') IS NULL FROM transitions")); got != "t|t" {
			h.t.Errorf("Den changed: %s", got)
		}
	}
}

// behindProxy gives Den a public name, as scripts/host.sh does, and stands in for the
// Tailscale of the machine, which owner@example.com put into their network.
func (h *home) behindProxy() {
	h.t.Helper()
	if err := os.WriteFile(filepath.Join(h.dir, "home", "public-name"), []byte("den.example.ts.net\n"), 0o600); err != nil {
		h.t.Fatal(err)
	}
	h.stub("tailscale", `echo '{"Self": {"UserID": 7}, "User": {"7": {"LoginName": "owner@example.com"}, "8": {"LoginName": "eve@example.com"}}}'
`)
}

// stub puts a program before the real one of that name, for the next command only.
func (h *home) stub(name, script string) {
	h.t.Helper()
	dir := h.t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"+script), 0o700); err != nil {
		h.t.Fatal(err)
	}
	h.path = dir + ":"
}

// failAtHome tries upgrades that work on the copy, and fail only then, but after
// which Den goes on.
func (h *home) failAtHome(old string) {
	h.t.Helper()
	addMigration(h.t, h.source, "CREATE TABLE evenmore (a integer)")
	next := commit(h.t, h.source)

	h.stub("docker", `case "$*" in *" rm --stop "*)
	/usr/bin/env PATH="${PATH#*:}" docker exec "$DENDEN_HOME_PROJECT-postgres-1" psql --username denden --command "BEGIN READ WRITE; INSERT INTO trees VALUES ('late'); COMMIT" ;;
esac
PATH="${PATH#*:}" exec docker "$@"
`)
	h.refused("Den was used meanwhile", "up", next)
	h.expectVersion(old)
	if got := h.sql("SELECT count(*) FROM trees WHERE root = 'late'"); strings.TrimSpace(got) != "1" {
		h.t.Errorf("Den lost what it accepted during the upgrade: %s", got)
	}

	// Once the new volume is written down, Den goes on with it, but not while a power
	// cut could still undo that.
	h.stub("sync", "TARGET="+next+`
if [ "$1" = "$DENDEN_HOME_DIR" ] && grep -qs "^$TARGET " "$DENDEN_HOME_DIR/current"; then
	echo "cut short"
	exit 1
fi
PATH="${PATH#*:}" exec sync "$@"
`)
	h.refused("cut short", "up", next)
	if running := h.docker("ps", "--quiet", "--filter", "name=^"+h.project+"-server-"); running != "" {
		h.t.Errorf("the server runs although its volume may change: %s", running)
	}
	h.script("up", next)
	h.expectVersion(next)
	h.sql("SELECT * FROM evenmore")

	// The machine stops between two versions, and Docker removes unused images.
	h.docker("compose", "--project-name", h.project, "down")
	h.docker("image", "rm", "denden:home-"+next)
	// It has run before, so if it does not start now, no older backup is advised.
	h.stub("docker", `case "$*" in *" up "*server*) exit 1 ;; esac
PATH="${PATH#*:}" exec docker "$@"
`)
	if out := h.refused("its data is still there", "up"); strings.Contains(out, "To go back") {
		h.t.Error("a version that has run before must not be left for an older backup")
	}
	h.script("up") // There is no origin to fetch from.
	h.expectVersion(next)
}

// goBack upgrades to versions that do not start, and expects the way back. Den
// runs next, which follows old, the version of the backup.
func (h *home) goBack(old, next, backup string) {
	h.t.Helper()

	// With a new migration, the data moves, and the way back is a backup.
	addMigration(h.t, h.source, "CREATE TABLE unreached (a integer)")
	// Its server is healthy, but the port on this machine leads nowhere.
	run(h.t, h.source, nil, "sed", "-i", `s/^\(  *- "127.0.0.1:.*\):8081"$/\1:8099"/`, "compose.yaml")
	unreachable := commit(h.t, h.source)
	if out := h.refused("nobody reaches Den", "up", unreachable); !strings.Contains(out, "To go back") {
		h.t.Errorf("a Den that nobody reaches is not called a failure:\n%s", out)
	}

	// Whatever fails after this, the way back stays the backup of the last Den that worked.
	advice := "scripts/den.sh restore " + h.backup()

	// Den alone has a fixed port, so this starts on the copy only.
	run(h.t, h.source, nil, "sed", "-i", `s/^  server:$/&\n    command: ["${DENDEN_PORT:+no-such-}serve"]/`, "compose.yaml")
	broken := commit(h.t, h.source)
	out := h.refused("To go back", "up", broken)
	if !strings.Contains(out, advice) || !strings.HasSuffix(advice, next[:12]) {
		h.t.Errorf("want the advice %q", advice)
	}
	// After a second one, the way back is still the same.
	addMigration(h.t, h.source, "CREATE TABLE another (a integer)")
	broken = commit(h.t, h.source)
	if out := h.refused("To go back", "up", broken); !strings.Contains(out, advice) {
		h.t.Errorf("want the advice %q again", advice)
	}
	// Unwatched, as on a server, Den goes back by itself.
	out, err := h.try("bash", "-c", `DENDEN_HOME_GO_BACK=1 scripts/den.sh up "$0"`, broken)
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 42 {
		h.t.Fatalf("up = %v, want it to say that it went back:\n%s", err, out)
	}
	h.expectVersion(next)
	h.refused("To go back", "up", broken)
	// Going back must not be advised once it would hide something.
	h.sql("INSERT INTO another VALUES (1)")
	if out := h.refused("its data is still there", "up", broken); strings.Contains(out, "To go back") {
		h.t.Error("following this advice would hide what Den has accepted")
	}
	h.refused("does not follow", "up", old)

	// A restore that cannot start Den must not advise to go back to what it replaced.
	h.stub("docker", `case "$*" in *"--project-name $DENDEN_HOME_PROJECT "*" up "*server) exit 1 ;; esac
PATH="${PATH#*:}" exec docker "$@"
`)
	if out := h.refused("its data is still there", "restore", backup); strings.Contains(out, "To go back") {
		h.t.Error("following this advice would undo the restore")
	}
	h.script("up")
}

// sendsItsKnowledgeAway sends copies of Knowledge to a repository that stands in for one on
// GitHub, refuses what could show or lose them, and fills Den from there again.
func (h *home) sendsItsKnowledgeAway() {
	h.t.Helper()
	const name = "nobody/knowledge"
	remote, other, bin := filepath.Join(h.t.TempDir(), "remote"), filepath.Join(h.t.TempDir(), "other"), h.t.TempDir()
	write := func(path, text string) {
		h.t.Helper()
		if err := os.WriteFile(path, []byte(text), 0o700); err != nil {
			h.t.Fatal(err)
		}
	}
	// What GitHub answers to a stranger who asks for the repository, in the order of the
	// questions. The last answer stays.
	answers := filepath.Join(bin, "answers")
	answer := func(all ...int) {
		h.t.Helper()
		write(answers, strings.Trim(strings.Join(strings.Fields(fmt.Sprint(all)), "\n"), "[]")+"\n")
	}
	write(filepath.Join(bin, "curl"), `#!/bin/sh
case "$*" in
*[Aa]uthorization*https://api.github.com/*) printf 599 ;;
*https://api.github.com/repos/nobody/*)
	head -1 "`+answers+`" | tr -d '\n'
	[ "$(wc -l <"`+answers+`")" = 1 ] || sed -i 1d "`+answers+`" ;;
*) PATH="${PATH#*:}" exec curl "$@" ;;
esac
`)
	broken := filepath.Join(bin, "broken")
	write(filepath.Join(bin, "docker"), `#!/bin/sh
[ ! -e "`+broken+`" ] || case "$*" in *"$DENDEN_HOME_PROJECT-copy "*knowledge-restore*) echo 'made to fail' >&2; exit 1 ;; esac
PATH="${PATH#*:}" exec docker "$@"
`)
	// Nothing that waits for GitHub may keep Den's lock from a stop or a release.
	hook := "#!/bin/sh\necho pushed >>'" + filepath.Join(bin, "pushes") + "'\nflock --nonblock '" + filepath.Join(h.dir, "home", "lock") + "' true || { echo 'the lock is held' >&2; exit 1; }\n"
	for _, dir := range []string{remote, other} {
		run(h.t, "", nil, "git", "init", "--quiet", "--bare", "--initial-branch=main", dir)
		write(filepath.Join(dir, "hooks", "pre-receive"), hook)
	}
	h.env = []string{
		"PATH=" + bin + ":" + os.Getenv("PATH"), "GIT_CONFIG_COUNT=2",
		"GIT_CONFIG_KEY_0=url." + remote + ".insteadOf", "GIT_CONFIG_VALUE_0=git@github.com:" + name + ".git",
		"GIT_CONFIG_KEY_1=url." + other + ".insteadOf", "GIT_CONFIG_VALUE_1=git@github.com:nobody/other.git",
	}
	git := func(args ...string) string {
		h.t.Helper()
		return strings.TrimSpace(run(h.t, remote, nil, "git", args...))
	}
	put := func(version int, value string) {
		h.t.Helper()
		h.sql(fmt.Sprintf(`INSERT INTO versions (item, version, type, value, source_uri, source_revision, recorded_at)
			VALUES ('made-up/rule', %d, 'made.up.Type', '%s', 'https://example.com', 'made-up', '2026-01-02T03:04:05.678901Z')`, version, value))
	}
	remove := func(version int) {
		h.t.Helper()
		h.sql(fmt.Sprintf("DELETE FROM versions WHERE item = 'made-up/rule' AND version = %d", version))
	}
	held := func() string {
		h.t.Helper()
		return h.sql("SELECT v FROM versions v ORDER BY item, version")
	}
	noted := func(want string) {
		h.t.Helper()
		if got := strings.TrimSpace(h.sql("SELECT problem FROM knowledge_sent")); got != want {
			h.t.Errorf("Den noted the problem %q, want %q", got, want)
		}
	}
	commits := func(want string) {
		h.t.Helper()
		if got := git("rev-list", "--count", "main"); got != want {
			h.t.Errorf("the repository has %s commits, want %s", got, want)
		}
	}
	const file = "main:made-up/rule/@1.value"
	put(1, "first")

	// Until it is set up, the nightly run does nothing, and nobody misses it.
	if out := h.script("knowledge-backup"); !strings.Contains(out, "go nowhere yet") {
		h.t.Errorf("without a repository:\n%s", out)
	}
	h.refused("OWNER/NAME", "knowledge-backup", "https://github.com/"+name)
	answer(200)
	h.refused("make it private first", "knowledge-backup", name)
	answer(403) // It has been asked too often.
	h.refused("does not say whether the repository is private", "knowledge-backup", name)
	if got := h.sql("SELECT count(*) FROM knowledge_sent"); strings.TrimSpace(got) != "0" {
		h.t.Error("what was never set up is missed")
	}

	answer(404)
	out := h.script("knowledge-backup", name)
	if !strings.Contains(out, "\nssh-ed25519 ") || !strings.Contains(out, "github.com/"+name+"/settings/keys/new") || strings.Contains(out, "PRIVATE") {
		h.t.Errorf("the setup does not show the public key alone, and where it goes:\n%s", out)
	}
	if !strings.Contains(out, "it can be restored") {
		h.t.Errorf("no restore was tried from a new repository:\n%s", out)
	}
	if info, err := os.Stat(filepath.Join(h.dir, "home", "knowledge", "places", name, "key")); err != nil || info.Mode().Perm() != 0o600 {
		h.t.Errorf("others can use the key: %v, %v", info, err)
	}
	noted("")
	commits("1")
	if _, err := os.Stat(filepath.Join(bin, "pushes")); err != nil {
		h.t.Error("nobody looked whether a copy that is sent leaves Den's lock alone")
	}
	if got := git("show", file); got != "first" {
		h.t.Errorf("the repository holds %q", got)
	}
	if out := h.script("knowledge-backup"); strings.Contains(out, "restore") { // Nothing is new.
		h.t.Errorf("a restore is tried more than once a month:\n%s", out)
	}
	commits("1")
	// A month later it fails, until a night on which it does not.
	monthAgo := time.Now().Add(-31 * 24 * time.Hour)
	if err := os.Chtimes(filepath.Join(h.dir, "home", "knowledge", "places", name, "tried"), monthAgo, monthAgo); err != nil {
		h.t.Fatal(err)
	}
	write(broken, "")
	untouched := held()
	h.refused("could not be restored from the repository", "knowledge-backup")
	noted("unrestored")
	if err := os.Remove(broken); err != nil {
		h.t.Fatal(err)
	}
	if out := h.script("knowledge-backup"); !strings.Contains(out, "it can be restored") {
		h.t.Errorf("a restore that failed is not tried again:\n%s", out)
	}
	noted("")
	if left := h.docker("ps", "--all", "--quiet", "--filter", "label=com.docker.compose.project="+h.project+"-copy"); left != "" {
		h.t.Errorf("the try left containers: %s", left)
	}
	if held() != untouched {
		h.t.Error("the try changed what Den's own Knowledge holds")
	}
	put(2, "second")
	h.script("knowledge-backup")
	commits("2")

	answer(200)
	h.refused("make it private first", "knowledge-backup")
	noted("public")
	// It became public while the copy was made.
	put(3, "third")
	answer(404, 200)
	h.refused("make it private first", "knowledge-backup")
	commits("2")
	remove(3)
	answer(404)
	put(3, "ghp_abcdefghijklmnopqrstuvwx")
	if out := h.refused("looks like a key or token", "knowledge-backup"); strings.Contains(out, "ghp_") {
		h.t.Errorf("the token is shown:\n%s", out)
	}
	noted("secret")
	remove(3)

	// A Knowledge that has shrunk does not replace the copy, unless somebody says so.
	remove(1)
	h.refused("lacks something that the last copy holds", "knowledge-backup")
	noted("lost")
	commits("2")
	h.script("knowledge-backup", "start-over")
	noted("")
	commits("3")
	if _, err := try(remote, nil, "git", "show", file); err == nil {
		h.t.Error("a copy that starts over holds what Knowledge does not")
	}
	git("show", "main~1:made-up/rule/@1.value") // It stays in the history.
	put(1, "first")

	// Somebody else replaced what the repository holds.
	git("update-ref", "refs/heads/main", git("-c", "user.name=eve", "-c", "user.email=eve@example.com",
		"commit-tree", "-m", "other", "main^{tree}"))
	h.refused("no longer holds the last copy", "knowledge-backup")
	noted("changed")
	h.script("knowledge-backup", "start-over")
	noted("")
	// It went back to an earlier copy, while Den knows no more than that either.
	last := git("rev-parse", "main")
	git("update-ref", "refs/heads/main", "main~1")
	h.refused("no longer holds the last copy", "knowledge-backup")
	h.refused("no longer holds the last copy", "knowledge-restore")
	git("update-ref", "refs/heads/main", last)
	// Starting over replaces only a copy that this version knows.
	index := []string{"GIT_INDEX_FILE=" + filepath.Join(bin, "index")}
	run(h.t, remote, index, "git", "read-tree", "main")
	write(filepath.Join(bin, "contents"), `{"format": 2}`)
	run(h.t, remote, index, "git", "update-index", "--cacheinfo", "100644,"+git("hash-object", "-w", filepath.Join(bin, "contents"))+",@contents")
	later := strings.TrimSpace(run(h.t, remote, index, "git", "-c", "user.name=den", "-c", "user.email=den@example.com",
		"commit-tree", "-p", "main", "-m", "later", strings.TrimSpace(run(h.t, remote, index, "git", "write-tree"))))
	git("update-ref", "refs/heads/main", later)
	h.refused("not of a format that this version reads", "knowledge-backup", "start-over")
	noted("changed")
	git("update-ref", "refs/heads/main", last)

	// Another repository gets what Knowledge holds now, and nothing of the history.
	h.script("knowledge-backup", "nobody/other")
	if got := strings.TrimSpace(run(h.t, other, nil, "git", "rev-list", "--count", "main")); got != "1" {
		h.t.Errorf("a new repository got %s commits, want only the last copy", got)
	}
	h.script("knowledge-backup", name)

	// The machine is lost, and a new Den knows nothing. Only the repository is left.
	before := held()
	h.sql("TRUNCATE versions, links, knowledge_sent")
	if err := os.RemoveAll(filepath.Join(h.dir, "home", "knowledge")); err != nil {
		h.t.Fatal(err)
	}
	h.refused("lacks something that the last copy holds", "knowledge-backup", name)
	h.script("knowledge-restore", name)
	if after := held(); after != before || !strings.Contains(after, "first") && !strings.Contains(after, `\x6669727374`) {
		h.t.Errorf("Knowledge holds\n%s\nwant\n%s", after, before)
	}
	h.refused("Knowledge was not restored", "knowledge-restore")
	// A copy that was cut off spoils nothing: what was sent last is still restored.
	copied := filepath.Join(h.dir, "home", "knowledge", "places", name, "copy", "made-up", "rule")
	for _, end := range []string{".json", ".value"} {
		run(h.t, copied, nil, "cp", "@1"+end, "@4"+end)
	}
	h.sql("TRUNCATE versions, links")
	h.script("knowledge-restore")
	if after := held(); after != before {
		h.t.Errorf("after a copy that was cut off, Knowledge holds\n%s\nwant\n%s", after, before)
	}
	h.script("knowledge-backup") // It goes on from there.
	noted("")

	// Another repository than one for copies is left alone.
	git("update-ref", "refs/heads/main", git("-c", "user.name=ann", "-c", "user.email=ann@example.com",
		"commit-tree", "-m", "code", git("hash-object", "-t", "tree", "-w", "/dev/null")))
	h.refused("something other than copies", "knowledge-backup", "start-over")
	noted("changed")
	h.env = nil
}
