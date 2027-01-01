package workspace

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"

	"github.com/davecarr1024/denden/internal/github"
)

// exitDelay is how long the pipes of a program may stay open after it ended.
const exitDelay = 5 * time.Second

// errTooMuch says that git wrote more than the caller accepts.
var errTooMuch = errors.New("the output is too large")

// ErrUnreachable says that a fetch or a push could not reach the other
// repository, so another try may succeed.
var ErrUnreachable error = unreachable{}

type unreachable struct{}

func (unreachable) Error() string { return "the other repository could not be reached" }

// Away has a task wait for GitHub, where the other repository is.
func (unreachable) Away() string { return github.Name }

// What git 2.43 writes, with LC_ALL=C, when it goes to another repository. Each
// pattern starts at the start of a line, so text that the server sends through,
// which git shows behind "remote:", never matches.
var (
	// hasAnswered outweighs cutOff: git can say that the other end hung up after
	// an answer too.
	hasAnswered = regexp.MustCompile(`(?m)^(fatal: remote error:|fatal: .*not our ref| ! \[(remote )?rejected\]|` +
		`error: RPC failed; HTTP (3\d\d|40[0-79]|41\d|42[0-8]|4[3-9]\d) )`)
	cutOff = regexp.MustCompile(`(?m)^(fatal: unable to access '[^'\n]*': (` +
		`Could not resolve (host|proxy)|Resolving timed out|Failed to connect to |Connection timed out|` +
		`Operation timed out|Operation too slow|Empty reply from server|transfer closed with |` +
		`Recv failure|Send failure|GnuTLS recv error|OpenSSL SSL_(read|connect)|` +
		`The requested URL returned error: (408|429|5\d\d))|` +
		`error: RPC failed; (HTTP (200|408|429|5\d\d) )?curl |` +
		`fatal: early EOF|fatal: the remote end hung up unexpectedly)`)
)

// unreached reports whether what git wrote says that the other repository could
// not be reached. Anything unknown does not.
func unreached(said []byte) bool { return !hasAnswered.Match(said) && cutOff.Match(said) }

// settings are the settings that every git command gets.
var settings = []string{
	"credential.helper=",
	"core.hooksPath=/dev/null",
	"core.fsmonitor=false",
	"core.protectHFS=true",
	"core.protectNTFS=true",
	"transfer.fsckObjects=true",
	// A small fetch keeps its pack, instead of one file for each object.
	"fetch.unpackLimit=1",
	"http.followRedirects=false",
	// Nothing may go on writing into the directory after git has ended.
	"gc.auto=0",
	"maintenance.auto=false",
	// Larger files are streamed, not held in memory. None is ever compared.
	"core.bigFileThreshold=16m",
}

// limited keeps the first bytes up to the limit, and then fails, which ends the
// program that writes to it. Do not embed the buffer: its ReadFrom would let
// io.Copy skip Write.
type limited struct {
	data  bytes.Buffer
	limit int
	over  bool
}

func (l *limited) Write(p []byte) (int, error) {
	kept := p[:min(len(p), l.limit-l.data.Len())]
	l.data.Write(kept)
	if len(kept) < len(p) {
		l.over = true
		return len(kept), errTooMuch
	}
	return len(p), nil
}

// tail keeps the last bytes up to the limit, in whole lines, so that no line can
// lose its start and read as another.
type tail struct {
	data  []byte
	limit int
	cut   bool
}

func (t *tail) Write(p []byte) (int, error) {
	t.data = append(t.data, p...)
	if over := len(t.data) - t.limit; over > 0 {
		t.data, t.cut = t.data[over:], true
	}
	return len(p), nil
}

func (t *tail) lines() []byte {
	if !t.cut {
		return t.data
	}
	_, rest, _ := bytes.Cut(t.data, []byte("\n"))
	return rest
}

// git runs one git command on the workspace's repository, without any
// configuration, credential, or variable of the user or the system. It returns
// at most limit bytes of output, and errTooMuch if there was more. What git says
// about an error is dropped, because it can hold names and contents of files.
func (w *Workspace) git(ctx context.Context, input io.Reader, limit int, args ...string) ([]byte, error) {
	return w.run(ctx, input, limit, io.Discard, args...)
}

// remote runs a git command that goes to another repository, a fetch or a push.
// The end of what git says about an error is compared with fixed patterns, to
// tell ErrUnreachable apart, and then dropped.
func (w *Workspace) remote(ctx context.Context, args ...string) error {
	said := &tail{limit: 4096}
	_, err := w.run(ctx, nil, 4096, said, args...)
	if err != nil && ctx.Err() == nil && unreached(said.lines()) {
		return fmt.Errorf("%w: %w", ErrUnreachable, err)
	}
	return err
}

// run is git, with a place for what git says about an error.
func (w *Workspace) run(ctx context.Context, input io.Reader, limit int, stderr io.Writer, args ...string) ([]byte, error) {
	all := []string{}
	for _, setting := range settings {
		all = append(all, "-c", setting)
	}
	command := exec.CommandContext(ctx, "git", append(all, args...)...)
	command.Dir = w.root
	command.Env = []string{
		"PATH=" + os.Getenv("PATH"),
		"HOME=" + w.root,
		"XDG_CONFIG_HOME=" + w.root,
		"LC_ALL=C",
		"GIT_DIR=" + filepath.Join(w.root, "repo.git"),
		"GIT_CONFIG_NOSYSTEM=1",
		"GIT_CONFIG_GLOBAL=/dev/null",
		"GIT_ATTR_NOSYSTEM=1",
		"GIT_TERMINAL_PROMPT=0",
		"GIT_NO_REPLACE_OBJECTS=1",
		"GIT_LITERAL_PATHSPECS=1",
		"GIT_ALLOW_PROTOCOL=" + w.protocol,
	}
	// git starts other programs, so cancelling must end its whole group.
	command.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	command.Cancel = func() error { return endGroup(command) }
	command.WaitDelay = exitDelay
	command.Stdin = input
	stdout := &limited{limit: limit}
	// Not nil, so that Run also waits for the programs that git started.
	command.Stdout, command.Stderr = stdout, stderr
	err := command.Run()
	switch {
	case ctx.Err() != nil:
		return nil, fmt.Errorf("run git: %w", context.Cause(ctx))
	case stdout.over:
		return stdout.data.Bytes(), fmt.Errorf("git %s: %w", args[0], errTooMuch)
	case err != nil:
		return nil, fmt.Errorf("git %s: %w", args[0], err)
	}
	return stdout.data.Bytes(), nil
}

// endGroup ends a command that has a process group of its own, and what it started.
func endGroup(command *exec.Cmd) error { return syscall.Kill(-command.Process.Pid, syscall.SIGKILL) }

// withoutPath returns the reason of a failed file operation without the file's
// name, which can hold a secret.
func withoutPath(err error) error {
	var failed *fs.PathError
	if errors.As(err, &failed) {
		return failed.Err
	}
	return err
}

// line runs a git command whose output is one short line.
func (w *Workspace) line(ctx context.Context, input io.Reader, args ...string) (string, error) {
	out, err := w.git(ctx, input, 256, args...)
	return strings.TrimSpace(string(out)), err
}
