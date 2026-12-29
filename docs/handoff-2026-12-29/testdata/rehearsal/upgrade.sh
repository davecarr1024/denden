#!/usr/bin/env bash
# Usage: bash upgrade.sh /path/to/clean-baseline /path/to/guard
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
old=$(cd "${1:?supply the old checkout}" && pwd)
new=$(cd "${2:?supply the new checkout}" && pwd)
[[ "$old" != "$new" && -z $(git -C "$old" status --porcelain) ]] || {
  echo "Use two different checkouts and a clean baseline" >&2
  exit 1
}
tmp=$(mktemp -d)
db=
cleanup() {
  if [[ -n $db ]]; then docker stop "$db" >/dev/null; fi
  rm -rf -- "$tmp"
}
trap cleanup EXIT
compile() {
  local root=$1 name=$2
  python3 -c 'import json, sys; print(json.dumps({"Replace": {sys.argv[1]: sys.argv[2]}}))' \
    "$root/internal/scheduler/upgrade_rehearsal_test.go" "$here/upgrade_test.go" >"$tmp/$name.json"
  (cd "$root" && go test -c -race -overlay "$tmp/$name.json" -o "$tmp/$name" ./internal/scheduler)
  echo "$name built from $root at $(git -C "$root" rev-parse HEAD)"
}
compile "$old" old
compile "$new" new
db=$(docker run -d --rm -e POSTGRES_PASSWORD=denden -p 127.0.0.1::5432 \
  --tmpfs /var/lib/postgresql/data postgres:17-alpine)
for i in $(seq 1 60); do
  if docker exec "$db" pg_isready -q -h 127.0.0.1 -U postgres; then break; fi
  sleep 1
done
docker exec "$db" createdb -U postgres original
addr=$(docker port "$db" 5432/tcp)
run() {
  DENDEN_UPGRADE_URL="postgres://postgres:denden@$addr/$2?sslmode=disable" \
    DENDEN_UPGRADE_MODE="$1" DENDEN_UPGRADE_PHASE="$3" DENDEN_UPGRADE_DIR="$tmp" \
    "$tmp/$1" -test.run '^TestApprovalUpgradeRehearsal$' -test.v -test.timeout 1m
}
# Each old invocation advances the same source. Only the fresh copies are upgraded.
for phase in pending replay drained; do
  run old original "$phase"
  docker exec "$db" createdb -U postgres "$phase"
  docker exec "$db" pg_dump -Fc -U postgres original |
    docker exec -i "$db" pg_restore --exit-on-error -U postgres -d "$phase"
  run new "$phase" "$phase"
done
