package scripts_test

import (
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

// A stand-in for den.sh, which says what it was asked. It fails as long as the
// file "broken" holds what it should say.
const fakeDen = `#!/usr/bin/env bash
echo "$*" >>"$DENDEN_HOME_DIR/asked"
[ "$1" != up ] || [ ! -e "$DENDEN_HOME_DIR/broken" ] || { cat "$DENDEN_HOME_DIR/broken"; exit 1; }
`

// A stand-in for Docker, which has the images that the file "images" lists, and says
// which it removes.
const fakeDocker = `#!/usr/bin/env bash
case "$1 $2" in
  "image ls") cat "$DENDEN_HOME_DIR/images" 2>/dev/null || true ;;
  "image rm") echo "$3" >>"$DENDEN_HOME_DIR/removed" ;;
esac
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

// deploy runs one deployment, and returns what den.sh was asked during it.
func (s *server) deploy() (asked string, ok bool) {
	s.t.Helper()
	_ = os.Remove(filepath.Join(s.dir, "asked"))
	command := exec.Command("bash", filepath.Join(s.checkout, "scripts/host.sh"), "deploy")
	command.Env = append(withoutGit(os.Environ()), "DENDEN_HOME_DIR="+s.dir, "DENDEN_GITHUB_API="+s.api.URL,
		// The stand-in is on this machine.
		"no_proxy=127.0.0.1", "NO_PROXY=127.0.0.1",
		"PATH="+filepath.Join(s.dir, "bin")+":"+os.Getenv("PATH"))
	out, err := command.CombinedOutput()
	s.t.Logf("deploy:\n%s", out)
	said, _ := os.ReadFile(filepath.Join(s.dir, "asked"))
	return strings.TrimSpace(string(said)), err == nil
}

func (s *server) expect(want string, succeeds bool) {
	s.t.Helper()
	if asked, ok := s.deploy(); asked != want || ok != succeeds {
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
	s.expect("", true)

	// The next one waits its turn, and then removes what neither version uses.
	after := s.commit()
	s.expect("", true)
	s.age("deployed")
	s.write(filepath.Join(s.dir, "images"), "home-old\nhome-old-claude\nhome-"+next+"\nhome-"+after+"\nhome-"+after+"-claude\ndev\n")
	s.expect("up "+after, true)
	if removed, err := os.ReadFile(filepath.Join(s.dir, "removed")); err != nil || string(removed) != "denden:home-old\ndenden:home-old-claude\n" {
		t.Errorf("removed %q, %v; want only the image that neither version uses", removed, err)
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
	s.expect("up "+next, false)
}

func TestHostGoesBackWhenNothingIsLost(t *testing.T) {
	t.Parallel()
	s := newServer(t)
	next := s.commit()
	s.write(filepath.Join(s.dir, "broken"), "den: Den does not start\nden: nothing was added since the upgrade. To go back: scripts/den.sh restore /backups/old\n")

	s.expect("up "+next+"\nrestore /backups/old", false)
	s.age("failed")
	s.expect("", true)
}

// withoutGit drops what would point Git at the caller's own repository.
func withoutGit(environ []string) []string {
	return slices.DeleteFunc(environ, func(setting string) bool { return strings.HasPrefix(setting, "GIT_") })
}
