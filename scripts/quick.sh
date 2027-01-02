#!/usr/bin/env bash
# Runs a part of the quick check, which looks at a change before it is reviewed and never
# decides what lands. It takes the tests of the packages that the change touches, and of
# those that import them. The tests of real containers and the coverage are left to the check.
# "scripts/quick.sh parts" prints the parts that a change needs, as JSON, and
# "scripts/quick.sh NAME 1/3" runs the first of three parts of NAME.
source "$(dirname "$0")/lib.sh"
module=github.com/davecarr1024/denden
# The packages whose tests take longest, and over how many machines each is spread.
declare -A slow=([pages]=4 [publish]=4 [ask]=3 [develop]=2)

# Prints the folders of the packages that differ from main and of what imports them. It
# reads the text alone, so that finding the parts needs no Go.
near() {
  local base changed
  base="$(git merge-base refs/remotes/origin/main HEAD)"
  # A file that is no Go code counts for the nearest folder above it that has some.
  changed="$(git diff --name-only --no-renames "$base" HEAD -- internal cmd gen | while read -r file; do
    dir="$(dirname "$file")"
    while [ "$dir" != . ] && ! compgen -G "$dir/*.go" >/dev/null; do dir="$(dirname "$dir")"; done
    echo "$dir"
  done | sort -u)"
  {
    echo "$changed"
    for dir in $changed; do { git grep -lF "\"$module/$dir\"" -- '*.go' || true; } | xargs -r -n1 dirname; done
  } | grep -vxF . | sort -u
}

case "${1:-}" in
parts)
  dirs="$(near)"
  {
    echo lint 1/1
    for i in 1 2; do echo "rest $i/2"; done
    for name in "${!slow[@]}"; do
      grep -qxF "internal/$name" <<<"$dirs" || continue
      for ((i = 1; i <= slow[$name]; i++)); do echo "$name $i/${slow[$name]}"; done
    done
  } | jq -Rc '[inputs // empty]' --null-input
  ;;
lint)
  scripts/install-tools.sh
  scripts/lint.sh
  ;;
rest | pages | publish | ask | develop)
  scripts/test.sh "$1" "$2"
  ;;
*) echo "usage: scripts/quick.sh parts | NAME PART/OF" >&2 && exit 2 ;;
esac
