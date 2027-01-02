package scripts_test

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// A stand-in for den.sh, which says what it was asked and keeps what it runs. It
// fails as long as the file "broken" holds what it should say, with the exit status
// in "status". What the file has under "den: " counts as said by den.sh itself, and
// a line under "child: " as another program's.
const fakeDen = `#!/usr/bin/env bash
# A deployment pass first lets Den take writes again, which is kept apart.
[ "$1" != thaw ] || { echo thaw >>"$DENDEN_HOME_DIR/thaws"; exit 0; }
echo "$*" >>"$DENDEN_HOME_DIR/asked"
case "$1" in backup | knowledge-backup) echo "${DENDEN_HOME_WAIT:-0}" >>"$DENDEN_HOME_DIR/waits" ;; esac
[ "$1" != backup ] || [ ! -e "$DENDEN_HOME_DIR/broken" ] || exit 1
[ "$1" = up ] || exit 0
[ ! -e "$DENDEN_HOME_DIR/broken" ] ||
  { sed -n 's/^den: //p' "$DENDEN_HOME_DIR/broken" >>"$DENDEN_HOME_SAID"
    [ "$DENDEN_HOME_GO_BACK" = 1 ] || exit 3
    cat "$DENDEN_HOME_DIR/broken"; exit "$(cat "$DENDEN_HOME_DIR/status" 2>/dev/null || echo 1)"; }
printf 'drill 600s\nswitch 77s\n' >"$DENDEN_HOME_DIR/times"
echo 'tasks 5MB, input twice 2MB' >"$DENDEN_HOME_DIR/kinds"
echo 'backup 3M, database 9 MB' >"$DENDEN_HOME_DIR/sizes"
echo "$2 volume" >"$DENDEN_HOME_DIR/current"
`

// A stand-in for Docker, which has the images that the file "images" lists, and says
// which it removes.
const fakeDocker = `#!/usr/bin/env bash
case "$1 $2" in
  "image ls") cat "$DENDEN_HOME_DIR/images" 2>/dev/null || true ;;
  "image rm") echo "$3" >>"$DENDEN_HOME_DIR/removed" ;;
esac
`

// A stand-in for measure.sh, which says what it was asked and that Den was served first.
const fakeMeasure = `#!/usr/bin/env bash
echo "$* after $(cat "$DENDEN_HOME_DIR/asked" 2>/dev/null || echo nothing)" >>"$DENDEN_HOME_DIR/measured"
[ ! -e "$DENDEN_HOME_DIR/unmeasured" ]
`

type server struct {
	t              *testing.T
	checkout, main string // The server's checkout, and what main comes from.
	dir            string // Den's directory.
	api            *httptest.Server

	mu         sync.Mutex
	conclusion string
	reported   []string
}

func newServer(t *testing.T) *server {
	t.Helper()
	s := &server{t: t, main: t.TempDir(), checkout: filepath.Join(t.TempDir(), "denden"), dir: t.TempDir(), conclusion: "success"}
	script, err := os.ReadFile("../../scripts/host.sh")
	if err != nil {
		t.Fatal(err)
	}
	s.write(filepath.Join(s.main, "scripts/host.sh"), string(script))
	s.write(filepath.Join(s.main, "scripts/den.sh"), fakeDen)
	s.write(filepath.Join(s.main, "scripts/measure.sh"), fakeMeasure)
	s.write(filepath.Join(s.dir, "bin/docker"), fakeDocker)
	s.git(s.main, "init", "--quiet", "--initial-branch=main")
	s.commit()
	s.git("", "clone", "--quiet", s.main, s.checkout)
	s.api = httptest.NewServer(http.HandlerFunc(s.serve))
	t.Cleanup(s.api.Close)
	return s
}

func (s *server) serve(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	body, _ := io.ReadAll(r.Body)
	switch {
	case strings.HasSuffix(r.URL.Path, "/check-runs"):
		if r.URL.Query().Get("check_name") != "presubmit" || !strings.Contains(r.URL.Path, "/commits/"+s.git(s.main, "rev-parse", "HEAD")+"/") {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = io.WriteString(w, `{"check_runs":[{"conclusion":"`+s.conclusion+`"}]}`)
	case r.Header.Get("Authorization") != "Bearer secret":
		w.WriteHeader(http.StatusUnauthorized)
	case strings.HasSuffix(r.URL.Path, "/deployments"):
		_, _ = io.WriteString(w, `{"id":7}`)
	default:
		s.reported = append(s.reported, string(body))
	}
}

// presubmit sets how GitHub's check ends for every commit.
func (s *server) presubmit(conclusion string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.conclusion = conclusion
}

func (s *server) write(path, content string) {
	s.t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		s.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o700); err != nil {
		s.t.Fatal(err)
	}
}

