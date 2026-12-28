package review

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// exitDelay is how long the pipes of a program may stay open after it ended.
const exitDelay = 5 * time.Second

// errTooMuch says that git wrote more than the caller accepts.
var errTooMuch = errors.New("the output is too large")

// settings are the settings that every git command gets. With no other
// configuration, the output for the same commits does not differ between
// machines.
var settings = []string{
	"credential.helper=",
	"core.hooksPath=/dev/null",
	"core.fsmonitor=false",
	"transfer.fsckObjects=true",
	// A small fetch keeps its pack, instead of one file for each object.
	"fetch.unpackLimit=1",
	"http.followRedirects=false",
	// Nothing may go on writing into the directory after git has ended.
	"gc.auto=0",
	"maintenance.auto=false",
}

// attributes overrides every .gitattributes file of a repository, so that none
// can hide a change from a diff, or change how commits are merged.
const attributes = "* !diff !text !eol !ident !filter !working-tree-encoding !merge !whitespace\n"

// failed is a git command that ended with an error. What git says about it can
// hold names and contents of files, so it is only looked at, never shown.
type failed struct {
	command string
	status  int
	said    string
}

func (f *failed) Error() string { return fmt.Sprintf("git %s: exit status %d", f.command, f.status) }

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

// repository is a bare repository in a temporary directory.
type repository struct {
	root, protocol string
}

// git runs one git command on the repository, without any configuration,
// credential, or variable of the user or the system. It returns at most limit
// bytes of output, and errTooMuch if there was more.
func (r repository) git(ctx context.Context, limit int, args ...string) ([]byte, error) {
	all := []string{}
	for _, setting := range settings {
		all = append(all, "-c", setting)
	}
	command := exec.CommandContext(ctx, "git", append(all, args...)...)
	command.Dir = r.root
	command.Env = []string{
		"PATH=" + os.Getenv("PATH"),
		"HOME=" + r.root,
		"XDG_CONFIG_HOME=" + r.root,
		"LC_ALL=C",
		"GIT_DIR=" + filepath.Join(r.root, "repo.git"),
		"GIT_CONFIG_NOSYSTEM=1",
		"GIT_CONFIG_GLOBAL=/dev/null",
		"GIT_ATTR_NOSYSTEM=1",
		"GIT_TERMINAL_PROMPT=0",
		"GIT_NO_REPLACE_OBJECTS=1",
		"GIT_LITERAL_PATHSPECS=1",
		"GIT_ALLOW_PROTOCOL=" + r.protocol,
	}
	// git starts other programs, so cancelling must end its whole group.
	command.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	command.Cancel = func() error { return syscall.Kill(-command.Process.Pid, syscall.SIGKILL) }
	command.WaitDelay = exitDelay
	stdout, stderr := &limited{limit: limit}, &limited{limit: 4096}
	command.Stdout, command.Stderr = stdout, stderr
	err := command.Run()
	var exit *exec.ExitError
	switch {
	case ctx.Err() != nil:
		return nil, fmt.Errorf("run git: %w", context.Cause(ctx))
	case stdout.over:
		return nil, fmt.Errorf("git %s: %w", args[0], errTooMuch)
	case errors.As(err, &exit):
		return stdout.data.Bytes(), &failed{command: args[0], status: exit.ExitCode(), said: stderr.data.String()}
	case err != nil:
		return nil, fmt.Errorf("git %s: %w", args[0], err)
	}
	return stdout.data.Bytes(), nil
}

// exited reports whether a git command ended with this status.
func exited(err error, status int) bool {
	var f *failed
	return errors.As(err, &f) && f.status == status
}

// absent are what git says when the other side does not have what was asked for.
// GitHub asks for a login where there is no public repository.
var absent = []string{
	"not our ref", "Repository not found", "could not read Username", "does not appear to be a git repository",
}

func isAbsent(err error) bool {
	var f *failed
	if !errors.As(err, &f) {
		return false
	}
	for _, said := range absent {
		if strings.Contains(f.said, said) {
			return true
		}
	}
	return false
}

var errRepositoryTooLarge = errors.New("the repository is too large")

// fetch gets two commits and their whole history, and stops once the
// repository holds more than limit bytes.
func (r repository) fetch(ctx context.Context, url string, limit int64, every time.Duration, commits ...string) error {
	if _, err := r.git(ctx, 4096, "init", "--quiet", "--bare", "--template="); err != nil {
		return err
	}
	info := filepath.Join(r.root, "repo.git", "info")
	if err := errors.Join(
		os.MkdirAll(info, 0o700),
		os.WriteFile(filepath.Join(info, "attributes"), []byte(attributes), 0o600),
	); err != nil {
		return fmt.Errorf("prepare the repository: %w", err)
	}
	// git has no limit of its own on what it fetches.
	during, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	watched := make(chan struct{})
	go func() {
		defer close(watched)
		watch(during, r.root, limit, every, func() { cancel(errRepositoryTooLarge) })
	}()
	args := append([]string{"fetch", "--quiet", "--no-tags", "--no-recurse-submodules", "--end-of-options", url}, commits...)
	_, err := r.git(during, 4096, args...)
	if size(r.root) > limit {
		err = errRepositoryTooLarge
	}
	cancel(nil)
	<-watched
	return err
}

// watch calls exceeded once the directory holds more than limit bytes, and
// returns then or when the context ends.
func watch(ctx context.Context, dir string, limit int64, every time.Duration, exceeded func()) {
	ticker := time.NewTicker(every)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if size(dir) > limit {
				exceeded()
				return
			}
		}
	}
}

// size is how many bytes the files of a directory hold. Files that come and go
// while it looks do not count.
func size(dir string) int64 {
	var total int64
	_ = filepath.WalkDir(dir, func(_ string, entry fs.DirEntry, err error) error {
		if err == nil && !entry.IsDir() {
			if info, err := entry.Info(); err == nil {
				total += info.Size()
			}
		}
		return nil
	})
	return total
}

// empty returns the object that git compares a new or deleted file with, or the
// tree that it compares the first commit with.
func (r repository) empty(ctx context.Context, kind string) (string, error) {
	out, err := r.git(ctx, 256, "hash-object", "-w", "-t", kind, "/dev/null")
	return strings.TrimSpace(string(out)), err
}

