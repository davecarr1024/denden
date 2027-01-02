#!/usr/bin/env bash
# Runs Den, the one copy of Denden that I rely on:
#
#   scripts/den.sh up [COMMIT]      start Den, or upgrade it (default: origin/main)
#   scripts/den.sh backup           store everything in it, and print where
#   scripts/den.sh check [BACKUP]   prove that a backup can be restored (default: the
#                                    newest)
#   scripts/den.sh restore BACKUP   make Den what it was, or a new Den
#   scripts/den.sh login claude     let Den write changes with your Claude plan
#   scripts/den.sh login codex      let Den review changes with your ChatGPT plan
#   scripts/den.sh login publisher  let Den publish changes with a GitHub App's key
#   scripts/den.sh logout NAME      stop one of these, and forget the login
#   scripts/den.sh budget DOLLARS   what Den may spend in a month, plans aside
#   scripts/den.sh writers NUMBER   how many changes Claude writes at once (default: 2)
#   scripts/den.sh heartbeat        tell a watcher outside that Den is alive
#   scripts/den.sh people [NAMES]   say who may act on Den's pages, with commas between them,
#                                    or print who may
#   scripts/den.sh stop             let no work start, without the pages
#   scripts/den.sh start-again      let work start after a stop, without your passkey
#   scripts/den.sh knowledge-backup [OWNER/NAME]
#                                   send a copy of Knowledge to a private repository on
#                                    GitHub. With its name, set that up first
#   scripts/den.sh knowledge-backup start-over
#                                   the same, although Knowledge lacks something that the
#                                    last copy holds, which its history keeps
#   scripts/den.sh knowledge-restore [OWNER/NAME]
#                                   fill the Knowledge of a new, empty Den from there
#   scripts/den.sh thaw             take writes again, after an upgrade that was cut off
#
# Den shares nothing with development copies, and runs only what is committed.
#
# An upgrade that changes the database's schema or server does not change Den's data
# in place: it fills a new volume from a backup, brings it up to date, and checks it.
# If anything fails until then, Den goes on with the old volume. Then Den changes to
# the new one, and from that moment it may accept something, so only a restore goes
# back. An upgrade that changes neither is not tried on a copy: it backs Den up and
# replaces the server on the same data, and the one before takes over again if the new
# one does not start or its pages do not load. That a backup can be restored is proven
# each night by check.
from="$PWD" # lib.sh changes to the checkout.
source "$(dirname "$0")/lib.sh"
shopt -s inherit_errexit

# Tests change these, to have a Den of their own. The project's name must not be
# one that Compose would give to a checkout, which is the name of its directory.
# Keep the original names on disk and in Docker so upgrades find the existing data.
project="${DENDEN_HOME_PROJECT:-denden-home-7373}"
port="${DENDEN_HOME_PORT:-7373}" # internal/config names it too.
dir="${DENDEN_HOME_DIR:-${XDG_DATA_HOME:-$HOME/.local/share}/denden/home}"
program="${DENDEN_HOME_PROGRAM:-$HOME/.local/bin/denden}"
# For scripts/host.sh, which nobody watches. DENDEN_HOME_WAIT is how many seconds to
# wait for another den.sh. With DENDEN_HOME_GO_BACK, an up whose new version does not
# start goes back by itself if that loses nothing, and then exits with 42.
# DENDEN_HOME_SAID names a file that also gets what den.sh says, without what other
# programs print.
go_back=""

# The dir holds:
#   current      the commit that Den runs, and the volume with its data
#   previous     the volume that the last upgrade or restore replaced, if it could be
#                backed up
#   replaced     the same, while that is not finished yet
#   back         the backup to go back to, until Den has started with its new volume
#   after        what the new volume held when Den changed to it, in short
#   public-name  if Den is behind a proxy, the host name that browsers use there
#   people       who may act on Den's pages, as Tailscale names them, if it is behind that
#   heartbeat    the secret address that hears that Den is alive, if one is set
#   logins/      the login of each private worker, which starts it with Den
#   worker-secret  the server's, from which each kind of worker gets one of its own to
#                show. It is made here, and may be removed: the next up makes another and
#                starts Den again with it
#   monthly-budget  the dollars that Den may spend in a month, if any
#   writers      how many writers Den has, if that is not as its version says
#   unfinished   a volume that was never Den's, and can be removed
#   unproven     the backup that the last check could not restore, if it could not
#   times        how long each part of the last upgrade took
#   kinds        how much the records of tasks held after it
#   sizes        how big Den's data was when last backed up
#   versions/    the Compose file of each commit
#   knowledge/   where copies of Knowledge go, with the key to that and the last copy
#   backups/     each with the database, its contents in short, and settings
umask 077 # A backup holds everything that Denden knows.
mkdir -p "$dir/versions" "$dir/backups" "$dir/logins"
dir="$(realpath "$dir")"
exec 8>"$dir/lock"
flock --wait "${DENDEN_HOME_WAIT:-0}" 8 || { echo "another den.sh is at work"; exit 1; }

# The volume exists already, so Compose must neither make nor remove it.
cat >"$dir/volume.yaml" <<'END'
volumes:
  postgres-data:
    name: ${DENDEN_HOME_VOLUME}
    external: true
END

# Bash ignores a failing command in a function whose own result is tested. So the
# functions below return explicitly wherever a failure matters.

say() {
  echo "den: $*" >&2 || true
  [ -z "${DENDEN_HOME_SAID:-}" ] || echo "$*" >>"$DENDEN_HOME_SAID" || true
}
fail() { say "$@"; exit 1; }

# quietly COMMAND... shows what a command said only if it fails.
quietly() {
  local said
  if ! said="$("$@" 2>&1)"; then
    echo "$said" >&2
    return 1
  fi
}

# write FILE TEXT replaces a file, so that a power cut leaves the old or the new one.
write() {
  echo "$2" >"$dir/$1.new" && sync "$dir/$1.new" && mv "$dir/$1.new" "$dir/$1" &&
    sync "$(dirname "$dir/$1")"
}

home_commit="" home_volume=""
read_current() {
  home_commit="" home_volume=""
  [ -e "$dir/current" ] || return 0
  read -r home_commit home_volume <"$dir/current" && [ -n "$home_volume" ] || { say "$dir/current is damaged"; return 1; }
}
read_current || exit 1
public_name=""
[ ! -e "$dir/public-name" ] || public_name="$(cat "$dir/public-name")"
people=""
[ ! -e "$dir/people" ] || people="$(cat "$dir/people")"
heartbeat_url=""
[ ! -e "$dir/heartbeat" ] || heartbeat_url="$(cat "$dir/heartbeat")"
monthly_budget=""
[ ! -e "$dir/monthly-budget" ] || monthly_budget="$(cat "$dir/monthly-budget")"
writers=""
[ ! -e "$dir/writers" ] || writers="$(cat "$dir/writers")"
worker_secret=""
[ ! -e "$dir/worker-secret" ] || worker_secret="$(cat "$dir/worker-secret")"
if ! [[ "$worker_secret" =~ ^[0-9a-f]{64}$ ]]; then
  # Never shown, and not in a backup. A version that knows no secret ignores it.
  worker_secret="$(od -An -v -N32 -tx1 /dev/urandom | tr -d ' \n')"
  [ "${#worker_secret}" = 64 ] && write worker-secret "$worker_secret" || fail "cannot make a secret for the workers"
fi
# secret_of KIND prints what a kind of worker shows the server, which makes it in the same
# way (internal/authority). Compose gives it to that worker alone.
secret_of() {
  local sum
  sum="$(printf '%s %s' "$1" "$worker_secret" | sha256sum)" && [[ "${sum%% *}" =~ ^[0-9a-f]{64}$ ]] && echo "${sum%% *}"
}
# Now, because without one of them Compose would give that worker the server's.
programs_secret="$(secret_of worker)" && writer_secret="$(secret_of writer)" &&
  reviewer_secret="$(secret_of reviewer)" && publisher_secret="$(secret_of publisher)" ||
  fail "cannot make the secrets of the workers"
