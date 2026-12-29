# Claude handoff for December 29, 2026

**Start with the two requests on [#134](https://github.com/davecarr1024/denden/pull/134).**
Check Den privately before starting more work. Keep approvals first and defer the
alert test button. Read [AGENTS.md](../AGENTS.md), the [goal](roadmap.md#the-goal)
and [alignment review](alignment.md). Use Denden wherever it can do the work.
Record each intervention against the original request.

This is a working snapshot. Keep this draft out of main. The five patches below
are separate candidates for review. None has landed. The existing
[December 28 notes](https://github.com/davecarr1024/denden/blob/21e7cfd10ac0aeef11e28aa7777737b0cb50a3ba/docs/handoff-claude.md)
cover earlier work on routing, Knowledge and availability.

## First checks on Den

At 17:04 UTC on December 29, main was `21e7cfd`. GitHub deployment
`8927723514` reported success for that revision at 10:11:56 UTC. Compare the
running revision, main and the latest deployment. Check the queue and plan
readings privately. A public task report can include an owner's note.

1. [Test alert proposal](https://github.com/davecarr1024/denden/pull/134#issuecomment-8184271146)
   `ask-8184271146`. Cancellation was requested. The
   [reply](https://github.com/davecarr1024/denden/pull/134#issuecomment-8184479362)
   said the task had succeeded. That does not identify the decision. Check
   whether `ask-8184271146-step-1` started. Leave proposal answers to the owner.
2. [Alert delay](https://github.com/davecarr1024/denden/pull/134#issuecomment-8184374627)
   `ask-8184374627`. Denden acknowledged a request to set high urgency.
   Check its result before requesting another change. The phone opened the
   right decision. The observation time does not establish the delivery time
   or the cause of the delay.

These were the only two of 190 GitHub work commands since December 22 UTC
without matching outcome comments at the check. There was no new presubmit
run after the proposal. The private queue may contain other work.

## Pick up the changes

The [patches](handoff-2026-12-29/testdata/bootstrap-patches) contain only the
extra edits on each listed base. Apply each to a separate, clean worktree.
Keep the owner configuration out of the first rollout.

| Order | Candidate | Base and next step |
| --- | --- | --- |
| 1 | [Phone trial](handoff-2026-12-29/testdata/bootstrap-patches/denden.patch) | [#146](https://github.com/davecarr1024/denden/pull/146) at `afdf59c`. Record what was observed and leave the test button for later. |
| 2 | [Plan selection](handoff-2026-12-29/testdata/bootstrap-patches/denden-routing.patch) | Main at `21e7cfd`. Independently review the explanation when the remaining cap excludes all recent offers of another plan. Selection and spending rules stay the same. |
| 3 | [Approval guard](handoff-2026-12-29/testdata/bootstrap-patches/denden-guard.patch) | Main at `21e7cfd`. Check the stopped upgrade below. Two schedulers on the base showed two cards for one commit. The candidate allowed one, including across different findings. |
| 4 | [Changed findings tests](handoff-2026-12-29/testdata/bootstrap-patches/denden-findings.patch) | Based on `2d9754b`. Transplant just these tests onto the guard. Keep the repository, head and findings cases together. |
| 5 | [Approval limits](handoff-2026-12-29/testdata/bootstrap-patches/denden-approvals.patch) | [#145](https://github.com/davecarr1024/denden/pull/145) at `2d9754b`. Read the [first](https://github.com/davecarr1024/denden/pull/145#issuecomment-8184304437) and [second](https://github.com/davecarr1024/denden/pull/145#issuecomment-8184358925) Denden reviews. Verify the guarded revision is live before considering key activation. Watch the first genuine signed landing. |

Also open at the snapshot was [#8](https://github.com/davecarr1024/denden/pull/8)
at `8e8d7ae`, with merge conflicts. Its three images already appear in
[the proposal](v2.md#the-world-view). Compare its separate concept note before
deciding whether to retain any prose. It is outside the combined tree.

## Recover and verify

From this branch in a full clone, fetch any missing PR commits. Stop and
reconcile if a PR has moved. The following commands use a fresh directory
and leave the current worktree untouched.

```sh
set -e
git fetch origin refs/pull/145/head refs/pull/146/head
work=$(mktemp -d)
base=21e7cfd10ac0aeef11e28aa7777737b0cb50a3ba
files="$PWD/docs/handoff-2026-12-29/testdata"
git worktree add --detach "$work/base" "$base"
bash "$files/rehearsal/classify.sh" "$work/base"
git worktree add --detach "$work/guard" "$base"
git -C "$work/guard" apply --index "$files/bootstrap-patches/denden-guard.patch"
git -C "$work/guard" diff --cached --check
bash "$files/rehearsal/run.sh" "$work/guard" approvals
bash "$files/rehearsal/upgrade.sh" "$work/base" "$work/guard"
```

Read the [rehearsal guide](handoff-2026-12-29/testdata/rehearsal/README.md)
and [path classifications](handoff-2026-12-29/testdata/rehearsal/paths.md).
The classifier checks all five Git trees and reconstructs the combined test
tree `23916ccb9c4915f841fee3174f952d91d9acec44`. Inspect it with
`git diff "$base" 23916ccb9c4915f841fee3174f952d91d9acec44`.
The integration patch reconciles overlapping tests and the roadmap for that
exact tree only. Do not deploy the combined tree.

## Before delivery

- Follow [delivery](../AGENTS.md#delivery) for each candidate. Independent
  reviews are outstanding. This handoff grants no new spending or delivery permission. The earlier Denden reviews on #145 cover its
  published revisions. They do not cover these additional edits.
- Lint passed on the guard. One browser timeout in the full test run passed
  on its own. Eight targeted race-enabled tests passed on the combined tree.
  Run the full checks again on each final change. The cluster build stopped
  at npm installation. Use trusted registry access, adequate disk and Docker
  with working cgroups for the two pause tests.
- Use a stopped upgrade. Old writers can still create unkeyed questions.
  Approve, AskOwner and Answered move to version 2, LandChange to 4,
  NextStep and DevelopChange to 6. Stop old writers before the switch.
  On restored copies, preflight blocked on a pending old question and later
  on the parent that could replay it. Once the old worker finished, preflight
  passed and both histories matched. Resolve incompatible work on the old
  version with the owner before trying again.
- A local restore verified a simulated signed answer against independently
  trusted project settings. Off-machine recovery, verification on another
  computer, a retry naming a different approval and the first live signed
  landing remain open. Keep [the proof run](roadmap.md#the-proof-run)
  unstarted until its prerequisites hold.
