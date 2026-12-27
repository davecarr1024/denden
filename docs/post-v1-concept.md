# Denden Post-V1 Concept: Bootstrapping and Continuous Improvement

Status: exploratory direction, 2026-12-27.

This document captures the next conceptual direction after the status-drift
proof. [Design](design.md) and [roadmap](roadmap.md) remain authoritative for
V1. Nothing here expands the current implementation scope or changes the
current repository delivery policy. The post-V1 implementation order is to be
earned by a retrospective, not predetermined by this document.

## Core question

How quickly can Denden become the system through which I develop Denden, and
then become better at that work through evidence from its own operation?

The endpoint is not a feature-complete agent framework. It is a computation
environment that progressively takes over its own development, administration,
and maintenance while preserving human control, bounded expenditure, and
inspectable causality.

I want Denden to become useful early, and then use that usefulness to make
Denden better. The original long-term design describes many interesting
capabilities. The work after V1 should be ordered by what enables practical
self-hosting, not by how attractive a feature sounds in isolation.

## Principles

- Keep the contract rule: a program, model, person, or composition may fulfil
  the same contract without the caller depending on the implementation.
- Preserve the layer boundaries and the deterministic authority of the task
  system. Knowledge about operational state is not authority over it.
- Make work small, typed, durable, atomic at its defined commit boundary, and
  composable. Use handoffs for long waits instead of keeping agents alive.
- Prioritize features that transfer real responsibilities into Denden. Avoid
  dead features and permanent scaffolding.
- Treat verification, integration, and retrospective as part of completion.
- Use actual work, not a synthetic framework exercise, to earn abstractions.
- Preserve the ability to inspect, suspend, recover, and operate the system
  manually. Self-hosting is not a reason to remove human authority.

## First post-V1 milestone: bootstrap retrospective

After V1 completes the status-drift demonstration, the external development
agent should examine its experience building Denden. This retrospective is the
first post-V1 deliverable; it is not a prerequisite for finishing V1.

Review the available design revisions, commits, checks, reviews, tool
invocations, safely retained agent traces, human interventions, costs, and
administrative steps. Where evidence is missing, record that limitation.

Questions:

- What did the coordinator actually do repeatedly?
- What work was delegated to development subagents? What inputs and outputs
  did each unit really need?
- What knowledge and instructions had to be rediscovered or reconstructed?
- Which steps were deterministic? Which needed judgment or generation?
- Where did work become blocked, require manual intervention, or consume
  unnecessary time or model calls?
- What is the smallest missing Denden capability that would have removed each
  dependency on external orchestration?
- Which prospective features have no demonstrated need yet?

The deliverable is a versioned retrospective, a map of the actual development
workflow, and a revised roadmap proposing small verified increments. Rank them
by immediate utility, reduction in external orchestration, ability to unlock
the next bootstrap step, and implementation risk. Record rejected alternatives
and why they can wait. Have the owner review and integrate the resulting plan.

## Progressive transfer of responsibility

An external coordinator and development agent remain available as bridge
implementations until Denden can administer and develop itself. The coordinator
is not a new privileged hierarchy inside Denden. It is temporary scaffolding
that uses the public task and administration interfaces.

A possible progression, subject to the retrospective:

| Stage | Useful proof |
| --- | --- |
| Bridge | An external agent can inspect and administer a running Denden through its API and CLI. |
| Native subtasks | One real development operation runs as a durable Denden task, and the bridge consumes its typed outcome. |
| Native development | A bounded change is decomposed into implementation, deterministic verification, review, and PR tasks. |
| Native coordination | Intake and handoffs coordinate that workflow without the bridge holding an agent session open. |
| Self-hosting | Denden proposes, develops, verifies, and integrates a change to itself under the owner's configured policy. |
| Continuous improvement | Denden observes the result of the change and uses that evidence in future maintenance work. |

These are acceptance examples, not a fixed phase list. Multiple stages may
overlap. The bridge should shrink as its duties move to native implementations.
Measure the work still done externally rather than claiming self-hosting merely
because a model runs inside a worker.

Do not wait for advanced autoscaling, semantic view matching, predictive
scheduling, a polished GUI, or multi-human collaboration if a simpler
implementation can support the next real development step.

## Pull requests as the unit of integration

Development should happen in focused pull requests, even for one-person
projects. A PR is an inspectable integration boundary connecting the original
request, design, change, verification, review, approvals, and final revision.

