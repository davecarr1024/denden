# Shared settings for the check scripts. Source it; do not run it.
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")/.."
PATH="$PATH:$(go env GOPATH)/bin"

# Stops if another check is using this checkout, because each run replaces the
# coverage data. The scripts that a check starts share its lock.
lock_checkout() {
  [ -z "${DENDEN_CHECKOUT_LOCKED:-}" ] || return 0
  mkdir -p coverage
  exec 9>coverage/lock
  flock --nonblock 9 || { echo "another check is running in this checkout"; exit 1; }
  export DENDEN_CHECKOUT_LOCKED=1
}

# A fresh, empty directory for one kind of coverage data.
fresh_cover_dir() {
  local dir="$PWD/coverage/$1"
  rm -rf "$dir"
  mkdir -p "$dir"
  echo "$dir"
}

# Prints the number and branch of the open pull request to main whose head is
# the given commit, or fails and says that there is none. A pull request from a
# fork does not count, because its branch is not in this repository.
open_pull_request() {
  local found
  # gh prints GitHub's error as if it were an answer, so its exit code decides.
  found="$(gh api "repos/{owner}/{repo}/commits/$1/pulls" --jq '.[]
    | select(.state == "open" and .base.ref == "main")
    | select(.head.sha == "'"$1"'" and .head.repo.full_name == .base.repo.full_name)
    | "\(.number) \(.head.ref)"')" ||
    { echo "GitHub did not list the pull requests of $1: is it pushed?" >&2; return 1; }
  [ -n "$found" ] ||
    { echo "$1 is not the head of an open pull request to main" >&2; return 1; }
  echo "$found"
}
