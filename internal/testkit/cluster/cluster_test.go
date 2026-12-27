package cluster

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// These tests need no Docker. The tests in test/cluster exercise the rest.

func TestCommandReturnsStandardOutput(t *testing.T) {
	out, err := command(time.Minute, []string{"COLOR=green"}, "sh", "-c", "echo $COLOR; echo noise >&2")
	if err != nil {
		t.Fatal(err)
	}
	if out != "green" {
		t.Errorf("got %q, want %q", out, "green")
	}
}

func TestCommandFailureShowsTheCommandAndItsOutput(t *testing.T) {
	_, err := command(time.Minute, nil, "sh", "-c", "echo to-stdout; echo to-stderr >&2; exit 3")
	expectError(t, err, "sh -c", "exit status 3", "to-stdout\n", "to-stderr\n")
}

func TestCommandGivesUpAtItsLimit(t *testing.T) {
	_, err := command(50*time.Millisecond, nil, "sh", "-c", "echo started; exec sleep 60")
	expectError(t, err, "gave up after 50ms")
}

func TestMissingDockerIsExplained(t *testing.T) {
	fakeDocker(t, "echo cannot connect to the daemon >&2; exit 1")
	expectError(t, checkDocker(), "need Docker", "cannot connect to the daemon")
}

func TestCoverageLeavesOutTheTestHarnesses(t *testing.T) {
	src, err := findSource()
	if err != nil {
		t.Fatal(err)
	}
	for pkg, want := range map[string]bool{"/cmd/denden": true, "/internal/app": true, "/internal/testkit": false, "/gen/": false} {
		if got := strings.Contains(src.buildFlags, pkg); got != want {
			t.Errorf("coverage of %s = %t, want %t; flags: %s", pkg, got, want, src.buildFlags)
		}
	}
}

func TestEachCheckoutHasItsOwnImage(t *testing.T) {
	src, err := findSource()
	if err != nil {
		t.Fatal(err)
	}
	if image := imageName(src.root); image != src.image || image == imageName(src.root+"-2") {
		t.Errorf("image %s, want one name per checkout", src.image)
	}
}

func TestContainersMayWriteToTheTestsOwnDirectory(t *testing.T) {
	t.Setenv("DENDEN_COVER_DIR", "")
	want := t.TempDir()
	got, err := coverDir(want)
	if err != nil {
		t.Fatal(err)
	}
	if got != want || mode(t, got) != 0o777 {
		t.Errorf("got %s with mode %o, want %s with mode 777", got, mode(t, got), want)
	}
}

func TestChosenCoverageDirectoryIsNeverChanged(t *testing.T) {
	private := t.TempDir()
	if err := os.Chmod(private, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("DENDEN_COVER_DIR", private)

	_, err := coverDir("/unused")

	expectError(t, err, "any user can write", private)
	if mode(t, private) != 0o700 {
		t.Errorf("mode became %o, want 700", mode(t, private))
	}
}

func TestCoverageDirectoryMustExistAndBeAbsolute(t *testing.T) {
	t.Setenv("DENDEN_COVER_DIR", ".")
	_, err := coverDir("/unused")
	expectError(t, err, "absolute path")

	t.Setenv("DENDEN_COVER_DIR", filepath.Join(t.TempDir(), "absent"))
	_, err = coverDir("/unused")
	expectError(t, err, "use DENDEN_COVER_DIR", "absent")
}

func mode(t *testing.T, path string) os.FileMode {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	return info.Mode().Perm()
}

func TestReadinessNeedsTheExactStatus(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "not ready", http.StatusServiceUnavailable)
	}))
	url := server.URL

	if err := expectStatus(url, http.StatusServiceUnavailable); err != nil {
		t.Errorf("the status matched, but got error: %v", err)
	}
	expectError(t, expectStatus(url, http.StatusOK), "503", "not ready")

	server.Close()
	if expectStatus(url, http.StatusServiceUnavailable) == nil {
		t.Error("a server that does not answer counted as not ready")
	}
}

// fakeDocker puts a shell script in place of the docker command.
func fakeDocker(t *testing.T, script string) {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "docker"), []byte("#!/bin/sh\n"+script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

func expectError(t *testing.T, err error, wants ...string) {
	t.Helper()
	if err == nil {
		t.Fatalf("got no error, want one that mentions %q", wants)
	}
	for _, want := range wants {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error does not mention %q:\n%v", want, err)
		}
	}
}
