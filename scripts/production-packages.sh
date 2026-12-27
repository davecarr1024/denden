#!/usr/bin/env bash
# Lists the packages that must be fully covered: every package except those
# matched by scripts/coverage-exceptions.txt.
source "$(dirname "$0")/lib.sh"

go list ./... | grep -vEf <(grep -vE '^(#|$)' scripts/coverage-exceptions.txt)