A typical workflow could be:

    Interpret change request
      -> Resolve effective development configuration
      -> Fetch pinned repository and relevant Knowledge
      -> Plan bounded change
      -> Implement in isolated workspace
      -> Run verification
      -> Open or update PR
      -> Review and address findings
      -> Obtain required approvals
      -> Integrate exact reviewed revision
      -> Record evidence and update Knowledge
      -> Report and, at milestone boundary, run retrospective

This is a composition of ordinary contracts, not a special executor. Different
projects can select different compositions.

Review requirements and process should be configurable at organizational,
personal, and project scope, with narrower rules for relevant paths. Possible
review requirements include none (no additional reviewer, not a bypass of
required tests), bot, authorized human, project owner, or combinations. The
policy may specify reviewer independence, required checks, evidence, merge
strategy, and how findings are resolved.

Resolve the policy for the actual changed files. Record the policy version,
reviewed revision, checks, review outcomes, approvals, and final integrated
revision. A material revision change must invalidate the applicable stale
evidence. The repository's real branch protections remain authoritative.

Creating a branch, opening a PR, posting comments, merging, and updating
Knowledge are external effects with their own authorization and idempotency
rules. A lost response must not create duplicate PRs or accidentally integrate
a different revision. Reconcile against the provider before retrying an
uncertain effect. A PR provides an atomic *integration boundary*, not an
atomic transaction over GitHub and Denden.

## Hierarchical configuration as Knowledge

I want a configuration model similar to VS Code, where the settings that
apply to a task are resolved from several scopes rather than manually
reconstructed from a monolithic instruction file.

| Scope | Examples |
| --- | --- |
| Organization | Mandatory security rules, permitted tools, budgets, review requirements. |
| Personal | Model preferences, working style, default development process. |
| Project | Architecture, conventions, verification commands, review policy. |
| Directory / file | Local instructions, such as AGENTS.md, and path-specific conventions. |
| Request / task | Explicit goals, constraints, and approved exceptions. |

Knowledge should represent versioned configuration objects, their sources,
scope associations, and effective resolution. Existing developer-record
documents and repository-local guidance are natural bootstrap inputs. Over
time, move my development configuration into Knowledge as the authoritative
source for the settings Denden owns, while preserving repository-local
configuration where it belongs. Do not create two competing sources of truth.

Distinguish defaults and preferences from mandatory constraints. Narrower
scopes may refine or override defaults according to explicit precedence, but
cannot weaken a higher-authority requirement or grant new permissions. Make
conflicts visible and fail safely when a necessary policy cannot be resolved.

The task receives pinned references to its effective configuration and relevant
knowledge. Record where each setting came from and why it applies. Scope
resolution and knowledge materialization should themselves become reusable,
typed computations. A changed policy or instruction may change a task's
effective input, and thus its eligibility for view reuse. Approval and access
decisions still need current authorization at the point of effect.

Start with the scopes and merge rules actually needed by the bootstrap
development workflow. Generalized context algebra and approximate matching can
wait until concrete use exposes their value.

## Administration: CLI and GUI

Develop a first-class administration CLI in parallel with the GUI. The GUI is
the human-oriented inspection and interaction surface. The CLI is also the
bridge for external agentic control until Denden is self-hosting.

Both use the same authenticated APIs and permissions; neither owns independent
authoritative state. Prefer stable, machine-readable outputs and explicit
identifiers. A human-facing explanation can derive from the same result.

Representative operations (names provisional):

    denden project list
    denden task submit
    denden task inspect
    denden task cancel
    denden task answer
    denden knowledge get
    denden knowledge put
    denden knowledge resolve
    denden view list
    denden view retire
    denden config resolve
    denden budget inspect

The CLI must allow the bridge agent to inspect state, submit tasks, manage
knowledge, and operate workflows without directly accessing database tables.
It should also remain useful for manual recovery after the bridge is no longer
needed for ordinary work.

Add an operation when a real administrative or development workflow needs it;
do not implement a comprehensive CLI command catalog in advance.

## Decomposing development into native work

The external development agent's own subagents should move into ephemeral
Denden tasks as soon as their contracts can be identified. The same applies
to deterministic tool operations currently hidden inside an agent loop.

| Candidate contract | Implementation |
| --- | --- |
| FetchRepository | Deterministic, pinned revision. |
| ResolveConfiguration | Deterministic scoped policy resolution. |
| FetchKnowledge | Deterministic selection and retrieval. |
| MaterializeKnowledge | Deterministic projection or bounded model synthesis. |
| PlanChange | Model or human, with typed plan. |
| ImplementChange | Model-backed isolated work, producing a patch or revision. |
| VerifyChange | Deterministic checks, with structured evidence. |
| OpenOrUpdatePR | Deterministic provider adapter. |
| ReviewChange | Model or human, subject to policy. |
| ResolveFindings | Bounded model task or human decision. |
| ApproveIntegration | Authorized human or explicitly configured policy. |
| IntegratePR | Deterministic, revision-checked provider adapter. |
| RecordKnowledge | Explicit, versioned write. |
| Report | Synthesis from actual outcomes. |

