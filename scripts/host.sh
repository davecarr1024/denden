#!/usr/bin/env bash
# Makes an Ubuntu server into Den's host, which only Tailscale reaches and which
# follows main by itself:
#
#   scripts/host.sh setup     install what Den needs, join Tailscale, and start Den
#   scripts/host.sh deploy    bring Den to main, if main is new (a timer runs this)
#   scripts/host.sh nightly   back up Den, remove old backups, and send a copy of its
#                             Knowledge away if that is set up (a timer runs this)
#
# docs/hosting.md says how to get the server.
#
# Beside what den.sh keeps in Den's directory, this keeps:
#   deployed       the commit that the last successful deployment brought
#   attempted      written when a deployment starts, to space them out
#   said           what den.sh said during the last one
#   waiting        the commit that waits for Den's unfinished work, and its
#                  deployment's number
#   failed         the commit that the last deployment failed to bring, and "final"
#                  if it must not be tried again
#   github-token   if present, deployments are reported on GitHub with it
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")/.."

port=7373 # den.sh publishes it, on this machine only.
dir="${DENDEN_HOME_DIR:-${XDG_DATA_HOME:-$HOME/.local/share}/denden/home}"
# As den.sh does, so that both name a backup alike.
dir="$(realpath --canonicalize-missing "$dir")"
token="$dir/github-token"
api="${DENDEN_GITHUB_API:-https://api.github.com}"
# Backups that stay: the newest ones, whatever their age, and the last of each of as
# many days, so that a day of many deployments does not push the earlier days out.
kept=10
days=14
# Every deployment stops Den for a moment, so this many minutes pass between two.
pause=30
USER="${USER:-$(id -un)}"

fail() { echo "host: $*" >&2; exit 1; }

# content FILE prints what a file in Den's directory holds, or nothing.
content() { [ ! -e "$dir/$1" ] || cat "$dir/$1"; }

install_docker() {
  sudo apt-get update
  sudo apt-get install --yes git curl docker.io docker-compose-v2 docker-buildx
  sudo systemctl enable --now docker
  sudo usermod --append --groups docker "$USER"
}

# Building Den needs more memory for a moment than running it.
add_swap() {
  [ -z "$(swapon --show --noheadings)" ] || return 0
  sudo fallocate --length 4G /swapfile
  sudo chmod 600 /swapfile
  sudo mkswap /swapfile
  sudo swapon /swapfile
  echo "/swapfile none swap sw 0 0" | sudo tee --append /etc/fstab >/dev/null
}

install_tailscale() {
  command -v tailscale >/dev/null && return 0
  local codename url
  codename="$(. /etc/os-release && echo "$VERSION_CODENAME")"
  url="https://pkgs.tailscale.com/stable/ubuntu/$codename"
  curl -fsSL "$url.noarmor.gpg" | sudo tee /usr/share/keyrings/tailscale-archive-keyring.gpg >/dev/null
  curl -fsSL "$url.tailscale-keyring.list" | sudo tee /etc/apt/sources.list.d/tailscale.list >/dev/null
  sudo apt-get update
  sudo apt-get install --yes tailscale
}

# Puts Den on the tailnet over HTTPS, and tells den.sh the name it has there.
publish() {
  local name
  # With --ssh, Tailscale signs you in from your devices, so none needs a key here.
  sudo tailscale up --hostname=den --ssh
  sudo tailscale serve --bg "$port"
  # The measurements, which only read. A page from there is another origin than Den's, and
  # Den takes no form from one.
  sudo tailscale serve --bg --https=9090 http://127.0.0.1:9090
  name="$(tailscale status --json --peers=false |
    python3 -I -c 'import json, sys; print(json.load(sys.stdin)["Self"]["DNSName"].rstrip("."))')"
  [ -n "$name" ] || fail "Tailscale did not say what this machine is called"
  echo "$name" >"$dir/public-name"
}

ask_for_token() {
  [ ! -s "$token" ] || return 0
  local given=""
  echo "To see deployments on GitHub, paste a token that may write them (docs/hosting.md)."
  read -r -s -p "Token, or nothing to skip: " given || true
  echo
  [ -z "$given" ] || echo "$given" >"$token"
}

# unit NAME COMMAND TIMING... runs scripts/host.sh COMMAND from a timer.
unit() {
  local name="$1" command="$2"
  shift 2
  sudo tee "/etc/systemd/system/$name.service" >/dev/null <<END
[Unit]
Requires=docker.service
After=docker.service network-online.target
Wants=network-online.target

[Service]
Type=oneshot
User=$USER
Environment="DENDEN_HOME_DIR=$dir"
ExecStart="$PWD/scripts/host.sh" $command
END
  { printf '[Timer]\n' && printf '%s\n' "$@" && printf '\n[Install]\nWantedBy=timers.target\n'; } |
    sudo tee "/etc/systemd/system/$name.timer" >/dev/null
  sudo systemctl daemon-reload
  sudo systemctl enable --now "$name.timer"
}

