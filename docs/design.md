# Denden Design

This is the canonical design for Denden as it runs today. See the
[roadmap](roadmap.md) for progress, and the [v2 design](v2.md) for what comes
next. The [original concept](https://github.com/davecarr1024/davecarr1024/blob/main/future-project-designs/denden-origin.md)
explains the long-range ideas that [ideas](ideas.md) lists; section numbers refer
to it. Several
names have changed since then; see [Names](#names).

## Core Question

Can AI-assisted work run as durable, typed tasks, where any implementation of a
task (a program, a model, a human, or a composition of other tasks) can stand
in for any other without its caller knowing?

## Point of View

The [philosophy](philosophy.md) says why Denden exists. This is the view that
the design takes from it:

Denden is a personal computation environment that keeps working on several
projects at once. I can open it, see what is running, blocked, or waiting for
me, make a decision, and walk away without keeping an agent session alive.

The intelligence belongs in the execution plane. The intelligence *about*
execution belongs in the control plane.

## Goals

- **Interesting and functional.** Denden should be a working system, not only
  a model that teaches how schedulers work.
- **V1 is the first slice of the real system.** It has the real shape at small
  scale: a distributed system with real contracts, API, SDK, and store, run
  locally in Docker. Work that later versions would throw away does not belong
  in it.
- **Everything is explainable.** Stored state can say why a task ran, stopped,
  waited, or cost what it did, even after a crash.

Existing workflow engines such as Temporal already provide durable execution
and waiting for humans. Denden's own ground is interchangeable implementations
behind one contract, with cost and cause recorded on every attempt.

## Fundamental Object

The **task**: a durable, typed request for an outcome, with pinned inputs that
never change after submission. The layers beneath it exist so that a task can
say exactly what it knew, what it was asked for, and what it produced.

## Names

| Name | Meaning | Replaces |
| --- | --- | --- |
| Knowledge | The versioned store of what the system knows. | Context |
| Item | One known thing with a stable identity. | Context object |
| Version | One immutable state of an item. | |
| Link | A typed relationship between items. | Relationship |
| Ref | A pointer to exactly one version. | |
| Snapshot | A fixed set of refs used as input. | Materialized context |
| Blob | Large stored bytes. | Artifact |
| Contract | A kind of work: input type, output type, version, permitted effects, and whether its values may be reused. | Task definition |
| Implementation | One way to fulfil a contract. | Processor |
| View | A stored value derived under a contract from pinned inputs. | Cached computation |
| Fingerprint | The identity used to find a view. | Cache key |
| Task | A durable request to fulfil a contract. | |
| Attempt | One run of an implementation for one task. | |
| Lease | An attempt's time-limited right to finish its task. | |
| Worker | A process that runs implementations. | Processor |
| Child task | A task submitted by another task. | Delegation |
| Handoff | Finishing by passing the obligation to a child task. | Continuation |
| Outcome | A value or a failure. | Result |
| Transition | A recorded change of task state. | Event |

"Context" is avoided because Go uses `context.Context` everywhere. "Event" is
kept for triggers from outside, which come later.

## Layers

Denden is built from the bottom up. Each layer uses only those below it and is
useful before the next one exists.

```text
4. Tasks      who does the work, when, and at what cost
3. Views      typed values derived from knowledge, stored for reuse
2. Knowledge  versioned items, links, and sources
1. Platform   PostgreSQL, API, containers, health, logs
```

These are code boundaries. They do not have to be separate services.

## Knowledge

- An item keeps its identity while its versions accumulate. Old versions are
  never changed.
- Every version records its source, such as a repository URL and commit, or an
  identifier supplied by whatever produced it.
- A writer names the version it is replacing. If another writer got there
  first, the write is rejected instead of silently overwriting.
- "Latest" is a question asked before work begins. Its answer is a ref, so a
  computation always knows which version it used.
- Repositories stay in Git. Knowledge stores their URL, commit, and the facts
  and claims taken from them.

V1 selects knowledge by explicit refs and simple link lookups. Richer
composition and automatic expansion wait for real need.

## Views

A view answers: has this contract already been fulfilled for these inputs?

- **Fingerprint.** It covers the contract, its version, and the exact inputs.
  It leaves out the implementation, because the contract rule makes
  implementations interchangeable. The view still records which one produced
  it, and its version.
- **Exact matches only** in v1. Approximate reuse comes later.
- **Reuse is opt-in per contract.** A deterministic fact extraction can be
  reused freely. A model or human judgment is reused only if its contract says
  so.
- **Only values are stored**, never failures.
- **Races are harmless.** If two computations finish together, the first stored
  value wins and both callers receive it. Tasks differ: see below.
- **Invalidation retires a view without deleting it.** This is how a faulty
  implementation's values are withdrawn.
  A caller storing a new value names the latest retirement it has seen, so that
  repeating an old request never brings a withdrawn value back.
- **Every answer explains itself:** reused, or computed because no view matched
  or the match had been retired.

Before the task layer exists, plain programs compute views in-process. Tasks
later add slow, paid, and human work without changing stored views. Sharing
work that is still unfinished is out of scope for v1.

## The Contract Rule

This is the hard requirement that everything else must fit:

> Any implementation of a task satisfies that task's contract, and a caller
> cannot depend on which implementation was used.

It has these consequences:

- **Values are checked, not trusted.** The layer that accepts a value checks
  it: Views for in-process work, the scheduler for tasks. A value that does not
  match the output type is rejected and counts as a failure. A contract can also
  state a rule that ties the value to its input, such as that every finding
  quotes a claim. It is checked in the same place, whoever made the value. A
  person whose answer is rejected can answer again.
- **Failure is part of the interface.** All contracts share one small set of
  failure reasons, so an outcome can pass between tasks without translation. An
  expected answer that a caller should act on, such as "no" or "nothing found",
  belongs in the output type instead.
- **Contract versions are immutable.** Changing a type, its meaning, its
  rule, or the permitted effects makes a new version. V1 matches versions exactly. Old values
  stay readable, and a conversion between versions is ordinary work with its
  own contract.
- **Authority is part of the interface.** An implementation, including any tasks
  it creates, may not exceed the contract's permitted effects.
- **Child tasks, handoffs, and reused views are implementation details.** They
  are visible when I inspect a task, never to code that awaits its outcome.

Matching types do not prove that a value is good. Each contract also has a
conformance test that every implementation must pass.

The shared failure reasons are: invalid input, insufficient information, not
possible, not permitted, budget exhausted, attempts exhausted, dependency
failed, and cancelled. Each carries a readable explanation and its cause.

## Tasks: Children

A task can ask the scheduler for other work and use its outcome.

```text
Submit(contract, input, dependencies, key) -> TaskID
Get(TaskID) -> state, and outcome if finished
```

The SDK wraps a task ID in a typed `Handle[T]` and builds `Await` from these two
calls. Waiting for several children, or for one per item of a list, is ordinary
code around it. The scheduler needs no knowledge of those patterns.

- **Retries.** `key` is unique within the parent. When a retried parent submits
  the same key and request, it gets the existing task back. The same key with a
  different request is rejected. The contract's version is part of the request,
  so a parent that is retried after an upgrade cannot adopt a child that was
  submitted under the old version; it fails instead of mixing the two.
- **Nondeterministic plans.** If a model decides what to submit, planning is its
  own task. Its stored value then drives submission, so a retry repeats the
  same plan.
- **Failure.** `Await` returns a failure to the parent, which may handle it. A
  declared dependency that fails instead fails the dependent task, naming the
  cause.
- **Passing a failure on.** A parent that returns the failure of a child ends for
  the same reason, naming the child, so its caller sees what a handoff would have
  shown. If the child was cancelled or ran out of attempts, the reason is a
  failed dependency. A parent with nothing left to do can instead hand off to
  the child, as [the next section](#tasks-handoff) explains.
- **Waiting.** `Await` keeps the parent's worker process alive and renews its
  lease. The SDK releases the worker's execution slot meanwhile, so waiting
  parents cannot starve their children.

## Tasks: Handoff

A handoff finishes a task's own work by passing the obligation to one of its
children. That child may take any inputs, but its output type must equal the
original task's.

```go
// Analyze: Repo -> Report
facts := Submit(ctx, "facts", ExtractFacts, repo)          // Handle[Facts]
return HandOff(Submit(ctx, "report", WriteReport, facts))  // Handle[Report]
```

`HandOff` accepts only a `Handle` of the declared output type, so Go checks it
at compile time and the scheduler checks it again. A chain whose last step
produces something else needs a final task that converts it.

- **The outcome is forwarded.** `Get` on the original task reports `HandedOff`
  until the child ends, and then the child's success, failure, or cancellation.
  It always names the child, and keeps the original's own attempts and cost. The
  one exception is a value that breaks a rule of the original's own contract:
  the original then fails, naming the child.
- **It is atomic.** Ending the attempt and linking the child happen in one
  transaction. A crash before it leads to a retry, which finds the already
  submitted tasks by key.
- **A handed-off task is not retried.** The child has its own attempts.
- **Other children stop.** The child that takes over and its dependencies go on.
  Any other unfinished child is cancelled, because nobody can use its value.

A handoff is therefore how a task waits without staying alive. It suits long
waits, especially for humans; `Await` suits short ones.

## Tasks: Structure Without Deadlock

- Every task except a root has one owner: the task that submitted it.
- A task may await or hand off to only the tasks it submitted, and those tasks
  may depend only on each other. Values from elsewhere arrive as input values.
- Dependencies must already exist when named.

Waits then only point down to children or back to earlier siblings, so cycles
cannot be built. Unrelated tasks share finished work through views.

When a task reaches a final state, its unfinished descendants are cancelled.
`HandedOff` is not final, so the child and its dependencies keep running.

## Tasks: States

| From | Event | To |
| --- | --- | --- |
| new | submitted, and a reusable view matches | Succeeded, naming the view |
| new | submitted, with or without unmet dependencies | Blocked or Ready |
| Blocked | last dependency succeeds | Ready, or Succeeded if a reusable view matches |
| Blocked | a dependency fails or is cancelled | Failed, naming the cause |
| Ready | claimed, and any cost reservation fits | Running |
| Ready, human | valid answer | Succeeded |
| Running | valid value | Succeeded |
| Running | valid handoff | HandedOff, and children it does not need are cancelled |
| Running | retryable failure, invalid value, or expiry, with attempts left | Ready |
| Running | the same with no attempts left, or a permanent failure | Failed |
| HandedOff | the child reaches a final state | the same final state, or Failed if its value breaks this contract's rule |
| any unfinished | cancelled, its owner reached a final state, or its owner handed off without it | Cancelled |

"Waiting for me" and "held by budget" describe Ready tasks; they are not extra
states. A claim that is refused because of its price leaves the lowest such price
on the task, until enough is left of the cap or the task moves on. A task that
only a server with another contract version can go on with says so when it is
read. A dependent task's inputs are complete only when its dependencies
succeed, so it looks for a matching view then. Every task is recorded as Blocked
first, even if it is Ready in the same transaction.

When a task succeeds, directly or through a handoff, and its contract allows
reuse, its value is stored as a view. The rules only say which tasks succeeded;
the scheduler stores the views in the same transaction. If two tasks answer the
same question at the same time, each keeps its own value, because both fulfil the
contract, and later tasks reuse the one that was stored first. A value is not
stored if a matching view was retired after the attempt began, because the same
fault may be in both. The transition that makes a task Ready names a
retired view, if there was one.

## Tasks: Execution Rules

- **Transitions are pure.** One function, `Apply(state, command, now)`, decides
  every change. The scheduler saves the new state and its transitions in one
  database transaction. Tests use the same function with a simulated clock.
- **The database settles races.** A root task and its descendants form a tree,
  and commands on one tree are serialized by a database lock on its root. Time
  comes from the database clock. Correctness never depends on there being only
  one scheduler process.
- **Leases.** Only the active attempt can finish a task, submit children, or
  renew, and only while `now < deadline`. Each attempt records which `Finish`
  ended it, so that repeating that request changes nothing and is accepted.
- **Upgrades.** Submitting, claiming, and answering name the version of the
  contract that the caller was built with, and another version is refused. A
  server that does not have the version of a stored task leaves that task alone:
  it does not unblock it, hand it out, or accept a value for it, even from the
  task that took over. A server that has the version goes on with it later. A
  worker whose result cannot be checked repeats it for a minute, in case another
  server can.
- **Money.** Each root task has a spending cap shared by its descendants.
  Claiming a paid task reserves its maximum cost. If the attempt expires or is
  cancelled, the reservation stays charged as *unknown* until usage is
  reported. Late outcomes are rejected; late usage reports are accepted. The cap
  is only as firm as the bound that can be enforced on each call: if an attempt
  reports that it spent more than it reserved, that is counted, because it is
  true. Each attempt reports its total usage once, when it will spend no more.
  Until the attempt ends, its whole reservation still counts.
- **Uncertain spending.** When a worker dies after sending a paid call, a retry
  is allowed only if its own reservation also fits under the cap. The first
  reservation still counts, so uncertainty can waste money but not exceed the
  cap.
- **No spending by default.** The cap is zero unless I set one.
- **Subscription limits.** A subscription has usage limits instead of a price
  per call. Reaching one is not a failure of the task: the task waits and
  records when to try again. Such an attempt does not count towards the limit on
  attempts, so a task can wait like this for as long as it takes.
- **Human decisions.** They have no lease or timeout. An answer names the task,
  whose question and pinned evidence never change, and is accepted once. "No" is a value, not
  a failure.
- **Authority.** V1 workers cannot change repositories. Model implementations
  see only allow-listed files at pinned commits, in the work that a check plans.
  Whoever can reach the API can also submit a comparison of other text, so it is
  published only on the local machine. The exact text sent is not stored, but
  can be made again from the task's pinned input and the commit of the program,
  where the attempt names one. The version of an implementation is a name for
  people and does not identify its code.
- **What did the work.** A worker says in each offer which commit its program
  was built from, and the attempt keeps it. A development build says `unknown`.
  Usage names the models that answered as they are reported. A name counts as an
  exact version only if the provider gives a canonical name for it or it ends in
  the date of a snapshot. Other names are kept apart, as of a version that is not
  known. What Claude Code reports of this has not been confirmed by a live run.
  An answer whose cost is not known still names its models. The server drops
  what is too long or too much in these records, and keeps the answer.
  V1 allows only repositories that are already public.

## V1 Shape

V1 is a distributed system from the start, run and tested locally with Docker
Compose:

- a Go service that provides knowledge, views, and the scheduler, and keeps no
  authoritative state in memory;
- PostgreSQL, holding all authoritative state;
- worker containers built on a Go SDK with typed handles;
- contracts and APIs defined in Protocol Buffers;
- a CLI to browse knowledge and views, and to submit, answer, cancel, and
  inspect tasks.

V1 configuration chooses which implementation of a contract each worker offers.
Scheduler-driven selection comes later without changing any caller.

### Ready For Kubernetes Later

Moving to Kubernetes should need new deployment files, not new application
code. V1 therefore follows these rules:

- **Containers are disposable.** Any scheduler or worker can be stopped or
  replaced at any time. On a stop signal, a worker claims nothing new, gives its
  current attempts a few seconds to finish, and returns the others at once.
- **Workers connect out.** They call the scheduler to claim work, so nothing
  needs to know a worker's address, and adding workers needs no registration.
- **No shared disk.** Workers fetch repositories by URL and commit, not from
  mounted folders. Values are small enough to live in PostgreSQL. Larger blobs,
  which could move to object storage, are not needed yet.
- **Configuration comes from outside.** Settings and secrets arrive through
  environment variables or mounted files, and are never built into images.
- **Services report health.** Each has health and readiness checks, and writes
  structured logs to standard output. They name the task, and in a worker the
  attempt, that a line is about.
- **No server can hold up the others.** One that freezes or is cut off while it
  holds a tree's lock loses its transaction after a few seconds.
- **Schema changes are a separate step**, not a side effect of starting a
  scheduler.

### Task API

`Submit`, `Get`, `List`, `History`, `Cancel`, `Answer`, `Claim`, `Renew`,
`Finish`, and `ReportUsage`.

## First Runnable Moments

- **Knowledge:** two programs write to one item, and neither can silently
  overwrite the other. Importing repositories and browsing arrive with the
  end-to-end demo.
- **Views:** derive values from facts once, reuse them, change one fact, and see
  exactly what was rebuilt and why.
- **Tasks:** `Analyze` submits two fact-finding tasks that run in parallel, then
  hands off to a task that joins them. Replacing it with a single-step
  implementation gives its caller the same typed value.

## Build Order

| Layer | Deliverable | Proof |
| --- | --- | --- |
| 1. Platform | Compose, PostgreSQL, migrations, API skeleton, health checks, logs, and a container test harness | A trivial service keeps its data when killed and restarted, and works with two copies running. |
| 2. Knowledge | Items, versions, links, refs, and sources | Two racing writers cannot silently overwrite each other. |
| 3. Views | Contracts, fingerprints, stored values, reuse, and invalidation | A value derived from knowledge is computed once, reused, and explains each reuse or rebuild. |
| 4a. Task rules | `Apply`, child tasks, and handoffs, in memory | The task runnable moment, plus randomized crash and ordering tests. |
| 4b. Distributed tasks | Scheduler, SDK, and worker containers | A worker is killed between submitting and handing off, without duplicated children. A paused worker's late outcome is rejected. Two schedulers run at once, and one is killed, without a lost or doubled transition. |
| 4c. Models and humans | Model and human implementations, with a spending cap | One contract is fulfilled by a program, a model, me, and a composition, and all pass its conformance test. |
| 4d. End-to-end demo | Status drift, from import to report, and CLI browsing | Facts and claims are imported from pinned repositories. I answer a question later, with no worker running, and get the report. **V1 ends here.** |

The provisional thread through every layer is **status drift**: extract facts
from several pinned repositories, compare them with the claims in my developer
record, let me choose the real findings, and write a report. For example,
`projects.md` still calls Go Forth and Spring Body Lab future designs. The demo
exercises the system; it does not define it.

## Testing

Tests are part of the product, not a check on it.

- **Coverage is measured and required.** Unit and integration coverage are
  combined, and hand-written production code must reach 100%. GitHub refuses a
  change to `main` that has not passed. An exception must be narrow, listed in
  one file, and explained there.
- **Unit tests** cover rules in memory with a simulated clock.
- **Integration tests** use real PostgreSQL, real containers, and a real
  browser. Code running inside containers counts toward coverage.
- **Harnesses keep tests readable.** A test should read as a short story: set
  up, act, expect. Starting databases, killing containers, waiting, and
  collecting logs belong in shared harnesses, which have their own tests.
- **No fixed sleeps.** Tests wait for a stated condition with a deadline, and a
  timeout reports what was last seen.
- **Model implementations** are tested with recorded responses. Ordinary checks
  never spend money or call a model.

## Later Directions

The [v2 design](v2.md) comes next. The [roadmap](roadmap.md) orders what follows:
scheduler-driven choice and escalation between implementations, project
priorities and budgets, richer knowledge selection, approximate view reuse, a web
UI that acts as well as shows, and deployment to Kubernetes. All of them build on
v1 without replacing it. The full list, with everything further away, is in
[ideas](ideas.md).

## Out Of Scope For V1

- The later directions above.
- Speculative or quorum attempts, forecasts, and schedule optimization.
- Running on Kubernetes, autoscaling, and self-hosted inference.
- Multi-human workflows and changing repositories.

## Main Design Risk

Building a general computation platform before it performs any useful
computation. The origin concept names this risk itself (Section 21).

Building from the bottom up raises it, because the scheduler, the most
distinctive part, arrives last. Layers 1-3 therefore build only what status
drift needs, and each must end with something I can use on its own.

## First Model Provider

The first model implementation runs the unmodified Claude Code program under
the operator's own subscription, within that subscription's limits. Denden never
collects, stores, or shares anyone's Claude login: each operator supplies their
own credential to their own worker. Anyone offering Denden to other people needs
API keys instead. Other providers are other implementations of the same
contracts.

**Asking a model.** Every implementation that uses a model asks it through one
small interface, in `internal/model`, which the Claude Code program satisfies.
A question has a JSON schema, and the output is read as a typed value. An answer
also names the models that gave it, as reported, and says what it cost, if that
is known, also when it comes with an error. The cost is reported before anything
else is done with the answer. The error says what the task does next: wait,
because a usage limit was reached or the login is refused; fail, because asking again cannot help, as when the answer
would cost too much; or try again, after any other failure.

**How the cap holds.** Claude Code reports an estimated cost for each run, and
stops at a limit that it checks only between replies. So each attempt reserves
the worker's budget for one answer, and gives Claude Code half of it as the
limit. The estimate counts against the task's cap like a price, although a
subscription bills nothing extra. If the usage limit is reached, the task waits.

The cap is therefore firm about what starts, not about what one answer costs. A
single reply can pass the limit before Claude Code looks, as it does if the
limit is tiny. What it cost then still counts, so nothing more is started. A
budget under one cent is refused, because it does not buy a reply.

**Terms.** Read on 2026-12-27, Claude Code's
[legal page](https://code.claude.com/docs/en/legal-and-compliance) says that plan
limits assume "ordinary, individual usage", that people may sign in to the
unmodified program with their own subscription, and that products for others
should use API keys. Neither it nor the
[page on running the program from scripts](https://code.claude.com/docs/en/headless)
says whether unattended personal use is ordinary. I start every check by hand
and cap it, and will move to an API key if that is ever ruled out.

## Why V2 Starts Now

While v1 was being built, the conditions for a v2 were that I keep running v1,
that its contracts support substantially different work, and that real runs expose
a specific limitation. V1 had only just been finished when I chose to start v2,
so the first two were not met. The reason is the third: building Denden took many
hand-run reviews and decisions that only a chat log records, and v1 can neither
run those reviews nor prove who decided. It also shows its work only one command
at a time. V2 tests the other two conditions, by using the same task model for
that different work every day.
