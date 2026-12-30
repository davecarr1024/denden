package scripts_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// A stand-in for Docker with two containers of Den and one that goes between two calls.
const measuredDocker = `#!/usr/bin/env bash
case "$*" in
  ps*) [ ! -e "$DENDEN_HOME_DIR/away" ] && printf '%s\n' aaa bbb gone ;;
  *aaa) echo den writer 1 ;;
  *bbb) echo den server 2 ;;
  *gone) exit 1 ;;
  compose*) echo "$DENDEN_READINGS" >>"$DENDEN_HOME_DIR/started" ;;
esac
`

func TestWhatEachContainerUsesIsNoted(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	write := func(path, content string) {
		t.Helper()
		path = filepath.Join(dir, path)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	write("bin/docker", measuredDocker)
	for file, content := range map[string]string{
		"memory.current": "100\n", "memory.peak": "300\n", "memory.swap.current": "5\n", "memory.max": "1572864000\n",
		"memory.events": "low 0\noom 3\noom_kill 2\n", "cpu.stat": "usage_usec 2500000\nuser_usec 1\n",
	} {
		write("groups/system.slice/docker-aaa.scope/"+file, content)
	}
	// Where Docker manages the groups itself, and an older kernel knows no peak.
	write("groups/docker/bbb/memory.current", "7\n")
	write("groups/docker/bbb/memory.max", "max\n")

	up := func() {
		t.Helper()
		command := exec.Command("bash", "../../scripts/measure.sh", "up")
		command.Env = append(os.Environ(), "DENDEN_HOME_DIR="+dir, "DENDEN_CONTROL_GROUPS="+filepath.Join(dir, "groups"),
			"PATH="+filepath.Join(dir, "bin")+":"+os.Getenv("PATH"))
		if out, err := command.CombinedOutput(); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
	}
	expect := func(file, want string) {
		t.Helper()
		if got, err := os.ReadFile(filepath.Join(dir, file)); err != nil || string(got) != want {
			t.Errorf("%s has %q, %v, want %q", file, got, err, want)
		}
	}
	const noted = `container_cpu_usage_seconds_total{project="den",container="writer",copy="1"} 2.500
container_memory_max_usage_bytes{project="den",container="writer",copy="1"} 300
container_memory_swap{project="den",container="writer",copy="1"} 5
container_memory_usage_bytes{project="den",container="server",copy="2"} 7
container_memory_usage_bytes{project="den",container="writer",copy="1"} 100
container_oom_events_total{project="den",container="writer",copy="1"} 2
container_spec_memory_limit_bytes{project="den",container="server",copy="2"} 0
container_spec_memory_limit_bytes{project="den",container="writer",copy="1"} 1572864000
`
	up()
	expect("readings/containers.prom", noted)

	// Docker that does not answer leaves the last readings, whose age shows, and stops nothing.
	write("away", "")
	up()
	expect("readings/containers.prom", noted)
	readings := filepath.Join(dir, "readings") + "\n"
	expect("started", readings+readings)
}
