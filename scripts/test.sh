#!/usr/bin/env bash
# Runs the unit, database, and browser tests against a throwaway PostgreSQL and
# Chrome. "scripts/test.sh pages", "publish" and "ask" run only that package, because
# they take longest, and "scripts/test.sh others" the rest.
# "scripts/test.sh compile" runs none and only leaves Go what it compiled.
# A share says more: "scripts/test.sh pages 1/2" runs every second test of that package,
# and "scripts/test.sh others 1/2" every second one of the other packages.
part="${1:-all}"
share="${2:-1/1}"
case "$part" in all | pages | publish | ask | others | compile) ;;
*) echo "say pages, publish, ask, others, compile, or nothing" >&2 && exit 2 ;; esac
[[ "$share" =~ ^([1-9])/([1-9])$ && "${BASH_REMATCH[1]}" -le "${BASH_REMATCH[2]}" ]] ||
  { echo "say which share to run, such as 1/3" >&2 && exit 2; }
own="${share%/*}" shares="${share#*/}"
# Keeps the lines of this share.
own_share() { awk -v i="$own" -v n="$shares" 'NR % n == i % n'; }
source "$(dirname "$0")/lib.sh"
lock_checkout

production="$(scripts/production-packages.sh | paste -sd,)"
# Go ends what hangs after this time and names the test. GitHub ends the whole job after
# ten minutes, and then nobody learns which one it was.
tests=(go test -timeout 8m -race -tags integration -count=1 -covermode=atomic -coverpkg="$production")
if [ "$part" = compile ]; then
  "${tests[@]}" -exec true ./... >/dev/null
  exit
fi

cover="$(fresh_cover_dir test)"
run="$(od -An -N4 -tx4 /dev/urandom | tr -d ' ')"
database="denden-test-db-$run"
browser="denden-test-browser-$run"
trap 'docker rm -f "$database" "$browser" >/dev/null 2>&1' EXIT
# With this trap, an interrupted script first waits for its current command.
trap 'exit 130' INT TERM
# An interrupt must not reach docker run itself. Docker could still be creating
# the container after it stopped, too late for this script to remove it.
setsid docker run -d --rm --name "$database" -e POSTGRES_PASSWORD=denden -p 127.0.0.1::5432 \
  --tmpfs /var/lib/postgresql/data postgres:17-alpine \
  -c max_connections=300 -c fsync=off >/dev/null

# It shares this machine's network, to reach the servers that tests start. It
# picks a free port and listens only on this machine.
setsid docker run -d --name "$browser" --network host --shm-size 512m \
  --entrypoint /headless-shell/headless-shell \
  chromedp/headless-shell@sha256:4e0b5aa7371da0f37d5aec4287254ee074753ad220a25206332a11459ae2e0b0 \
  --no-sandbox --remote-debugging-address=127.0.0.1 --remote-debugging-port=0 >/dev/null

# The image starts a private server to initialize itself, which TCP cannot
# reach, so checking over TCP waits for the real one.
for _ in $(seq 150); do
  docker exec "$database" pg_isready -q -h 127.0.0.1 -U postgres && ready=1 && break
  sleep 0.2
done
[ -n "${ready:-}" ] || { docker logs "$database"; echo "PostgreSQL did not start"; exit 1; }

for _ in $(seq 150); do
  browser_url="$(docker logs "$browser" 2>&1 | sed -n 's/^DevTools listening on //p' || true)"
  [ -z "$browser_url" ] || break
  sleep 0.2
done
[ -n "$browser_url" ] || { docker logs "$browser"; echo "Chrome did not start"; exit 1; }

# Only packages with tests: go test needs an extra tool to report coverage for
# the others. The coverage gate still notices a package that no test loads.
list="$(go list -tags integration \
  -f '{{if or .TestGoFiles .XTestGoFiles}}{{.ImportPath}}{{end}}' ./...)"
slow='/internal/(pages|publish|ask)$'
case "$part" in
pages | publish | ask)
  list="$(grep "/internal/$part\$" <<<"$list")"
  # These mostly wait for Chrome and Git, so more run at once than the machine has
  # processors. The others don't: their packages already run side by side, and with
  # this some waited too long for an answer.
  tests+=(-parallel 8)
  # In the order of the files, because the tests of one file take about as long as each other.
  names() { grep -hoE '^func (Test|Example|Fuzz)[A-Za-z0-9_]*' "internal/$part"/*_test.go | cut -d' ' -f2; }
  if [ "$own" -lt "$shares" ]; then
    tests+=(-run "^($(names | own_share | paste -sd'|'))\$")
  elif [ "$shares" -gt 1 ]; then
    # The last share runs whatever no other one names, so that no test is left out.
    tests+=(-skip "^($(names | awk -v n="$shares" 'NR % n' | paste -sd'|'))\$")
  fi
  ;;
others) list="$(grep -vE "$slow" <<<"$list" | own_share)" ;;
esac
mapfile -t tested <<<"$list"

# Coverage is judged once, over all tests, so the partial figures are removed.
DENDEN_TEST_DATABASE_URL="postgres://postgres:denden@$(docker port "$database" 5432/tcp)/postgres?sslmode=disable" \
  DENDEN_TEST_BROWSER_URL="$browser_url" \
  "${tests[@]}" "${tested[@]}" \
  -args -test.gocoverdir="$cover" | sed 's/\tcoverage: .*//'