setup() {
  [ "$(id -u)" != 0 ] || fail "run this as your own user, who may use sudo"
  (umask 077 && mkdir -p "$dir")
  install_docker
  add_swap
  install_tailscale
  umask 077
  publish
  ask_for_token
  umask 022
  # This shell does not have the new group yet.
  sg docker -c "scripts/host.sh deploy" || echo "host: the first deployment failed; the timer will try again" >&2
  unit denden-deploy deploy OnBootSec=2min OnUnitActiveSec=5min
  unit denden-backup nightly OnCalendar=daily Persistent=true
  echo "Den is at https://$(content public-name)"
}

# repository prints OWNER/NAME of origin on GitHub.
repository() { git remote get-url origin | sed -E 's#^.*github\.com[:/]##; s#\.git$##'; }

# checked COMMIT tells whether GitHub's presubmit check of it passed.
checked() {
  curl -fsS --max-time 30 "$api/repos/$(repository)/commits/$1/check-runs?check_name=presubmit" |
    python3 -I -c 'import json, sys
runs = json.load(sys.stdin)["check_runs"]
sys.exit(not (runs and all(run["conclusion"] == "success" for run in runs)))'
}

# send PATH JSON writes to GitHub. The token stays out of the arguments, which every
# user of the machine can read.
send() {
  printf 'header = "Authorization: Bearer %s"\n' "$(cat "$token")" |
    curl --config - -fsS --max-time 30 --data "$2" "$api/repos/$(repository)/$1"
}

# announce COMMIT records a deployment on GitHub and prints its number.
announce() {
  [ -s "$token" ] || return 0
  send deployments "{\"ref\":\"$1\",\"environment\":\"den\",\"auto_merge\":false,\"required_contexts\":[]}" |
    python3 -I -c 'import json, sys; print(json.load(sys.stdin)["id"])' ||
    echo "host: GitHub did not record the deployment" >&2
}

# report NUMBER STATE DESCRIPTION says how a deployment goes. Den does not depend
# on it, so a failure is only mentioned.
report() {
  [ -n "$1" ] || return 0
  send "deployments/$1/statuses" "$(python3 -I -c 'import json, sys
print(json.dumps({"state": sys.argv[1], "description": sys.argv[2][:140]}))' "$2" "$3")" >/dev/null ||
    echo "host: GitHub did not record the deployment's state" >&2
}

# why prints, in short, why den.sh failed. It is published, so it holds only what
# den.sh itself said, never a line of another program.
why() {
  local said
  # What follows going back is about the restore.
  said="$(content said | sed '/^going back to /,$d' |
    grep -vE '^(building|letting|stopping|trying|backed up|Den stays|to try again|to finish|its data|nothing was added)' |
    paste -sd ';' || true)"
  said="${said:-den.sh failed: see journalctl -u denden-deploy}"
  echo "${said//"$HOME"/\~}"
}

# den_commit prints the commit that Den runs, or nothing.
den_commit() {
  local commit=""
  read -r commit _ <<<"$(content current)" || true
  echo "$commit"
}

# tried COMMIT tells whether it failed so recently, or so badly, that it waits.
tried() {
  local commit="" final=""
  read -r commit final <<<"$(content failed)" || true
  [ "$commit" = "$1" ] || return 1
  [ -n "$final" ] || [ -z "$(find "$dir/failed" -mmin +60)" ]
}

