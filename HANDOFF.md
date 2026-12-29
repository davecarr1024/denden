# Denden bootstrap handoff to cloud Codex

Development paused at the owner's request on 2026-12-29. This branch is a
reading copy for the next session. Keep the handoff out of main. The four
work branches below are independent. Each starts at `769c4d4` on main.
All four were pushed as drafts. The session stopped before landing or deploying
any of them. Check for newer commits and reviews before acting.

## Start here

Use the draft PR for `handoff/cloud-bootstrap` as the coordination thread.
When you take over, reply there with the head you fetched, the work you
are taking and whether the runner can reach daily Den. Keep the reply
public-safe. Check the latest replies before submitting a request. Put
changes and check results on the individual work PRs and link them back
to the handoff. The workstation session has paused and released the branches.

Read [AGENTS.md](AGENTS.md), [README](README.md), the
[goal and order](docs/roadmap.md#the-goal), [design](docs/design.md),
[decisions](docs/decisions.md), [proposal](docs/v2.md), and
[development loop](docs/developing.md). Start with the bounded writer.
The immediate proof is a repeatable loop under direction. The week of
unattended operation across five releases has yet to start.

Use a small number of inexpensive agents for separate tasks. Let Denden
do work within its plan ceilings when available. Keep one coordinator for
scope, cost, checks and delivery. Use focused tests and scripted answers
for early iterations. Preserve independent review for protected changes,
owner decisions and the repository submission checks. Record every request,
retry, wait, cost and session intervention. This session counts as an
intervention.

A cloud checkout may have just one branch. Fetch the desired branch by name
and work on the existing PR head. For example, for the writer trial, from a
clean clone with GitHub access, run

```sh
git fetch origin refs/heads/main:refs/remotes/origin/main
git fetch origin refs/heads/bootstrap/writer-trial:refs/remotes/origin/bootstrap/writer-trial
git worktree add --detach ../denden-writer origin/bootstrap/writer-trial
git -C ../denden-writer log --oneline origin/main..HEAD
git -C ../denden-writer diff --check origin/main...HEAD
```

Use that worktree for inspection. Before edits, check out a local branch
tracking the remote head. If a head has moved, reconcile the new work.
Keep GitHub's newer changes. Use the normal PR and submission path for
each change. A combined checkout from the earlier handoff is a rehearsal
only. Production approval stays with the owner.

## Where the work lives

| Draft | Branch and head at pause | What to pick up |
| --- | --- | --- |
| [#151](https://github.com/davecarr1024/denden/pull/151) | `bootstrap/writer-trial` at `5677e03` | Bounded writer regression and two historical source pins. First priority. |
| [#149](https://github.com/davecarr1024/denden/pull/149) | `bootstrap/plan-selection` at `0f24da1` | Explain a rejected writing plan in the public attempt history. |
| [#150](https://github.com/davecarr1024/denden/pull/150) | `bootstrap/approval-guard` at `fd99d53` | Concurrent approval guard, migration and two follow-up fixes. Protected work. |
| [#152](https://github.com/davecarr1024/denden/pull/152) | `bootstrap/phone-evidence` at `2d560a4` | One observed alert and the remaining parts of the phone trial. Replaces closed #146. |

### Writer trial

Start with [the real requests on #140](https://github.com/davecarr1024/denden/pull/140). The two writing
attempts are pinned in the branch's `docs/developing.md`. Both asked
to change `internal/develop/develop.go` and its test. Den provided the
input revisions and Git confirmed they exist. Keep the historical evidence
separate from the scripted size test. A historical oversized writer answer
still needs a verified request and revision. The large review input on
[#118](https://github.com/davecarr1024/denden/pull/118) hit a different limit before a model call.

The scripted trial invokes the current production writer with a missing
file, a valid 512 KiB JSON response and one extra byte inside that JSON.
The decoder discards trailing whitespace, so adding a space after the
closing brace loses the boundary case. The tests check the wait reason,
reported usage and protection of answer contents. Denden reviewed the first
revision. The second shares the pinned fixture, clarifies the postponement
and removes duplicated construction. The focused develop package passed.

The recovery loop is still open. Follow [the writer proof](docs/roadmap.md#claude-and-codex-are-interchangeable).
Pin the failing examples before running a live trial. A deterministic task
must enforce scope, base revision, lookup limits and total bytes. Resume via a
fresh question with the original cap and rights. Verify replay and provider
loss before changing the contract in production. An oversized answer needs
a separate compact-edit trial. Preserve old open work and test provider
changes, lost replies, usage and settlement.

### Plan selection

Denden reviewed the first head. The final test sets the costly offer
explicitly and keeps the raw obsolete-plan insert. A poll for an unconfigured
plan skips registration. The tests hold relevant registrations inside the
four-second selection window and check the number of affected rows. Verify
all three cases, especially a waiting plan with an expensive offer. An
attempt with unreported usage counts its entire reservation. The final
scheduler integration package passed with disposable PostgreSQL. Lint passed
on an earlier tree. Repeat the independent review on the final revision.
The feature affects the explanation only. Keep amounts out of public history.

### Protected approval work

Read the [review on #150](https://github.com/davecarr1024/denden/pull/150) and [earlier handoff](https://github.com/davecarr1024/denden/pull/147)
before editing. The first candidate enforces one open question for a
repository and head across schedulers. The stopped-upgrade rehearsal used
`21e7cfd` as the old build and PostgreSQL 17. The rehearsal passed all six phases.
The old open question blocked preflight, the replay-capable parent still
blocked it after an answer, and draining the parent allowed upgrade.
Seven race-enabled integration packages passed on the initial candidate.

Two later commits address Denden's findings. A savepoint preserves the record of an expired
sibling lease when the unique index refuses another approval. The scheduler
race suite passed. The competing development request now leaves a checked
pull request for a person and clears carried approval. The develop package
and its focused race-enabled PostgreSQL collision test passed. Rerun the
whole rehearsal on the final candidate after addressing the review.

Resolve these review findings before marking the draft ready.

- Verify the expected reviewed head in the question contract itself. A
  syntactically valid different commit can still reach a later refusal.
  Consider the contract version and upgrade path before changing its meaning.
- Prove a signed decision cannot move between tasks after deferral. Recheck
  repository, head, findings, retries, lost responses and concurrent requests.
- The fallback identifies the collision by RPC status plus message text.
  Check replay after another question closes and whether a stable typed
  refusal is needed. Ensure unrelated submission failures stay closed.
- Read the other review findings on the PR. Recheck all protected changes
  independently. A stopped upgrade requires old writers to drain, preflight
  on a migrated copy and owner review. Keep activation of the owner's key
  separate. No migration or key activation was performed on daily Den.

### Phone trial and older branches

Denden caught an overstatement in #146. The follow-up on current main
records when the alert was seen. Arrival time, other tabs being closed and
what opened the decision page remain unknown. The full phone trial is open.
The independent Codex review accepted the clean one-commit revision. The
phone test button stays deferred. Keep the original branch for its history.

[Handoff #147](https://github.com/davecarr1024/denden/pull/147) at `4d5ea03` holds the original patches
and rehearsal scripts. Read `docs/handoff-claude.md` on that branch.
The scheduler, phone and approval guard candidates now have the separate
heads above. The changed-findings tests and approval limits still need
reconciliation against [#145](https://github.com/davecarr1024/denden/pull/145) and the revised guard. Recheck the
current head of #145 and both earlier reviews. Retain the guard's existing
upgrade restrictions. The historical integration patch was tied to one tree.

## Checks and reviews

The full local check remains open. The Ubuntu workstation used rootless Docker.
`make all` on the scheduler branch passed lint. Early runs saw competing
ephemeral ports and PostgreSQL connection exhaustion. Running with
`GOMAXPROCS=2 GOFLAGS=-p=2` reduced connection pressure. Browser integration
then failed to reach the DevTools socket on loopback. Cluster and home tests
also failed, including a host port collision. Coverage was never confirmed.
The final scheduler fixture corrections came after the suite started.

A separate writer-branch attempt to share the rootless daemon's network
namespace for `make test` was interrupted for this handoff. Its result is
unknown. On a cloud runner, check support for Docker Compose, browser host
networking, pause, PostgreSQL and the pinned tools before rerunning the
checks. Use the repository's scripts and a disposable database. Ordinary
checks use scripted model replies. Preserve the full coverage gate. For
Denden-authored patches, follow the read-only and GitHub-only check rule
in AGENTS.md.

Denden's public review requests for #149, #146, #150 and #151 were capped at
2, 2, 2 and 1 respectively. Read the findings and actual usage in the PR
comments before any repeat. Each review covered the revision current when
requested. Local `make review` needed an authenticated CLI. The Windows
client ran the read-only review using the Linux Git diff via standard input.
The phone revision passed. The scheduler review found a stale fixture and
a timing risk, subsequently edited. Verify the final tree. Claude was at
its weekly limit. Count an unavailable review as skipped. Review reports
can contain private material. Check them for private material before posting.

## Daily Den

Daily Den runs in the cloud. Check the live revision, queue and current
plan readings privately through authorized access before resubmitting any
work. The Windows client used private networking and verified HTTPS. A
cloud checkout may require its own connection. Use the public PR commands
documented in [the design](docs/design.md#asking-on-github) for permitted
work. Keep private addresses, owner decisions, tokens, raw logs and model
transcripts outside the public repository.

At the last private check the two outstanding requests from [#134](https://github.com/davecarr1024/denden/pull/134)
had both reached writing and were waiting on a plan. The proposal's first
development step had started. A successful parent alone says nothing about
the owner's answer. The alert delay request was also in flight. Recheck
both before any duplicate submission. Claude's weekly reading was at its
ceiling. Codex had room at that check. Treat those readings as historical.

The session requested four bounded reviews from daily Den.
Owner answers, protected landing, migration and deployment remain open.
The next session should start from current Git and Den evidence and carry
the owner's pause forward until asked to resume.
