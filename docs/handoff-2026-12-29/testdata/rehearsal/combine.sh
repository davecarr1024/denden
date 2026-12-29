#!/usr/bin/env bash
# Assemble the verification tree in a disposable index. No ref or working file changes.
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
cd "${1:?pass a checkout with all three pinned revisions}"
base=21e7cfd10ac0aeef11e28aa7777737b0cb50a3ba
alert=afdf59cfc596067d4feb2138f80168c947a8e57a
owner=2d9754babfe78685eceb0e4a33ce483f7bcc6fbc
tmp=$(mktemp -d)
trap 'rm -f "$tmp/index" "$tmp/index.lock"; rmdir "$tmp"' EXIT
export GIT_INDEX_FILE="$tmp/index"
patches="$here/../bootstrap-patches"
git read-tree "$base"
git diff --no-ext-diff --binary "$base" "$alert" | git apply --cached
git apply --cached "$patches/denden.patch"
git diff --no-ext-diff --binary "$base" "$owner" | git apply --cached
git apply --cached "$patches/denden-approvals.patch"
git apply --cached "$patches/denden-routing.patch"
# The roadmap proof text and the two findings tests overlap. Use their reconciled
# insertion locations in integration.patch and verify the final tree below.
git apply --cached --exclude=docs/roadmap.md "$patches/denden-guard.patch"
test "$(git write-tree)" = 776e680a5c74a979880522cef4868216d46c4205
git apply --cached --unidiff-zero "$here/integration.patch"
git diff --cached --check "$base"
tree=$(git write-tree)
test "$tree" = 23916ccb9c4915f841fee3174f952d91d9acec44
echo "$tree"
