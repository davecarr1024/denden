#!/usr/bin/env bash
# Runs every check. Independent checks run at the same time, and each one's
# output is shown together when it ends.
source "$(dirname "$0")/lib.sh"
lock_checkout

logs="$(mktemp -d)"
declare -A jobs
# If this is interrupted, the checks must stop and clean up after themselves.
stop() {
  for job in "${jobs[@]}"; do kill -TERM -- "-$job" 2>/dev/null || true; done
  wait
  rm -rf "$logs"
}
trap stop EXIT
trap 'exit 130' INT TERM

set -m # Gives each check a process group, so that all of it can be stopped.
for name in lint test cluster-test; do
  "scripts/$name.sh" >"$logs/$name" 2>&1 &
  jobs[$name]=$!
done
failed=0
for name in lint test cluster-test; do
  if wait "${jobs[$name]}"; then result=passed; else result=FAILED failed=1; fi
  echo "== $name: $result"
  cat "$logs/$name"
done
[ "$failed" = 0 ] || exit 1
echo "== coverage"
scripts/coverage.sh
