package develop

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/davecarr1024/denden/internal/contract"
)

// A new version of a contract needs a line in each of two lists. They hold
// hashes, which no model can compute, so a program adds them.
const (
	shapesList    = "internal/contract/shapes.txt"
	publishedList = "internal/contract/published-contracts.txt"
	listLimit     = 1 << 20
)

// addLines adds, to the lists of the repository at files, the lines that they lack
// for its contract files as they are now. base reads a file of the base commit.
// What an earlier round of the change added to a list is made again, because the
// contract files may have changed since. It adds only to a list that the base has,
// and to the published one only if named has it. If buf does not understand the
// files, or they have options that this program does not have, the lists stay as
// they are, and the check says what is missing.
func addLines(ctx context.Context, program string, files *os.Root, named []string,
	base func(name string) (string, bool, error),
) error {
	type list struct {
		name, now, kept string
		there           bool
	}
	lists := [2]list{{name: shapesList}, {name: publishedList}}
	for i := range lists {
		l := &lists[i]
		if l.name == publishedList && !slices.Contains(named, publishedList) {
			continue
		}
		before, there, err := base(l.name)
		if err != nil {
			return fmt.Errorf("read a list of contracts in the base: %w", err)
		}
		if !there {
			continue
		}
		now, err := readList(files, l.name)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return fmt.Errorf("read a list of contracts: %w", err)
		}
		l.now, l.kept, l.there = now, withoutAdded(now, before), true
	}
	if !lists[0].there && !lists[1].there {
		return nil
	}
	// buf only reads the files here, and runs no plugin.
	command := exec.CommandContext(ctx, program, "build", "--as-file-descriptor-set", "--exclude-source-info",
		"--output", "-#format=binpb")
	command.Dir, command.Env, command.WaitDelay = files.Name(), bufEnvironment(), time.Second
	set, err := command.Output()
	// One that was killed, or did not start, says nothing about the files.
	if ended := (*exec.ExitError)(nil); errors.As(err, &ended) && ended.Exited() {
		return nil
	}
	if err != nil {
		return fmt.Errorf("build the contract files: %w", err)
	}
	shapes, hashes, err := contract.MissingLines(set, lists[0].kept, lists[1].kept)
	if errors.Is(err, contract.ErrOtherOptions) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("add the lines of new contracts: %w", err)
	}
	for i, lines := range [][]string{shapes, hashes} {
		l := lists[i]
		if content := appended(l.kept, lines); l.there && content != l.now {
			err = errors.Join(err, writeList(files, l.name, content))
		}
	}
	return err
}

// readList reads a list below files. A process that outlived the editor could
// have replaced it, so this never waits for a pipe and looks at the opened file.
func readList(files *os.Root, name string) (string, error) {
	file, err := files.OpenFile(name, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return "", err
	}
	defer func() { _ = file.Close() }()
	if info, err := file.Stat(); err != nil || !info.Mode().IsRegular() {
		return "", errors.Join(errors.New("a list of contracts is not a regular file"), err)
	}
	content, err := io.ReadAll(io.LimitReader(file, listLimit))
	return string(content), err
}

// writeList puts a new file in the place of a list, so that nothing that took its
// place is opened.
func writeList(files *os.Root, name, content string) error {
	var file *os.File
	err := files.Remove(name)
	if err == nil {
		file, err = files.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	}
	if err == nil {
		_, err = file.WriteString(content)
		err = errors.Join(err, file.Close())
	}
	return err
}

// withoutAdded is a list without the entries that the base does not have. Comments
// stay.
func withoutAdded(now, before string) string {
	had := map[string]bool{}
	for line := range strings.Lines(before) {
		had[strings.TrimSpace(line)] = true
	}
	var kept strings.Builder
	for line := range strings.Lines(now) {
		if text := strings.TrimSpace(line); text == "" || strings.HasPrefix(text, "#") || had[text] {
			kept.WriteString(line)
		}
	}
	return kept.String()
}

// appended is a list with lines added at its end.
func appended(list string, lines []string) string {
	if len(lines) == 0 {
		return list
	}
	if list != "" && !strings.HasSuffix(list, "\n") {
		list += "\n"
	}
	return list + strings.Join(lines, "\n") + "\n"
}

// bufEnvironment is all that buf is told of the worker's settings, some of which
// are secret.
func bufEnvironment() []string {
	return []string{"PATH=" + os.Getenv("PATH"), "HOME=" + os.Getenv("HOME")}
}
