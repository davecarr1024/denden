package cluster

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const buildLimit = 10 * time.Minute

// compose runs Docker Compose commands on one project.
type compose struct{ project, coverDir string }

func (c compose) run(limit time.Duration, args ...string) (string, error) {
	src, err := findSource()
	if err != nil {
		return "", err
	}
	args = append([]string{"compose",
		"--project-name", c.project,
		"--project-directory", src.root,
		"--file", filepath.Join(src.root, "compose.yaml"),
		"--file", filepath.Join(src.root, "compose.test.yaml"),
	}, args...)
	env := []string{"DENDEN_COVER_DIR=" + c.coverDir, "GO_BUILD_FLAGS=" + src.buildFlags, "DENDEN_TEST_IMAGE=" + src.image}
	return command(limit, env, "docker", args...)
}

func docker(args ...string) (string, error) {
	return command(commandLimit, nil, "docker", args...)
}

// buildOnce builds the image the first time a test needs it. Every caller gets
// the same error if that fails.
var buildOnce = sync.OnceValue(func() error {
	if err := checkDocker(); err != nil {
		return err
	}
	// Building mounts nothing, but Compose wants every variable set.
	_, err := compose{project: "denden-test-build", coverDir: os.TempDir()}.run(buildLimit, "build")
	return err
})

func checkDocker() error {
	if _, err := docker("version"); err != nil {
		return fmt.Errorf("these tests need Docker: start it, and make sure this user may use it: %w", err)
	}
	return nil
}

// source is the checkout under test. Its image has a name of its own, so that
// two checkouts never test each other's code.
type source struct{ root, buildFlags, image string }

// findSource locates the repository and works out what coverage to measure.
var findSource = sync.OnceValues(func() (source, error) {
	root, err := command(commandLimit, nil, "go", "list", "-m", "-f", "{{.Dir}}")
	if err != nil {
		return source{}, err
	}
	packages, err := command(commandLimit, nil, filepath.Join(root, "scripts", "production-packages.sh"))
	if err != nil {
		return source{}, err
	}
	return source{
		root:       root,
		buildFlags: "-tags=clustertest -cover -covermode=atomic -coverpkg=" + strings.Join(strings.Fields(packages), ","),
		image:      imageName(root),
	}, nil
})

func imageName(root string) string {
	sum := sha256.Sum256([]byte(root))
	return fmt.Sprintf("denden:test-%x", sum[:6])
}

// coverDir returns the directory for coverage data: DENDEN_COVER_DIR, or
// fallback if that is unset. Containers write to it as another user. Only the
// fallback, which belongs to the test, is opened to them here: changing the
// permissions of a directory that someone else chose would be a surprise.
func coverDir(fallback string) (string, error) {
	if dir := os.Getenv("DENDEN_COVER_DIR"); dir != "" {
		info, err := os.Stat(dir)
		if err != nil {
			return "", fmt.Errorf("use DENDEN_COVER_DIR: %w", err)
		}
		if !filepath.IsAbs(dir) || info.Mode().Perm()&0o007 != 0o007 {
			return "", fmt.Errorf("DENDEN_COVER_DIR must be an absolute path that any user can write, not %q", dir)
		}
		return dir, nil
	}
	if err := os.Chmod(fallback, 0o777); err != nil {
		return "", fmt.Errorf("open coverage directory to containers: %w", err)
	}
	return fallback, nil
}

// command runs a program and returns what it wrote to standard output. An
// error includes everything it wrote. The limit is not tied to a test's
// context, because cleanup runs after that context has ended.
func command(limit time.Duration, env []string, name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	defer cancel()
	var stdout, stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Env = append(os.Environ(), env...)
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	// A killed program's children can hold its output open.
	cmd.WaitDelay = 5 * time.Second
	err := cmd.Run()
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		err = fmt.Errorf("gave up after %s: %w", limit, ctx.Err())
	}
	if err != nil {
		return "", fmt.Errorf("%s: %w\n%s%s", strings.Join(cmd.Args, " "), err, &stdout, &stderr)
	}
	return strings.TrimSpace(stdout.String()), nil
}
