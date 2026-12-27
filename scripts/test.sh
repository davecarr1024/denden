#!/usr/bin/env bash
# Runs the unit and database tests against a throwaway PostgreSQL.
source "$(dirname "$0")/lib.sh"
lock_checkout

cover="$(fresh_cover_dir test)"
database="denden-test-db-$(od -An -N4 -tx4 /dev/urandom | tr -d ' ')"
trap 'docker rm -f "$database" >/dev/null 2>&1' EXIT
# With this trap, an interrupted script first waits for its current command.
trap 'exit 130' INT TERM
# An interrupt must not reach docker run itself. Docker could still be creating
# the container after it stopped, too late for this script to remove it.
setsid docker run -d --rm --name "$database" -e POSTGRES_PASSWORD=denden -p 127.0.0.1::5432 \
  --tmpfs /var/lib/postgresql/data postgres:17-alpine \
  -c max_connections=300 -c fsync=off >/dev/null

# The image starts a private server to initialize itself, which TCP cannot
# reach, so checking over TCP waits for the real one.
for _ in $(seq 150); do
  docker exec "$database" pg_isready -q -h 127.0.0.1 -U postgres && ready=1 && break
  sleep 0.2
done
[ -n "${ready:-}" ] || { docker logs "$database"; echo "PostgreSQL did not start"; exit 1; }

# Only packages with tests: go test needs an extra tool to report coverage for
# the others. The coverage gate still notices a package that no test loads.
list="$(go list -tags integration \
  -f '{{if or .TestGoFiles .XTestGoFiles}}{{.ImportPath}}{{end}}' ./...)"
mapfile -t tested <<<"$list"
production="$(scripts/production-packages.sh | paste -sd,)"

# Coverage is judged once, over all tests, so the partial figures are removed.
DENDEN_TEST_DATABASE_URL="postgres://postgres:denden@$(docker port "$database" 5432/tcp)/postgres?sslmode=disable" \
  go test -race -tags integration -count=1 -covermode=atomic \
  -coverpkg="$production" "${tested[@]}" \
  -args -test.gocoverdir="$cover" | sed 's/\tcoverage: .*//'