func (s *server) git(dir string, args ...string) string {
	s.t.Helper()
	command := exec.Command("git", append([]string{"-c", "user.name=test", "-c", "user.email=test@example.com"}, args...)...)
	command.Dir, command.Env = dir, withoutGit(os.Environ())
	out, err := command.CombinedOutput()
	if err != nil {
		s.t.Fatalf("git %q: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// commit moves main, and returns its new name.
func (s *server) commit() string {
	s.t.Helper()
	s.git(s.main, "add", "--all")
	s.git(s.main, "commit", "--quiet", "--allow-empty", "--message", "change")
	return s.git(s.main, "rev-parse", "HEAD")
}

// run runs one command of host.sh, and returns what den.sh was asked during it.
func (s *server) run(name string) (asked string, ok bool) {
	s.t.Helper()
	_ = os.Remove(filepath.Join(s.dir, "asked"))
	command := exec.Command("bash", filepath.Join(s.checkout, "scripts/host.sh"), name)
	command.Env = append(withoutGit(os.Environ()), "DENDEN_HOME_DIR="+s.dir, "DENDEN_GITHUB_API="+s.api.URL,
		// The stand-in is on this machine.
		"no_proxy=127.0.0.1", "NO_PROXY=127.0.0.1",
		"PATH="+filepath.Join(s.dir, "bin")+":"+os.Getenv("PATH"))
	out, err := command.CombinedOutput()
	s.t.Logf("%s:\n%s", name, out)
	said, _ := os.ReadFile(filepath.Join(s.dir, "asked"))
	return strings.TrimSpace(string(said)), err == nil
}

func (s *server) expect(want string, succeeds bool) {
	s.t.Helper()
	if asked, ok := s.run("deploy"); asked != want || ok != succeeds {
		s.t.Fatalf("den.sh was asked %q and deploy succeeded: %t; want %q and %t", asked, ok, want, succeeds)
	}
}

func (s *server) expectReported(want string) {
	s.t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.reported) == 0 || !strings.Contains(s.reported[len(s.reported)-1], want) {
		s.t.Errorf("GitHub was told %q, want at last %q", s.reported, want)
	}
}

// Den's host has no Go, and den.sh reads the same settings as the checks.
func TestScriptsStartWithoutGo(t *testing.T) {
	t.Parallel()
	bin := t.TempDir()
	for _, name := range []string{"bash", "dirname"} {
		path, err := exec.LookPath(name)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(path, filepath.Join(bin, name)); err != nil {
			t.Fatal(err)
		}
	}
	command := exec.Command(filepath.Join(bin, "bash"), "-c", "source ../../scripts/lib.sh")
	command.Env = []string{"PATH=" + bin}
	if out, err := command.CombinedOutput(); err != nil {
		t.Errorf("lib.sh failed without Go: %v\n%s", err, out)
	}
}

func TestHostDeploysWhatPassed(t *testing.T) {
	t.Parallel()
	s := newServer(t)
	s.write(filepath.Join(s.dir, "github-token"), "secret\n")
	next := s.commit()

	s.presubmit("failure")
	s.expect("", true)

	s.presubmit("success")
	s.expect("up "+next, true)
	s.expectReported(`"state": "success"`)
	s.expectReported("; drill 600s,switch 77s")
	if said := s.reported[len(s.reported)-4]; !strings.Contains(said, `"description": "disk: `) || !strings.Contains(said, " free of ") {
		t.Errorf("before the success, GitHub was not told of the disk: %q", said)
	}
	// What the tasks hold is said before, so that the latest state still says what runs.
	if said := s.reported[len(s.reported)-2]; !strings.Contains(said, "tasks 5MB, input twice 2MB") {
		t.Errorf("before the success, GitHub was told %q", said)
	}
	// The sizes are said before, so that the latest state still says what runs.
	if said := s.reported[len(s.reported)-3]; !strings.Contains(said, "data: backup 3M, database 9 MB") {
		t.Errorf("before the success, GitHub was told %q", said)
	}
	s.expect("", true)

	// The next one waits its turn, and then removes what neither version uses.
	after := s.commit()
	s.expect("", true)
	s.age("attempted")
	s.write(filepath.Join(s.dir, "images"), "home-old\nhome-old-claude\nhome-"+next+"\nhome-"+after+"\nhome-"+after+"-claude\ndev\n")
	s.expect("up "+after, true)
	if removed, err := os.ReadFile(filepath.Join(s.dir, "removed")); err != nil || string(removed) != "denden:home-old\ndenden:home-old-claude\n" {
		t.Errorf("removed %q, %v; want only the image that neither version uses", removed, err)
	}
	if thaws, err := os.ReadFile(filepath.Join(s.dir, "thaws")); err != nil || len(thaws) == 0 {
		t.Errorf("no pass let Den take writes again: %v", err)
	}
}

// age makes a file in Den's directory look two hours old.
func (s *server) age(file string) {
	s.t.Helper()
	old := time.Now().Add(-2 * time.Hour)
	if err := os.Chtimes(filepath.Join(s.dir, file), old, old); err != nil {
		s.t.Fatal(err)
	}
}

// After a restore of an older backup, Den is behind what was deployed last.
func TestHostDeploysAgainAfterARestore(t *testing.T) {
	t.Parallel()
	s := newServer(t)
	next := s.commit()
	s.expect("up "+next, true)
	s.write(filepath.Join(s.dir, "current"), "older volume\n")
	s.age("attempted")

	s.expect("up "+next, true)
}

func TestHostCollectsMeasurementsWhateverBecomesOfADeployment(t *testing.T) {
	t.Parallel()
	s := newServer(t)
	commit := s.commit()
	s.write(filepath.Join(s.dir, "unmeasured"), "")
	s.expect("up "+commit, true) // Without measurements too.
	s.expect("", true)           // Nothing new to deploy.
	s.write(filepath.Join(s.dir, "broken"), "den: no")
	next := s.commit()
	s.age("attempted")
	s.expect("up "+next, false)

	got, err := os.ReadFile(filepath.Join(s.dir, "measured"))
	if want := fmt.Sprintf("up after up %s\nup after nothing\nup after up %s\n", commit, next); err != nil || string(got) != want {
		t.Errorf("measurements were asked for %q, %v, want %q", got, err, want)
	}
}

func TestHostWaitsToBackUp(t *testing.T) {
	t.Parallel()
	s := newServer(t)

	if asked, ok := s.run("nightly"); asked != "backup\ncheck\nknowledge-backup" || !ok {
		t.Fatalf("nightly asked den.sh %q and succeeded: %t", asked, ok)
	}
	if waits, err := os.ReadFile(filepath.Join(s.dir, "waits")); err != nil || string(waits) != "3600\n3600\n" {
		t.Errorf("the backups wait %q, %v; want an hour each", waits, err)
	}
}

// The copy that leaves the machine is worth most when the backup on it fails.
func TestHostSendsACopyAlthoughTheBackupFails(t *testing.T) {
	t.Parallel()
	s := newServer(t)
	s.write(filepath.Join(s.dir, "broken"), "den: Den cannot be backed up\n")

	if asked, ok := s.run("nightly"); asked != "backup\nknowledge-backup" || ok {
		t.Fatalf("nightly asked den.sh %q and succeeded: %t; want both and a failure", asked, ok)
	}
}

// A day of many deployments must not push out the backups of earlier days.
func TestHostKeepsABackupOfEarlierDays(t *testing.T) {
	t.Parallel()
	s := newServer(t)
	var want []string
	add := func(name string, stays bool) {
		s.write(filepath.Join(s.dir, "backups", name, "database"), "")
		if stays {
			want = append(want, name)
		}
	}
	// Of 16 days, each with an earlier and a last backup, the newest 14 keep their
	// last one. The oldest of all stays, because Den may have to go back to it.
	add("20261201T010000Z-back", true)
	add("20261201T020000Z-old", false)
	add("20261202T020000Z-old", false)
	for day := 3; day <= 16; day++ {
		add(fmt.Sprintf("202612%02dT010000Z-early", day), false)
		add(fmt.Sprintf("202612%02dT020000Z-last", day), true)
	}
	// Then one day with many, of which the newest 10 stay.
	for minute := range 30 {
		add(fmt.Sprintf("20261216T03%02d00Z-deploy", minute), minute >= 20)
	}
	// The last backup of that day is now one of those.
	want = slices.DeleteFunc(want, func(name string) bool { return name == "20261216T020000Z-last" })
	s.write(filepath.Join(s.dir, "back"), filepath.Join(s.dir, "backups", "20261201T010000Z-back")+"\n")

	if _, ok := s.run("nightly"); !ok {
		t.Fatal("nightly failed")
	}

	entries, err := os.ReadDir(filepath.Join(s.dir, "backups"))
	if err != nil {
		t.Fatal(err)
	}
	var left []string
	for _, entry := range entries {
		left = append(left, entry.Name())
	}
	slices.Sort(want)
	if !slices.Equal(left, want) {
		t.Errorf("left %q, want %q", left, want)
	}
}

func TestHostTriesAFailedCommitAgainLater(t *testing.T) {
	t.Parallel()
	s := newServer(t)
	s.write(filepath.Join(s.dir, "github-token"), "secret\n")
	next := s.commit()
	s.write(filepath.Join(s.dir, "broken"), "den: building it\nden: the migration failed\nden: Den stays at it\n")

	s.expect("up "+next, false)
	s.expectReported(`"description": "the migration failed"`)
	s.expect("", true)

	s.age("failed")
	s.age("attempted")
	s.expect("up "+next, false)
}

// A failed deployment stopped Den too, so the next commit waits its turn.
func TestHostSpacesDeploymentsAfterAFailure(t *testing.T) {
	t.Parallel()
	s := newServer(t)
	s.write(filepath.Join(s.dir, "broken"), "den: the migration failed\n")
	first := s.commit()
	s.expect("up "+first, false)
	next := s.commit()

	s.expect("", true)
	s.age("attempted")
	s.expect("up "+next, false)
}

// den.sh exits with 42 once it has gone back, and then the commit is not tried again.
func TestHostDoesNotRetryWhatDenWentBackFrom(t *testing.T) {
	t.Parallel()
	s := newServer(t)
	s.write(filepath.Join(s.dir, "github-token"), "secret\n")
	next := s.commit()
	s.write(filepath.Join(s.dir, "broken"), "den: Den does not start\nden: going back to /backups/old\nden: the rest\n")
	s.write(filepath.Join(s.dir, "status"), "42\n")

	s.expect("up "+next, false)
	s.expectReported(`"description": "went back: Den does not start"`)
	s.age("failed")
	s.expect("", true)
}

// den.sh exits with 43 while unfinished work holds a version up. That is tried at every
// pass, and recorded once.
func TestHostTriesAgainAtOnceWhatWaitsForWork(t *testing.T) {
	t.Parallel()
	s := newServer(t)
	s.write(filepath.Join(s.dir, "github-token"), "secret\n")
	next := s.commit()
	s.write(filepath.Join(s.dir, "broken"), "den: unfinished work waits\n")
	s.write(filepath.Join(s.dir, "status"), "43\n")

	s.expect("up "+next, true)
	s.expectReported(`"state": "queued"`)
	told := len(s.reported)
	s.expect("up "+next, true)
	if len(s.reported) != told {
		t.Errorf("told again: %q", s.reported[told:])
	}

	if err := os.Remove(filepath.Join(s.dir, "broken")); err != nil {
		t.Fatal(err)
	}
	s.expect("up "+next, true)
	s.expectReported(`"state": "success"`)
}

// The status is public, so nothing that another program printed goes into it.
func TestHostPublishesOnlyWhatDenSaid(t *testing.T) {
	t.Parallel()
	s := newServer(t)
	s.write(filepath.Join(s.dir, "github-token"), "secret\n")
	next := s.commit()
	s.write(filepath.Join(s.dir, "broken"), "postgres://denden:hunter2@postgres\n")

	s.expect("up "+next, false)
	s.expectReported(`"description": "den.sh failed: see journalctl -u denden-deploy"`)
}

// withoutGit drops what would point Git at the caller's own repository.
func withoutGit(environ []string) []string {
	return slices.DeleteFunc(environ, func(setting string) bool { return strings.HasPrefix(setting, "GIT_") })
}
