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

// addLines adds, at the end of the lists of the repository at files, the lines that
// they lack for its contract files as they are now. It changes and removes none.
// It adds to the published list only if named has it. If the files have options
// that this program does not have, the lists stay as they are, and the check says
// what is missing. It runs only once buf has made code from the files, so a buf
// that fails to build them now is an error, which may pass.
func addLines(ctx context.Context, program string, files *os.Root, named []string) error {
	names := [2]string{shapesList, publishedList}
	var now [2]string
	var there [2]bool
	for i, name := range names {
		if name == publishedList && !slices.Contains(named, publishedList) {
			continue
		}
		content, err := readList(files, name)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return fmt.Errorf("read a list of contracts: %w", err)
		}
		now[i], there[i] = content, true
	}
	if !there[0] && !there[1] {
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
	shapes, hashes, err := contract.MissingLines(set, now[0], now[1])
	if errors.Is(err, contract.ErrOtherOptions) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("add the lines of new contracts: %w", err)
	}
	for i, lines := range [][]string{shapes, hashes} {
		if there[i] && len(lines) > 0 {
			err = errors.Join(err, writeList(files, names[i], appended(now[i], lines)))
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

// appended is a list with lines added at its end.
func appended(list string, lines []string) string {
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
