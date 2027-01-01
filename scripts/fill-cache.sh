#!/usr/bin/env bash
# Compiles what GitHub's check compiles, and runs none of it.
source "$(dirname "$0")/lib.sh"
case "${1:-}" in
test)
  production="$(scripts/production-packages.sh | paste -sd,)"
  time go test -race -tags integration -count=1 -covermode=atomic -coverpkg="$production" -exec true ./... >/dev/null
  ;;
cluster)
  scripts/install-tools.sh
  time scripts/lint.sh
  time go test -tags cluster -count=1 -exec true ./test/... ./internal/testkit/cluster/... >/dev/null
  CGO_ENABLED=0 go test -c -tags claudecode -o /dev/null ./internal/claude
  CGO_ENABLED=0 go test -c -tags claudecode -o /dev/null ./internal/develop
  time go build -o /dev/null ./tools/covergate
  ;;
esac
