#!/usr/bin/env bash
# Runs the tests that start, kill, and restart real containers.
source "$(dirname "$0")/lib.sh"
lock_checkout

DENDEN_COVER_DIR="$(fresh_cover_dir cluster)"
export DENDEN_COVER_DIR
chmod 777 "$DENDEN_COVER_DIR" # Containers write here as another user.

# Tests remove their own containers, but not if they are interrupted.
DENDEN_TEST_RUN="$(od -An -N4 -tx4 /dev/urandom | tr -d ' ')"
export DENDEN_TEST_RUN
remove_leftovers() {
  # A cluster that was interrupted early may have no containers yet.
  {
    docker ps --all --format '{{.Label "com.docker.compose.project"}}'
    docker network ls --format '{{.Label "com.docker.compose.project"}}'
    docker volume ls --format '{{.Label "com.docker.compose.project"}}'
  } | grep "^denden-test-$DENDEN_TEST_RUN-" | sort -u |
    while read -r project; do
      docker compose --project-name "$project" down --volumes --remove-orphans
    done || true
  # The volumes of a Den belong to no project.
  docker volume ls --quiet --filter "name=^denden-test-$DENDEN_TEST_RUN-" | xargs --no-run-if-empty docker volume rm || true
}
# Twice, because Docker may still be creating something when it is first asked.
trap 'remove_leftovers; sleep 1; remove_leftovers' EXIT
trap 'exit 130' INT TERM

# No other test builds the worker that asks Claude. It needs the program, and
# certificates to download repositories.
image="$(docker build --quiet --target claude .)"
docker run --rm --entrypoint sh "$image" -c 'claude --version && test -s /etc/ssl/certs/ca-certificates.crt'
image="$(docker build --quiet --target reviewer .)"
docker run --rm --entrypoint sh "$image" -c 'codex --version && git --version && test -w "$CODEX_HOME"'

go test -tags cluster -count=1 -timeout 15m ./test/... ./internal/testkit/cluster/...
