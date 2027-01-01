#!/usr/bin/env bash
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
cd "${1:?pass the path of a Denden checkout}"
export DENDEN_CHECKOUT="$PWD"
tmp=$(mktemp -d)
db=$(docker run -d --rm -e POSTGRES_PASSWORD=denden -p 127.0.0.1::5432 --tmpfs /var/lib/postgresql/data postgres:17-alpine)
trap 'docker stop "$db" >/dev/null' EXIT
export DENDEN_DB_CONTAINER="$db"
for i in $(seq 1 60); do docker exec "$db" pg_isready -q -h 127.0.0.1 -U postgres && break; sleep 1; done
export DENDEN_TEST_DATABASE_URL="postgres://postgres:denden@$(docker port "$db" 5432/tcp)/postgres?sslmode=disable"
if [[ ${2:-} == approvals || ${2:-} == all || ${2:-} == signed-restore ]]; then
  check=TestOneOpenApprovalPerHead
  if [[ $2 == signed-restore ]]; then check=TestRestoredOwnerAnswer; fi
  if [[ $2 == all ]]; then check="(OneOpenApprovalPerHead|RestoredOwnerAnswer)"; check="Test$check"; fi
  python3 -c 'import json,sys; print(json.dumps({"Replace":{sys.argv[1]+"/approval_test.go":sys.argv[2]+"/approval_test.go"}}))' "$PWD/internal/publish" "$here" >"$tmp/overlay.json"
  go test -race -tags integration -overlay "$tmp/overlay.json" -count=1 -v -run "^${check}$" ./internal/publish
  if [[ $2 != all ]]; then exit 0; fi
fi
python3 -c 'import json,sys; print(json.dumps({"Replace":{sys.argv[1]+"/"+f:sys.argv[2]+"/"+f for f in ("recovery_test.go","review_test.go")}}))' "$PWD/internal/project" "$here" >"$tmp/overlay.json"
go test -race -tags integration -overlay "$tmp/overlay.json" -count=1 -v -run '^TestBootstrapRecovery$' ./internal/project
if [[ ${2:-} == all ]]; then
  go test -race -tags integration -p 1 -count=1 -run 'TestPhoneEnrollmentWaitsForBothReviewsAfterFallback|TestWriterResumesWithOneReadOnlySource|TestResolveSource|TestSourceTrial|TestAnotherOpenApprovalLeavesCheckedChangeUnapproved|TestAnotherRequestTakesTheHeadDuringDeferral|TestDeferredQuestionRequiresANewSignature|TestOpenQuestion|TestOnlyOneOpenQuestion|TestCompactEdit|TestServerBecomesReadyOnceMigrated|TestCancellingARootStopsRunningWork' ./internal/{develop,scheduler,app,work}
fi
