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

// commitReader reads a file of one commit, and says whether it is there.
type commitReader func(ctx context.Context, name string) (string, bool, error)

// addLines adds, to the lists of the repository at files, the lines that they lack
// for its contract files as they are now. base and head read the commits that the
// change is against and that the edit started from. What an earlier round of the
// change added to a list, and so the head has, is made again, because the contract
// files may have changed since. A line that this edit wrote stays: it may be one
// that the check gave. It adds only to a list that the base has, and to the
// published one only if named has it. If the files have options that this program
// does not have, the lists stay as they are, and the check says what is missing.
// It runs only once buf has made code from the files, so a buf that fails to build
// them now is an error, which may pass.
func addLines(ctx context.Context, program string, files *os.Root, named []string, base, head commitReader) error {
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
		before, there, err := base(ctx, l.name)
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
		earlier, _, err := head(ctx, l.name)
		if err != nil {
			return fmt.Errorf("read a list of contracts in the head: %w", err)
		}
		l.now, l.kept, l.there = now, withoutAdded(now, before, earlier), true
	}
	if !lists[0].there && !lists[1].there {
		return nil
	}
	// buf only reads the files here, and runs no plugin.
	command := exec.CommandContext(ctx, program, "build", "--as-file-descriptor-set", "--exclude-source-info",
		"--output", "-#format=binpb")
	command.Dir, command.Env, command.WaitDelay = files.Name(), bufEnvironment(), time.Second
	set, err := command.Output()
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
	content, err := io.ReadAll(io.LimitReader(file, listLimit+1))
	// Written back, a part of a list would lose the rest.
	if err == nil && len(content) > listLimit {
		err = errors.New("a list of contracts is too large")
	}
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

// withoutAdded is a list without the entries that the head has and the base does
// not. Comments stay.
func withoutAdded(now, before, earlier string) string {
	had := func(list string) map[string]bool {
		lines := map[string]bool{}
		for line := range strings.Lines(list) {
			lines[strings.TrimSpace(line)] = true
		}
		return lines
	}
	base, head := had(before), had(earlier)
	var kept strings.Builder
	for line := range strings.Lines(now) {
		if text := strings.TrimSpace(line); text == "" || strings.HasPrefix(text, "#") || base[text] || !head[text] {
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
