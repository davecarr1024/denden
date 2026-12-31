package scripts_test

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A stand-in for Docker with a container of Den, one of the collecting, one without a
// control group, and one that goes between two calls. It is asked for no other project.
const measuredDocker = `#!/usr/bin/env bash
case "$*" in
  ps*project=den) [ ! -e "$DENDEN_HOME_DIR/away" ] && printf '%s\n' aaa gone ;;
  ps*project=den-measure) printf '%s\n' bbb none ;;
  *aaa) echo den writer 1 ;;
  *bbb) echo den-measure prometheus 1 ;;
  *none) echo den-measure without-a-group 1 ;;
  *gone) exit 1 ;;
  compose*) echo "$DENDEN_READINGS $DENDEN_MEASURED" >>"$DENDEN_HOME_DIR/started" ;;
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
		command.Env = append(os.Environ(), "DENDEN_HOME_DIR="+dir, "DENDEN_HOME_PROJECT=den", "DENDEN_CONTROL_GROUPS="+filepath.Join(dir, "groups"),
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
container_memory_usage_bytes{project="den",container="writer",copy="1"} 100
container_memory_usage_bytes{project="den-measure",container="prometheus",copy="1"} 7
container_oom_events_total{project="den",container="writer",copy="1"} 2
container_spec_memory_limit_bytes{project="den",container="writer",copy="1"} 1572864000
container_spec_memory_limit_bytes{project="den-measure",container="prometheus",copy="1"} 0
`
	write("times", "build 24s\nbackup 61s\nrestore 48s\nhalf a li")
	write("backups/20261231T023800Z-e12a7e3999e4/dump", "")
	write("backups/20261230T060000Z-e12a7e3999e4/dump", "")
	write("backups/partial.x/dump", "")
	ended := time.Date(2026, 12, 31, 2, 42, 0, 0, time.UTC)
	if err := os.Chtimes(filepath.Join(dir, "times"), ended, ended); err != nil {
		t.Fatal(err)
	}
	up()
	expect("readings/containers.prom", noted)
	expect("readings/releases.prom", `den_release_part_seconds{part="build"} 24
den_release_part_seconds{part="backup"} 61
den_release_part_seconds{part="restore"} 48
den_release_timestamp_seconds 1798684920
den_backup_timestamp_seconds 1798684680
`)

	// Docker that does not answer leaves the last readings, whose age shows, and stops nothing.
	write("away", "")
	up()
	expect("readings/containers.prom", noted)
	// Neither does a machine that keeps its control groups elsewhere.
	if err := errors.Join(os.Remove(filepath.Join(dir, "away")), os.RemoveAll(filepath.Join(dir, "groups"))); err != nil {
		t.Fatal(err)
	}
	up()
	expect("readings/containers.prom", noted)
	readings := filepath.Join(dir, "readings") + " den\n"
	expect("started", readings+readings+readings)
}

// Den's entrance for people is a port of the machine, and believes who its caller says it is.
func TestNothingThatCollectsHasTheNetworkOfTheMachine(t *testing.T) {
	t.Parallel()
	services, err := os.ReadFile("../../scripts/measure/compose.yaml")
	if err != nil {
		t.Fatal(err)
	}
	for _, way := range []string{"network_mode", "extra_hosts", "docker.sock", "privileged", "pid:"} {
		if strings.Contains(string(services), way) {
			t.Errorf("scripts/measure/compose.yaml has %q", way)
		}
	}
}
