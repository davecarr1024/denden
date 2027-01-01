# Denden development handoff to Claude

The owner transferred external development to Claude. Codex has stopped
editing these branches. Claude owns coordination, review scheduling, further
edits and delivery. This does not change the Codex worker inside Denden.
Check the [coordination thread](https://github.com/davecarr1024/denden/pull/153)
and the live queue before dispatch. The previous workstation notes are in
this branch at `006a3d43ee23b8db24d8f7368b85168f932a4bd2`.

These are unfinished drafts. **No head below is cleared for landing.**
The owner requested publication for transfer before the normal gates.
Keep this reading copy and the combined snapshot out of main. No production
upgrade, passkey activation or new paid jobs were part of the transfer.

## What to fetch

Base main is `769c4d40fb52e6f370acf7aa6d77b6d22ba80848`. Each row starts
there except the source trial, which stacks on the new #151 head.

| Work | Branch | Final Codex commit |
| --- | --- | --- |
| #149 routing | `bootstrap/plan-selection` | `9062e6724d8a1ec89fb07e51ef307ff7e5ac3aa4` |
| #150 approval guard | `bootstrap/approval-guard` | `3571683b59a1b7d3a4fb708fa48a6469a7bafaa9` |
| #151 writer trial | `bootstrap/writer-trial` | `cee8bcb7109095ef67cca8103f5b4412f39ffa48` |
| #152 phone evidence | `bootstrap/phone-evidence` | `4fa6c65f18883da5e53d6a8e3db5a148bc818043` |
| Typed lookup | `draft/codex-source` | `c3b1994524a223461aaa27783a77db1603fd074d` |
| Compact edit | `draft/codex-compact` | `cca35e8c5705196d130eed5a34ed401c4ecc3212` |
| Combined reference only | `draft/codex-integration` | `3d33b0b5bdfcd1ad1a436e2a551b221112872a85` |

The combined tree is `ea8782637a40537db7fb888ebb3016929fecad3f`.
It resolves overlapping appends to the contract list and developing guide.
Do not reapply the #147 patches. The #145 owner configuration is excluded.
Regenerate after combining task.proto with Claude's Usage edits. Keep #155
as the separate starting point for Knowledge.

## Next steps

1. **Writer and routing.** #149 explains exclusions and ties on started
   attempts without changing selection. No claim means no selection record.
   #151 distinguishes size refusals, pins two real missing-source requests
   and tests replay. The oversized case is synthetic. Keep the compact
   substitution trial separate. It checks unique matches including overlaps,
   pinned bases, protected files and the complete reapplied patch. No live
   provider produces that schema yet.
2. **Typed lookup.** The isolated worker implements ResolveSource v1.
   A planner supplies one permitted path and a revision. The need uses a
   fixed reason. A 16 KiB, ten-second read yields a reference or an omission.
   The replacement writer checks the scope, fetches again and screens with
   its own login. The resumed input and lookup result contain no file text.
   The regular worker does not advertise it. Before enabling, verify parent
   and first-result provenance against scheduler records. Never trust a
   caller's allowed_path alone. Keep lookup text out of editable files.
3. **Production plan still open.** Preserve WriteChange returning Patch for
   landing provenance. Consider a zero-cost planner and a routed paid
   attempt returning a patch or a typed need. Make first, source and resume
   siblings. Bound retries and handle omissions. Prove depth, settlement,
   routing, old-worker fencing and landing. Exhausting the cap today leaves
   a ready task with the unaffordable amount and no second attempt. Add a
   terminal explanation in the plan. An incompatible plan wait is keyed by
   plan with a year-9999 sentinel. An upgrade alone cannot retry the old
   question. Preserve its history and cap. Prove a real ordinary delivery
   while the other provider is unavailable.
4. **Protected #150.** Approve and AskOwner v2, Answered v2, DevelopChange
   and NextStep v6, LandChange v4. Migration 0009 reserves an open key by
   repository and head. The signed statement includes the task ID. Landing
   checks it again. A competing question after deferral leaves the original
   checked PR for a person. The RPC uses OpenQuestionConflict details.
   Review scheduler storage and task rules, passkeys, publisher and landing
   independently. Recheck replay after the competing question closes.
   Start fresh if using an earlier unpublished v2 draft. Drain old writers
   and replayable work, verify backup and preflight on a migrated copy.
   Keep #145 separate and on hold pending its own limits and approvals.
5. **#152 and live requests.** One phone alert was observed. Timing,
   reconnection, device details and the full trial remain open. The test
   button is deferred. Recheck the existing #134 requests privately.
   Never infer owner decisions from a parent status or resubmit blindly.

## Verification and gaps

Local lint, generated-code checks, contract manifest checks and focused
race-enabled PostgreSQL tests passed on the combined changes. These covered
the typed lookup, replay after a lost reply, replacement writer, exact cap,
compact edit, approval collisions and savepoint failures. Earlier focused
runs covered routing, publishing, migrations, push and Chromium passkeys.
Those runs do not establish independent checks of each branch.

Earlier local rehearsals restored a signed answer and rejected changed
content, a different owner and a non-approval. Migration 9 preserved history
and preflight blocked pending and replayable approvals until drained.
Recovery matched 20 documents at each of 21e7cfd and 769c4d4. A scripted
review used the pinned invariant and produced one blocking finding on the
counterexample. These rehearsals preceded the final lookup changes.

To repeat, use this branch as the notes checkout, a clean worktree at the
base as the baseline and the combined reference as the candidate. The
scripts use Docker, disposable PostgreSQL 17, Bash, Python 3 and Go.

```sh
bash "$notes/testdata/bootstrap-handoff/upgrade.sh" "$baseline" "$candidate"
bash "$notes/testdata/bootstrap-handoff/run.sh" "$candidate" all
```

Run the full repository checks on the final heads. Full coverage and
cluster checks remain open. The cloud Docker daemon lacked the freezer
needed by pause tests, and local storage was limited. Fresh independent
reviews are outstanding. Automatic approval review blocked sending the
diff for the external Astra review. Previous reviews covered older heads.
No live writer proof, production backup verification or deployment was
performed by Codex. Scripted trials count as interventions and do not
count toward the five ordinary deliveries.