rm -rf "$dir"/partial.* # Backups that were cut short.
# The workers that get a login: whose login, and the service in compose.yaml. The stage
# of the Dockerfile that has the program is named like the login.
declare -A private=([claude]=writer [codex]=reviewer [publisher]=publisher)
# Codex renews its login where it keeps it, so it lives in a volume and not here.
codex_volume="$project-codex-login"
# What Den says outlives its containers where the machine keeps a journal on its disk.
log_driver=json-file
[ ! -S /run/systemd/journal/socket ] || [ ! -d /var/log/journal ] || log_driver=journald
copy_commit="" copy_volume=""
prepared="" # What the copy holds once it is up to date, in short.

compose() {
  docker compose --project-name "$1" --file "$dir/versions/$2.yaml" --file "$dir/volume.yaml" "${@:3}" 8>&-
}

# publisher_login PART prints a part of the publisher's login: app, installation,
# or key.
publisher_login() {
  local lines=""
  case "$1" in app) lines=1p ;; installation) lines=2p ;; key) lines='3,$p' ;; esac
  [ ! -e "$dir/logins/publisher" ] || sed -n "$lines" "$dir/logins/publisher"
}

# home ARGS... and copy ARGS... run Compose on Den, and on the copy in which a new
# volume is made ready. Den starts again with the machine, even if it was stopped.
# The copy has no public name, so it sends no alerts, and no heartbeat.
home() {
  DENDEN_LOG_DRIVER="$log_driver" DENDEN_HOME_VOLUME="$home_volume" DENDEN_IMAGE="denden:home-$home_commit" DENDEN_COMMAND=denden \
    DENDEN_PORT="$port" DENDEN_RESTART=always DENDEN_INSTANCE='' DENDEN_PUBLIC_NAME="$public_name" \
    DENDEN_HEARTBEAT_URL="$heartbeat_url" DENDEN_PEOPLE="$people" \
    DENDEN_WENT_BACK="$(cat "$dir/went-back" 2>/dev/null)" DENDEN_UNPROVEN="$(cat "$dir/unproven" 2>/dev/null)" \
    DENDEN_WORKER_SECRET="$worker_secret" DENDEN_PROGRAMS_SECRET="$programs_secret" \
    DENDEN_WRITER_SECRET="$writer_secret" DENDEN_REVIEWER_SECRET="$reviewer_secret" \
    DENDEN_PUBLISHER_SECRET="$publisher_secret" \
    DENDEN_MONTHLY_BUDGET="$monthly_budget" DENDEN_WRITERS="$writers" DENDEN_CLAUDE_IMAGE="denden:home-$home_commit-claude" \
    DENDEN_CODEX_IMAGE="denden:home-$home_commit-codex" DENDEN_CODEX_VOLUME="$codex_volume" \
    DENDEN_PUBLISHER_IMAGE="denden:home-$home_commit-publisher" \
    DENDEN_GITHUB_APP_ID="$(publisher_login app)" DENDEN_GITHUB_INSTALLATION_ID="$(publisher_login installation)" \
    DENDEN_GITHUB_KEY="$(publisher_login key)" \
    CLAUDE_CODE_OAUTH_TOKEN="$(cat "$dir/logins/claude" 2>/dev/null)" compose "$project" "$home_commit" "$@"
}
copy() {
  DENDEN_HOME_VOLUME="$copy_volume" DENDEN_IMAGE="denden:home-$copy_commit" DENDEN_COMMAND=denden \
    DENDEN_PORT="" DENDEN_RESTART=no DENDEN_INSTANCE='' DENDEN_PUBLIC_NAME='' DENDEN_HEARTBEAT_URL='' DENDEN_MONTHLY_BUDGET="$monthly_budget" \
    DENDEN_WORKER_SECRET="$worker_secret" compose "$project-copy" "$copy_commit" "$@"
}

# has_volume VOLUME returns 1 if it is gone. If Docker does not answer, nobody knows:
# that is 2, and nothing may be decided from it.
has_volume() {
  local volumes
  volumes="$(docker volume ls --quiet)" || { say "Docker does not answer"; return 2; }
  grep -qxF -- "$1" <<<"$volumes"
}

# need_volume stops unless Den's data is there.
need_volume() {
  local found=0
  has_volume "$home_volume" || found=$?
  [ "$found" != 1 ] || fail "the volume $home_volume is gone: restore a backup"
  [ "$found" = 0 ] || exit 1
}

# new_volume COMMIT prepares the copy with an empty volume for that version.
new_volume() {
  copy_commit="$1"
  copy_volume="$project-$(date -u +%Y%m%dT%H%M%SZ)-$$-$RANDOM"
  write unfinished "$copy_volume" && docker volume create "$copy_volume" >/dev/null
}

# discard_copy removes the copy, and its volume unless Den has taken it over.
discard_copy() {
  local containers volume found=0
  # A checkout may have the same project name, but not the same directory.
  containers="$(docker ps --all --quiet --filter "label=com.docker.compose.project=$project-copy" \
    --filter "label=com.docker.compose.project.working_dir=$dir/versions")" || return 1
  # shellcheck disable=SC2086 # One argument for each container.
  [ -z "$containers" ] || quietly docker rm --force --volumes $containers || return 1
  containers="$(docker ps --all --quiet --filter "label=com.docker.compose.project=$project-copy")" || return 1
  [ -z "$containers" ] || { say "something else uses the project $project-copy"; return 1; }
  [ -e "$dir/unfinished" ] || return 0
  volume="$(cat "$dir/unfinished")" || return 1
  if [ -n "$volume" ] && ! grep -qsF -- "$volume" "$dir/current"; then
    has_volume "$volume" || found=$?
    [ "$found" != 2 ] || return 1
    [ "$found" = 1 ] || quietly docker volume rm "$volume" || return 1
  fi
  rm "$dir/unfinished"
}

# stamps COMMIT tells whether its Dockerfile can put the commit into the program.
stamps() { grep -qs '^ARG DENDEN_COMMIT' <<<"$(git show "$1:Dockerfile" 2>/dev/null)"; }

# image COMMIT TAG OPTIONS... builds a commit.
image() {
  local source built=0
  source="$(mktemp -d)" || return 1
  { git archive "$1" | tar -x -C "$source"; } &&
    quietly docker build --quiet --build-arg "DENDEN_COMMIT=$1" --label "denden.commit=$1" --tag "$2" "${@:3}" "$source" 8>&- || built=1
  rm -rf "$source"
  return "$built"
}

# build COMMIT makes its image and keeps its Compose file, unless both are there. An
# image that an older script built of a version that names its commit does not know
# it, and is built again, but serves if that fails. An image of an older version is
# kept, label or not.
build() {
  local file label unstamped=""
  if [ -s "$dir/versions/$1.yaml" ] &&
    label="$(docker image inspect --format '{{index .Config.Labels "denden.commit"}}' "denden:home-$1" 2>/dev/null)"; then
    [ "$label" != "$1" ] && stamps "$1" || return 0
    unstamped=1
  fi
  say "building ${1:0:12}"
  file="$(git show "$1:compose.yaml")" || return 1
  grep -q 'DENDEN_PORT' <<<"$file" || { say "${1:0:12} is too old to be Den"; return 1; }
  if image "$1" "denden:home-$1" && write "versions/$1.yaml" "$file"; then return 0; fi
  if [ -n "$unstamped" ]; then
    say "cannot build ${1:0:12} again, so its attempts will say that their commit is unknown"
    return 0
  fi
  return 1
}

# build_private NAME makes the image of a private worker for Den's version.
build_private() {
  local tag="denden:home-$home_commit-$1"
  ! docker image inspect "$tag" >/dev/null 2>&1 || return 0
  say "building the ${private[$1]} of ${home_commit:0:12}"
  image "$home_commit" "$tag" --target "$1"
}

# has_private NAME tells whether Den's version has that worker.
has_private() { grep -q "^  ${private[$1]}:" "$dir/versions/$home_commit.yaml"; }

# start_database home|copy
start_database() { quietly "$1" up --detach --no-build --wait postgres; }

sql() { "$1" exec --no-TTY postgres psql --username denden --dbname denden --quiet --no-align --tuples-only --set ON_ERROR_STOP=1; }

# The columns of each table, except the schema version, which an upgrade changes.
columns="SELECT table_name, string_agg(quote_ident(column_name), ', ' ORDER BY ordinal_position) AS columns
  FROM information_schema.tables JOIN information_schema.columns USING (table_schema, table_name)
  WHERE table_schema = 'public' AND table_type = 'BASE TABLE' AND table_name <> 'schema_version' GROUP BY table_name"

