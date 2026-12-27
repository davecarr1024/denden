#!/usr/bin/env bash
# Combines the coverage of all tests and requires 100%.
source "$(dirname "$0")/lib.sh"
lock_checkout

go tool covdata textfmt -i=coverage/test,coverage/cluster -o coverage/profile.txt
# A plain assignment stops the script if the list could not be completed.
list="$(scripts/production-packages.sh)"
mapfile -t packages <<<"$list"
go run ./tools/covergate coverage/profile.txt "${packages[@]}"
