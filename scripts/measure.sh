#!/usr/bin/env bash
# Keeps the measurements of Den and of its machine (docs/hosting.md):
#
#   scripts/measure.sh up      start collecting, or go on with a changed configuration, and note
#                              what each container uses (scripts/host.sh runs this every 5 minutes)
#   scripts/measure.sh down    stop collecting, and keep what was collected
set -euo pipefail
usage() { sed -n '4,6s/^# *//p' "$0"; exit 2; }
[ "$#" = 1 ] || usage
files="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)/measure"

DENDEN_CONFIG_SUM="$(sha256sum <"$files/prometheus.yml" | cut -d ' ' -f 1)"
# As host.sh does.
DENDEN_READINGS="${DENDEN_HOME_DIR:-${XDG_DATA_HOME:-$HOME/.local/share}/denden/home}/readings"
export DENDEN_CONFIG_SUM DENDEN_READINGS
groups="${DENDEN_CONTROL_GROUPS:-/sys/fs/cgroup}"

# note SERIES VALUE adds a line, if the control group has the value.
note() { [ -z "$2" ] || printf '%s %s\n' "$1" "$2"; }

# containers prints what each container of Den uses, from its control group. The names are
# those that a cluster has for the same. What counts up or keeps a peak misses nothing
# between two runs.
containers() {
  local id project service copy group labels
  docker ps --quiet --no-trunc --filter label=com.docker.compose.project | while IFS= read -r id; do
    read -r project service copy < <(docker inspect --format \
      '{{index .Config.Labels "com.docker.compose.project"}} {{index .Config.Labels "com.docker.compose.service"}} {{index .Config.Labels "com.docker.compose.container-number"}}' "$id") || continue # It has just gone.
    for group in "$groups/system.slice/docker-$id.scope" "$groups/docker/$id"; do
      [ -r "$group/memory.current" ] || continue
      labels="{project=\"$project\",container=\"$service\",copy=\"$copy\"}"
      note "container_memory_usage_bytes$labels" "$(cat "$group/memory.current" 2>/dev/null)"
      note "container_memory_max_usage_bytes$labels" "$(cat "$group/memory.peak" 2>/dev/null)"
      note "container_memory_swap$labels" "$(cat "$group/memory.swap.current" 2>/dev/null)"
      note "container_spec_memory_limit_bytes$labels" "$(sed 's/^max$/0/' "$group/memory.max" 2>/dev/null)"
      note "container_oom_events_total$labels" "$(sed -n 's/^oom_kill //p' "$group/memory.events" 2>/dev/null)"
      note "container_cpu_usage_seconds_total$labels" \
        "$(awk '$1 == "usage_usec" { printf "%.3f", $2 / 1000000 }' "$group/cpu.stat" 2>/dev/null)"
    done
  done
}

# write_containers replaces the file that is read beside the machine's own readings, at once
# and as a whole.
write_containers() {
  local new="$DENDEN_READINGS/containers.new"
  # Another user reads it, and Den's own directory is closed to that one.
  mkdir -p "$DENDEN_READINGS" && chmod 755 "$DENDEN_READINGS" &&
    containers | LC_ALL=C sort >"$new" && chmod 644 "$new" && mv "$new" "$DENDEN_READINGS/containers.prom"
}

measure() { docker compose --project-name den-measure --file "$files/compose.yaml" "$@"; }
case "$1" in
  up)
    write_containers || echo "measure: the containers' use could not be read" >&2
    measure up --detach --quiet-pull --remove-orphans
    ;;
  down) measure down ;;
  *) usage ;;
esac