# The same without the tables of what is wrong, for telling whether Den has changed
# since an upgrade. A server writes those by itself, also on the copy that it is
# tried on, and they hold only what a look can find again.
kept="SELECT * FROM ($columns) AS all_tables WHERE table_name NOT IN ('troubles', 'trouble_waits', 'trouble_looks')"

# summarize SELECT prints the commands for psql that sum up the given columns of the
# given tables. A migration may add columns and tables, and nothing else. One that
# must change what is stored needs a change here in the same pull request.
summarize() {
  cat <<END
SELECT format('SELECT %L, count(*), md5(coalesce(string_agg(r, '''' ORDER BY r COLLATE "C"), '''')) FROM (SELECT md5(ROW(%s)::text) AS r FROM %I) AS rows',
  table_name || '|' || columns, columns, table_name) FROM ($1) AS wanted ORDER BY table_name::text COLLATE "C" \\gexec
END
}

# same_contents home|copy BACKUP [SELECT] tells whether the one holds what the backup says, and
# nothing else, unless it is asked for certain columns only.
same_contents() {
  local got wanted="${3:-}"
  if [ -z "$wanted" ]; then
    # A backup that was made while these were left out does not list them.
    wanted="$columns"
    grep -q '^troubles|' "$2/contents" || wanted="$kept"
  fi
  got="$(summarize "$wanted" | sql "$1")" || return 1
  if [ "$got" != "$(cat "$2/contents")" ]; then
    if [ "$1" = home ]; then
      say "Den differs from the backup"
    else
      say "the copy differs from the backup"
    fi
    diff "$2/contents" - <<<"$got" >&2
    return 1
  fi
}

# columns_of BACKUP prints a SELECT of the columns that it has.
columns_of() {
  local values
  values="$(sed "s/'/''/g; s/^\([^|]*\)|\([^|]*\)|.*/('\1', '\2'),/" "$1/contents")" || return 1
  echo "SELECT * FROM (VALUES ${values%,}) AS v (table_name, columns)"
}

# store writes a backup of Den and prints its path. Its database and contents are of
# one moment, and it gets its name only when it is complete.
store() {
  local name partial
  name="$dir/backups/$(date -u +%Y%m%dT%H%M%SZ)-${home_commit:0:12}"
  partial="$(mktemp -d "$dir/partial.XXXXXX")" || return 1
  if {
    echo 'BEGIN ISOLATION LEVEL REPEATABLE READ READ ONLY;'
    echo 'SELECT pg_export_snapshot() AS snapshot \gset'
    echo '\setenv SNAPSHOT :snapshot'
    echo '\! rm -f /tmp/database && pg_dump --username denden --dbname denden --format custom --compress=zstd:1 --snapshot "$SNAPSHOT" --file /tmp/partial && mv /tmp/partial /tmp/database'
    summarize "$columns"
  } | sql home >"$partial/contents" &&
    home exec --no-TTY postgres cat /tmp/database >"$partial/database" &&
    [ "$(home exec --no-TTY postgres sha256sum /tmp/database | cut -d' ' -f1)" = "$(sha256sum <"$partial/database" | cut -d' ' -f1)" ] &&
    home exec --no-TTY postgres pg_restore --list <"$partial/database" >/dev/null &&
    printf 'commit=%s\npage=%s\n' "$home_commit" "http://localhost:$port" >"$partial/settings" &&
    [ -s "$partial/contents" ] &&
    sync "$partial"/* "$partial" &&
    mv --no-target-directory "$partial" "$name" && sync "$dir/backups"; then
    home exec --no-TTY postgres rm /tmp/database || true
    sizes "$name" >"$dir/sizes" || true
    echo "$name"
  else
    say "Den cannot be backed up"
    rm -rf "$partial"
    return 1
  fi
}

# sizes BACKUP says how big it is, and Den's database and its largest tables, so that
# whoever sees a slow upgrade can tell whether the data grew. It holds nothing that
# they hold.
sizes() {
  local database dumped
  database="$(sql home 2>/dev/null <<END
SELECT format('database %s; largest: %s', pg_size_pretty(pg_database_size(current_database())),
  string_agg(relname || ' ' || pg_size_pretty(bytes), ', ' ORDER BY bytes DESC))
FROM (SELECT relname, pg_total_relation_size(relid) AS bytes FROM pg_stat_user_tables
  ORDER BY bytes DESC, relname LIMIT 3) AS largest
END
)" && dumped="$(du -h "$1/database" | cut -f1)" && echo "backup $dumped, $database$(stalled)"
}

# stalled says for how much of the last five minutes something on this machine waited
# for the processor, for memory and for the disk, where the kernel counts it.
stalled() {
  local kind share said=""
  for kind in cpu:cpu memory:mem io:io; do
    share="$(sed -n 's/^some .*avg300=\([0-9]*\).*/\1/p' "/proc/pressure/${kind%:*}" 2>/dev/null)"
    [ -n "$share" ] || return 0
    said="$said ${kind#*:} $share%"
  done
  echo "; waited:$said"
}