The names are illustrative, not new contracts to implement immediately.
Extract the smallest useful computation from the observed bridge workflow.
Do not create a giant DevelopProject implementation that conceals the whole
workflow from the scheduler. Atomicity here means a coherent result and
effect boundary, not necessarily a tiny model invocation.

The reusable task graph should expose where work can be parallelized, reused,
retried, escalated, or suspended. Its implementations should not need to know
global scheduling priorities or budgets. Use durable handoffs for work that
waits for reviews, CI, or human decisions.

## Knowledge backup and recovery

As configuration and accumulated knowledge migrate into Denden, they become
valuable independent of any model provider. Backup must become an explicit,
periodic, budgeted system workload.

A possible composition:

    Scheduled trigger
      -> Export consistent versioned Knowledge snapshot
      -> Validate scope, schema, and references
      -> Publish backup
      -> Record manifest and provenance
      -> Verify restore or periodically test recovery

A Git repository, potentially hosted on GitHub, may be a useful destination
for human-readable, versioned configuration and appropriate knowledge exports.
Choose visibility and access controls explicitly. A public repository is not
a backup destination for private information, credentials, private source, or
sensitive transcripts. Secrets remain in a dedicated secret store, not in
exported Knowledge.

A Knowledge export is not necessarily disaster recovery. Recovering the
running system also requires authoritative PostgreSQL state, durable task and
attempt history, accounting, and referenced artifacts/blobs. Use supported
database and artifact backup mechanisms, and prove restoration with a
repeatable exercise. Define recovery point and recovery time objectives when
the system has real workloads.

The system should know the last verified backup, its scope and age, and why a
backup or restoration failed. Keep an independent recovery path that does not
require a functioning scheduler.

## Milestones as learning opportunities

Every project milestone, including Denden's own, should end with integration
and a structured retrospective. This is a general development workflow,
not something special-cased for Denden.

The retrospective should evaluate what was built, what was verified, what
required intervention, what was repeatedly reconstructed, and what surprised
the operator. It should distinguish defects in the product from defects in
the process used to develop it.

Store findings, hypotheses, decisions, and proposals as versioned Knowledge
with links to the supporting evidence. The next plan should reflect those
findings rather than simply proceeding through the old roadmap.

Consequential changes to code, project policy, or task contracts follow the
same review and integration process as other work. The system does not acquire
additional authority merely by proposing an improvement.

## Continuous self-review as a background workload

Longer term, self-review and improvement should be a low-priority, budgeted
background project, not just a milestone event. It should be possible to
preempt it whenever foreground work needs the capacity.

A periodic or evidence-triggered review can examine operational telemetry,
task outcomes, costs, and development history. It may identify a candidate
improvement, estimate its value, propose a bounded experiment, and create
ordinary development or policy-change tasks. It should be equally capable of
reporting that no worthwhile change is supported by the evidence.

An illustrative policy:

    project: system/self-improvement
    priority: background
    preemptible: true
    budget: explicit owner-set spending and attention limits
    triggers: periodic review, repeated failures, regressions, milestones
    authority: read telemetry, propose changes, run authorized experiments,
               create PRs under the normal integration policy

The system should consolidate repetitive findings, bound the number and depth
of improvement tasks, and avoid self-triggering feedback storms. A trigger
does not confer authority or additional budget. Hard limits and admission
remain enforced by the trusted scheduler, not by the model's judgment.

### Observability is a source of requirements

Logging and metrics are load-bearing for this idea. The system cannot improve
its work intelligently if it cannot observe what actually happened.

Record structured task transitions, attempt outcomes, implementation versions,
lease expirations, retry reasons, handoffs, context selection, view reuse,
budget reservations and actual usage, and human waits. Correlate logs and
traces using request, task, attempt, project, and revision identities.
Aggregate metrics with bounded cardinality; put detailed IDs in traces and
logs, not unbounded metric labels.

Useful measurements and possible investigations:

| Observation | Potential improvement |
| --- | --- |
| Frequent model escalations | Evaluate alternative implementation selection. |
| Repeated insufficient-knowledge outcomes | Improve selection and materialization. |
| Low view reuse or frequent retirement | Examine input granularity and cache policy. |
| High cost per accepted outcome | Compare complete execution strategies, including retries. |
| Long critical-path waits | Reconsider task decomposition, scheduling, and capacity. |
| Repeated human clarification | Improve intake or scoped configuration. |
| Recurring PR review findings | Improve coding standards or deterministic checks. |
| Repeated manual administration | Identify the next useful native administrative task. |
| Worker crashes or long startup | Improve reliability and resource management. |

