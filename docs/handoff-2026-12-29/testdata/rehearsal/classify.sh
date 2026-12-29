#!/usr/bin/env bash
# Rebuild candidate trees in disposable indexes. The trusted checkout stays unchanged.
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
cd "${1:?pass the path to a clean checkout of the pinned Denden base}"
base=21e7cfd10ac0aeef11e28aa7777737b0cb50a3ba
test "$(git rev-parse HEAD)" = "$base" && test -z "$(git status --porcelain)" || {
  echo "Expected a clean checkout at $base" >&2
  exit 1
}
tmp=$(mktemp -d)
trap 'rm -f "$tmp/index" "$tmp/overlay.json"; rmdir "$tmp"' EXIT
restore() (
 export GIT_INDEX_FILE="$tmp/index"
 git read-tree "$2"
 git apply --cached "$here/../bootstrap-patches/$1.patch"
 test "$(git write-tree)" = "$3"
)
restore denden afdf59cfc596067d4feb2138f80168c947a8e57a a99be66d6339136d1ed251c655202e9d5c8955fa
restore denden-approvals 2d9754babfe78685eceb0e4a33ce483f7bcc6fbc d6553837cc48f2ea4ffaedd9534ecbec5c501654
restore denden-findings 2d9754babfe78685eceb0e4a33ce483f7bcc6fbc 78e961c65c32acc3940667297b8660ae26420345
restore denden-routing "$base" 62555f6a8fa9c6f038b4cc5776d3dd26ff98019c
restore denden-guard "$base" 2f3b8f344d893ec0a1406dd06cdefedf1057bc9e
bash "$here/combine.sh" "$PWD"
python3 -c 'import json,sys; print(json.dumps({"Replace":{sys.argv[1]:sys.argv[2]}}))' "$PWD/internal/approval/classify_test.go" "$here/classify_test.go" >"$tmp/overlay.json"
go test -overlay "$tmp/overlay.json" -count=1 -v -run '^TestHandoffPaths$' ./internal/approval