# uses_volume tells whether the copy's database really keeps its data in the new volume.
uses_volume() {
  local data mount id
  data="$(sql copy <<<'SHOW data_directory')" && id="$(copy ps --quiet postgres)" &&
    mount="$(docker inspect --format "{{range .Mounts}}{{if eq .Name \"$copy_volume\"}}{{.Destination}}{{end}}{{end}}" "$id")" || return 1
  [ -n "$mount" ] && [[ "$data/" = "$mount"/* ]]
}

# remove_copy removes the copy's containers, networks and own volumes. Docker can lose
# an answer, and then the rest goes with a second try.
remove_copy() {
  ! quietly copy down --volumes || return 0
  say "the copy could not be removed, so this is tried once more"
  sleep 3
  quietly copy down --volumes
}

# prepare COMMIT [BACKUP] fills a new volume from a backup, or leaves it empty, brings
# it up to date, and checks that this version runs with it.
prepare() {
  discard_copy && new_volume "$1" && start_database copy || return 1
  if [ -n "${2:-}" ]; then
    copy exec --no-TTY postgres pg_restore --username denden --dbname denden --no-owner \
      --exit-on-error --single-transaction <"$2/database" || { say "the backup cannot be restored"; return 1; }
    mark restore
    same_contents copy "$2" || return 1
    mark compare
  fi
  copy run --rm --no-deps migrate >&2 || { say "the migration failed"; return 1; }
  # Den will have only this volume, so everything else of the copy goes, also volumes
  # that this version may have put its data in by mistake.
  remove_copy && start_database copy || return 1
  uses_volume || { say "this version keeps its data outside Den's volume"; return 1; }
  copy run --rm --no-deps migrate preflight >&2 || { say "this version cannot go on with the tasks"; return 1; }
  if [ -n "${2:-}" ]; then same_contents copy "$2" "$(columns_of "$2")" || return 1; fi
  prepared="$(summarize "$kept" | sql copy)" && [ -n "$prepared" ] || return 1
  quietly copy up --detach --no-build --wait server || { say "the server does not start"; return 1; }
  if [ -n "$looking" ]; then
    # Without a port here it is not the pages that are wrong, and the switch will tell.
    local address
    address="$(copy port server 8081 2>/dev/null)" || address=""
    [[ $address != 127.0.0.1:[1-9]* ]] || pages_load "http://$address" || { gave_up "$1" "$failed_page"; return 42; }
  fi
  remove_copy
}

# failing URL prints which of Den's main pages there cannot be shown. A page that a
# version does not have does not count.
failing() {
  local page code
  for page in overview for-you tasks execution knowledge trouble stop; do
    code="$(curl -s --noproxy localhost,127.0.0.1 --max-time 30 --output /dev/null --write-out '%{http_code}' "$1/$page")" || true
    case "$code" in 2?? | 3?? | 404) ;; *) echo "/$page" ;; esac
  done
}
# newly_failing URL leaves out the pages that already failed before the change, which
# must not stop an unrelated repair.
newly_failing() { failing "$1" | grep -vxF -e "${failed_before:-none}" || true; }
# pages_load URL asks twice, so that one slow answer does not count against a version.
# It leaves the page in failed_page.
pages_load() {
  local new
  [ -n "$(newly_failing "$1")" ] || return 0
  sleep 5
  new="$(newly_failing "$1")"
  failed_page="${new%%$'\n'*}"
  [ -z "$new" ] || { say "its page $failed_page does not load"; return 1; }
}
# gave_up COMMIT [PAGE] notes that a version was not kept, and why, so that Den tells its
# owner: the page that did not load, or else that it did not start.
gave_up() { write went-back "${1:0:12} ${2:-}" || say "Den cannot say that it went back"; }

# answers tells whether people reach Den now.
answers() { quietly curl -fsS --noproxy localhost --max-time 5 "http://localhost:$port/readyz"; }

# open_server and open_workers start Den.
open_server() {
  has_volume "$home_volume" || return 1
  if ! quietly home up --detach --no-build --wait --remove-orphans server; then
    home logs --tail 20 >&2 || true
    return 1
  fi
  # The server's own check cannot see whether people reach it, which depends on Docker too.
  if ! quietly curl -fsS --noproxy localhost --retry 5 --retry-all-errors --retry-delay 1 --max-time 5 "http://localhost:$port/readyz"; then
    say "nobody reaches Den at http://localhost:$port"
    return 1
  fi
}
open_workers() { quietly home up --detach --no-build --wait; }

# open_private starts each private worker that has a login.
open_private() {
  local name
  for name in "${!private[@]}"; do
    [ -s "$dir/logins/$name" ] && has_private "$name" || continue
    build_private "$name" &&
      quietly home --profile "${private[$name]}" up --detach --no-build --no-deps --wait "${private[$name]}" || return 1
  done
}

# finish_private stops the private workers and lets them finish, while Den goes on. What
# they do was paid for.
finish_private() {
  local name services=()
  for name in "${!private[@]}"; do
    ! has_private "$name" || services+=("${private[$name]}")
  done
  [ "${#services[@]}" = 0 ] || quietly home --profile '*' stop "${services[@]}"
}

# all_but_database prints the services of Den's version that use the database.
all_but_database() {
  local services
  services="$(home --profile '*' config --services)" && grep -vx postgres <<<"$services"
}

# end_sessions is SQL that has every other session of Den's database connect again,
# which is when it learns whether it may write. The server notices that one of its
# connections has gone only once it has been idle for a second.
end_sessions="SELECT count(pg_terminate_backend(pid)) FROM pg_stat_activity WHERE datname = 'denden' AND pid <> pg_backend_pid();
SELECT pg_sleep(2);"

# freeze has Den's database refuse every write, so that the server can go on showing
# what it holds while it is backed up and a new version is tried. What it was in the
# middle of writing was not accepted. A Stop still writes, and the update then gives up.
freeze() {
  sql home >/dev/null <<END
ALTER DATABASE denden SET denden.frozen_at = '$(date -u +%Y-%m-%dT%H:%M:%SZ)';
ALTER DATABASE denden SET default_transaction_read_only = on;
$end_sessions
END
}

# thaw lets the database take writes again. It changes nothing that freeze did not.
thaw() {
  sql home >/dev/null <<END
SET default_transaction_read_only = off;
SELECT coalesce(current_setting('denden.frozen_at', true), '') <> '' AS frozen \\gset
ALTER DATABASE denden RESET default_transaction_read_only;
ALTER DATABASE denden RESET denden.frozen_at;
\\if :frozen
$end_sessions
\\endif
END
}

# recover starts Den after replace failed or was interrupted. Den is whatever
# current says.
recover() {
  trap '' INT TERM HUP PIPE
  go_back="" # Nothing may be restored from inside a trap.
  read_current || return 1
  if [ "$home_volume" = "$old_volume" ]; then
    discard_copy || say "a copy is left behind"
    [ -n "$old_volume" ] || return 0
    say "Den stays at ${home_commit:0:12}"
  else
    say "Den has already changed to ${home_commit:0:12}"
  fi
  start
}

# mark NAME notes how long the part of an upgrade that has just ended took, for
# scripts/host.sh to say with the deployment. Numbers alone, because it is published.
looking="" # Set when a new version's pages are to be looked at on the copy.
failed_page=""   # The page that counted against a new version.
failed_before="" # The pages that failed on the version that Den ran.
since=0
mark() {
  echo "$1 $((SECONDS - since))s" >>"$dir/times" || true
  since=$SECONDS
}

# retire keeps the volume that Den had before, which can be useful if something is
# wrong after all, and removes the one from before that, which is in a backup.
retire() {
  local replaced previous=""
  [ -e "$dir/replaced" ] || return 0
  replaced="$(cat "$dir/replaced")" || return 1
  if [ -n "$replaced" ] && [ "$replaced" != "$home_volume" ]; then
    [ ! -e "$dir/previous" ] || previous="$(cat "$dir/previous")" || return 1
    if [ -n "$previous" ] && [ "$previous" != "$replaced" ] && [ "$previous" != "$home_volume" ]; then
      quietly docker volume rm --force "$previous" || return 1
    fi
    write previous "$replaced" || return 1
  fi
  rm "$dir/replaced"
}

# replace COMMIT [BACKUP] changes Den to a version with the data of a backup, which
# by default is what it holds now. Without a Den, that is nothing.
replace() {
  local backup="${2:-}" stored="" found=0 users others
  # A restore must not depend on how its pages look.
  looking=""
  [ -n "$backup" ] || looking=1
  old_volume="$home_volume"
  # An earlier run may have been cut short.
  retire || say "a volume that is no longer needed is left"
  since=$SECONDS
  build "$1"
  if [ -n "$old_volume" ]; then has_volume "$old_volume" || found=$?; else found=1; fi
  [ "$found" != 2 ] || exit 1
  # Going back needs it. But a restore must not depend on it.
  [ "$found" = 1 ] || build "$home_commit" || [ -n "$backup" ] || exit 1
  mark build
  trap recover EXIT
  trap 'exit 130' INT TERM HUP
  if [ "$found" = 0 ]; then
    say "letting private workers finish"
    # What it does was paid for, and would be lost with the server. A restore
    # replaces that anyway.
    if ! finish_private; then
      say "a private worker did not finish"
      [ -n "$backup" ] || exit 1
    fi
    # Without names, this would stop the database too.
    users="$(all_but_database)" && [ -n "$users" ] || exit 1
    others="$users"
    # A restore replaces what Den shows, so its server does not go on.
    [ -n "$backup" ] || others="$(grep -vx server <<<"$users")"
    mark wait
    say "holding Den at ${home_commit:0:12} still"
    # shellcheck disable=SC2086 # One argument for each service.
    quietly home --profile '*' stop $others
    if start_database home && { [ -n "$backup" ] || freeze; } && stored="$(store)"; then
      say "backed up to $stored"
    elif [ -n "$backup" ]; then
      say "going on without, and keeping the volume $old_volume"
    else
      exit 1
    fi
  fi
  mark backup
  say "trying ${1:0:12} on a copy"
  prepare "$1" "${backup:-$stored}" || exit $?
  mark drill

  if [ "$found" = 0 ]; then
    # A restart of Docker starts a stopped server again, and it may have accepted
    # something. So it goes for good, and then nothing may have changed. Without
    # containers, a restart of the machine cannot bring back the old Den either.
    say "switching Den over"
    # shellcheck disable=SC2086 # One argument for each service.
    quietly home --profile '*' rm --stop --force $users
    # With the server gone, nothing is left to write, and the volume that is kept
    # must not stay as it is.
    start_database home && thaw || [ -n "$backup" ] || exit 1
    if [ -n "$stored" ]; then
      same_contents home "$stored" || { say "Den was used meanwhile, or cannot be read: try again"; exit 1; }
      write replaced "$old_volume"
      # After several versions that do not start, the way back is still the first.
      can_go_back || write back "$stored"
      write after "$prepared"
    fi
    quietly home --profile '*' down
  fi
  # The Den that a restore replaces is not one to go back to.
  [ -z "$backup" ] || rm -f "$dir/back" "$dir/after"
  write current "$copy_commit $copy_volume"
  read_current
  rm "$dir/unfinished"
  trap - EXIT INT TERM HUP
}

# keeps_data COMMIT tells whether a version leaves the data just as Den has it: the same
# migrations, and the same database server.
keeps_data() {
  local before after
  git diff --quiet "$home_commit" "$1" -- internal/postgres/migrations || return 1
  before="$(database_of "$home_commit")" && after="$(database_of "$1")" && [ -n "$before" ] && [ "$before" = "$after" ]
}
# database_of COMMIT prints what the Compose file says of the database server, with
# the values, networks and volumes around the services.
database_of() {
  local file
  file="$(git show "$1:compose.yaml")" || return 1
  sed -n '/^  postgres:/,/^  [a-z][a-z-]*:$/p' <<<"$file" | sed '$d'
  sed '/^services:/,/^networks:/{/^networks:/!d}' <<<"$file"
}

# goes_on COMMIT tells whether that version can do what Den has unfinished.
goes_on() {
  local before="$home_commit" refused=0
  home_commit="$1"
  quietly home run --rm --no-deps migrate preflight || refused=1
  home_commit="$before"
  [ "$refused" = 0 ] || say "this version cannot go on with the tasks"
  return "$refused"
}

# swap COMMIT changes Den to a version that keeps its data as it is. Den is never held
# still: the server is replaced on the same data. The one before can go on with that
# too, and does if the new one does not start or a page of it does not load.
swap() {
  local previous="$home_commit" stored
  old_volume="$home_volume"
  retire || say "a volume that is no longer needed is left"
  since=$SECONDS
  build "$1"
  build "$previous"
  mark build
  trap recover EXIT
  trap 'exit 130' INT TERM HUP
  start_database home && stored="$(store)" || exit 1
  say "backed up to $stored"
  mark backup
  # The version is not tried on a copy: the data stays, and it can go back. Asked
  # first while Den is up, a refusal mostly costs nothing.
  goes_on "$1" || exit 1
  say "letting private workers finish"
  finish_private || { say "a private worker did not finish"; exit 1; }
  mark wait
  say "switching Den over"
  # Nothing may add work between the last look and the new server.
  quietly home stop worker || exit 1
  local stopped=$SECONDS
  quietly home stop server && goes_on "$1" || exit 1
  # What there was to go back to is older than what Den held just now.
  rm -f "$dir/back" "$dir/after"
  home_commit="$1"
  # Den counts as changed only once the new server answers, so that a run that is cut
  # off leaves the version before.
  failed_page=""
  # How long nobody got a page is noted by itself, as a part of the switch.
  if ! open_server || ! { echo "away $((SECONDS - stopped))s" >>"$dir/times" || true; pages_load "http://localhost:$port"; }; then
    gave_up "$1" "$failed_page"
    say "Den does not start as ${1:0:12}, so it goes back to ${previous:0:12}, with the same data"
    home_commit="$previous"
    trap - EXIT INT TERM HUP
    start
    exit 42
  fi
  write current "$1 $home_volume"
  trap - EXIT INT TERM HUP
}

# can_go_back tells whether there is a backup to go back to, and Den still holds just
# what it did when it changed, so that going back would hide nothing. The database must
# run, and the server not.
can_go_back() {
  local got
  [ -e "$dir/back" ] && [ -e "$dir/after" ] && [ -e "$(cat "$dir/back")/database" ] || return 1
  got="$(summarize "$kept" | sql home)" && [ "$got" = "$(cat "$dir/after")" ]
}

# start starts Den and its workers, and does what an upgrade leaves for the end.
start() {
  local failed=0 found=0 backup
  # Den must not accept anything while a power cut could still bring back the old
  # volume.
  if ! sync "$dir" || ! start_database home || ! thaw || ! open_server; then
    say "Den does not start"
    has_volume "$home_volume" || found=$?
    if [ "$found" = 2 ]; then
      say "to try again, once Docker answers: scripts/den.sh up $home_commit"
    elif [ "$found" = 0 ]; then
      say "its data is still there. To try again: scripts/den.sh up $home_commit"
      if quietly home rm --stop --force server && start_database home && can_go_back; then
        backup="$(cat "$dir/back")"
        if [ -n "$go_back" ]; then
          # Under the same lock as the check, so nothing is accepted in between.
          go_back=""
          say "going back to $backup"
          gave_up "$home_commit"
          restore "$backup"
          exit 42
        fi
        say "nothing was added since the upgrade. To go back: scripts/den.sh restore $backup"
      fi
    else
      say "the volume $home_volume is gone. To restore a backup: scripts/den.sh restore BACKUP"
    fi
    return 1
  fi
  rm -f "$dir/back" "$dir/after"
  open_workers || { say "Den runs, but its worker does not start"; failed=1; }
  open_private || { say "Den runs, but a private worker does not start"; failed=1; }
  retire || { say "a volume that is no longer needed is left"; failed=1; }
  install_program || { say "$program is not up to date"; failed=1; }
  [ "$failed" = 0 ] || { say "to finish: scripts/den.sh up $home_commit"; return 1; }
  say "running ${home_commit:0:12}"
  echo "http://localhost:$port"
}

# install_program puts the command line of Den's version on this machine.
install_program() {
  local container
  mkdir -p "$(dirname "$program")" || return 1
  container="$(docker create "denden:home-$home_commit")" || return 1
  docker cp --quiet "$container:/denden" "$program.new" || { docker rm "$container" >/dev/null; return 1; }
  docker rm "$container" >/dev/null
  mv "$program.new" "$program"
}

# expect_none stops if Den's containers exist although its data is not known.
expect_none() {
  local containers
  containers="$(docker ps --all --quiet --filter "label=com.docker.compose.project=$project")"
  [ -z "$containers" ] || fail "there is a Den, but $dir/current does not say which volume holds its data"
}

# free_mb PATH prints how much is free on the disk that holds it, or nothing.
free_mb() { df -Pk "$1" 2>/dev/null | awk 'NR == 2 { print int($4 / 1024) }'; }

# make_room fails unless the disk has room to build a version, back Den up and try it on
# a copy. It first gives up most of what builds have kept, which only makes them slower.
make_room() {
  local root newest size=0 need free
  root="$(docker info --format '{{.DockerRootDir}}')" || return 1
  newest="$(find "$dir/backups" -mindepth 1 -maxdepth 1 2>/dev/null | sort | tail -n 1)"
  [ -z "$newest" ] || size="$(du -sm "$newest" | cut -f1)"
  # The new backup, and the copy of the data, which takes more than its backup.
  need=$((${DENDEN_HOME_ROOM_MB:-3072} + 6 * ${size:-0}))
  free="$(free_mb "$root")"
  [ -n "$free" ] && [ "$free" -lt "$need" ] || return 0
  docker builder prune --force --max-used-space 1gb >/dev/null 2>&1 ||
    docker builder prune --force --keep-storage 1gb >/dev/null 2>&1 || true
  docker image prune --force >/dev/null 2>&1 || true
  free="$(free_mb "$root")"
  [ -n "$free" ] && [ "$free" -lt "$need" ] || return 0
  say "not enough room on the disk for a release: $free MB free, $need MB wanted"
  return 1
}

# must_wait COMMIT tells whether Den has unfinished work that the version cannot do. It
# is asked before anything is touched, so that trying again soon costs next to nothing.
# Any other trouble is left to the upgrade to find.
must_wait() {
  local said
  answers 2>/dev/null && build "$1" || return 1
  ! said="$(home_commit="$1" && home run --rm --no-deps migrate preflight 2>&1)" &&
    grep -q 'finish or cancel these first' <<<"$said" || return 1
  echo "$said" >&2
  say "unfinished work waits for the version that Den runs, so ${1:0:12} waits for it"
}

up() {
  local commit wanted="${1:-origin/main}"
  name_the_owner || exit 1
  go_back="${DENDEN_HOME_GO_BACK:-}"
  rm -f "$dir/times" "$dir/kinds" "$dir/sizes"
  if [ -z "${1:-}" ] && ! git fetch --quiet origin main; then
    [ -n "$home_commit" ] || fail "cannot fetch the newest version"
    say "cannot fetch the newest version, so Den stays at ${home_commit:0:12}"
    wanted="$home_commit"
  fi
  if [ "$wanted" = "$home_commit" ]; then
    commit="$home_commit"
  else
    commit="$(git rev-parse --verify --quiet "$wanted^{commit}")" || fail "there is no commit $wanted"
  fi
  if [ -z "$home_commit" ]; then
    expect_none
    say "this is a new, empty Den"
    replace "$commit"
  elif [ "$home_commit" != "$commit" ]; then
    # A version that does not know every migration of Den could damage its data.
    git merge-base --is-ancestor "$home_commit" "$commit" ||
      fail "${commit:0:12} does not follow ${home_commit:0:12}, which Den runs. To start Den as it is: scripts/den.sh up $home_commit. To go back: scripts/den.sh restore BACKUP"
    need_volume
    make_room || exit 1
    if must_wait "$commit"; then exit 43; fi
    rm -f "$dir/went-back"
    failed_before=""
    ! answers 2>/dev/null || failed_before="$(failing "http://localhost:$port")"
    # A Den that does not work now is nothing to go back to.
    if keeps_data "$commit" && answers 2>/dev/null; then swap "$commit"; else replace "$commit"; fi
  else
    need_volume
    build "$home_commit"
  fi
  start
  # Only an upgrade has parts to say.
  [ ! -e "$dir/times" ] || {
    mark switch
    # Den is served by now. This only tells why its data grows.
    home run --rm --no-TTY --no-deps migrate sizes >"$dir/kinds" || rm -f "$dir/kinds"
  }
}

backup() {
  [ -n "$home_commit" ] || fail "there is no Den yet: scripts/den.sh up"
  need_volume
  build "$home_commit"
  start_database home
  store
}

newest_backup() { find "$dir/backups" -mindepth 1 -maxdepth 1 | sort | tail -1; }

# path_of BACKUP prints its path from the root.
path_of() { (cd "$from" && realpath --canonicalize-missing -- "$1"); }

# version_of BACKUP prints the commit that a backup belongs to.
version_of() {
  local commit
  if [ ! -f "$1/database" ] || [ ! -s "$1/contents" ] || [ ! -f "$1/settings" ]; then fail "$1 is not a backup"; fi
  commit="$(sed -n 's/^commit=//p' "$1/settings")"
  [[ "$commit" =~ ^[0-9a-f]{40}$ ]] || fail "$1 does not name its version"
  echo "$commit"
}

check() {
  local backup commit
  if [ -n "${1:-}" ]; then backup="$(path_of "$1")"; else backup="$(newest_backup)"; fi
  [ -n "$backup" ] || fail "there is no backup yet"
  commit="$(version_of "$backup")"
  build "$commit"
  trap discard_copy EXIT
  trap 'exit 130' INT TERM HUP
  if ! prepare "$commit" "$backup"; then
    [ -n "${1:-}" ] || proven no "$backup"
    fail "$backup is of no use"
  fi
  say "$backup can be restored"
  [ -n "${1:-}" ] || proven yes "$backup"
}

# proven yes|no BACKUP notes whether the newest backup could be restored, and has
# Den's server say so to its owner if that changed.
proven() {
  if [ "$1" = yes ]; then
    [ -e "$dir/unproven" ] || return 0
    rm "$dir/unproven"
  else
    write unproven "$(basename "$2")" || say "Den cannot say that its backup is of no use"
  fi
  [ -z "$home_commit" ] || quietly home up --detach --no-build --wait server ||
    say "Den could not be told about its backup"
}

restore() {
  local commit backup
  [ -n "${1:-}" ] || fail "say which backup: scripts/den.sh restore BACKUP"
  backup="$(path_of "$1")"
  commit="$(version_of "$backup")"
  [ -n "$home_commit" ] || expect_none
  replace "$commit" "$backup"
  # A list is not in a backup. Getting the data back does not wait for it.
  name_the_owner || say "nobody is named to act on Den's pages yet"
  start
}

# need_private NAME stops unless there is a Den, with a worker for that login.
need_private() {
  [ -n "$1" ] && [ -n "${private[$1]:-}" ] || fail "say whose login: scripts/den.sh login claude, codex, or publisher"
  [ -n "$home_commit" ] || fail "there is no Den yet: scripts/den.sh up"
  need_volume
  has_private "$1" || fail "${home_commit:0:12} has no ${private[$1]}: scripts/den.sh up"
}

# ask_claude prints a login for Claude. In a terminal, Claude Code makes one first,
# for whoever signs in on the page that it names. It is kept nowhere else.
ask_claude() {
  local given=""
  if [ -t 0 ]; then
    docker run --rm --interactive --tty --entrypoint claude "denden:home-$home_commit-claude" setup-token >&2 8>&- || return 1
  fi
  read -r -s -p "Paste the token that starts with sk-ant-oat, on one line. It is not shown: " given || true
  echo >&2
  # A key for the API starts otherwise, and would bill money. A shorter one lost its
  # end where the terminal broke the line.
  [[ "$given" =~ ^sk-ant-oat[A-Za-z0-9_-]{80,}$ ]] || { say "this is not a whole token of a Claude plan"; return 1; }
  echo "$given"
}

# ask_codex signs in to a ChatGPT plan: Codex shows a page and a code to type
# there. The login stays in the volume, so this prints only that there is one. Codex
# runs as the reviewer's own user here, and does not get the workers' secret.
ask_codex() {
  local status
  docker volume create "$codex_volume" >/dev/null 8>&- || return 1
  home --profile reviewer run --rm --no-deps --user node --env DENDEN_WORKER_SECRET= --entrypoint codex reviewer login --device-auth >&2 || return 1
  # A key for the API would bill money, and the plan could not be read.
  status="$(home --profile reviewer run --rm --no-deps --user node --env DENDEN_WORKER_SECRET= --entrypoint codex reviewer login status 2>&1)" || return 1
  if ! grep -q "using ChatGPT" <<<"$status"; then
    # A reviewer that runs already would use whatever the volume holds.
    quietly home --profile reviewer run --rm --no-deps --user node --env DENDEN_WORKER_SECRET= --entrypoint codex reviewer logout ||
      say "that login is still in the volume $codex_volume: scripts/den.sh logout codex"
    say "this is not a login of a ChatGPT plan"
    return 1
  fi
  echo "signed in"
}

# ask_publisher asks for the GitHub App that publishes, tries its key, and prints
# the login: the App's ID, the installation's ID, and the key.
ask_publisher() {
  local app="" installation="" file="" key repository="${DENDEN_GITHUB_REPOSITORY:-davecarr1024/denden}"
  read -r -p "App ID: " app || true
  read -r -p "Installation ID: " installation || true
  read -r -p "Path of the private key file (.pem): " file || true
  file="${file/#\~\//$HOME/}"
  [[ "$file" = /* ]] || file="$from/$file"
  key="$(cat -- "$file")" || { say "cannot read the key file"; return 1; }
  # The key goes by the environment, never by an argument that others can read.
  DENDEN_GITHUB_KEY="$key" docker run --rm --env DENDEN_GITHUB_KEY \
    --env DENDEN_SERVER_URL=http://server:8080 --env DENDEN_GITHUB_REPOSITORY="$repository" \
    --env DENDEN_GITHUB_APP_ID="$app" --env DENDEN_GITHUB_INSTALLATION_ID="$installation" \
    "denden:home-$home_commit-publisher" publisher-check >&2 8>&- ||
    { say "GitHub does not accept this App and key, so nothing was kept"; return 1; }
  say "kept. You can delete $file"
  printf '%s\n%s\n%s\n' "$app" "$installation" "$key"
}

login() {
  local given
  need_private "${1:-}"
  build_private "$1"
  given="$("ask_$1")" || exit 1
  write "logins/$1" "$given"
  start
}

logout() {
  need_private "${1:-}"
  # At once, also in the middle of something.
  quietly home --profile "${private[$1]}" stop --timeout 15 "${private[$1]}"
  quietly home --profile "${private[$1]}" rm --force "${private[$1]}"
  rm -f "$dir/logins/$1"
  [ "$1" != codex ] || quietly docker volume rm --force "$codex_volume" || fail "the login is still in the volume $codex_volume"
  say "the login for $1 is gone from here. To end it for good, revoke it where you made it"
}

# are_people NAMES tells whether these are logins as Tailscale gives them.
are_people() { [[ "$1" =~ ^[^[:space:],@]+@[^[:space:],@]+(,[^[:space:],@]+@[^[:space:],@]+)*$ ]]; }

# Behind a proxy somebody has to be named, or nobody could act on the pages. The first is
# whoever put this machine into their network. No name is ever said, because a log is read by
# more people than Den's machine.
name_the_owner() {
  local owner names="Say who may act on Den's pages: scripts/den.sh people NAMES"
  [ -n "$public_name" ] && [ -z "$people" ] || return 0
  owner="$(tailscale status --json | python3 -I -c '
import json, sys
status = json.load(sys.stdin)
print(status["User"][str(status["Self"]["UserID"])]["LoginName"])' 2>/dev/null)" && are_people "$owner" ||
    { say "Tailscale does not say whose machine this is. $names"; return 1; }
  write people "$owner" || { say "cannot keep who may act on Den's pages"; return 1; }
  people="$owner"
}

people() {
  [ -n "${1:-}" ] || { echo "$people"; return; }
  are_people "$1" || fail "say their logins with commas between them, such as ann@example.com,bob@github"
  write people "$1"
  people="$1"
  [ -n "$home_commit" ] || return 0
  grep -q 'DENDEN_PEOPLE:' "$dir/versions/$home_commit.yaml" ||
    fail "the list is kept, but the version that Den runs does not know it, so everyone with a name can still act: scripts/den.sh up"
  need_volume
  start
}

budget() {
  [[ "${1:-}" =~ ^[0-9]+(\.[0-9]{1,2})?$ ]] || fail "say how many dollars: scripts/den.sh budget DOLLARS"
  [ -n "$home_commit" ] || fail "there is no Den yet: scripts/den.sh up"
  need_volume
  write monthly-budget "$1"
  monthly_budget="$1"
  start
}

# Each writer may take memory of the machine as compose.yaml says, and draws on the
# same plan. One that is taken away finishes its patch first.
writers() {
  [[ "${1:-}" =~ ^[1-3]$ ]] || fail "say how many writers, from 1 to 3: scripts/den.sh writers NUMBER"
  [ -n "$home_commit" ] || fail "there is no Den yet: scripts/den.sh up"
  need_volume
  write writers "$1"
  writers="$1"
  grep -q 'DENDEN_WRITERS' "$dir/versions/$home_commit.yaml" ||
    fail "the number is kept, but the version that Den runs does not know it: scripts/den.sh up"
  start
}

# The address is a secret, so it is asked for and never an argument. An empty one
# ends the heartbeat.
heartbeat() {
  local given=""
  [ -n "$home_commit" ] || fail "there is no Den yet: scripts/den.sh up"
  need_volume
  read -r -s -p "Paste the ping address, or nothing to stop. It is not shown: " given ||
    fail "nothing was read, so the heartbeat stays as it was"
  echo >&2
  [ -z "$given" ] || [[ "$given" =~ ^https://[^/?#[:space:]]+[^[:space:]]*$ ]] || fail "this is not an https address"
  write heartbeat "$given"
  heartbeat_url="$given"
  start
}

# For scripts/host.sh, and for a person after a run that was cut off.
thaw-den() {
  local mark
  [ -n "$home_commit" ] || return 0
  # The running database says whether it was left held still, and mostly it was not.
  # One that cannot say is started, and asked no more.
  if mark="$(docker exec "$project-postgres-1" psql --username denden --dbname denden --no-align --tuples-only \
    --command "SELECT current_setting('denden.frozen_at', true)" 2>/dev/null)" && [ -z "$mark" ]; then
    return 0
  fi
  need_volume
  build "$home_commit"
  start_database home
  thaw
}

# The copy of Knowledge that leaves this machine. knowledge/ keeps the name of the repository
# that it goes to, and for each repository in places/ its only key, a Git directory, the copy
# itself, and which commit was sent last. What went wrong is one of the words that
# internal/knowledge/sent.go lists, for the Trouble page.
#
# Nothing that waits for a person or for GitHub holds Den's lock, so that a stop and a release
# never wait for it. A lock of its own keeps two of these apart.
knowledge="$dir/knowledge"
place="" problem=""

let_go_of_den() { flock --unlock 8; }

# hold_den takes Den's lock again. Den may have changed meanwhile.
hold_den() {
  flock --wait "${DENDEN_HOME_WAIT:-600}" 8 || { say "another den.sh is at work"; return 1; }
  read_current && has_volume "$home_volume" && build "$home_commit" && start_database home
}

# copies ARGS... runs Git on the copy, for 15 minutes at most and without the settings of
# whoever runs this. It trusts only GitHub's own key, as published at
# https://docs.github.com/en/authentication/keeping-your-account-and-data-secure/githubs-ssh-key-fingerprints
copies() {
  GIT_CONFIG_NOSYSTEM=1 GIT_CONFIG_GLOBAL=/dev/null GIT_TERMINAL_PROMPT=0 \
    GIT_SSH_COMMAND="ssh -F /dev/null -i $(printf %q "$place/key") -o IdentitiesOnly=yes -o BatchMode=yes -o ConnectTimeout=30 -o ServerAliveInterval=30 -o ServerAliveCountMax=4 -o StrictHostKeyChecking=yes -o UserKnownHostsFile=$(printf %q "$place/known_hosts")" \
    timeout --foreground --kill-after=30 900 git -C "$place/copy" --git-dir="$place/git" --work-tree="$place/copy" -c user.name=Den -c user.email=den@localhost \
    -c core.autocrlf=false -c core.hooksPath=/dev/null -c gc.autoDetach=false "$@" 7>&- 8>&-
}
has_commit() { copies rev-parse --verify --quiet "$1^{commit}" >/dev/null; }

# is_private OWNER/NAME asks GitHub, where the copy goes, as a stranger would. Unless the
# repository is plainly hidden from them, nothing is sent.
is_private() {
  local answer
  problem=failed
  answer="$(curl -q -sS --max-time 30 --output /dev/null --write-out '%{http_code}' "https://api.github.com/repos/$1" 7>&- 8>&-)" ||
    { say "GitHub cannot be asked whether the repository is private, so nothing is sent"; return 1; }
  case "$answer" in
    404) ;;
    2* | 3*) problem=public; say "everybody can see that repository: make it private first"; return 1 ;;
    *) say "GitHub does not say whether the repository is private ($answer), so nothing is sent"; return 1 ;;
  esac
}

# read_copies OWNER/NAME gets what the repository holds now.
read_copies() {
  problem=failed
  mkdir -p "$place/copy" &&
    echo "github.com ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIOMqqnkVzrm0SdG6UOoqKLsabgH5C9okWi0dh2l9GKJl" >"$place/known_hosts" || return 1
  [ -e "$place/git/HEAD" ] || copies init --quiet --initial-branch=main || return 1
  # Nobody else is at work here, so these are of a run that was cut off.
  find "$place/git" -name '*.lock' -delete || return 1
  copies fetch --quiet --prune "git@github.com:$1.git" '+refs/heads/*:refs/remotes/github/*' ||
    { say "the repository cannot be read: is its name right, and is the key among its deploy keys?"; return 1; }
  if [ -n "$(copies for-each-ref refs/remotes/github)" ] && ! copies cat-file -e refs/remotes/github/main:@contents 2>/dev/null; then
    problem=changed
    say "the repository holds something other than copies of Knowledge: use one that is empty"
    return 1
  fi
}

# holds_last tells whether the repository still holds the last copy that was sent.
holds_last() {
  [ ! -e "$place/sent" ] || copies merge-base --is-ancestor "$(cat "$place/sent")" refs/remotes/github/main 2>/dev/null
}

clear_copy() { find "$place/copy" -mindepth 1 -delete; }

# take_theirs makes the copy here what the repository holds, whatever a run that was cut off
# left. So what was sent last can always be restored.
take_theirs() {
  if has_commit refs/remotes/github/main; then
    copies update-ref refs/heads/main refs/remotes/github/main &&
      copies reset --quiet --hard refs/heads/main && copies clean --quiet -ffdx
  else
    copies update-ref -d refs/heads/main && copies read-tree --empty && clear_copy
  fi
}

# in_knowledge COMMAND runs it on the copy, as the user who owns the files. It says why it
# refuses in a word, which goes to the caller, and in its log, which goes to whoever watches.
in_knowledge() {
  local out status=0
  hold_den &&
    out="$(home run --rm --no-deps --no-TTY --user "$(id -u):$(id -g)" --volume "$place/copy:/copy" server "$1" /copy 2>&1)" || status=1
  let_go_of_den
  [ "$status" = 0 ] || echo "${out:-}" >&2
  case "${out:-}" in *'"outcome":"'*) problem="$(sed -n 's/.*"outcome":"\([a-z]*\)".*/\1/p' <<<"$out" | tail -1)" ;; esac
  return "$status"
}

# send_copy OWNER/NAME [start-over] brings the copy up to date and sends it. A copy only ever
# gains files. So if Knowledge has lost something, that fails, and what was sent stays.
send_copy() {
  local listed strange
  is_private "$1" && read_copies "$1" || return 1
  if [ -z "${2:-}" ] && ! holds_last; then
    problem=changed
    say "the repository no longer holds the last copy. If that is right: scripts/den.sh knowledge-backup start-over"
    return 1
  fi
  take_theirs || return 1
  if [ -n "${2:-}" ] && has_commit refs/heads/main; then
    # Only a copy that this version understands is replaced by another.
    in_knowledge knowledge-check || { say "the repository does not hold a whole copy that this version knows: use an empty one"; return 1; }
    clear_copy || return 1
  fi
  if ! in_knowledge knowledge-copy; then
    [ "$problem" != lost ] ||
      say "Knowledge lacks something that the last copy holds, so that copy stays. If this is right: scripts/den.sh knowledge-backup start-over"
    say "Knowledge was not copied"
    return 1
  fi
  copies add --all --force . || return 1
  # Nothing but what the copy consists of.
  listed="$(copies ls-files --stage)" || return 1
  strange="$(grep -vE $'^100644 [0-9a-f]+ 0\t(@contents|.+/@[0-9]+\\.(json|value))$' <<<"$listed" || true)"
  if [ -n "$strange" ]; then
    problem=changed
    say "there are files beside the copy, so nothing is sent"
    return 1
  fi
  copies diff --cached --quiet || copies commit --quiet --message "Den's Knowledge" || return 1
  # Copying took a while.
  is_private "$1" || return 1
  copies push --quiet "git@github.com:$1.git" refs/heads/main:refs/heads/main ||
    { say "GitHub did not take the copy: does the deploy key allow write access?"; return 1; }
  write "${place#"$dir/"}/sent" "$(copies rev-parse refs/heads/main)" || return 1
  say "GitHub has a copy of Knowledge, with $(sed -n 's/.*"versions": *\([0-9]*\).*/\1/p' "$place/copy/@contents") versions"
}

# tell_den OUTCOME has the Trouble page know.
tell_den() {
  local status=0
  hold_den && quietly home run --rm --no-deps --no-TTY server knowledge-sent "$1" || status=1
  let_go_of_den
  [ "$status" = 0 ] || say "Den could not note how this went"
  return "$status"
}

# make_key OWNER/NAME makes a key for the repository, unless it has one, and waits until its
# owner has added it there.
make_key() {
  if [ ! -s "$place/key.pub" ]; then
    rm -f "$place/key"
    quietly ssh-keygen -q -t ed25519 -N "" -C den -f "$place/key" || fail "cannot make a key"
  fi
  cat >&2 <<END

Open https://github.com/$1/settings/keys/new and give the key any title.
Paste this line, tick "Allow write access", and add the key:

$(cat "$place/key.pub")

END
  read -r -p "Press Enter when that is done: " || true
  echo >&2
}

# go_to OWNER/NAME gets ready to work with that repository, without Den's lock.
go_to() {
  [ -n "$home_commit" ] || fail "there is no Den yet: scripts/den.sh up"
  [[ "$1" =~ ^[A-Za-z0-9][A-Za-z0-9-]*/[A-Za-z0-9._-]+$ && "$1" != */. && "$1" != */.. ]] || fail "say which repository on GitHub: OWNER/NAME"
  let_go_of_den
  place="$knowledge/places/$1"
  mkdir -p "$place"
  exec 7>"$knowledge/lock"
  flock --nonblock 7 || fail "copies of Knowledge are at work already"
}

copies_go_to() { [ ! -e "$knowledge/repository" ] || cat "$knowledge/repository"; }

# try_restore OWNER/NAME gets the copy from GitHub anew and restores it into an empty
# database, which it then removes. Copying that again must find every version. Den goes on.
try_restore() {
  local main="$place" place="$place/try" began="$SECONDS" tried=0
  say "trying to restore from the repository, into a database of its own"
  rm -rf "$place" && mkdir "$place" && ln -s ../key "$place/key" &&
    read_copies "$1" && take_theirs || return 1
  if hold_den; then
    restore_copy || tried=1
    discard_copy || say "a copy is left behind"
  else
    tried=1
  fi
  let_go_of_den
  [ "$tried" = 0 ] && [ -z "$(copies status --porcelain)" ] || return 1
  rm -rf "$place"
  write "${main#"$dir/"}/tried" "" || return 1
  say "it can be restored, which took $((SECONDS - began)) seconds"
}
restore_copy() {
  local command
  discard_copy && new_volume "$home_commit" && start_database copy && quietly copy run --rm --no-deps migrate || return 1
  for command in knowledge-restore knowledge-copy; do
    quietly copy run --rm --no-deps --no-TTY --user "$(id -u):$(id -g)" --volume "$place/copy:/copy" server "$command" /copy || return 1
  done
}
tried_lately() { [ -n "$(find "$place/tried" -mtime -30 2>/dev/null)" ]; }

# keep_sending OWNER/NAME [start-over] sends a copy, has Den know, and if it arrived makes this
# the repository for the next ones. Once a month it also tries to restore from there.
keep_sending() {
  local outcome=arrived
  if ! send_copy "$1" "${2:-}"; then
    # What was never set up is not missed.
    [ "$1" != "$(copies_go_to)" ] || tell_den "$problem" || true
    return 1
  fi
  write knowledge/repository "$1" || return 1
  tried_lately || try_restore "$1" || { say "Knowledge could not be restored from the repository"; outcome=unrestored; }
  tell_den "$outcome" && [ "$outcome" = arrived ]
}

knowledge-backup() {
  local to over=""
  to="$(copies_go_to)"
  case "${1:-}" in
    "" | start-over)
      if [ -z "$to" ]; then
        say "copies of Knowledge go nowhere yet: scripts/den.sh knowledge-backup OWNER/NAME"
        [ -z "${1:-}" ] || exit 1
        return 0
      fi
      over="${1:-}"
      go_to "$to"
      ;;
    *)
      go_to "$1"
      is_private "$1" || exit 1
      [ "$1" = "$to" ] && [ -s "$place/key" ] || make_key "$1"
      to="$1"
      ;;
  esac
  keep_sending "$to" "$over" || exit 1
}

knowledge-restore() {
  local to
  to="${1:-$(copies_go_to)}"
  go_to "$to"
  is_private "$to" || exit 1
  [ -z "${1:-}" ] && [ -s "$place/key" ] || make_key "$to"
  read_copies "$to" || exit 1
  has_commit refs/remotes/github/main || fail "the repository is empty"
  holds_last || fail "the repository no longer holds the last copy that was sent. To restore what it holds now, remove $place/sent first"
  take_theirs || exit 1
  in_knowledge knowledge-restore || fail "Knowledge was not restored"
  say "Knowledge holds again what the repository does"
  # So that the next copies go there, and the key can write.
  keep_sending "$to" || exit 1
}

stop() {
  [ -n "$home_commit" ] || fail "there is no Den yet: scripts/den.sh up"
  quietly home exec --no-TTY --env DENDEN_PERSON="${USER:-someone}" server /denden stop || fail "Den did not take this"
  say "Den is stopped"
}

start-again() {
  [ -n "$home_commit" ] || fail "there is no Den yet: scripts/den.sh up"
  quietly home exec --no-TTY --env DENDEN_PERSON="${USER:-someone}" server /denden start || fail "Den did not take this"
  say "Den is not stopped"
}

case "${1:-}" in
  thaw) thaw-den ;;
  up | backup | check | restore | login | logout | budget | writers | heartbeat | people | stop | start-again | knowledge-backup | knowledge-restore) [ $# -le 2 ] || fail "too many arguments"; "$@" ;;
  *) sed -n '3,28s/^# *//p' "$0"; exit 2 ;;
esac