Use purpose-built telemetry storage for high-volume metrics, traces, and logs.
Promote durable summaries and relevant evidence references into Knowledge
rather than duplicating all raw telemetry. Redact sensitive data and bound
retention. Preserve the original execution and policy versions so observations
are attributable.

### Improvements are experiments

A proposal should state the observed problem, supporting evidence, hypothesis,
candidate intervention, expected cost and benefit, evaluation criteria, and
rollback strategy. Prefer a small reversible change and comparable before/after
evidence over a sweeping rewrite.

For example, suppose many architecture-analysis attempts report insufficient
knowledge. A candidate change might include directly linked architectural
decisions in initial materialization. Evaluate whether it lowers escalation and
cost per accepted outcome without compromising correctness or increasing
irrelevant context. Compare comparable workloads and record confounders.
Do not declare improvement solely because a proxy metric improved.

A successful experiment may change a default policy, a skill composition, an
implementation, or the system itself. A failed experiment is also valuable
Knowledge. Version changes, verify their effects, and keep rollback possible.

Protect trusted recovery, authorization, accounting, and review boundaries.
Denden must not grant itself broader access, increase hard spending limits,
disable mandatory checks, or weaken its own approval rules. Keep an
independent way to halt and recover the system.

## SRE application: a self-improving incident and debugging skill

The same loop applies to individual skills and task families. An SRE incident
management and debugging skill should improve through experience of real
investigations, not merely accumulate longer instructions.

An incident is an urgent workload with its own budget, authority, and latency
requirements. It could gather current metrics, logs, traces, service topology,
and recent changes in parallel; retrieve applicable runbooks and prior incident
knowledge; generate and test hypotheses; present the evidence; and carry out
only authorized remediation with verification.

The incident retrospective should separately analyze the incident itself
and the process of investigation:

- Which diagnostic step narrowed the problem most effectively?
- Which information was missing, stale, misleading, or repeatedly requested?
- Which hypotheses were disproved, and what evidence disproved them?
- Which operations were deterministic and can become reusable diagnostic
  implementations?
- Which human intervention supplied valuable domain knowledge?
- Which observability gaps require instrumentation improvements?
- Which actions restored service, under what conditions and with what evidence?

A debugging skill could become a versioned composition of diagnostic contracts,
deterministic tools, relevant Knowledge associations, model interpretation,
failure signatures, validation fixtures, escalation rules, and authorization
policy. Its improvements are measurable and reviewable rather than implicit
changes to a prompt.

A useful evolution:

    Novel failure -> bounded model-led investigation
                  -> verified diagnostic history
                  -> reusable investigation plan
                  -> common steps become deterministic implementations
                  -> cheaper interpretation of structured evidence
                  -> expensive reasoning reserved for novel failures

Distinguish the foreground incident-response loop from background incident
learning. Response prioritizes safety and timely restoration. Learning runs
afterward or opportunistically, with an independent budget, and must not
compete with an active incident. Prior incidents supply hypotheses, not proof
that a new incident shares their cause. Live observations and environment
versions matter; old diagnostic results must not be mistaken for current state.
Production effects require explicit authority, current preconditions, and
appropriate human approval.

This is a generic prospective SRE workload, not a description of any
employer's proprietary systems, data, or implementation.

## Success criteria and guardrails

The first meaningful post-V1 success is a real part of my development workflow
moving into Denden with a verified outcome. Subsequent milestones should
demonstrate fewer manual steps, less repeated context reconstruction, or better
verified results, with evidence rather than claims.

Keep the existing contract and layer invariants, deterministic tests, and
coverage discipline. Test recovery and external-effect reconciliation, policy
precedence, stale reviews and approvals, bounded background work, backup
restoration, and that self-improvement cannot bypass authorization. Model-based
evaluations should use fixtures or controlled experiments, not uncontrolled
spending in ordinary presubmit.

Long-range possibilities remain open: richer context matching, model
selection, cloud autoscaling, multi-human collaboration, and sophisticated
scheduling. Their priority is determined by the actual bootstrap workflow
and later operational evidence.

The guiding cycle is:

    Build -> use -> observe -> retrospect -> improve -> integrate -> repeat

The goal is not an agent with special power to rewrite itself. It is a
distributed system in which improving the way work is performed is itself
ordinary, inspectable, budgeted work.
