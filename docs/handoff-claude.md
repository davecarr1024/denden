# Claude handoff for December 28, 2026

**Bootstrap remains open.** Dave decides who coordinates next. Start with
[AGENTS.md](../AGENTS.md), the [goal](roadmap.md#the-goal) and the
[alignment review](alignment.md). Keep Denden doing the work wherever it
can. Record any intervention against the original request.

## First checks

1. Compare main, the last successful GitHub deployment and the running
   revision before assuming a feature is available. At 01:35 UTC on Dec 29
   the latest verified deployment was `6c0102a`. The next normal deployment
   window starts after the ownership decision. Check preflight before rollout.
   If it names unfinished v1 review or landing work, let the old system
   finish it or resolve cancellation with its owner, then retry.
2. Ask the owner to use `/denden status` on GitHub if fresh aggregate data
   is needed and direct access is unavailable. [#117](https://github.com/davecarr1024/denden/pull/117)
   added this command. The [earlier snapshot](https://github.com/davecarr1024/denden/pull/117#issuecomment-8169929534)
   counted 27 unfinished tasks. Four were waiting on Claude quota, 15 were
   blocked, six handed off, one ready and one running. Inspect dependencies
   privately before attributing the other waits to quota.
3. Check existing work before submitting duplicates. Look for
   `ask-8165666009-step-2` (phone enrollment), `ask-8168795682` (roadmap),
   `ask-8168853644` (planning), `ask-8168790681` (evidence) and
   `ask-8169033819` (routing). Resolve old proposals against Dave's current
   direction. Leave owner decisions to Dave. Keep private answers off GitHub.
4. A failed submission leaves acceptance uncertain. Check the original
   decision in Den before retrying. A successful POST can redirect to a
   page that fails. The lost answer was first put down to a 429. The owner
   recalls only that Den was unavailable, which
   [fits an upgrade](roadmap.md#den-stays-reachable). Nothing in Den's server
   sends a 429. [#119](https://github.com/davecarr1024/denden/pull/119)
   protects drafts in the browser with JavaScript and leaves retry to the
   person. It cannot recover an earlier lost answer.

## Prove routing in service

[#118](https://github.com/davecarr1024/denden/pull/118) gives both providers
the same WriteChange and FixChange contracts. Keep workers atomic. The
scheduler owns selection using recent idle offers, eligibility, deadlines,
attempts and reservation costs. A generic 429 alone cannot establish a
Claude quota window. Existing unclassified waits retain their deadlines.

Upgrade servers before replacement workers and drain old schedulers before
opting in. This session left the server switch `DENDEN_ROUTE_WRITES=1`
**off by default** and did not change production settings. Disable routing
and drain before reversing the rollout. Follow the [design](design.md).
Check both registrations while idle. On a bounded request, record the
original task, both attempts, quota evidence, selected implementation,
cost and final outcome. Preserve independent reviews. A scripted phone
rehearsal covered initial writing and repair. Live switching remains unproven.

At `e5979ac`, the bounded Codex writer could replace existing permitted
files shown in full. A static screen gave these upper bounds.

| Non-merge sample | Writer fits | Ordinary landing fits | Both |
| --- | ---: | ---: | ---: |
| All 207 | 69 | 20 | 11 |
| 66 from #70 | 23 | 17 | 9 |

All eight remaining recent landing candidates added Go tests, including
#105, #106, #107, #108 and #111. Try a tightly scoped new-test-file path
next. Replay both samples and measure actual outcomes separately. The five
earlier landings came from nine requests with human coordination over
72 minutes and 34 seconds. Include deferred and narrowed work in the proof.

## Make project knowledge usable

[#120](https://github.com/davecarr1024/denden/pull/120) adds
[versioned document reconciliation](knowledge-sync.md) and a pinned
atomic-worker invariant. Verify the first docs task and edition after
deployment. Check a nonempty review for the rule version, exact-head
quotation and verdict. Fail and unknown block automated landing.

Use the [migration checklist](bootstrap-knowledge.md) to recover policy,
effective non-secret configuration, decisions and active work from a clean
restore. Keep private guidance scoped to its audience. The offline alignment
example is one versioned document. Next persist the individual claims and
typed links, schedule independent checks by dependency, reconcile conflicting
evidence and propose incremental plan and documentation changes at each
milestone. Test that a worker choosing its own fallback fails the review.
Record interventions and compare sustained operation with the full history.

## Availability

Multiple servers can share PostgreSQL. Hosted deployments still stop for a
snapshot and volume switch. For compatible releases, first prove readiness,
traffic draining and stable routing to overlapping servers against one live
database. Test response submission during cutover. Never accept writes on
two database copies. Keep a maintenance window for incompatible upgrades.