# deploy brings Den to main. den.sh tries a new version on a copy first, and keeps
# the old one if that fails.
deploy() {
  local commit running previous out number status=0 reason said times free kinds sizes waits=""
  # A run of den.sh that was cut off may have left Den taking no writes. While
  # one is at work, this does nothing.
  if ! said="$(scripts/den.sh thaw 2>&1)" && [[ $said != *"another den.sh is at work"* ]]; then
    echo "host: Den may still take no writes: $said" >&2
  fi
  git fetch --quiet origin main || fail "cannot fetch main"
  commit="$(git rev-parse FETCH_HEAD)"
  running="$(den_commit)"
  # A restore by hand leaves Den behind what was deployed, and an upgrade that did
  # not start leaves it ahead.
  [ "$commit" != "$running" ] || [ "$commit" != "$(content deployed)" ] || return 0
  ! tried "$commit" || return 0
  [ -z "$(find "$dir" -maxdepth 1 -name attempted -mmin "-$pause")" ] || return 0
  checked "$commit" || { echo "host: ${commit:0:12} has not passed presubmit, so it waits"; return 0; }
  git merge --quiet --ff-only "$commit"
  # One that waits for Den's work is tried at every pass, and recorded once.
  read -r waits number <<<"$(content waiting)" || true
  if [ "$waits" != "$commit" ]; then
    waits=""
    number="$(announce "$commit")"
    report "$number" in_progress "upgrading"
  fi
  touch "$dir/attempted"
  : >"$dir/said"
  out="$(DENDEN_HOME_SAID="$dir/said" DENDEN_HOME_GO_BACK=1 scripts/den.sh up "$commit" 2>&1)" || status=$?
  echo "$out"
  if [ "$status" = 43 ]; then
    rm -f "$dir/attempted" # Nothing was touched, so the next pass tries again.
    [ -n "$waits" ] || report "$number" queued "waits for unfinished work"
    echo "$commit $number" >"$dir/waiting"
    return 0
  fi
  rm -f "$dir/waiting"
  if [ "$status" = 0 ]; then
    previous="$(content deployed)"
    echo "$commit" >"$dir/deployed"
    rm -f "$dir/failed"
    # How long each part took, such as to tell how long Den was held still.
    times="$(content times | paste -sd , - || true)"
    # Said first, so that the latest state still says what Den runs.
    free="$(df -h --output=avail,size "$dir" 2>/dev/null | awk 'NR == 2 { print $1 " free of " $2 }')" || free=""
    [ -z "$free" ] || report "$number" in_progress "disk: $free"
    sizes="$(content sizes || true)"
    [ -z "$sizes" ] || report "$number" in_progress "data: $sizes"
    kinds="$(content kinds || true)"
    [ -z "$kinds" ] || report "$number" in_progress "$kinds"
    report "$number" success "running ${commit:0:12}${times:+; $times}"
    # A retry after a failed switch finds Den there already.
    [ "$running" != "$commit" ] || running="$previous"
    tidy "$commit" "$running" || echo "host: could not free disk space" >&2
    return 0
  fi
  if grep -qx "another den.sh is at work" <<<"$out"; then
    rm -f "$dir/attempted" # Nothing was stopped.
    report "$number" inactive "another den.sh was at work"
    return 0
  fi
  reason="$(why)"
  if [ "$status" = 42 ]; then
    echo "$commit final" >"$dir/failed"
    reason="went back: $reason"
  else
    echo "$commit" >"$dir/failed"
  fi
  report "$number" failure "$reason"
  return 1
}

# tidy COMMIT PREVIOUS frees what earlier deployments left, so that the disk does
# not fill up. The two versions stay, and den.sh builds any other again if needed.
# Its caller looks at the result, so Bash ignores a command that fails here.
tidy() {
  local image failed=0
  docker image ls --format '{{.Tag}}' denden | while IFS= read -r image; do
    case "$image" in
      "home-$1" | "home-$1-"* | "home-${2:-$1}" | "home-${2:-$1}-"*) ;; # Also of private workers.
      home-*) docker image rm "denden:$image" >/dev/null ;;
    esac
  done || failed=1
  docker image prune --force >/dev/null || failed=1
  # What builds keep grows with every release, so it is held to a size, not an age.
  docker builder prune --force --max-used-space 1gb >/dev/null 2>&1 ||
    docker builder prune --force --keep-storage 1gb >/dev/null || failed=1
  prune_backups || failed=1
  return "$failed"
}

# prune_backups removes the backups that neither rule keeps. A backup's name starts
# with its day.
prune_backups() {
  local back old
  [ -d "$dir/backups" ] || return 0
  back="$(content back)"
  find "$dir/backups" -mindepth 1 -maxdepth 1 | sort --reverse |
    awk -F/ -v kept="$kept" -v days="$days" '{
      day = substr($NF, 1, 8)
      last = !(day in seen) && ++counted <= days
      seen[day] = 1
      if (NR > kept && !last) print
    }' | while IFS= read -r old; do
    # den.sh may still need the one to go back to.
    [ "$old" = "$back" ] || rm -rf -- "$old"
  done
}

nightly() {
  local failed=0
  # A deployment may be at work, and the next backup is a day away.
  # Then that it can be restored, which no upgrade does while the database stays.
  { DENDEN_HOME_WAIT=3600 scripts/den.sh backup && prune_backups &&
    DENDEN_HOME_WAIT=3600 scripts/den.sh check; } || failed=1
  # Either is worth having without the other.
  DENDEN_HOME_WAIT=3600 scripts/den.sh knowledge-backup || failed=1
  return "$failed"
}

# measure keeps the collecting of measurements going, which Den does not depend on. It has
# a time limit, because it may have to download what it runs.
measure() {
  timeout 300 scripts/measure.sh up >/dev/null 2>&1 || echo "host: no measurements are collected: see scripts/measure.sh up" >&2
}

case "${1:-}" in
  # Last, and whatever became of the deployment, so that it holds up none.
  deploy) trap measure EXIT; deploy ;;
  setup | nightly) "$1" ;;
  *) sed -n '4,9s/^# *//p' "$0"; exit 2 ;;
esac
