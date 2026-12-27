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
