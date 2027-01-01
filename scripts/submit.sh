#!/usr/bin/env bash
# Sends the current commit to main, if it is the head of an open pull request.
# GitHub accepts a commit on main only after its presubmit check has passed, so
# this first sends the commit to a temporary ref, unless it has passed already, waits
# for the check, and then moves main to that same commit. GitHub also refuses it while
# another run of the check on that commit is unfinished, as after an interrupted
# submission, so this waits for every one. It deletes the pull request's branch once
# GitHub shows it as merged. After an interruption, run it again.
source "$(dirname "$0")/lib.sh"
use_github

# Deletes a branch on GitHub, unless it has moved on from the commit. One that is
# already gone counts as deleted.
delete_branch() {
  local there
  there="$(git ls-remote origin "refs/heads/$1")" || return 1
  [ -z "$there" ] || git push -q --force-with-lease="refs/heads/$1:$commit" origin ":refs/heads/$1"
}

# Prints the number of the pull request, if it may land.
ready_pull_request() {
  local pull
  pull="$(open_pull_request)" || return 1
  [ "${pull#* }" = false ] || { echo "pull request ${pull% *} is a draft" >&2; return 1; }
  echo "${pull% *}"
}

# Waits until GitHub shows a pull request as merged, and deletes its branch.
finish() {
  local merged
  echo "waiting for GitHub to show pull request $1 as merged"
  for _ in $(seq 24); do
    if merged="$(gh api "repos/{owner}/{repo}/pulls/$1" --jq .merged)" && [ "$merged" = true ]; then
      delete_branch "$branch" && return
      echo "the commit is on main, but $branch was kept: it has moved on, or GitHub refused"
      return 1
    fi
    sleep 5
  done
  echo "the commit is on main, but GitHub does not show pull request $1 as merged, so $branch was kept"
  return 1
}

[ "$branch" != main ] || { echo "check out the pull request branch, not main"; exit 1; }
fetch_main
if git merge-base --is-ancestor "$commit" origin/main; then
  # An earlier run may have been interrupted after it moved main.
  number="$(pulls all "[.[] | select(.head.sha == \"$commit\")][0].number // empty")"
  [ -n "$number" ] || { echo "nothing to submit"; exit 0; }
  finish "$number"
  exit
fi
base="$(git rev-parse origin/main)"
git merge-base --is-ancestor "$base" "$commit" || { echo "main has moved: rebase first"; exit 1; }
ready_pull_request >/dev/null

# Denden's own reviews record their verdicts. For a commit that a session or a person wrote
# only the pull request can say them, so there each rule of main needs its name with the
# verdict right after it. Nothing lands with a break of a rule that blocks.
authors="$(git log --no-merges --format=%ae "$base..$commit")"
if grep -qvx 'denden@example\.invalid' <<<"$authors"; then
  rules="$(git show "$base:.denden/invariants.json" | python3 -I -c 'import json, sys
file = json.load(sys.stdin)
for rule in file["invariants"]:
    print(rule["name"], "blocking")
for rule in file["rules"]:
    print(rule["name"], rule["rank"])')" || rules=""
  [ -n "$rules" ] || { echo "main names no rules in .denden/invariants.json"; exit 1; }
  text="$(pulls open '.[0].body // ""')"
  while read -r rule rank; do
    given() { grep -qE "(^|[^[:alnum:]-])$rule[^[:alnum:]]+($1)([^[:alnum:]]|$)" <<<"$text"; }
    given "pass|fail|unknown" ||
      { echo "the pull request gives no verdict on $rule: add a line such as \"$rule: pass, REASON\""; exit 1; }
    if [ "$rank" = blocking ] && given fail; then
      echo "the pull request says that the change breaks $rule, which blocks it"
      exit 1
    fi
  done <<<"$rules"
fi

# Prints the ID, ref, and result of each run of the check on this commit, or
# nothing if GitHub did not answer. A failed request must print nothing, because
# gh prints GitHub's error as if it were an answer.
run_states() {
  local answer
  if answer="$(gh api "repos/{owner}/{repo}/actions/workflows/presubmit.yml/runs?head_sha=$commit&per_page=100" \
    --jq '.workflow_runs[] | "\(.id) \(.head_branch) \(.conclusion // "running")"')"; then
    echo "$answer"
  fi
}

# A change that Denden wrote has already been checked, as exactly this commit, before
# its pull request was opened. Any other needs a check now.
# Each time it needs a new ref, because only a new ref starts a new run. It must not
# exist yet. The empty lease says so, but Git ignores that if the ref is already at this
# commit, so its answer must also say that the ref is new.
ref="$(run_states | sed -n "s|^[^ ]* \(presubmit/denden-$commit[^ ]*\) success\$|\1|p" | sed -n 1p)"
if [ -n "$ref" ]; then
  echo "GitHub has already checked this commit"
else
  ref="presubmit/${commit:0:12}-$(od -An -N8 -tx8 /dev/urandom | tr -d ' ')"
  pushed="$(git push --porcelain --force-with-lease="refs/heads/$ref:" origin "$commit:refs/heads/$ref")" ||
    { echo "could not create the temporary branch $ref"; exit 1; }
  grep -q '^\*' <<<"$pushed" || { echo "the temporary branch $ref already exists"; exit 1; }
  trap 'delete_branch "$ref" || echo "warning: the temporary branch $ref was not deleted"' EXIT
  echo "waiting for GitHub to check $ref"
fi
for _ in $(seq 240); do
  states="$(run_states)"
  checked="" running=""
  while read -r run on result; do
    case "$result" in
      "") ;;
      running) running=1 ;;
      # Only the run for this ref is sure to be there, so it must be among them.
      success) [ "$on" != "$ref" ] || checked=1 ;;
      *)
        echo "GitHub's check ended with: $result"
        gh run view "$run" --log-failed | tail -100 || true
        echo "if run $run failed by chance, run it again with: gh run rerun $run -R $GH_REPO"
        exit 1
        ;;
    esac
  done <<<"$states"
  if [ -n "$checked" ] && [ -z "$running" ]; then
    # The pull request may have changed during the check. It can still change
    # between this look and the push, which only GitHub could prevent.
    number="$(ready_pull_request)"
    git push --force-with-lease="refs/heads/main:$base" origin "$commit:refs/heads/main"
    finish "$number"
    exit
  fi
  sleep 5
done
echo "GitHub did not finish the check in 20 minutes"
exit 1
