package develop

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"
	"time"

	"github.com/davecarr1024/denden/internal/contract"
)

// A new version of a contract needs a line in each of two lists. They hold
// hashes, which no model can compute, so a program adds them.
const (
	shapesList    = "internal/contract/shapes.txt"
	publishedList = "internal/contract/published-contracts.txt"
)

// addLines adds, to the lists of the repository at files, the lines that they lack
// for its contract files as they are now. It adds only to a list that is there,
// and to the published one only if named has it. If buf does not understand the
// files, it adds nothing, and the check says what is missing.
func addLines(ctx context.Context, program string, files *os.Root, named []string) error {
	shapes, shapesErr := files.ReadFile(shapesList)
	published, publishedErr := files.ReadFile(publishedList)
	hasShapes, hasPublished := shapesErr == nil, publishedErr == nil
	if !hasShapes && !hasPublished {
		return nil
	}
	// buf only reads the files here, and runs no plugin.
	command := exec.CommandContext(ctx, program, "build", "--as-file-descriptor-set", "--exclude-source-info",
		"--output", "-#format=binpb")
	command.Dir, command.Env, command.WaitDelay = files.Name(), bufEnvironment(), time.Second
	set, err := command.Output()
	if ended := (*exec.ExitError)(nil); errors.As(err, &ended) {
		return nil
	}
	lines, hashes, unread := contract.MissingLines(set, string(shapes), string(published))
	if err = errors.Join(err, unread); err != nil {
		return fmt.Errorf("add the lines of new contracts: %w", err)
	}
	if !slices.Contains(named, publishedList) {
		hashes = nil
	}
	return errors.Join(
		appendLines(files, shapesList, shapes, hasShapes, lines),
		appendLines(files, publishedList, published, hasPublished, hashes),
	)
}

// appendLines adds lines at the end of a list, if it is there.
func appendLines(files *os.Root, name string, before []byte, there bool, lines []string) error {
	if !there || len(lines) == 0 {
		return nil
	}
	text := string(before)
	if text != "" && !strings.HasSuffix(text, "\n") {
		text += "\n"
	}
	return files.WriteFile(name, []byte(text+strings.Join(lines, "\n")+"\n"), 0o600)
}

// bufEnvironment is all that buf is told of the worker's settings, some of which
// are secret.
func bufEnvironment() []string {
	return []string{"PATH=" + os.Getenv("PATH"), "HOME=" + os.Getenv("HOME")}
}
