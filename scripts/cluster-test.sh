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
builds=""
# The image checks have a process group of their own, so that it can be stopped whole.
trap '[ -z "$builds" ] || kill -- "-$builds" 2>/dev/null || true
  remove_leftovers; sleep 1; remove_leftovers' EXIT
trap 'exit 130' INT TERM

images() {
  # No other test builds the worker that asks Claude. It needs the program, git, and
  # certificates to download repositories.
  image="$(docker build --quiet --target claude .)"
  docker run --rm --entrypoint sh "$image" -c 'claude --version && git --version && test -s /etc/ssl/certs/ca-certificates.crt'
  # The program itself has to keep to the directory it is given. A stand-in for the
  # API plays the model, so this costs nothing and needs no login.
  CGO_ENABLED=0 go test -c -tags claudecode -o coverage/claude.test ./internal/claude
  docker run --rm --network none --volume "$PWD/coverage/claude.test:/claude.test:ro" --entrypoint /claude.test \
    "$image" -test.v -test.run '^TestTheRealProgram'
  # It also makes code from contract files, which needs programs of its own.
  CGO_ENABLED=0 go test -c -tags claudecode -o coverage/develop.test ./internal/develop
  docker run --rm --network none --volume "$PWD/coverage/develop.test:/develop.test:ro" --entrypoint /develop.test \
    "$image" -test.v -test.run '^TestTheRealProgram'
  image="$(docker build --quiet --target codex .)"
  docker run --rm --entrypoint sh "$image" -c 'codex --version && git --version && test -w "$CODEX_HOME"'
}
# Beside the tests below, which take far longer, so that nothing waits for the
# builds. What they say is kept apart from the output of the tests.
set -m
images >coverage/images.log 2>&1 &
builds=$!
set +m

tested=0
go test -tags cluster -count=1 -timeout 15m ./test/... ./internal/testkit/cluster/... || tested=$?
built=0
wait "$builds" || built=$?
builds=""
# A fix is made from the end of this output. If only the tests failed, it has to say
# which, so nothing is put after them.
[ "$tested" != 0 ] && [ "$built" = 0 ] || cat coverage/images.log
[ "$tested" = 0 ] || { echo "the tests failed"; exit "$tested"; }
[ "$built" = 0 ] || { echo "the worker images failed their checks, as shown above"; exit "$built"; }
