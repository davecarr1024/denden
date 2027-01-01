#!/usr/bin/env bash
# Runs the tests that start, kill, and restart real containers. GitHub runs the longest
# of them, "home", beside the "others", and on two machines: "home-restored" is what
# restores a backup and fails to upgrade, and "home-upgraded" everything else of it.
# Without an argument all run.
source "$(dirname "$0")/lib.sh"
part="${1:-all}"
case "$part" in all | home-only-* | home-replaced | home | home-restored | home-upgraded | others) ;;
*) echo "usage: scripts/cluster-test.sh [home | home-restored | home-upgraded | others]"; exit 1 ;; esac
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

# One names its parts and the other leaves just those out, so that a new one runs too.
restored='^TestDenKeepsEverything$/^(restored|broken)$'
case "$part" in
home-upgraded) chosen=(-skip '^TestDenKeepsEverything$/^(restored|broken|in_place|at_home)$') ;;
home-replaced) chosen=(-run '^TestDenKeepsEverything$/^(in_place|at_home)$') ;;
home-only-*) n="${part#home-only-}"; chosen=(-v -run "^TestDenKeepsEverything\$/^${n//-/_}\$") ;;
home) chosen=() ;;
home-restored) chosen=(-run "$restored") ;;
esac
if [[ "$part" = home* ]]; then
  go test -tags cluster -count=1 -timeout 15m "${chosen[@]}" ./test/home/...
  exit
fi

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

list="$(go list -tags cluster ./test/... ./internal/testkit/cluster/...)"
# By what is left out, so that a new package is tested too.
if [ "$part" = others ]; then list="$(grep -v '/test/home$' <<<"$list")"; fi
mapfile -t tested <<<"$list"
go test -tags cluster -count=1 -timeout 15m "${tested[@]}"
