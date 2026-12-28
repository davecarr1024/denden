# Shared settings for the check scripts. Source it; do not run it.
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")/.."
# For the tools that scripts/install-tools.sh puts there. Den's host has no Go, and
# den.sh needs none.
if command -v go >/dev/null; then PATH="$PATH:$(go env GOPATH)/bin"; fi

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

# Brings origin/main up to date, also in a clone that does not fetch every branch.
fetch_main() {
  git fetch -q origin +refs/heads/main:refs/remotes/origin/main
}

# Finds the commit, its branch, and the repository on GitHub that origin pushes
# to. Every later call of gh is about that repository, whatever GH_REPO said.
use_github() {
  local url github
  commit="$(git rev-parse HEAD)"
  branch="$(git symbolic-ref --quiet HEAD)" || { echo "check out the pull request's branch first"; exit 1; }
  branch="${branch#refs/heads/}"
  url="$(git remote get-url --push --all origin)"
  # The address is not shown, because it may hold a password.
  # A single git push would update every destination, even one with no review.
  [[ "$url" != *$'\n'* ]] || { echo "origin must have one push URL"; exit 1; }
  # The host must be github.com itself: a path or another host that only ends like
  # an address there says nothing about which repository this is.
  github='^((https|ssh)://([^/@?#\]*@)?github\.com/|git@github\.com:)([A-Za-z0-9._-]+/[A-Za-z0-9._-]+)$'
  [[ "$url" =~ $github ]] || { echo "origin is not a repository on GitHub"; exit 1; }
  export GH_HOST=github.com GH_REPO="${BASH_REMATCH[4]%.git}"
  # The scripts read main and the branch from the fetch address.
  [ "$url" = "$(git remote get-url origin)" ] || { echo "origin must fetch from the address it pushes to"; exit 1; }
}

# Applies a jq filter to the pull requests from this branch to main, which are
# open, closed, or all.
pulls() {
  gh api --method GET "repos/{owner}/{repo}/pulls" \
    -f state="$1" -f base=main -f head="${GH_REPO%/*}:$branch" --jq "$2"
}

# Prints the number of the open pull request to main whose head is this commit,
# and whether it is a draft. If there is none, it fails and says why.
open_pull_request() {
  local found number draft head
  # gh prints GitHub's error as if it were an answer, so its exit code decides.
  found="$(pulls open '.[] | "\(.number) \(.draft) \(.head.sha)"')" ||
    { echo "GitHub did not say which pull requests are open" >&2; return 1; }
  read -r number draft head <<<"$found"
  [ -n "$number" ] || { echo "$branch has no open pull request to main" >&2; return 1; }
  [ "$head" = "$commit" ] ||
    { echo "$commit is not the head of pull request $number: push the branch first" >&2; return 1; }
  echo "$number $draft"
}
