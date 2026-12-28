#!/usr/bin/env bash
# Makes an Ubuntu server into Den's host, which only Tailscale can reach:
#
#   scripts/host.sh setup     install what Den needs, join Tailscale, and start Den
#   scripts/host.sh lock      close every way in but Tailscale
#   scripts/host.sh upgrade   bring Den to the newest main
#   scripts/host.sh nightly   back up Den and keep the newest 14 (a timer runs this)
#
# docs/hosting.md says how to get the server.
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")/.."

port=7373 # den.sh publishes it, on this machine only.
dir="${DENDEN_HOME_DIR:-${XDG_DATA_HOME:-$HOME/.local/share}/denden/home}"
kept=14
USER="${USER:-$(id -un)}"

fail() { echo "host: $*" >&2; exit 1; }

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
  sudo tailscale up --hostname=den
  sudo tailscale serve --bg "$port"
  name="$(tailscale status --json --peers=false |
    python3 -I -c 'import json, sys; print(json.load(sys.stdin)["Self"]["DNSName"].rstrip("."))')"
  [ -n "$name" ] || fail "Tailscale did not say what this machine is called"
  (umask 077 && mkdir -p "$dir" && echo "$name" >"$dir/public-name")
}

schedule_backups() {
  sudo tee /etc/systemd/system/denden-backup.service >/dev/null <<END
[Unit]
Description=Back up Den
Requires=docker.service
After=docker.service

[Service]
Type=oneshot
User=$USER
ExecStart="$PWD/scripts/host.sh" nightly
END
  sudo tee /etc/systemd/system/denden-backup.timer >/dev/null <<END
[Unit]
Description=Back up Den every day

[Timer]
OnCalendar=daily
Persistent=true

[Install]
WantedBy=timers.target
END
  sudo systemctl daemon-reload
  sudo systemctl enable --now denden-backup.timer
}

setup() {
  [ "$(id -u)" != 0 ] || fail "run this as your own user, who may use sudo"
  install_docker
  add_swap
  install_tailscale
  publish
  schedule_backups
  # This shell does not have the new group yet.
  sg docker -c scripts/den.sh\ up
  echo "Den is at https://$(cat "$dir/public-name")"
}

# Refuses unless this session itself came through Tailscale, which shows that there
# will still be a way in.
lock() {
  local session="${SSH_CONNECTION:-}"
  local from="${session%% *}"
  [[ ("$from" =~ ^100\.(6[4-9]|[7-9][0-9]|1[01][0-9]|12[0-7])\. || "$from" == fd7a:115c:a1e0:*) ]] ||
    fail "first connect through Tailscale: ssh $USER@den, then run this again"
  sudo ufw default deny incoming
  sudo ufw allow in on tailscale0
  sudo ufw --force enable
}

upgrade() {
  git pull --ff-only origin main
  scripts/den.sh up
}

nightly() {
  scripts/den.sh backup
  local back="" old
  [ ! -e "$dir/back" ] || back="$(cat "$dir/back")"
  find "$dir/backups" -mindepth 1 -maxdepth 1 | sort | head --lines="-$kept" | while IFS= read -r old; do
    # den.sh may still need the one to go back to.
    [ "$old" = "$back" ] || rm -rf -- "$old"
  done
}

case "${1:-}" in
  setup | lock | upgrade | nightly) "$1" ;;
  *) sed -n '3,6s/^# *//p' "$0"; exit 2 ;;
esac
