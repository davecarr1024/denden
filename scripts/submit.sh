#!/usr/bin/env bash
# Sends the current commit to main, if it is the head of an open pull request.
# GitHub accepts a commit on main only after its presubmit check has passed, so
# this first sends the commit to a temporary ref, waits for the check, and then
# moves main to that same commit. It deletes the pull request's branch once
# GitHub shows it as merged.
source "$(dirname "$0")/lib.sh"

commit="$(git rev-parse HEAD)"
git fetch -q origin main
[ "$commit" != "$(git rev-parse origin/main)" ] || { echo "nothing to submit"; exit 0; }
git merge-base --is-ancestor origin/main HEAD || { echo "main has moved: rebase first"; exit 1; }
open_pull_request "$commit" >/dev/null

# A new ref each time, so that a second try never finds the first one's result.
ref="presubmit/${commit:0:12}-$(date +%s)"
git push -q origin "$commit:refs/heads/$ref"
trap 'git push -q origin --delete "$ref"' EXIT

# Prints the ID and result of the run for this ref, or nothing if GitHub has
# not started it yet or did not answer. A failed request must print nothing,
# because gh prints GitHub's error as if it were an answer.
run_state() {
  local answer
  if answer="$(gh api "repos/{owner}/{repo}/actions/runs?branch=$ref" \
    --jq '.workflow_runs[] | select(.name == "presubmit") | "\(.id) \(.conclusion // "running")"')"; then
    echo "$answer"
  fi
}

# Moves main, and then removes the branch, unless it has moved on by then.
land() {
  local pull number branch merged
  # The pull request may have changed while GitHub was checking the commit.
  pull="$(open_pull_request "$commit")"
  read -r number branch <<<"$pull"
  git push origin "$commit:refs/heads/main"
  echo "waiting for GitHub to show pull request $number as merged"
  for _ in $(seq 24); do
    if merged="$(gh api "repos/{owner}/{repo}/pulls/$number" --jq .merged)" && [ "$merged" = true ]; then
      git push --force-with-lease="refs/heads/$branch:$commit" origin ":refs/heads/$branch" && return
      echo "the commit is on main, but its branch $branch could not be deleted"
      return 1
    fi
    sleep 5
  done
  echo "the commit is on main, but GitHub does not show pull request $number as merged, so $branch was kept"
  return 1
}

echo "waiting for GitHub to check $ref"
for _ in $(seq 240); do
  read -r run result <<<"$(run_state)" || true
  case "${result:-}" in
    success)
      land
      exit
      ;;
    "" | running) sleep 5 ;;
    *)
      echo "GitHub's check ended with: $result"
      gh run view "$run" --log-failed | tail -100 || true
      exit 1
      ;;
  esac
done
echo "GitHub did not finish the check in 20 minutes"
exit 1
