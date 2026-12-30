#!/usr/bin/env bash
# Keeps the measurements of Den and of its machine (docs/hosting.md):
#
#   scripts/measure.sh up      start collecting, or go on with a changed configuration
#   scripts/measure.sh down    stop collecting, and keep what was collected
set -euo pipefail
usage() { sed -n '4,5s/^# *//p' "$0"; exit 2; }
[ "$#" = 1 ] || usage
files="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)/measure"

DENDEN_CONFIG_SUM="$(sha256sum <"$files/prometheus.yml" | cut -d ' ' -f 1)"
export DENDEN_CONFIG_SUM
measure() { docker compose --project-name den-measure --file "$files/compose.yaml" "$@"; }
case "$1" in
  up) measure up --detach --quiet-pull --remove-orphans ;;
  down) measure down ;;
  *) usage ;;
esac
