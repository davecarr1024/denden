# Reviewing progress toward bootstrap

**The milestone remains open.** Five consecutive landings provide useful
evidence about delivery. A session also deferred one request and narrowed
another. The history leaves both sustained operation and recovery of project
knowledge unverified.

This is a worked example of an incremental retrospective for
[the goal](roadmap.md#roadmap-the-goal). It covers selected claims. The
[document sync](knowledge-sync.md) can carry this page as one document.
The review procedure below is a proposal. It has no authority to approve
a change or mark a milestone complete.

## How to review

1. Pin the edition of the documents, the source revision and the period
   being reviewed. Read the single JSON block below. Each key in `nodes`
   identifies one claim across edits. Keep that key when wording changes.
   Give a different claim a new key. Locate each `quote` in its `source`
   section at `source_revision`. Missing or ambiguous evidence stays
   unverified.
2. Start with changed claims, sources, watched code, rule versions or new
   observations. Follow incoming links to include every affected parent.
   Check both the old and new links for removed claims. Revisit all
   period-dependent evidence when the period changes. Check for omitted
   claims when a document changes.
3. Review independent nodes in parallel. Each node waits for its
   `requires`, `supports` and `challenges` inputs. These name prerequisites,
   supporting observations and contrary observations respectively. For
   example, a change to writer selection calls for checking worker
   composition, ordinary delivery, sustained work and the milestone.
   The knowledge recovery branch can keep its results if its inputs and
   period are unchanged.
4. For each result record the node key, exact input versions, dates,
   supporting and contrary evidence, verdict and follow-up task. Reuse
   a result only with matching inputs. A `gap` describes missing proof.
   A quotation locates a statement. Verifying behavior takes separate
   evidence. Record **holds**, **violated** or **unverified** and keep any
   unresolved prerequisite visible in the parent review.

## Check the example offline

Run from the repository root with Python 3 and Git. The pinned commit must
be available locally. A shallow checkout may lack it.

```sh
python3 -B scripts/retro/milestone_alignment.py
python3 -B scripts/retro/milestone_alignment.py plan-selection
python3 -B -m unittest discover -s scripts/retro
```

The first command validates the graph, checks source quotations and watched
files at the pinned commit, and prints source locations and parallel review
batches as JSON. The second takes one or more changed keys and lists only
their affected batches. It schedules five of the sixteen nodes in this
example. The caller identifies what changed. Neither command runs reviews,
updates Knowledge or verifies the behavior described by a claim.

## Selected claims and evidence

```json
{
  "schema": 1,
  "project": "davecarr1024/denden",
  "source_revision": "61b553309e7e601f865b6e7b694759ce0ce7ea83",
  "scope": "Selected evidence for the bootstrap milestone",
  "root": "bootstrap",
  "nodes": {
    "repair-77": {
      "kind": "observation",
      "source": "docs/retrospective-first-landings.md#what-went-well",
      "quote": "The first patch of #77 failed a test",
      "claim": "The retrospective records an independent repair of #77."
    },
    "five-landed": {
      "kind": "observation",
      "source": "docs/roadmap.md#the-first-five-landings",
      "quote": "#105, #106, #107, #108, and #111 landed",
      "claim": "Five consecutive changes reached main."
    },
    "held-back": {
      "kind": "observation",
      "source": "docs/roadmap.md#the-first-five-landings",
      "quote": "A session held it back until the five",
      "claim": "A coordinator deferred #104 during the counted streak."
    },
    "replanned": {
      "kind": "observation",
      "source": "docs/roadmap.md#the-first-five-landings",
      "quote": "After the first two, a session thought of a simpler",
      "claim": "A session narrowed the request that became #111."
    },
    "narrow-sample": {
      "kind": "observation",
      "source": "docs/retrospective-first-landings.md#is-denden-bootstrapped",
      "quote": "All five are about Den's pages",
      "claim": "The five earlier landings (#70, #73, #74, #76 and #77) covered pages only."
    },
    "plan-selection": {
      "kind": "design",
      "source": "docs/design.md#choosing-an-implementation",
      "quote": "Only the scheduler chooses.",
      "claim": "The scheduler selects eligible writers while preserving task identity and budget.",
      "watch": ["internal/scheduler/routing.go", "internal/task/plans.go"],
      "gap": "Trace a real refusal, replacement, lease and final charge on one request."
    },
    "worker-composition": {
      "kind": "invariant",
      "source": "docs/roadmap.md#finishing-a-milestone",
      "quote": "trace a real handoff and a failure",
      "rule": {"item": "project/davecarr1024/denden/invariants/atomic-workers", "version": 1},
      "claim": "Workers perform bounded operations. Tasks record orchestration, retries and handoffs.",
      "requires": ["plan-selection"],
      "watch": ["internal/project/project.go", "internal/review/invariant.go"],
      "gap": "Repeat a handoff and a failure with a second implementation. Inspect both task histories."
    },
    "same-head": {
      "kind": "design",
      "source": "docs/design.md#landing-ordinary-changes",
      "quote": "It has [the reviews that the project needs]",
      "claim": "The reviews that the project needs must be of the exact head being landed.",
      "watch": ["internal/publish/land.go"],
      "gap": "Show a refused stale review and the accepted reviews of its replacement head."
    },
    "ordinary-delivery": {
      "kind": "proof",
      "source": "docs/roadmap.md#milestone-4-a-ready-pull-request",
      "quote": "An ordinary change goes from my request to running on Den",
      "claim": "An ordinary request reaches the running deployment without developer help.",
      "requires": ["same-head", "worker-composition"],
      "supports": ["repair-77", "five-landed"],
      "challenges": ["replanned", "held-back"],
      "gap": "Link each original request to its deployed revision and record every intervention."
    },
    "history-coverage": {
      "kind": "proof",
      "source": "docs/roadmap.md#the-goal",
      "quote": "Use the whole range and also a recent range.",
      "claim": "Compare work across protected and ordinary changes, upgrades, testing, documentation and recovery.",
      "challenges": ["narrow-sample"],
      "gap": "Pin both ranges and count static eligibility, rehearsals and live outcomes separately by work type."
    },
    "sustained-work": {
      "kind": "proof",
      "source": "docs/roadmap.md#the-goal",
      "quote": "Count outcomes per original request.",
      "claim": "Sustain delivery across multiple releases and interruptions.",
      "requires": ["ordinary-delivery", "history-coverage"],
      "challenges": ["held-back", "replanned"],
      "gap": "Declare dates and revisions. Include abandoned requests, failures, waits, costs and external work."
    },
    "document-edition": {
      "kind": "design",
      "source": "docs/knowledge-sync.md#reconcile-a-change",
      "quote": "The write names the exact version it replaces.",
      "claim": "Project documents reconcile from a pinned main revision with a version check.",
      "watch": ["internal/project/project.go"],
      "gap": "Observe a restart during reconciliation, an independent edit and a retry with no duplicate edition."
    },
    "review-rule": {
      "kind": "design",
      "source": "docs/design.md#reviews",
      "quote": "A missing or mismatched rule stops the review.",
      "claim": "The deployed reviewer checks the pinned rule independently of the proposed patch.",
      "watch": ["internal/review/invariant.go", "internal/publish/land.go"],
      "gap": "Show the exact rule version, evidence and verdict for a real change and a counterexample."
    },
    "dependent-updates": {
      "kind": "proof",
      "source": "docs/bootstrap-knowledge.md#reconcile-a-change",
      "quote": "Recheck dependent claims and leave an open",
      "claim": "An accepted change updates dependent documents and rules, and unresolved conflicts remain visible.",
      "requires": ["document-edition", "review-rule"],
      "gap": "Change a rule, restart, reconcile twice and verify which version the next review used."
    },
    "knowledge-recovery": {
      "kind": "proof",
      "source": "docs/roadmap.md#the-goal",
      "quote": "From a fresh installation with restored",
      "claim": "A fresh installation recovers enough knowledge to continue development independently.",
      "requires": ["dependent-updates"],
      "gap": "Recover policy, effective configuration, decisions, deployment and open work without session memory."
    },
    "bootstrap": {
      "kind": "milestone",
      "source": "docs/roadmap.md#the-goal",
      "quote": "sustain its own development without a",
      "claim": "Denden can sustain its own development without a development session.",
      "requires": ["sustained-work", "knowledge-recovery"],
      "gap": "Review both proof branches for the same period and publish the retrospective and updated design and plan."
    }
  }
}
```
