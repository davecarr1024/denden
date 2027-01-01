#!/usr/bin/env bash
# Runs the tests that start, kill, and restart real containers. GitHub runs the longest
# of them, "home", beside the "others", and on three machines: "home-restored" is what
# restores a backup and fails to upgrade, "home-replaced" what is upgraded where it is,
# and "home-upgraded" everything else of it. Without an argument all run. "compile" runs
# none and only leaves Go what it compiled.
source "$(dirname "$0")/lib.sh"
part="${1:-all}"
case "$part" in all | home | home-restored | home-replaced | home-upgraded | others | compile) ;;
*) echo "usage: scripts/cluster-test.sh [home | home-restored | home-replaced | home-upgraded | others | compile]"; exit 1 ;; esac
lock_checkout

# The tests inside the images, which scripts/test.sh has no such image for.
image_test() { CGO_ENABLED=0 go test -c -tags claudecode -o "coverage/$1.test" "./internal/$1"; }
if [ "$part" = compile ]; then
  image_test claude
  image_test develop
  go test -tags cluster -count=1 -exec true ./test/... ./internal/testkit/cluster/... >/dev/null
  exit
fi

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

# Two name their parts and the third leaves just those out, so that a new one runs too.
restored='restored|broken' replaced='in_place|at_home'
case "$part" in
home) chosen=() ;;
home-restored) chosen=(-run "^TestDenKeepsEverything\$/^($restored)\$") ;;
home-replaced) chosen=(-run "^TestDenKeepsEverything\$/^($replaced)\$") ;;
home-upgraded) chosen=(-skip "^TestDenKeepsEverything\$/^($restored|$replaced)\$") ;;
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
image_test claude
docker run --rm --network none --volume "$PWD/coverage/claude.test:/claude.test:ro" --entrypoint /claude.test \
  "$image" -test.v -test.run '^TestTheRealProgram'
# It also makes code from contract files, which needs programs of its own.
image_test develop
docker run --rm --network none --volume "$PWD/coverage/develop.test:/develop.test:ro" --entrypoint /develop.test \
  "$image" -test.v -test.run '^TestTheRealProgram'
image="$(docker build --quiet --target codex .)"
docker run --rm --entrypoint sh "$image" -c 'codex --version && git --version && test -w "$CODEX_HOME"'

list="$(go list -tags cluster ./test/... ./internal/testkit/cluster/...)"
# By what is left out, so that a new package is tested too.
if [ "$part" = others ]; then list="$(grep -v '/test/home$' <<<"$list")"; fi
mapfile -t tested <<<"$list"
go test -tags cluster -count=1 -timeout 15m "${tested[@]}"
