# Denden Design

This describes what runs. What is planned is in the [roadmap](roadmap.md), and how it
should work in the [proposal](v2.md). The [original concept](https://github.com/davecarr1024/davecarr1024/blob/main/future-project-designs/denden-origin.md)
uses some [older names](#names).

<a name="core-question"></a>
## Core Question

Can AI-assisted work run as durable, typed tasks, where any implementation of a
task (a program, a model, a human, or a composition of other tasks) can stand
in for any other without its caller knowing?

A **task** is a durable, typed request for an outcome. Its inputs stay pinned.
After a restart I can see what it knew, who tried to answer, why it waited or
stopped, and what it cost. The [philosophy](philosophy.md) explains why.

Workflow engines such as Temporal already provide durable execution and waiting for
people. Denden's own ground is interchangeable implementations behind one contract, with
cost and cause recorded on every attempt. What decides what to run is a program with
plain rules. Intelligence belongs in the work, not in the scheduler.

<a name="names"></a>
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

<a name="layers"></a>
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

There are already two kinds of choice in a [development request](developing.md).
The steps of `DevelopChange` say when a patch needs checking or repair.
The [scheduler](#choosing-an-implementation) chooses between registered
writers for a ready task. The [model interface](#first-model-provider)
passes a question with an answer schema and records reported usage.
The distinction between required work and the attempt that performs it
is the starting point for the [proposed hierarchy](v2.md#from-knowledge-to-work).

<a name="knowledge"></a>
## Knowledge

- An item keeps its identity while its versions accumulate. Old versions are
  never changed.
- Every version records its source, such as a repository URL and commit, or an
  identifier supplied by whatever produced it.
- A writer names the version it is replacing. If another writer got there
  first, the write is rejected instead of silently overwriting.
- "Latest" is a question asked before work begins. Its answer is a ref, so a
  computation always knows which version it used.
- A link says which items belong together, not which version was relied on.
- Repositories stay in Git. Knowledge stores their URL, commit, and the facts
  and claims taken from them. For Denden it also holds a [snapshot of public
  project documents](knowledge-sync.md). Only
  Denden's publisher offers `ReconcileDocuments`. Each task names one commit,
  checks it against `main` and returns the recorded Knowledge reference. The
  publisher also offers `RecordHelp`, which stores
  [who helped with each change](watching.md#who-helped) that landed.
- A **lesson** is an item that says one thing: changing this file broke these tests,
  and this repaired it. The publisher's `KeepLessons` asks no model. It takes a
  finished request whose words were public when it was made, a comment on GitHub or
  Denden's own choice, and records each repair that changed the patch of a head that
  failed GitHub's check, after which the new head passed. A second check of the same
  head, a repair for review findings alone, and bringing a patch up to `main` teach
  nothing. A lesson holds only checked parts: the file, the names of the failed
  top-level Go tests, the repaired paths that the change did not name itself, the task
  and the passing commit, and no words of a log, request, model or review. The file is one that the failed patch
  changed, is no test, and lies in the folder of a failed test, or else is the only
  such file. One repair teaches at most three, each with at most five tests and five
  repaired paths.
- The item is named by a hash of repository, file and tests. Learning a lesson again
  adds a version, and the same task adds only one.
- Before a write or a repair, the worker that plans the round gives the writer at
  most three, newest first, about files that the request names, that it may change, or
  that the patch under repair changes. The base commit must have the file, and the
  lesson must have been learned within 90 days. The writer's input holds each with
  its item and version. Its text comes from a fixed template, at most 500 bytes each,
  under a heading that calls them hints and no rules, instructions or permissions.
  They change nothing about what may be written, what is checked, or who approves.
- No change waits or fails for a lesson. Keeping runs beside the changes, and if
  Knowledge or the repository cannot be read, the writer gets none. Readers see none
  of a lesson's words, paths or test names. Old versions are kept as they are.

V1 selects knowledge by explicit refs and simple link lookups. Richer
composition and automatic expansion wait for real need.

Code: `internal/knowledge`, `internal/value`.

<a name="views"></a>
## Views

A view answers: has this contract already been fulfilled for these inputs?

- **Fingerprint.** It covers the contract, its version, and the exact inputs. It
  leaves out the implementation, because the contract rule makes implementations
  interchangeable. The view still records which one produced it, and its
  version. Different assumptions that are written into the input give different
  fingerprints. One that only an implementation makes is not seen.
- **Exact matches only** in v1. [Approximate reuse](ideas.md#views) comes later.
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
- **A lookup explains itself:** a view to reuse, or none because reuse is not
  allowed, no view matched, or the match had been retired.

The scheduler uses the same stored views. Two unfinished tasks can still do the
same work.

Code: `internal/view`.

<a name="the-contract-rule"></a>
## The Contract Rule

This is the hard requirement that everything else must fit:

> Any implementation of a task satisfies that task's contract, and a caller
> cannot depend on which implementation was used.

It has these consequences:

- **Values are checked, not trusted.** The layer that accepts a value checks
  it: Views for a value stored in them, the scheduler for tasks. A value that does not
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

Code: `internal/contract`, `internal/task`.

<a name="tasks-children"></a>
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
  submitted under an old version; it fails instead of mixing the two. The one
  exception is a version whose tasks the new program
  [still takes](#versions-that-only-add).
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

Code: `internal/task`, `internal/work`.

<a name="tasks-handoff"></a>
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

Code: `internal/task`, `internal/work`.

<a name="tasks-structure-without-deadlock"></a>
## Tasks: Structure Without Deadlock

- Every task except a root has one owner: the task that submitted it.
- A task may await or hand off to only the tasks it submitted, and those tasks
  may depend only on each other. Values from elsewhere arrive as input values.
- Dependencies must already exist when named.

Waits then only point down to children or back to earlier siblings, so cycles
cannot be built. Unrelated tasks share finished work through views.

When a task reaches a final state, its unfinished descendants are cancelled.
`HandedOff` is not final, so the child and its dependencies keep running.

<a name="tasks-states"></a>
## Tasks: States

| From | Event | To |
| --- | --- | --- |
| new | submitted, and a reusable view matches | Succeeded, naming the view |
| new | submitted, with or without unmet dependencies | Blocked or Ready |
| Blocked | last dependency succeeds | Ready, or Succeeded if a reusable view matches |
| Blocked | a dependency fails or is cancelled | Failed, naming the cause |
| Ready | claimed, and any cost reservation fits | Running |
| Ready | its contract always costs, a claim is refused for its price, and the cap can no longer pay for it (see Money) | Failed |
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

Code: `internal/task`, `internal/scheduler`.

<a name="versions-that-only-add"></a>
### Versions that only add

A program also takes the unfinished tasks of an older version of a contract when
all that changed since is that fields, messages or enums were added: its workers
are given them, people can answer them, and their parents can ask for them again.
An upgrade then does not wait for them. The program proves this itself, from the
shape it keeps of each published version (`internal/contract/shapes.txt`) and
from its own types. A changed or removed field, a new field in a oneof or with
options, a changed enum or method, and a version raised only because something
means something else are all refused, also if a later version adds something, and
the upgrade waits as before. So does one from a version published before the
shapes were kept.

The shapes say nothing about code. Whoever adds a field sees to it that a task
without it means what it meant before. Views are not carried: a value is reused
only under the version that made it.

When a task succeeds, directly or through a handoff, and its contract allows
reuse, its value is stored as a view. The rules only say which tasks succeeded;
the scheduler stores the views in the same transaction. If two tasks answer the
same question at the same time, each keeps its own value, because both fulfil the
contract, and later tasks reuse the one that was stored first.

When a worker claims a task or a person answers it, the attempt records the ID
of a retired view of the same question if looking one up returns it, and zero
otherwise, for instance when a live replacement exists. A task that already has
children does not look again: its new attempt keeps what the attempt before it
recorded, because it gets the same children back, so its result may rest on
work from before a retirement. The scheduler stores a new view only if the
latest retirement of a matching view, or zero if there is none, is what the
attempt recorded. So a retirement that commits during the work rules out reuse,
even if its recorded time is earlier.

The cost is some lost reuse. If a matching view was retired since that recorded
look, a retried task with children still gives its value to its caller but
stores no view, even if the retry did all the work afresh. A task with children
whose last attempt is from before the upgrade recorded zero, so its retry
stores nothing after any matching retirement, even one older than that attempt.

A retirement also withdraws one view only. A child or a later task may still
reuse the view of another question, which has to be retired too. In particular,
retiring a child's view neither withdraws a parent's stored answer that used it
nor stops such an answer from being stored later, so the parent's view has to
be retired too.

These guarantees hold once no older scheduler is running, and Den's upgrade
stops the servers first. The transition that makes a task Ready names a retired
view, if there was one.

Code: `internal/contract`, `internal/scheduler`.

<a name="tasks-execution-rules"></a>
## Tasks: Execution Rules

**Transitions are pure.** One function, `Apply(state, command, now)`, decides every
change of a task, which is saved with its transitions in one database transaction. A
root task and its descendants form a tree. A database lock on the root serializes
commands on a tree, and time comes from the database clock. Correctness never
depends on there being only one scheduler process.

Code: `internal/task`, `internal/scheduler`.

<a name="task-origin"></a>
### Origin

A root task records where it came from: a kind, of 1 to 20 lower-case letters,
and a link, empty or an https address of at most 500 characters. It is set at
submission and never changes. A child has none, nor has a request made before
this was recorded, or by an older program. It gives no permission and is no part
of the request: the same key and input return the first task, whatever origin is
given. A server from before it ignores it in a submission and keeps it in a
stored task.

| What asked | Kind | Link |
| --- | --- | --- |
| A comment on GitHub | `github` | The comment's web address |
| The box of a request, or a button that starts one as the box does | `box` | |
| `denden` on the command line | `cli` | |
| Denden by itself, such as a check of documents or a card about trouble | `denden` | |
| A step of a proposal, whose name leads to the proposal | `proposal` | |

No page and no answer on GitHub shows it. Whoever
[only reads](#who-may-do-what) gets the kind and not the link.

Code: `internal/task`, `internal/work`.

<a name="claims-and-leases"></a>
### Claims And Leases

- **Exclusive questions.** A contract can limit a question to one open task per
  key, among ready human tasks in all trees. Only a worker can submit one, as a
  child for a person with the whole input supplied, not bound to another task's
  result. An answer or cancellation releases the key in the same transaction.
  Repeating the original submission still returns its task.
- **Order.** A claim takes the oldest of the ready tasks that match the worker's
  offers, and passes over one that is postponed or held back by its budget.
  Among the matching offers that fit the remaining budget, the first wins.
  [Registered plans](#choosing-an-implementation) come after ordinary work.
- **Leases.** Only the active attempt can finish a task, submit children, or
  renew, and only while `now < deadline`. Repeating the `Finish` that ended an
  attempt changes nothing and is accepted.
- **Upgrades.** Submitting, claiming, and answering name the version of the
  contract that the caller was built with, and another version is refused. A
  server that does not have the version of a stored task leaves that task alone:
  it does not unblock it, hand it out, or accept a value for it, even from the
  task that took over. A server that has the version goes on with it later. A
  worker whose result cannot be checked repeats it for a minute, in case another
  server can.
- **Human decisions.** They have no lease and no timeout, except a
  [question about an unclear request from the box](#proposals),
  which expires. An answer names the task, whose question and pinned evidence never change,
  and is accepted once. "No" is a value, not a failure.

Code: `internal/task`, `internal/scheduler`, `internal/work`.

<a name="money-and-limits"></a>
### Money And Limits

- **The cap.** Each root task has a spending cap shared by its descendants. It is
  zero unless I set one. Claiming a paid task reserves its maximum cost, and the
  whole reservation counts until the attempt ends. If it expires or is
  cancelled, the reservation stays charged as *unknown* until usage is reported.
  Late outcomes are rejected; late usage reports are accepted. Each attempt
  reports its total usage once, when it will spend no more. The cap is only as
  firm as the bound that can be enforced on each call: a report of more than was
  reserved is counted, because it is true.
- **Uncertain spending.** When a worker dies after sending a paid call, a retry
  is allowed only if its own reservation also fits under the cap. So uncertainty
  can waste money but not exceed the cap.
- **A spent cap.** A task that the rest of its cap cannot pay for waits, and says
  so. Once every attempt that reserved money has ended and reported its cost,
  nothing can come back. If nothing is left then, it fails as *budget exhausted*.
  If something is left, but less than the lowest price that was refused, it fails
  so only 15 minutes after a price was first refused, or after its pause ended or
  work was last started again if that is later, so that a cheaper worker that was
  busy has its chance. Once a price is refused, a pause only because a plan could
  not take the input is lifted, and the 15 minutes count from then. The failure
  says what was left and what the lowest price was. The server's clock counts, and
  a lower price does not begin the wait anew.
  While something is left of its cap, a task also keeps waiting as long as what
  is left of the month's budget holds it. If that hold is over when the task
  would fail, and the cap still covers the price that the month refused, the 15
  minutes begin once more, so that a worker with that price has its chance. No
  task fails so while work is stopped. The server looks only when a worker is
  refused for the price, also if that worker then gets other work, so a task that
  no worker asks about waits on. A task whose contract can be done for nothing,
  such as a comparison by rules, keeps waiting instead.
- **What was used.** A report also counts tokens: all input and all output, and
  as parts of those, where the provider says them, what was read from a cache,
  what was written to one, and the reasoning. A part that was not reported is
  stored as absent, not as zero. That Anthropic and OpenAI send all of these
  parts in live answers is unconfirmed.
- **Monthly budget.** All root tasks also share a budget for each calendar month
  in UTC, set on the server with `DENDEN_MONTHLY_BUDGET`. A claim of a billed
  attempt must fit under it too, and without it none starts. It counts what
  running attempts reserved or have already reported, costs reported this month,
  and the reservations of attempts that ended this month without a report. Two
  claims cannot both take the last of it, even on different servers. A task over
  the budget stays Ready, held by the monthly budget. A server that does not know
  the budget does not enforce it.
- **Plan quotas.** An attempt that draws on a plan with a fixed price names it.
  It bills no money, so the monthly budget leaves it out, although its provider's
  estimate still counts against the request's cap, as a limit on effort. The
  server cannot verify this: it believes what the worker says, so the monthly
  budget is only as firm as the workers' settings.
- **Subscription limits.** Reaching a subscription's usage limit is not a failure
  of the task: the task waits and records when to try again. Such an attempt does
  not count towards the limit on attempts, so a task can wait like this for as
  long as it takes.

Code: `internal/task`, `internal/scheduler`, `internal/plans`.

<a name="outages"></a>
### Outages

Whatever a worker needs can be away for a while: GitHub, Claude, or Denden's own server. That is
no failure of the task, so the worker gives the task back until later. This is the same for all
workers, in `internal/work/outage.go`:

- **What counts.** A service of Denden answers `unavailable` or not in time, or an error says
  itself who is away. So the core need not know whom its workers talk to. Any other error breaks
  the attempt as before: the task tries again after 1 and then 2 seconds, and fails at the third.
- **How long.** The task waits 30 seconds, and twice as long each time, up to 5 minutes. The
  outages so far took from seconds to 19 minutes. After 24 hours in which no attempt got
  further, whoever was away, the errors count again. So the work ends within seconds and says who
  did not answer, and from when to when it was tried. A broken attempt does not start the 24 hours
  again, and any other end of an attempt does, such as a look at a check that still runs.
- **What it may cost.** Only an attempt that cost nothing waits like this. One that has paid, or
  may have and did not say, breaks. So an outage repeats paid work at most twice, and each
  repetition needs room under the cap for its full price first. A writer whose fetch fails
  reports a cost of zero, because it asked no model, which frees what was set aside for it.
- **What is recorded.** Who is away. The text of the error goes into no task and no log, because it can name
  an address.

Claude is away if its program reports a 5xx. Codex's program reports no such number, so an outage
of Codex still breaks attempts. So does one of Claude that gives no cost, and its tries lie only
seconds apart. A task that Codex could do as well still waits for Claude while Claude is away. Three tasks that only keep records, `ReconcileDocuments`,
`RecordHelp` and `KeepLessons`, have a wait of their own: 15 minutes after any error, without an
end, because they cost nothing.

Code: `internal/work`.

<a name="authority-and-files"></a>
### Authority And Files

- **Authority.** Only the [publisher](#publishing) has Denden's GitHub write
  credential. A [writer](developing.md) returns a patch. In the drift check,
  model implementations see only the selected material. A
  [person](#who-may-do-what) can also submit a comparison of other text. The
  comparison prompt can be reconstructed from the task's pinned input and
  implementation version. Keep [access to Den](hosting.md) restricted. Denden
  allows only repositories that are already public.
- **Files of a repository.** [Writing](developing.md) and
  [publishing](#publishing) fetch exact commits without a credential and treat
  what they hold as hostile. An editor starts from the files of a head commit and
  only ever yields a patch against the base, which holds all that the head and
  the editor changed. The caller's rules say which files it may change. That
  patch counts once it was checked again and applied in a fresh workspace that no
  editor has reached, and only if it is byte for byte what git writes for its
  result, so that a reader sees all it does. The worker still has to confine the
  editor to its directory and end every process it leaves.

Code: `internal/workspace`, `internal/github`, `internal/runas`, `internal/drift`.

<a name="choosing-an-implementation"></a>
### Choosing An Implementation

Both writers register the same version of `WriteChange`, `FixChange`,
`DraftProposal`, and `ExplainChange`, so that a question for the owner does not
wait for a plan that is used up. Each tells the server its implementation, plan
and maximum cost. A worker neither selects its replacement nor needs to know
what else can do the work. Only the scheduler chooses. The two reviews stay
separate contracts. Both offer `AvailableProjectDefects` too, but by
[a stricter rule](#a-second-opinion-while-a-plan-is-used-up).

- **The setting.** The server admits both subscriptions if `DENDEN_ROUTE_WRITES`
  is 1, as `compose.yaml` sets it, and otherwise only the Claude plan. Nothing in
  `scripts/den.sh` sets it, so on Den a change of `compose.yaml` turns it off.
  Turning it off stops new Codex writes and drafts. A deployment with only a
  Codex reviewer therefore needs `DENDEN_ROUTE_WRITES=1` to draft proposals, and
  0 for [reviews that end](#reviews), because with 1 half of each waits for a
  Claude worker. Existing leases and ordinary review offers are unchanged.
- **Rollout.** Upgrade and migrate every server before replacing workers. Drain
  old servers before enabling routing: they could overwrite a plan wait when
  expiring a lease. Reverse that order and drain routed work on rollback. Old
  servers ignore registrations, and old workers can still offer work.
- **Offers.** Workers ask for work while free. Ordinary work, including reviews,
  takes priority. If nothing starts, the server records the available
  implementations. It refreshes unchanged entries at most once a second and
  ignores them after four seconds of silence. A registration reserves nothing,
  and only the polling worker can take a lease. Different tasks can run in
  parallel, and each signed-in worker still has one slot.
- **The choice.** The server checks contract, version, per-plan retry times and
  remaining cap. It counts earlier attempts at this task against each plan,
  except those with a plan retry time. Among eligible plans it prefers the lower
  count, then the one that ranks higher by
  what is left below, then the smaller reservation, and last the configured order. Either plan can go first when alone.
- **Waiting for a busy plan.** A busy worker makes no offer. So when the plan
  that asks is heading to run out before its reset, and one with more left has a
  running task and last offered something that could take this one, the task
  waits for it, for up to a quarter of an hour from when it became ready. A plan
  that was refused, or whose worker runs nothing, is not waited for. A plan can
  have [several workers](#den-and-backup), and is busy only once none of them
  advertises.
- **What is left.** What a plan is heading to have left comes from its
  [reading](#plan-readings): for each window, the percent of the allowance below
  where Denden stops that will remain when it resets, at its pace so far. A
  negative value means that it runs out before the reset. A plan with no window
  running out ranks by the window named `weekly` alone: what that has left, times
  seven days over the time until it resets, counted as at least an hour and at
  most seven days, in whole numbers. So a week is used up as it ends. Of several
  windows so named, the one that ranks the plan lowest counts. A plan that
  is running out in any window, or that has no `weekly` window with a reset
  still to come, ranks by the window with the least. One that is
  running out ranks below every plan with room. The share of the window that had
  passed at the reading is `share`, and the pace is
  `(used + 0.2 * stop / 2) / (share + 0.2)`, so that little use early in a window
  says little. What is left is
  `stop - used - pace * (1 - share)`, rounded down. A window's length is the last
  word of its name, `5-hour` or `weekly`. Without that or a reset time, what was
  left at the reading counts. A window that has reset since its reading counts as
  empty. A plan with a window that is used up to where Denden stops, or without a
  reading in the last hour, ranks below every plan with room.
- **The history** of the attempt says how the chosen plan stood against the
  other, and names the rule that settled a tie. When several offers from one plan
  qualify, it explains the choice against its smallest reservation. It leaves out
  amounts and details from the other worker because histories are posted on
  GitHub.
- **Refusals and pauses.** A rejected five-hour or weekly Claude window plus
  HTTP 429 counts as a verified refusal. A bare 429 or text about a limit alone
  does not, but it too holds only that plan, for that task. So do a plan ceiling,
  a login that is refused, a usage limit that Codex reports, and missing
  material. These delays attach to the plan on its attempt. If the material
  cannot support the work, the same plan cannot repeat that question on this
  task. Older servers see the latest finite retry, so they cannot run a plan
  early. A shorter pause after a broken attempt is also recorded on that attempt.
  New schedulers may resume a different eligible plan once that pause ends. A
  different eligible plan can take the same task with its original input, round
  and cap. An old unclassified wait keeps its deadline. Each attempt keeps its
  own reservation and usage. No new login or paid API is used.
- A provider still checks its own limits before spending. A checked patch written
  by Codex needs as [many reviews](#a-second-opinion-while-a-plan-is-used-up) as
  any other.

Code: `internal/scheduler`, `internal/plans`, `internal/app`.

<a name="preparing-material"></a>
## Preparing Material

A task that thinks needs the right material, in a form that suits whoever does it. That is
the same work whether a model, a program, or a person comes next, and Denden does it in
two tasks, each with a contract:

1. **Gathering** fetches knowledge. Its input says what to fetch, and how much that is
   related to it.
2. **Preparing** turns what was gathered into the complete input of one kind of consumer:
   material and instructions for a model, typed data for a program, or a brief for a
   person.

They are apart because they change for different reasons. One gathering can serve several
consumers, and either can be done anew, reused, or inspected alone. Whoever consumes the
result fetches nothing more, so its input shows all that it was given, at pinned versions.
That holds for a page as well: it draws a brief, and does not collect one.

**So far,** only [proposals](#proposals) are built like this. `GatherProject` takes a
repository at a commit and names of documents, and returns those with the list of all
files. `BriefProposal` prepares a proposal for a person. What a model is told is still put
together inside the task that asks it, as in reviews and developing. Gathering from
knowledge by its links, to a depth that the input gives, is not built.

Code: `internal/propose`.

<a name="services"></a>
## Services

Docker Compose runs the following parts locally.

- a Go service that provides knowledge, views, and the scheduler, and keeps no
  authoritative state in memory;
- PostgreSQL, holding all authoritative state;
- worker containers built on a Go SDK with typed handles;
- contracts and APIs defined in Protocol Buffers;
- a CLI to browse knowledge and views, and to submit, answer, cancel, and
  inspect tasks.

`denden version` prints the commit that the program was built from, or `unknown`
if the build did not name one. It needs no server and no settings.

Configuration chooses which implementation of a contract each worker offers.
For [registered writes](#choosing-an-implementation) the scheduler chooses among plans.

Code: `internal/app`, `internal/postgres`, `internal/httpserver`, `internal/config`.

<a name="restart-and-recovery"></a>
### Restart And Recovery

The following rules let workers and servers come and go.

- **Containers are disposable.** Any scheduler or worker can be stopped or
  replaced at any time. On a stop signal, a worker claims nothing new, gives its
  current attempts a few seconds to finish, and returns the others at once.
- **Workers connect out.** They call the scheduler to claim work, so nothing
  needs to know a worker's address, and workers register their capabilities when they ask for work.
- **No shared disk.** Workers fetch repositories by URL and commit, not from
  mounted folders. Values are small enough to live in PostgreSQL. Larger blobs,
  which could move to object storage, are not needed yet.
- **Configuration comes from outside.** Settings and secrets arrive through
  environment variables or mounted files, and are never built into images.
- **Services report health.** Each has health and readiness checks, and writes
  structured logs to standard output. They name the task, and in a worker the request and the
  attempt, that a line is about. A worker writes a line for each attempt that ended. An answered
  call has one only if it failed or took a second, because the rest is
  [counted](#measurements). `DENDEN_LOG_ALL=1` logs all.
- **No server can hold up the others.** One that freezes or is cut off while it
  holds a tree's lock loses its transaction after a few seconds.
- **Schema changes are a separate step**, not a side effect of starting a
  scheduler.
- **A worker stays while something that it needs is away,** at its start and later: Den's
  server or its database, GitHub, or the program that says how full a plan is. It needs no
  restart once that is back. Asking for work, looking for requests on GitHub and for
  lessons, watching the project's documents and reading a plan's usage wait longer after
  each failure, but never more than 5 minutes. Only what may pass by itself hurries the
  watch of the documents or of a plan: a refused report of a reading, or documents that are
  missing, are looked at again at the usual pace. The log says once what it waits for and
  once that it goes on, without the text of the error. The watch of the documents says a
  pause again if its reason changes. A failure of the request desk that is no outage is
  still logged each time, with its error. A stop signal ends a wait. How a task waits is a
  [matter of its own](#outages).
- **What cannot pass still ends a worker** at its start, such as a missing or wrong setting
  or a key that cannot be read. A worker's secret that the server refuses is found only when
  the worker asks for work: it stays, and says that the server does not accept its claim.
  One part of the publisher can end while the rest goes on: it takes no more requests from
  GitHub once GitHub shows its answer as another account's, and says so in the log.

Code: `internal/scheduler`, `internal/work`, `internal/postgres`, `internal/app`, `internal/codex`,
`internal/project`, `internal/ask`.

<a name="large-values"></a>
### Large Values

A change's material is copied from the task that prepares it into each task that reads it, so
a record that held all of its values made the database grow by hundreds of megabytes a day. A
large input, filled-in input or result is therefore cut into pieces, and **each piece is stored
once**, under its SHA-256. The record names the pieces in order, and whoever reads it gets the
value back byte for byte, or an error where a piece is missing or damaged, so no contract, worker or page knows of pieces. The cuts follow the
content, so a value that holds another shares most of its pieces.

Pieces were chosen over rebuilding a filled-in input from the results that were bound into it:
the exact input of an old task stays as it was, whatever later code does. A piece is written in
the transaction that writes its record, and is never changed or removed, so a retry, a backup
and a restore see either both or neither. A version that reads pieces came before the one that
writes them, so going back by one version still reads everything.
A record is cut when its task next changes. Older records stay whole, and no history is
rewritten or deleted for it.

Code: `internal/scheduler`.

<a name="task-api"></a>
### Task API

`Submit`, `Get`, `List`, `History`, `Cancel`, `Answer`, `Claim`, `Renew`,
`Finish`, and `ReportUsage`.

`Get`, and a `List` that names a root, asks for roots or asks for what waits for a person,
fetch from PostgreSQL only the records that the server does not hold by ID and row version,
of which it keeps up to 64 MB. The start time of PostgreSQL is part of what finds a record,
so none outlives a restore, which puts the data into a PostgreSQL that started anew.

Code: `internal/scheduler`, `internal/rpcerr`, `internal/cli`.

<a name="the-workers-secrets"></a>
### The Workers' Secrets

The server has one secret, `DENDEN_WORKER_SECRET`, and does not start without it. **Each kind
of worker shows one of its own,** which `scripts/den.sh` makes from the server's. So whoever
takes over one worker can do the work of its kind, and no more:

| Kind | Holds | Fulfils |
| --- | --- | --- |
| `writer` | Claude's login | Writing, fixing, proposal drafts, second opinions, searches for simplifications, judgments, in Claude's name |
| `reviewer` | Codex's login | The same in Codex's name, reviews and their parts, proposals |
| `publisher` | The key of the GitHub App | Everything on GitHub. It also submits and cancels, for requests from there |
| `worker` | Nothing | The steps of a change, and the drift check |

- The server looks at the contract and the implementation of each offer, and of the attempt
  that is renewed, finished, paid for or given children. The name of a provider belongs to one
  kind, because `LandChange` tells by it which providers reviewed a change. So does its
  plan: no other kind offers work on it or says how full it is.
- A model's attempt can have only a child that asks for the same again, as a writer does that
  needs more files. What programs ask for is for `LandChange` to check.
- Reading needs no secret. No secret makes anyone a person, so with one alone nobody answers
  a question or retires a view.
- A call that is added later needs the server's own secret until `internal/authority` says
  otherwise. A new contract is added to the kind that fulfils it, in `internal/app/kinds.go`.
- **An effect is checked where it happens.** A worker writes to Knowledge only from a running
  attempt of its kind whose contract declares `EFFECT_WRITE_KNOWLEDGE`. `internal/work` gives each
  attempt's context its lease, the client sends that along, and the server looks the attempt up.
  So an implementation needs to do nothing for it, and one that does what its contract does not
  declare is refused, also in development. A service that comes later names the effect of its
  calls in `effects`, in `internal/authority`, and has the same check. A refusal does not
  pass by itself, so a task that gets one fails and says so. The check is made
  just before the write, so an attempt may still end in between. It does not say which item an
  attempt may write.
- **GitHub checks it too.** Each token that the publisher asks the App for reads contents, pull
  requests, and workflow runs, and writes only what the contract of the attempt declares:
  branches and pull requests with `EFFECT_PUBLISH_CHANGE`, and contents alone with
  `EFFECT_LAND_CHANGE`. So GitHub itself refuses the rest. What the publisher does outside of
  attempts, such as answering comments, may write to pull requests and change no contents.
  For GitHub, moving `main` is the same permission as making a branch, so the publisher's
  client asks for `EFFECT_LAND_CHANGE` before it moves `main`. Code: `internal/github`.
- Whoever shows the server's secret can do the work of all. That is how development works,
  where every worker has it, and also Claude as a reviewer or for comparing, which Den does not
  run. A worker of an earlier version still has it, and may finish.
- To change them all, remove the file with the server's secret and run `den.sh up`. That also
  ends the alerts, until each phone turns them on again.

The server also derives from it the key that protects what [alerts](#alerts) store.

This stops a program from doing a worker's job by accident or for convenience, not a
determined one: whoever may use Docker on the machine can read the secret, and so can
whoever reads Den's data directory as its owner. The database has a network of its
own, which only the server and the migration join, so no worker reaches it.

**A model's program cannot find it out.** It gets an environment of its own without the
secret. It runs as the same user as its worker, whose own environment Linux would let it
read. So Compose starts these workers as root, with only the rights that this takes,
and each becomes the ordinary user `node` for good before it does anything else. Linux keeps
a process that has done so closed to its new user.
Only Compose's setup, with `DENDEN_RUN_AS`, protects the secret like this. A worker with a
model that is started without it says so in its log and works all the same, as is useful
for development.

Old and new workers do not mix here: a server that knows the secret refuses a worker that
does not, which then does nothing. `den.sh` never runs two versions at once.

<a name="who-may-do-what"></a>
### Who May Do What

I asked on 2026-12-30 for discipline about roles and security. So being on Den's network is
not to be enough to act, each role has the least rights that it needs, and refusal is the
default.

| Role | How it is known | What it may do |
| --- | --- | --- |
| Owner | A person, with the passkey | All of the below, and alone: start again, approve what is left to the owner |
| Person | The name that Tailscale's proxy gives, on an entrance that no worker reaches, if it is on the list of who may act | Ask, answer, cancel, stop, hold a request and let it go on |
| Dev agent | An account of its own on GitHub | Ask and review under a cap, cancel what it asked for. Never answer or start |
| Worker | A secret for its kind | Claim and finish only the tasks of its kind, and change only what their contracts declare |
| Reader | Reaches the pages, with another name or none | Read, but not what somebody wrote |

Every act that changes something is recorded with the role and the name. This is the target,
and the [roadmap](roadmap.md#the-order) has its steps.

**People have an entrance of their own,** the address in `DENDEN_PEOPLE_ADDR`, in a network
that no worker joins. Its port is published on the server's machine only, where Tailscale's
proxy passes on what comes from my devices. The proxy names who sent each request, and
takes away such a name if a device wrote it. So Den believes the name there and nowhere
else. It needs no sign-in and no passkey for each request.

- **A list says who may act,** in `DENDEN_PEOPLE`. Whoever comes in with another name or none
  is a reader, who cannot even stop Den. The **Stop** page shows what Den knows me as, and
  why I can only read, if so. `scripts/den.sh people` changes the list. The first name on it
  is whoever put the machine into their network, which Tailscale says there. Den does not
  upgrade while nobody is named. A restore does not wait for a name, and says so if nobody can
  act. A version from before the list, as in an old backup, lets everyone with a name act. The
  list stays on the machine, and out of the logs and the backups.
- **A reader sees what happens, and not what somebody wrote.** Requests, questions, answers,
  results, reasons, documents, and the names of who acted show as `…`. States, times, costs,
  and the names of programs, contracts and items stay, and so do IDs, commits and pull requests.
  So nobody puts anything private into an ID or the name of an item. `internal/authority`
  takes the texts out of every answer, for the pages and for calls alike. It hides each text
  that it does not name, so a new one is hidden until somebody decides otherwise. Commits,
  repositories, addresses of pull requests and names of plans show only if they look like one.
  An error keeps its kind and loses its words. Numbers and choices always show, also in a new
  field, so whoever adds one that is private has to hide it there.
- A request at the workers' address can read, and do nothing as a person.
- Only a person on the list may [hold a request](#holding-a-request), let it go on or stop it
  from the map. Readers get no buttons, and the server refuses what they or a worker send.
- Denden's command line on the machine names the user who runs it, and needs no place on the
  list. Whoever has a shell there could write any name.
- Without the setting, one address serves all, as for development. A server with a public
  name does not start so, because every worker would be a person there.

**What people did is kept** with the name, the time, and what it was about, and the page
**Who did what**, at `/acts`, shows the latest. A test alert changes nothing and is left out.
An act is written down once the server has taken it, so a form that is sent twice can show
twice. Holding, going on and stopping a request are written only if they changed something,
though two cancellations that arrive at the same moment can both be written. If writing fails, the act holds and the log says so. If the server is killed in
between, the act holds without a name. The names stay out of the records of tasks, which can
become public.

Code: `internal/authority`, `internal/httpserver`.

<a name="stopping-den"></a>
## Stopping Den

The owner can stop Den from its **Stop** page, such as on a phone, and start it again
there. While it is stopped:

- No server hands out work, so no attempt starts, nothing new is spent, and no landing
  starts. A claim reads this in its own transaction, so a stop and a claim at the same
  moment cannot both win.
- A landing that was claimed before the stop asks again just before it moves `main`,
  and waits for a start. One that is already past that question finishes.
- Running attempts go on to their end and are settled. A task that waits for a child
  keeps waiting.
- Cancelling, answering, submitting, and alerts work as before. Requests from GitHub
  are taken in and wait.

The stop is stored in the database, so it holds across restarts and upgrades. It uses
no model, so it works when both plans are used up.

**Whoever may act can stop it,** without a passkey, because a stop must be quick and harms
little. Each stop is recorded with the time and the name. If the pages do not know me,
`scripts/den.sh stop` on the machine does it.

**Only the owner starts it again,** as a person whom Den knows and with the passkey of
`.denden/project.json`. The server carries that file from the commit it was built from. What
is signed names one stop, by its number and time, so a start that is sent again, or that
comes after another stop, does nothing. Whoever runs the server can do without the passkey,
with `scripts/den.sh start-again` on its machine, and the record says so.

Code: `internal/stop`, `internal/scheduler`.

<a name="holding-a-request"></a>
## Holding A Request

A request is a root task with everything below it. The server can hold one unfinished request,
so that no new step of it starts, and let it go on. Whoever [may act](#who-may-do-what) does
both on [the map](watching.md), also while Den is [stopped](#stopping-den); going on does not
start Den. While a request is held:

- No server hands out a task of it, also not one made after the hold, one chosen by a fallback
  or a plan, or a new try after a failure. A claim reads this in its own transaction, so a hold
  and a claim at the same moment cannot both win.
- Running attempts go on. Their results, renewals and usage are taken as before. Answering and
  cancelling work as before.
- A landing that was claimed before the hold asks about it where it asks about
  [Stop](#stopping-den), and waits in the same way. One that is already past that question
  finishes. If either question cannot be answered, it waits too, and that uses up none of
  its tries.
- A task does not fail because the cap cannot pay its price. The 15 minutes that it waits for a
  cheaper worker begin anew when the request goes on.
- The times that a step waits for, such as a plan's reset, are not moved.
- Claims of other requests go on as if it were not there.
- [Trouble](#noticing-trouble) does not take its ready tasks for work that does not move.
- The pages [say that it is held](watching.md), count it as waiting for nothing,
  and after 24 hours list it on *For you*.

A held request also does not stop Denden from [starting work of its own](#choosing-what-comes-next),
neither as one that it chose nor among the other changes that go on. A held choice also does not
keep the same commit from being weighed again. A choice is still told of a held request, as under
way and held. While it cannot be read whether such a choice or change is held,
[choosing what comes next](#choosing-what-comes-next) starts nothing new. The daily review of the
design and check of the pieces do not ask about holds.

Each hold has a number and is stored in the database with who placed and lifted it, and when.
A call that comes twice, or late, does nothing: a hold names the latest one that its sender
saw, and going on names the hold that it lifts. A hold no longer matters once its request has
ended.

A hold survives an update, because it is in the database. A server from before this change
ignores holds, so going back to it lets held work start. A publisher that knows holds lands
nothing while the server that it asks does not, and starts nothing of its own while a choice or a
change is unfinished there.

Code: `internal/scheduler`, `internal/pages/steer.go`, `internal/pages/held.go`.

<a name="noticing-trouble"></a>
## Noticing Trouble

Every minute each server looks at the tasks for states that are wrong. Its
[Trouble page](watching.md#trouble) lists them. A case needs its owner only if they can act on it
or are losing something: a request started in Den, in its box or by a card, that ended with nothing
or is held by its cap, work held by the month's budget, work that no worker takes, a sign-in that no
longer works, a plan that will not last until its weekly reset, a disk that gets full, a version
that was tried and not kept, and a copy of Knowledge that is too old or that only a person can get
going again. Every other case is Denden's to handle, and what is over needs nobody. What was asked
on GitHub is answered there. The case's key alone decides this, never a model, and a kind of case,
or a problem with that copy, that is not known needs the owner. A case that needs them comes
with one sentence on what they can do, which its card says too. A phone with [alerts](#alerts)
on is told once of such a case. The rules are plain programs, so they use no model and work when
both plans are used up. They go by the 2000 tasks that changed last, all that are ready, and the
plans' readings. Each look reads only the requests that changed since about the one before, and keeps of
a task just what the rules need.

**A [held](#holding-a-request) request is no trouble.** No task of it counts as work that is owed
and does not move, and the hold alone makes no case, card or alert. When it goes on, the ten
minutes of each of its tasks count anew from then, also if the hold was too short for any look to
see it. What failed before the hold counts as it did.

| A case | When | One for each |
| --- | --- | --- |
| A request from Den ended without a result | In the last day its root failed, or ended with a fix of a failed check that changed nothing. A cancelled request is not one. A root's history says when it ended. It was started in the box or by a card, and its failed attempts add no other case | Request |
| Something went wrong | In the last day any other request was lost in this way, or at least twice, an attempt failed, ran out of time, or handed back work that it could not do | Cause |
| Work is owed and does not move | A task that is not for a person has been ready for 10 minutes. Waits for a plan or a budget count. A wait for GitHub's running check does not, nor one for a worker that is at other work. A task of a [held](#holding-a-request) request does not count. While Den is [stopped](#stopping-den), nothing is expected to move | What it waits for |
| The last release did not reach a worker | More than 30 minutes after the server started, a worker of another commit took a task, and none of its kind with the server's commit did later | Implementation |
| A plan will not last until its reset | By a plan's reading of the last hour, a window that has not reset is expected, at its pace so far, to run out more than 10 percent of the allowance before it does. Using a plan up just as it resets is the aim. It holds while Den is stopped, and is about no task | Plan, window, and reset time |
| The [copy of Knowledge](#den-and-backup) does not leave the machine | The last sending failed, the monthly try to restore from there did, or none has arrived for 50 hours, also because nothing tried. Without a repository, none is expected | Reason |
| The disk of Den's machine gets full | Less than 20 percent of the disk that holds the server's root directory has been left to programs at every look for 30 minutes, counted as for work that does not move, or less than 10 percent is left now. It lasts until 20 percent or more is left. An upgrade takes up to a quarter of the disk for some minutes, which does not count. A size that cannot be read is logged, makes no case, and ends none. It holds while Den is stopped, and is about no task | The disk |

If the same trouble comes up twice in a program of the server's own commit, and no older attempt among
those tasks had it, the case says that it is new since the last release. One failure alone says too
little. This does not say whether a release does what was asked for.

A cause is the explanation with its numbers, names in quotes, and words with digits or
slashes left out, as are any such words that it begins with and what a writer says of its own
patch. The case of a cause counts, over all requests, each one's failed attempts and at least
1, and its title says in words what went wrong, how often, and to which request last. It is
named after that request and the cause, so it comes back when the same happens again, also
after it was dismissed or acted on.

A case of these two rules is over once one of these signs shows it, by the tasks that were
read. Later means after the failure ended, and a time, input, or outcome that is missing is
no sign:

- A lost review: a later review of the same repository, base and head succeeded. One of
  only the last part of the change is no sign.
- A lost reading of documents, record of help, or choice: a newer one of its kind succeeded,
  which also ends what its own attempts did.
- Any lost request: a later change or proposal has a line that is exactly `Again: <the lost
  request>`. If that one is lost too, it is a case itself.
- Failed attempts: after the last of them, the same implementation finished at least as many
  different tasks of the same contract, in any version, as had failed, and none of the tasks
  that had failed is still to be done or, in a request that went on, ended as failed. This
  holds for each contract and implementation that had the cause.

A cause is over only when every lost request and all failed attempts in it are. A lost request
with no sign says that Den can't tell whether somebody asked again. What is over is listed
apart for the rest of the day, is not counted or told, and gets no card. An unreadable history
hides no case.

The ten minutes are counted for each task from the first look that saw it
ready, so postponing it again and again does not look like progress, and a gap of less than
3 minutes does not end them. A case that was gone for 30 minutes is told anew when it comes
back, except one of a plan, which is remembered for a week and so told once in its window. If no look has succeeded for 3 minutes, the page says since when, and nothing is told.
What the very first look finds is listed and not told, so that old failures send no burst of
alerts. Such a case still needs the owner if its kind does.

Each case that the phone would be told of gets a card: a [decision](#decisions) like any other,
with what happened, what Denden suggests, and *Try again*, *Let Denden fix it*, and *Not a
problem* as far as each applies. What only a person can do on the server, as for a used-up
budget, a sign-in, or a full disk, gets no button that starts work. The card of a plan that will not last
says how much is used, when it resets, and what happens to work, and has one button, *Keep
going*. A case that is only listed gets a card
when a person asks on the Trouble page. The card's text is made by rules, without a model, since
what is wrong may be what keeps a model from answering. *Try again* and *Let Denden fix it*
start a request as the box of a request does, with its cap, from what the card showed, and only
on a person's press; a repair that Denden worded is not named as a request from the box. A case that was acted on or dismissed leaves the list, a card that is put
off comes again after all that wait, and an open card is withdrawn if its case goes away. If a
case has no card 5 minutes after one could be asked, the phone gets the plain alert. In its
first 10 minutes a server asks, withdraws, and acts on no card by itself, so that an upgrade can
still go back.

A case starts no work by itself. A server that hangs cannot report itself, so after each
look that succeeded, Den can [tell a watcher outside](hosting.md#hear-when-den-is-silent) that it
is alive. Only the copy that is relied on does.

Code: `internal/trouble`.

<a name="testing"></a>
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

<a name="watching"></a>
## Watching

The pages of Den and what they show have [a document of their own](watching.md).
`internal/story` puts together [how a request went](watching.md#how-it-went) from its tasks
and transitions, as `List` and `History` return them: a list of the request, its tasks,
tries, waits and questions, without the texts of people and models. It reads and stores
nothing. What keeps the pages safe is a rule, and stays here:

- Reading a page changes nothing. Only the form of a [decision](#decisions), the form
  of a request for a [proposal](#proposals), the one that asks for a card about a trouble,
  [Stop and Start](#stopping-den), the buttons that [hold a request](#holding-a-request), let
  it go on or cancel it, and the buttons for [alerts](#alerts) do. The server takes
  each form only if a browser says it came from the same origin, and from
  [a person](#who-may-do-what). Every page lets its forms be sent only to Den itself.
- The server refuses requests for pages and for the API that name another host than
  localhost, a numeric address, or one in `DENDEN_SERVER_NAMES`.
- Pages escape text from outside, show its control characters, cannot be framed, and load
  nothing from elsewhere.

Code: `internal/story`, `internal/pages/story.go`.

<a name="alerts"></a>
## Alerts

The server can alert a browser that asked for it about each decision that waits, by Web
Push for Chrome on Android. [For you](watching.md#phone-alerts) has the controls. Automated
checks use stand-ins for the push service and the notifications. [One phone received the alert](watching.md#acceptance-on-a-phone).
The full trial is still open.

| Route | Does |
| --- | --- |
| `POST /push/key` | Returns `{"publicKey": …}`, the VAPID key to subscribe with, making one first if needed |
| `POST /push/subscribe` | Takes what `PushSubscription.toJSON()` returns, with the `publicKey` that the browser subscribed with added to it, and stores it; 204. Answers 409 if that is not the present key, and 507 if there is no room |
| `POST /push/unsubscribe` | Takes the same, of which only the endpoint counts, and removes it; 204 |
| `POST /push/test` | Takes the same as unsubscribing, and tries once to send a [test alert](#alerts) to the stored subscription with that endpoint; 204 once the push service accepts it. Answers 410 if that device can no longer be alerted, and 502 if the push service did not accept |
| `GET /push/decision?ref=…` | Changes nothing, and redirects to the page of the decision that an alert means, or to [Trouble](#noticing-trouble) |

**Only a server with a public name has these routes and sends alerts.** `scripts/den.sh`
gives Den the name of its proxy in `DENDEN_PUBLIC_NAME`. The copy on which it tries an
upgrade has the same subscriptions and secret, but no such name, so it alerts nobody.

The server's [check of host names](#watching) covers them too. A `POST` needs an `Origin`
that is the server's own, over `https` or on its machine, and at most 4 KiB. An endpoint
must be an `https` address at exactly `fcm.googleapis.com`, and redirects are not followed.
The way to a decision is open only to a page of the same origin, or to a window that the
browser opened itself. Nothing lists the subscriptions, of which there are at most 20.
Making a key can remove subscriptions, so it takes a `POST`, and a page asks for the key only
once a person turns alerts on. Like [answering](#decisions), enrolling is open to every
[person](#who-may-do-what), so an alert gives no authority.

An alert of [trouble](#noticing-trouble) holds only `{"decision": "<reference>", "trouble":
"<reference>"}`, both the same. It is stored and sent like the alert of a decision, and its
reference leads to the Trouble page. A worker from before this takes it for a decision.

The alert of a decision holds `{"decision": "<reference>"}` and may hold `"title"`, encrypted
for that browser (RFC 8291) and sent with a token that shows which server sent it (VAPID,
RFC 8292). The reference is random. **An alert may hold the title of the question, and no brief,
task name, address or link. It can be read on a locked phone.**

The title is *Decide:*, or *Fix:* for the [card of a trouble case](#noticing-trouble), and
the title of the brief. For a question that needs the owner's signed yes (`decision.Approve`),
it begins with *Review:* instead. It is made without a model, when the alert is sent, and is stored
nowhere else and logged nowhere. It is one line, without control characters and marks that
change the direction of writing, and at most 60 characters after the verb, cut at a word if
there is one, then *…*. No title is sent if there is none, or if it seems to hold a link, a
path of a web address, or an e-mail address. A file name such as `design.md` looks like a host
and so counts. A single slash between words, as in *and/or*, does not.

The push service cannot read the message, and keeps it for a
day if the phone is away. It is sent with `Urgency: high` (RFC 8030), so that the push service
need not hold it back while the phone is idle.

Every 10 seconds, and apart from all other work, each server looks at the 500 oldest tasks
that wait for a person, and alerts those that are decisions with a brief, also ones that
waited before a browser enrolled. Without a subscription it does nothing. PostgreSQL records
each alert for each subscription and decision, so that several servers send it once:

- A sender claims an alert for a minute, and sends for at most 10 seconds. A claim that was
  abandoned lapses, and another takes over. A round sends at most 20.
- Before each try, the decision must still wait, the subscription still be there, and the
  claim still be the sender's. Only then does it count as a try.
- An accepted alert is not sent again. 404 or 410 removes the subscription.
- No answer, 408, 429, or 5xx is tried again after 30 seconds, 2, 8, and 32 minutes, and
  then each hour, 8 tries in all. Any other answer ends it at once.

An alert of a decision whose reply was lost, or not recorded, is sent again, so it can arrive twice. It
has the same reference, with which a browser can show one notification. Its `Topic` is the
same too, but differs for each subscription, and does not give the reference away.

**Test alerts.** While this device's alerts are on, *Send test alert* asks for one. The
request only picks the stored subscription: the address and keys are the stored ones, the
message is fixed at `{"test": "alert"}`, and it never enrolls a device or turns to another.
It goes through the same encryption and signing, once, for at most 10 seconds. It is not
retried, records nothing, creates no decision, and removes no subscription. Its `Topic` is
its own. Before asking, the page brings the service worker up to date, because an older one
would show the test as a decision. The worker shows *Den test alert — no action needed.*,
with a tag of its own, no actions, and nothing to open. An accepted test has not
necessarily arrived.

**The browser.** Loading a page only reads what the browser has. A tap on *Enable* asks for
permission, fetches the key, registers a service worker, subscribes, and sends the
subscription. The page says that alerts are on only after the server took it, which it
remembers in the browser. The worker's scope, `/static/alerts/`, holds no page, so it controls
none, and it caches nothing. About a decision it shows only the title that was sent, or else
*Den needs a decision*, tagged by
the reference, so that a repeat replaces it. A worker or a server from before titles shows the
latter. A tap on that opens `/push/decision`. If Den has tabs open, it first asks for
the headers of that route to learn which page it is, and focuses a tab that shows it.
Otherwise it sends the reference alone to the most recently focused window. The page has a
second to say whether it can leave. It cannot while it holds text that it could lose, sends
or signs, or shows that an answer is not confirmed. If it says no, or is visible and does not
answer, the other windows are asked at once, with one more second, and one that says yes comes
before a hidden one that is silent. If none can be led, a new window opens. Only a page that
is led is told to go. A hidden page that does not answer is focused all the same, and acts
when it wakes. If it has not answered five seconds later, the notification stays, to be tapped
again. The page accepts only a reference from Den's alerts worker and follows the local
route itself. It never follows an address from a message or sends an answer. Trouble uses
the same path.

**Secrets.** The signing key and each subscription are stored encrypted with AES-GCM, under
a key derived for this purpose from [the workers' secret](#the-workers-secrets). A copy for
development, whose secret everyone knows, so protects nothing. Logs name no endpoint, key,
or message, and keep no error of a delivery, only the status of a refusal.

**Replacing the key.** After the server's secret changes, nothing is sent and each round
says why. The next request for the public key makes a new one and removes all
subscriptions, and each browser enrols again: it unsubscribes, fetches the key, and
subscribes. To replace the key otherwise, delete the row of `push_key`, with the same effect.

**Backups** of [Den](#den-and-backup) hold the sealed rows and not the secret. A restore
beside the same secret goes on as before, but may send again what was accepted after the
backup, and may bring back a subscription that was removed since. Elsewhere, with another
secret, every browser enrols again.

Code: `internal/push`, `internal/pages/static/alerts.js`.

<a name="measurements"></a>
## Measurements

Each server tells how it does at `/metrics`, in the form that Prometheus reads: what the unfinished
tasks do, how often each kind of worker asked for work, how full the plans are, and how long
pages and calls took. It counts calls in memory and reads the rest from the database for each
reading. Each source has two seconds of its own, so one that hangs leaves the others.

Prometheus runs beside Den, in a Compose project of its own, and asks every 30 seconds. An upgrade of
Den doesn't stop it. It reaches the server in a network that leads to the port for workers and not
to the entrance for people. It keeps 400 days or 2 GB.
[Measuring Den](measuring.md) says what is measured, why so, and the rules for a new measurement.

Code: `internal/measure`.

<a name="plan-readings"></a>
## Plan Readings

Denden keeps the latest reading of each subscription plan: for each of its
windows, the percent used and when it resets, when it was read, and the percent at
which Denden stops asking. It counts everything that uses the plan. Workers that
hold a login report it to the server, which never lets an older reading replace a
newer one. A report that fails stops no work. The overview, `denden plans` and
[`/denden status`](#asking-on-github) show it, and say when a reading over an hour old is too old to choose by. The scheduler
[chooses a writer](#choosing-an-implementation) by it, and no model is ever asked
only to read it.

- **ChatGPT:** the reviewer reads it from Codex's program before each question, and
  every 15 minutes, or [sooner after a failure](#restart-and-recovery), which uses none of the
  plan.
- **Claude:** Claude Code says it beside an answer, so it is only as fresh as the
  last one. Denden does not ask for it in any other way, because no documented way
  without asking a model was found. Anthropic does say it to
  a token from `claude setup-token`: since 29 December 2026 Den chooses writers by it.

A plan that was never read is *not known*, and so is a window that has reset since
it was read. Denden stops asking Claude only when the plan refuses, at 100%,
because that plan is for Denden alone.

Code: `internal/plans`, `internal/claude`, `internal/codex`.

<a name="den-and-backup"></a>
## Den And Backup

[Den](../README.md#den), originally Home, runs apart from development copies.
Its Compose project, image tags and data directory keep their original names, so that an
upgrade finds the same data. An upgrade counts only once the server answers at the port on
this machine by which people come in. Its pages show the name in `DENDEN_INSTANCE`, which Compose
sets to Den for a copy with a named database volume.
With Linux and Docker running, Den stays up. Docker's `always` policy brings back the
database, server and ordinary worker. The optional launcher starts the Linux
environment when needed on ChromeOS. It waits up to a minute for `/readyz`,
then opens the page even on failure. It never upgrades Den.

`scripts/den.sh` builds from a commit, and the old `scripts/home.sh` forwards to it. A
backup holds the database dump, each table's row count and hash, the commit, and the
page's address. It stays on this machine.

**A copy of Knowledge alone** is made to leave the machine. `denden knowledge-copy DIRECTORY`,
beside the database, writes each version of each item into two small files: its value as it is
stored, and the rest as JSON. A version never changes, so the next copy into that directory only
adds files, and refuses to change or remove one, or to go on beside a file that is no part of a copy.
It is all from one moment, and `@contents`, which
is written last, holds the number of versions and a hash over all that was read. One copy at a time may
use a directory. If one is cut off, the directory cannot be restored from until the next has finished,
so whoever sends copies keeps the finished ones, as Git does below. A text that [looks like a key or
token](knowledge-sync.md) stops the copy, which then names the version and not the text.
`denden knowledge-restore DIRECTORY` fills an empty Knowledge with all of a finished copy or with
nothing, and keeps the time at which each version was recorded. A copy holds no tasks, answers,
approvals or spending, and no login.

`den.sh knowledge-backup` sends such a copy to a private repository on GitHub, each night once it
is [set up](hosting.md#keep-knowledge-off-the-machine). It makes the only key itself, which is for
that repository alone, stays in Den's data directory, and is in no backup. Each repository has a
key and a history of its own there, so a new one gets only what Knowledge holds now. While it waits
for a person or for GitHub, it does not hold the lock of `den.sh`, so a stop or a release never waits
for that, and each transfer ends after 15 minutes. Each time it starts from
what the repository holds, and it sends nothing if:

- somebody without a login can see the repository, or GitHub does not say. It asks before anything
  else, and again right before it sends;
- the repository holds something other than copies, or no longer the last one that was sent;
- Knowledge lacks anything that the last copy holds, so that a smaller one never replaces it
  unnoticed. A person can say that this is right, with `start-over`. The old copy then stays in the
  repository's history. What is not a whole copy of a format that this version knows is not replaced;
- a text looks like a key or token.

The copy is not encrypted. That suits what Knowledge holds today, which is copies of
public documents, rules for Denden's work, and who helped with a change. It has to be decided anew before private decisions go in.

How it went is noted in the table `knowledge_sent`, as one of a few fixed words, for
[Trouble](#noticing-trouble). `den.sh knowledge-restore` fills an empty Den from the repository,
and then sends a copy as well, so that only one that has arrived counts as sent.

A copy that nobody restored proves little. So after the first copy, and then after the first one that
arrives when the last good try is 30 days old, `den.sh` gets the repository's content anew and restores
it into an empty database, which it then throws away. Copying Knowledge from there once more must give
just the same files. It says how many seconds that took. Den goes on meanwhile. A stop or a release waits
for the database part, and not for GitHub. A try that fails is noted, and made again each night.

**Private workers** get a login that nothing else has. `den.sh login claude` keeps a token
of a Claude plan in Den's data directory, readable by its owner alone, and starts the
[writer](developing.md). `den.sh login codex` signs in to a ChatGPT plan with a
code, keeps that login in a volume of Docker, because Codex renews it there, and starts
the [reviewer](#reviews). A backup holds neither. An upgrade first lets these
workers finish what they were paid for while Den goes on, for up to 36 minutes. Each upgrade and restore builds
that worker's image and starts it again, if the version has one. Whoever may use Docker on
the machine can read the token there. `den.sh budget` keeps the monthly budget in the same way.

**Den has two writers,** so that one request need not wait for another's patch. Each is a
container of the same service, with its own home, workspaces and memory limit of 768 MiB,
and each takes one task at a time. They share the login, and so the plan, which two use up
faster. `den.sh writers 3` keeps another number, from 1 to 3, and mind that the limits add
up. A writer that is taken away, or stopped by an upgrade, first finishes its patch. Nothing
adds writers as work waits, and there is only ever one reviewer, because one Codex login
serves one worker. Two writers can change the same lines, as any two requests can. The one
that lands second is then [brought up to `main`](developing.md), and if that does not fit,
repaired or left for a person.

`den.sh` makes [the workers' secret](#the-workers-secrets) by itself and keeps it in Den's data
directory too. It is in no backup. If the file is removed, the next `den.sh up` makes another
and starts Den again with it. A server that is Den refuses the secret for development, which
is what an older `den.sh` would give it.

On [a server](hosting.md), Tailscale passes requests from the owner's devices to Den,
which still listens only on its own machine. `den.sh` reads the host name that those
devices use from `public-name` in Den's data directory, and the server accepts it. The server also
follows `main`, [deploying](hosting.md#deployments) its newest commit once that has passed
`presubmit`.

A version that changes no migration and nothing of the database server, on a Den that answers, is not tried
on a copy. Den is backed up while it goes on as it was. The private workers then finish, the old server and worker
stop, the version is asked once
more whether it can do the unfinished work, and the new server takes over
on the same data, so Den is away only while the server is replaced. The main pages are loaded from the new server. If the new one does not
start or a page that loaded before does not load, the one before takes over again, which it can
with the same data, Den tells its owner what failed, and that version is not tried again. Until
the pages have been looked at, the new server already takes what people send: if it raised a
contract's version and then fails, nothing looks for work that the version before cannot do.
A version that passes that look can also write something wrong into Den's data before it is
taken back. That risk is accepted for an update that takes minutes less. That a backup can be
restored is proven by [`den.sh check`](hosting.md#deployments) each night instead, and Den tells
its owner if the newest one cannot.

Any other upgrade first holds Den still: the workers stop, and the database is made
read-only, so that it refuses every write while the server goes on showing what it holds.
What people send then comes back to them to send again, except a [Stop](#stopping-den), which
is written all the same, and for which the upgrade gives up. The upgrade backs Den up, and
rehearses a restore and migration
in a new volume, checks the old contents and starts the server there before
switching. Only the switch itself leaves Den unreachable. A failure before it leaves the old
volume intact, and Den takes writes again. A run of `den.sh` that was cut off can leave Den
read-only: each deployment pass undoes that, the pages say so once it has lasted 20 minutes,
and the [watcher outside](hosting.md#hear-when-den-is-silent) hears no heartbeat meanwhile. After
the switch Den may have accepted new work, so going back needs an explicit
restore. The previous volume survives to the next upgrade. Upgrades must
descend from the installed commit. Complete or cancel any unfinished work
whose contract the new version lacks. See [recovery](../README.md#den).

So that a later upgrade can leave the older server running beside the new one, a migration
only adds: tables, columns that may be left out when a row is written, and indexes that
refuse nothing. A test holds every new migration to this. A change that must do otherwise
says so in that test, and Den has to be stopped for it.

Code: `scripts/den.sh`, `scripts/host.sh`, `scripts/home.sh`, `internal/heartbeat`.

<a name="pull-requests"></a>
## Pull Requests

[Delivery](../AGENTS.md#delivery) has the rules for people and agents. This is what the
scripts do for them:

- `make review` shows Codex every commit since `main` and the whole difference, including
  staged work, and asks for a verdict on each [invariant](#rules-on-trial). It keeps the
  report on this machine, and posts it only when told to.
- `make submit` refuses a commit that is not the head of an open pull request to `main`.
  It pushes the commit to a temporary `presubmit/` branch, unless GitHub has already
  passed exactly that commit on the branch where Denden published it. It waits for every run of
  GitHub's check of exactly that commit, looks at the pull request again, and moves
  `main` to it. Then it deletes the pull request's branch, unless that has moved on.
- GitHub does not check the pull request separately, because that would test a merge
  instead of the exact commit.
- GitHub refuses a commit on `main` that has not passed the check. It does
  [not yet](roadmap.md#milestone-0-watch-it-run) refuse one without a pull request, and
  the pull request can still change between the last look and the push.

<a name="developing-a-change"></a>
## Developing A Change

How a request becomes a pull request, in rounds of writing, checking, and reviewing, has
[a document of its own](developing.md). What follows here is what it relies on: the reviews,
publishing, and landing.

Code: `internal/develop`.

<a name="reviews"></a>
## Reviews

`ReviewChange` reviews the commits from a base to a head of a public GitHub
repository once; the base must be an ancestor of the head. It submits the following tasks
and hands off to the last.

1. `PrepareReview` gathers what the reviewers see: every commit since the base,
   with its message and patch; the difference between the two trees; in full, as
   they are at the head, the files that differ or that some commit touched, also
   if the change as a whole does not keep that; and `AGENTS.md`, `CLAUDE.md`,
   the [decisions](decisions.md), this design, and the documents on [developing](developing.md) and
   [watching](watching.md) as they are at the base, so that a change cannot relax
   the rules of its own review. Files that the head does not have, and generated and binary
   files, are named but not shown in full. It keeps only what a reviewer is shown, such as the
   sections below and a single commit's patch once. A change that then does not fit
   in a stored value, about 768 KiB, fails before anything is paid for.
2. `FindDefects` and `FindSimplifications` ask a model about that material, and
   may run in parallel. No model is asked about a change of no commits. The
   answer's schema lists the material's files, if there are 1 to 250 of them, so
   a model cannot name another one and lose the answer to it. Each finding has a
   rank (blocking, should fix, or minor), a file of the material, and the
   problem. To cost less, `FindSimplifications` is shown only `AGENTS.md`,
   `CLAUDE.md`, and the decisions of the rules, and is told which rule files were
   left out, which its answer's schema does not list unless the change shows them.
   The [scheduler chooses](#choosing-an-implementation) between Claude and Codex for
   this search, as for writing, so that no plan runs out over reviews. `FindDefects` stays
   with the reviewer's provider, and `LandChange` takes the provider of a review from that
   alone, so two answers of one provider never count as two.
3. `CombineFindings` puts both lists together and leaves out nothing.

Of this design and the documents on developing and watching, a search for defects is shown
only the sections that concern the change, followed by the headings of the others; a document
without named sections is shown whole. A section concerns it if it names a changed file, or
such a file's folder under `internal/` or `cmd/`, if a code span in it has a name of code from
a changed line, or if the change alters it, and so does each section that one of these links to.

Each review question starts with the same sentence and the shared rule files so a provider can
reuse that prefix from its cache. The final instructions quote a border made from the hash of
all preceding material to identify where the material ends and the review task begins.

**Project invariants.** The rules that every change is reviewed against are configuration of
the project, in `.denden/invariants.json`. A program carries that file from the commit it was
built from, and does not start if the file does not hold what reviews use. So a proposed
change never chooses the rule that judges it, and no review runs without its rule. A change of
the file needs the owner. Each version keeps its words, because records name the version, so
new words are a new version. Today that is one rule, about workers.

Code: `internal/review`, `internal/project`.

<a name="rules-on-trial"></a>
**Ranked rules.** The same file lists further `rules`, each with a rank. The question that
asks about the rule in force asks about these too, in the same call. A break is a finding
that begins with `[rule: NAME@VERSION]`, and the program gives it the rank of the rule,
whatever the model said:

- `setbacks-wait` is *blocking*: what can pass by itself is no permanent failure. Recovery
  follows a written policy with a bound on what it uses up, and says honestly what did not pass
  if that policy is exhausted. A wait that uses nothing up, as for the reset of a plan, may last
  as long as it takes. A break stops a landing until it is repaired.
- `known-is-said` is *should fix*: Denden says no more than what is recorded. A break can start
  a repair, as far as a round is left for it, and never stops a landing. So a model that judges
  the change is not shown it. What has to block by itself is reported once more without the mark.
- A new rule starts as *minor*, which holds nothing up, until some ten changes show whether it
  finds real faults and leaves good changes alone. The owner decides what it becomes.

The record of a review holds a verdict only on the rule about workers. These rules leave
findings and nothing else.

What a session or a person wrote is not reviewed inside Denden. Its pull request gives the
verdicts, and `make submit` refuses to land it unless each rule of the file has one there, and
if one that blocks is broken. That a verdict is right, no script can tell.

**The hierarchy of assurance.** Each rule is kept by the strongest of these means that fits it.
A model judges only what no program can:

| Means | What it is for | Examples |
| --- | --- | --- |
| Enforce at runtime | What must not happen | [Authority](#who-may-do-what), caps and the budget, leases, the states of a task |
| Verify by a program before landing | Breaks that the structure shows | The core uses no application, each table has one owner, published contracts stay as they are, each rule has a verdict |
| Judge by a model | What takes understanding | Workers do one job, `setbacks-wait`, `known-is-said` |
| Measure in use | What only use shows | [How Denden is doing](watching.md), what became dearer or slower, whether a change was seen to work |

A new rule is tried before it blocks. Version 2 of `setbacks-wait` had no trial of its own,
because it only makes version 1 more exact, as I asked.

A new rule says why no stronger means fits. If a part of it can be checked by a program, that
part moves up. [What could move up](design-reviews.md#what-a-program-could-check) is listed.

For a nonempty change to `davecarr1024/denden`, `ReadInvariant` returns the version that the
review asked for. During an upgrade a program may be asked for a later version than it knows.
Then the review waits until a newer program takes the task, which uses no attempt. For any
other rule it fails. Nothing here asks Knowledge. The rule is still named like the Knowledge
item that it once was, so that older reviews count and no contract changed.

`FindProjectDefects` takes the place of `FindDefects` in the same model call. `ReviewChange`
asks for it as `AvailableProjectDefects`, which
[another provider may give while a plan is used up](#a-second-opinion-while-a-plan-is-used-up).
It asks whether workers still do one bounded operation each and the execution
layer records how those operations compose. Its report records the base, head,
the rule and its version, verdict and explanation. Run `denden task ID/defects`
with the review task ID to see the report. A pass or fail needs a literal
quotation from a file shown at the head. The reviewer is told to pass a change
that has no bearing on the invariant. This checks the citation, but the
judgment still depends on the reviewer. Missing or unverifiable evidence
counts as unknown. `ProjectFindings` keeps every defect and adds a blocking
finding for fail or unknown. Ordinary landing also requires the matching pass
for this change and version. Changes to `internal/project/` require a person.

This changed the meaning of `ReviewChange` and `LandChange`, which got new versions for it. Upgrade preflight refuses to proceed with unfinished older tasks, including any
ready or running parent that could resubmit an older child. Keep the old
workers available to drain those tasks, then retry preflight. For projects with a configured invariant, a completed
v1 review cannot authorize v2 landing.

A worker with `DENDEN_REVIEW` as `codex` or `claude` offers all of these and what a
[proposal](#proposals) takes, one task at a time. With `DENDEN_ROUTE_WRITES` on, the writer's worker
does the search for simplifications instead, and Codex does it only
[while Claude's plan is used up](#a-second-opinion-while-a-plan-is-used-up). So a review waits while that worker writes
something else, and does not end without it. The attempts of all of these
are recorded as drawing on that provider's plan, so they do not count against the
monthly budget. If a person asked for the review, that person decides what to do about
it.

**A second opinion.** [The loop](developing.md) acts on the findings itself, so it
also asks for a `SecondOpinion` on the same material. Only the
[writer's worker](developing.md) offers that one, as a question of its own that
knows nothing of the writing. So Codex and Claude both look, if the reviewer is Codex.
If one of them fails, what the other found still counts, and the result says what is
missing. `denden review` asks for no second opinion.

No known cases yet show what such reviews find or miss.

<a name="a-second-opinion-while-a-plan-is-used-up"></a>
#### A Second Opinion While A Plan Is Used Up

A project says how many reviews it wants of a change and how many it needs, beside its
invariants in `.denden/invariants.json`. Denden wants two and needs one, so that no change
waits for days because one plan is used up. Without that setting a change needs two. A review
after the first counts only if another provider gave it, so none is asked of the provider that
gave the first. A change that a person has to approve needs no more AI reviews than any other.

**The first review is the one that has to be there.** It judges the project's invariant.
`ReviewChange` asks for the search for defects as `AvailableProjectDefects`. Codex's plan is
first on its list, and Claude does it only after Codex's plan refused that very task for its
quota, and only until that attempt may be repeated, or to spare Codex, as below. For Codex, a reading of its plan at
Denden's ceiling counts as such a refusal, and so does one that says the limit is reached. For
this search the ceiling of the week is [2 points lower](#first-model-provider). A
message alone does not, and neither does a worker that is not there or only busy. The
scheduler writes on the attempt for whom Claude stood in. It gets the same question and
material as Codex would, and nothing of the writing. The writer's worker gives the answer for
at most $1, and stops at half of that, because a price is only known after a reply. A review
of 370 KB went past that half. So where what would be shown is over 260 KB, the largest rule
files are left out until it fits. `AGENTS.md`, `CLAUDE.md` and the decisions always stay, and the
question names what was left out.

**Claude also takes it to spare Codex.** While Codex's plan is heading to run out before its
reset, by the [rule](#plan-readings) that the plan warning uses, and Claude's is not, the search
for defects is routed like other work for a change that no person has to approve and that
touches no contract: Claude first, and Codex if Claude cannot take it, such as after a quarter
of an hour of being busy. Who has to approve it is what `AssessChange` said, beside the review.
A review that somebody asks for by itself was not assessed, and stays with Codex. So do
migrations, which a person approves. What may land by itself is not changed.
A reading of Codex's plan at the ceiling lets Claude take such a review without Codex having
refused it. The attempt says that Claude stood in, so there is no second opinion from Claude, and the pull
request says so and asks for Codex to read it again.

Code: `internal/develop/develop.go`, `internal/scheduler`.

**The second opinion is Claude's.** `NextStep` asks for it once the first review is there,
and not if Claude gave that one. Where one review is enough, it asks for an
`AvailableOpinion`: if Claude's plan refuses, Claude is away, or the worker cannot ask it, the task fails
instead of waiting, and the change goes on with one review. A worker that is busy is waited
for. Where both are needed, it asks for a `SecondOpinion`, which waits.

`LandChange` believes none of this. It looks up what the scheduler has on record, and takes
no second opinion out that was given. The pull request and the record of the change say if
there was one review of two, and why. If Claude gave it in Codex's place, the pull request
also says **To read again**, and Codex reads the change once its plan starts anew. With
`DENDEN_ROUTE_WRITES` off nobody stands in, and Codex does the search for defects itself.
The writer may be of the same provider as the only review, so such a change can land without
another provider having seen it. Where a project has no invariant, `FindDefects` has no
stand-in and waits for its own provider.

Code: `internal/review`, `internal/scheduler`.

<a name="publishing"></a>
## Publishing

A publisher is a worker of its own, started with `denden publisher`. It alone holds
the private key of a GitHub App, serves one repository, and asks the App for tokens
limited to that repository and to what the work at hand [may do](#who-may-do-what). For Denden it also offers [document reconciliation](knowledge-sync.md).

- `UpdateChange` returns a patch against the newest `main`, in the form that git writes
  there. If that has not moved, the patch stays as it is. The task fails if `main` has all
  of the change already, or changed the same lines. Asked to keep such a conflict, it
  returns a patch whose files hold both sides between git's conflict markers, under the
  same rules for what a patch may change. It still fails if a conflict cannot be shown so,
  such as when one side deleted the file.
- `PublishChange` applies a patch in an isolated workspace
  under the rules for what Denden may write, makes one commit of it, and pushes it
  to `presubmit/denden-<commit>`. The commit depends only on the base, the patch,
  and its words, so asking again gives the same head and starts no second check.
  GitHub may show a pushed branch late, so the task ends only once GitHub shows it at
  that commit, and is postponed until then.
- `CheckChange` reads GitHub's `presubmit` check of that head. While it runs, the
  task is postponed and holds no worker. A run that could not judge the change is
  started again on another check branch, three times at most. A failed check is a
  value, with the end of the failed jobs' logs, cleaned and at most 16 KiB.
  [`NextStep`](developing.md) can name that failed run and ask for one more, which starts on
  the next check branch within the same three. If none is left, the verdict stands. Asking
  again starts no further run. A head that passed after a failure says which run failed.
- `CheckQuickly` pushes a published head to `quick/denden-<commit>`, which starts GitHub's
  quick check, and waits as `CheckChange` does. Its result is of a kind of its own: passed,
  failed with the cleaned log, or no verdict. That is so if GitHub shows no run of that
  branch within five minutes, the run ends without judging the change, no verdict is there
  30 minutes after the first try, or the branch is at another commit. It starts no second
  run, and makes no branch while `main` is not guarded. Nothing opens or lands by it, and no
  change asks for it yet.
- `OpenChange` opens the pull request from `denden/<commit>`. It asks GitHub
  whether the head passed, and does not believe its input. It fails if the pull
  request, found or just made, is at another commit. The pull request says who reviewed
  the head and what they found, as the server has it on record, or that nobody did. If a
  run of the check failed on the change before it passed, it says so and links to that run,
  as GitHub lists it.
- `AskOwner` makes the question that [the owner](#the-owners-approval) has to answer before a
  change may land, if there is one.
- `LandChange` moves `main` to the head of an [ordinary change](#landing-ordinary-changes), or
  of one that the owner approved.

It refuses a patch whose added lines or words, as they came or as they would be
published, look like a key or token. It pushes
and opens nothing until a ruleset restricts updates of `main`, but it cannot see
who may bypass that rule. Check branches are kept.

Code: `internal/publish`, `internal/github`.

<a name="when-github-is-away"></a>
### When GitHub Is Away

An outage of GitHub makes each of these tasks wait, [as any outage does](#outages). GitHub is away
if a request gets no whole answer, or the answer is 408, 429, a 5xx, or a 403 that speaks
of a rate limit. It is away for git if a fetch or a push cannot connect, loses the
connection, or gets 408, 429 or a 5xx, and if a fetch runs into its time limit. Git says
why only in words, so the end of its error output of these two commands is compared with
fixed patterns, and goes into no error or log. After any other error that would break an
attempt, the publisher asks where `main` is, and waits if that gets no answer.
If
GitHub refuses to move `main` with a 403 or a 422, `LandChange` returns that as its
reason. A 403 that speaks of a rate limit is no refusal, and the landing waits.

Code: `internal/publish`, `internal/github`.

<a name="landing-ordinary-changes"></a>
### Landing Ordinary Changes

`NextStep` asks `LandChange` to land the pull request that it opened. That happens only if
all of this holds for exactly the opened head:

- **Who may approve it has.** `.denden/project.json` says who lands, `denden` or `person`,
  and holds the [standards of approval](#standards-of-approval). Everything that the change
  does has to need no more than the lowest step, or [a model](#a-models-opinion-on-landing)
  found nothing in it for a person, or the [owner](#the-owners-approval) has approved it.
- **It has [the reviews that the project needs](#a-second-opinion-while-a-plan-is-used-up),**
  and none found anything blocking. `LandChange` looks
  up the tasks at the server and does not believe its input. Only the task that asked for
  the reviews can use them, so nobody can pick the best ones. The whole work may hold no
  further review of that commit. A finding that the fixer disputed still blocks.
- **Denden wrote it, as it was asked.** All of it began with a request to `DevelopChange`,
  from its first round on, and the patch answers that very request, at most on a newer
  base. And the patch goes back to one that `WriteChange` returned in that work, through
  repairs and updates alone, and each repair started from the commit that was published for
  the patch it repairs. So nobody can hand in a patch of their own, have the same one
  reviewed again until two reviewers find nothing, or widen on the way what the request may
  change.
- **GitHub agrees.** Every run of the check for that commit passed, a ruleset still
  restricts updates of `main`, and the pull request proposes that commit for `main`, is
  open, and is no draft. So a head that passed only when it was checked again waits for a
  person.
- **`main` is still at its base,** because the check and the reviews are about that. Then
  `main` moves to that very commit, never by force. GitHub refuses if `main` moved at the
  last moment, or if a rule keeps the App out.

If something does not hold, the value lists every reason, and the pull request stays open
for a person. A failure of `LandChange` does the same. If the file says `person`, that is
one of the reasons, so the others show what Denden would have done.

Code: `internal/publish`, `internal/approval`.

<a name="standards-of-approval"></a>
#### Standards Of Approval

A project says in `.denden/project.json` who has to approve what. Each policy names an
effect, the files whose change can have it, and the lowest step that may approve it: a
`rule`, a `model`, a `stronger model`, a `person`, or the `owner`. A higher step may say yes to
whatever a lower one may. If several policies name a file, or a
change touches several files, the highest step counts. The file is read at the commit that
the change is based on, so no change brings its own, and Denden's writer cannot touch it.

- **What nobody assigned goes to a person,** so a new folder does too. A project without
  valid standards has a person land everything.
- **Below that is a floor in the code** (`internal/approval`), which no setting lowers. The
  standards, that floor, and `docs/decisions.md`, which is
  reserved for what the owner has decided, need the owner. So does what else holds the rules of
  approval or enforces them: reviews, publishing and landing, the judge, signatures, what the
  writer may touch, who may act as which worker, the records of tasks, all that GitHub's check
  is made of, and the guides of agents. So do migrations, because going back
  does not repair one, and a trigger in the database keeps the monthly budget.
  What starts or connects the work, logins, secrets, what confines a program, and
  limits on spending need a person. Contracts, stored data, the page for decisions, and the
  documents that say what is planned and how landing works need at least a stronger model.
- **A large change, or one that takes something away, needs a model at least:** over 400
  lines added and deleted, a deleted file, or a test function that is gone and not moved to
  another file of its folder. Reviewers and the check easily miss these. A row that is gone
  from a table of cases is not noticed.

[Watching](watching.md) and [developing](developing.md) are shown to reviewers and need only
a rule all the same: they describe what is built and may change with it.

With `"judged": true` under `landing`, what needs a model or a person is first put to
[a model that did not write it](#a-models-opinion-on-landing), and the owner is asked only if that
does not clear it. Without it, all of this waits for the owner or as an open pull request. The
reasons name the step and the effect.

<a name="a-models-opinion-on-landing"></a>
#### A Model's Opinion On Landing

A person is asked about a change only if it loosens a limit, a permission or a rule, costs
money, or cannot be undone. Which files it touches says little about that, so a model reads the
difference and answers these three questions with yes, no or unsure. A test that is taken away with
no other in its place loosens something, unless the same difference takes away what it tested, and
that was no limit, refusal, check or record. A program or library from outside loosens something too. What
a link or a browser remembers of a page is nothing lasting. **Only three times no lands
the change.** A yes or an unsure leaves it to [the owner](#the-owners-approval), who is told what the
model found. What only a model has to approve comes to the owner too if one finds something in it. What the standards leave to the owner is never judged.

- `AssessChange` names the tasks that wrote the change, if a model may judge it and one
  provider wrote all of it. Nobody is asked about what two providers wrote, because then
  neither is independent, and the change goes to a person.
- `NextStep` asks for a `JudgeChange` once the reviews are in and nothing is blocking, and before the owner is asked. The
  model gets the request, the difference, what the writer says, what the reviewers found, and
  why a rule was not enough, and not the whole files. It is told that the words of the request and of the writer
  are claims, and to go by the difference. Whether the change is good is the reviewers' question.
- **Another provider than the writer's does it.** `Submit` can name ended tasks of the same
  tree in `unlike`, and the scheduler then refuses the task to the provider whose attempt made
  the value of one of them. An attempt that was refused, failed, or handed off made none.
- **The judge is the stronger model.** Claude judges with Opus by default, also where Sonnet writes
  and reviews. `DENDEN_CLAUDE_JUDGE_MODEL` names another, and one judgment may cost 1 dollar of
  the plan. Codex has one model here.
- **It is checked again where it counts.** `LandChange` takes no word for it and looks the judgment up in the same
  work. It has to be the only one of this very patch, so that nobody asks until one clears it. One
  attempt of another provider than the writers' gave it, and it was not handed off, reused, or given by a person. And the
  judge was told the reasons and the findings that hold at that moment.
- **Nobody waits for it.** If the judge's plan is used up, the judge is away, or the judgment fails, the
  change goes to a person as if the project had no judge. A change that the owner has answered is not judged.
- The pull request and the owner's page show the judgment and its reason if it counts by the same check, and `LandChange` returns them for a
  change that landed by it. The page of changes and Bootstrap [list those](watching.md#what-nobody-was-asked-about).

**What this does not guard against:** the judge can be wrong, and a wrong no lands a change that the
owner should have seen. Then the change can be taken back, except for what it did meanwhile.

Code: `internal/judge`.

<a name="the-owners-approval"></a>
#### The Owner's Approval

Some changes only the project's owner may approve, and others need a person, who is the owner
where the standards list the files for that. `AskOwner` asks about a head that passed the
check and its reviews if the owner's yes is all that is missing: `main` has not moved away,
and GitHub's check passed each time that it ran. `Approve` puts the question on [the page for
decisions](#decisions). Nothing stays alive in between, and there is no pull request yet.

- **The owner decides by what a change means, and not by its code.** `ExplainChange` has a
  model read the difference, in a question of its own, and compare it with what the writer
  says. It can be the provider that also wrote the change, and the page names it. It tells
  what is different once the change is live, what could go wrong, how to go back, and what the
  writer left out, and exactly that goes into the question. The page shows no code,
  only a link to it. For the rare change that is critical, it says why, and links to the few
  lines that matter. If no model can explain a change, nothing is asked, and the pull request
  waits for a person.
- **One open question per head.** A question is accepted only if it names the full commit
  ID of the checked head and the patch's repository. Together they are its exclusive key,
  even across requests or different findings. A competing submission receives an
  `OpenQuestionConflict` detail, and cannot borrow the first answer. Its `NextStep` then
  opens the checked pull request, which waits for a person, also if the owner had put this
  question off. A step that starts over finds it there, even if the other question has
  closed since. A new head has a different key, while the rules for carrying an approval
  across a rebase still apply.
- **A yes is signed.** The standards hold the address of the pages and the public keys of
  the owner's passkeys. The browser asks for the fingerprint, face, or PIN and signs a text
  that includes the title, summary, hash of the whole question and task ID.
  A deferred question has a new ID, so it needs a fresh signature even if
  the text stays the same. The server
  refuses a yes without a valid signature (`internal/passkey`). Every other answer needs none,
  because it permits nothing.
- **It is checked again where it counts.** `LandChange` looks the answer up in the same work,
  verifies the signature itself, and takes the keys from the standards on `main`, never from
  the question. It makes the question again from the records and compares all of it, so a
  yes to a question that told something else about the change does not count.
- **It is for one change in one request.** The question holds a hash of the request, the
  title, the explanation, and the patch. A newer `main` does not alter that, as long as the
  lines in and around the change stay the same, but the new head is checked and reviewed
  again. Line numbers do not count, so the same lines at a like place would pass. Anything
  else needs another request.
- **It permits what the page listed.** If the standards on a newer `main` ask for something
  else for this change, or name another key, the yes no longer counts and the question is put
  again. Cancelling the request takes a yes back, until the change lands.
- **It covers only the files that the standards list for it.** The list stands beside the keys,
  and also says which changes that need a person come to the owner.
  If a change touches any other file, the question is not put, a yes given earlier no longer
  lands it, and the pull request waits for a person. Without a list a signed yes lands
  nothing. Denden's own list opens three protected areas, `internal/ask/`, `internal/plans/`
  and `internal/push/`. The other names on it are documents and pages that such a change also
  touches, and none of them needs a person by itself.
- **It covers the whole change,** also what a person or a model could have approved. The page
  lists all of it.
- **A yes has no conditions.** Words can only go with another answer. With *No* they are the
  reason that the pull request waits with. *Not now* asks again, at the end of the list, for as
  long as the tree of tasks has room.
- **Words alone ask for changes.** `Answered` hands them to the fixer as a part of the request,
  in one more round, even if the writer has used up its own. The new head is checked, reviewed,
  explained, and asked about like any other, and the yes that it needs is a new one. If the
  repair comes to nothing or the tree has no room for it, the pull request waits with the words.

The owner makes a passkey on `/passkey`. Its public key is not sent anywhere: it goes into
`.denden/project.json` by hand, in a change that Denden cannot make. Until then, what is left
to the owner waits as an open pull request.

Every script and style sheet runs on this page too, so all of them and the frame of the pages
need at least a stronger model. **What this does not guard against:** the Go code and the
other templates of the pages need only a rule, and could still show a question wrongly to
have it signed. Only the two reviews and the check would see that.

**A question that waits can hold up an upgrade.** Its request stays unfinished until the owner
answers. If a new version of Denden no longer knows a contract that the request still needs,
such as `NextStep`, the upgrade's preflight refuses. Then the question has to be answered, or its
request cancelled, first. And a version that words the question otherwise does not take a yes
to the old words: the change then waits as a pull request.

Use Den’s stop-and-upgrade procedure for the change to version 2 of `Approve`.
An old server can still write questions without a key. Stop all old writers
before enabling the new ones. Preflight must pass on the migrated copy,
including for requests that could repeat an old submission.

**To stop it at once,** take the App off the bypass list of the ruleset `main-owner` on
GitHub. That needs no landing and no working Den. Closing a pull request, or making it a
draft, keeps only that one from landing, and only until the publisher has looked, which
can be seconds after it opened. Changing the file takes effect for the changes
that start from it.

**What this does not guard against.** Den runs whatever is on `main` within about half an
hour, beside the key of the GitHub App and the logins of both providers, and a server or a
worker is one program. So an ordinary file could hold code that does what no ordinary
change may. Nothing but the two reviews and the check would see that, and reviewers can be
wrong together. A [person](#who-may-do-what) can ask for a change, which then lands after
the same reviews and check. The App also could move `main` to any commit that passed the
check, if its key were stolen.

**Not yet:** a setting of an organization or of a person. And a change that does not fit
onto a moved `main` is left to a person, instead of being given to the fixer.

Code: `internal/publish/owner.go`, `internal/passkey`.

<a name="asking-on-github"></a>
### Asking On GitHub

The publisher also takes requests from comments on pull requests, so that work can
start and be followed without a terminal at Den. Every half minute it reads the
comments of the last week. One whose first line starts with `/denden` is a command:

```text
/denden change -cap 12
Say here, in as many lines as it takes, what to change.
```

- `/denden change -cap DOLLARS [-rounds N] [-may-change PATH]... [-no-review]` has the change
  written that the lines below it describe, on the newest `main`.
- `/denden review -cap DOLLARS [BASE HEAD]` reviews the pull request, or the commits
  between two full commit IDs.
- `/denden propose -cap DOLLARS` has Denden [propose](#proposals) what to build next, or how
  to build what the lines below it wish for.
- `/denden repair -cap DOLLARS` starts a change that goes on from the one that opened this pull request, with
  the lines below it as a finding, its rights and review, and at most two rounds, in a pull request of its own.
  A person lands it, as it did not begin with a request, and closes the old one. It is refused with the reason if that change was not found, was private or still goes on, or if the pull request is not open at the version that was opened.
- `/denden status` counts unfinished tasks across Den, children included, at the
  database's time. It takes up to 200, starting with the requests that changed last,
  and says when the count is partial. The public reply gives fixed labels, counts, times and names that Denden made.
  It separates tasks waiting for Claude or Codex quota from blocked tasks. The retry
  time includes the earliest plan retry. A plan wait may still permit another
  implementation to take the task.
  After the counts it lists at most 20 unfinished requests, the tasks without a parent,
  newest first, with what each waits for, by the
  same labels. The label is that of the task of the request that it waits on most directly:
  running, then waiting for a person, then a plan wait, quota or postponement, which
  includes a wait for GitHub, then ready, an expired lease, budget, an unavailable contract
  or another state, then blocked, and last handed off. A name is shown only in a form that
  Denden makes: `ask-NUMBER`, `wish-` and its 26 characters, or either with `-step-NUMBER`.
  Every other request is `other`. The answer says how many requests it does not show. When
  it is partial, that number is a minimum, and a label may miss tasks that were not read.
  Below them it lists at most 20 requests that ended in the last 24 hours, newest first,
  with names in the same forms, and for a failure the fixed name of its reason. No
  explanation or other text of a task is
  shown. It reads the history of up to 100 ended requests, those that changed last first.
  If that does not reach back 24 hours, the answer says so, and
  its number of requests not shown is a minimum. A request that ends while the answer is
  read is listed as ended and not as unfinished, though the counts may still have its tasks.
  Last it says how much of each model plan is used, from the latest
  [readings](#plan-readings) that the server keeps: for each 5-hour or weekly window of the
  Claude and Codex plans, also the percentage at which Denden stops.
  A reading that is too old to choose by says so. The use of a window that has reset
  since is not known, and neither is a plan without a window to show. Nothing is
  said of other plans and windows. If the readings cannot be had within 5 seconds, one line says so. These
  values are public with the rest of the answer, and the percentage used counts everything that
  uses the plan, also outside Denden.
  No model is asked and no task is started.
- `/denden task ID` shows any task, and `/denden cancel ID` stops one.

A line of three dashes ends the text, so that a signature can follow.

In a request for a change whose words were public, up to three lines, `Shows: CONTRACT succeeds`
or `Shows: "WORDS" ends` with at least three words, say what will show that it works. For three
days after such a request ends with a pull request, once the change is on `main`, the publisher
looks for this in attempts by programs built with it, and says once on the pull request what was
seen, was not, or cannot be told, as it says of what is still open when the three days end.
`succeeds` is seen once a task of the contract succeeds, and `ends` a day after Den first ran the
change, if no such attempt failed with the words and a contract that failed with them before has
succeeded. What only a private request shows settles nothing there. The publisher looks every ten
minutes. A line that starts with `Shows:` in neither form is said to be unreadable.

**Who may ask:** only the owner of the repository, as GitHub says. A comment that was
edited does not count, because others with rights here may edit it, and neither does one
that an App makes under its own account. One that an App makes for the owner counts as the
owner's, which is how a session asks. Nothing else on GitHub gives Denden work, but for
[the plan itself](#choosing-what-comes-next). A cap can
be at most 15 dollars, and the [monthly budget](#tasks-execution-rules) and the ceiling of a
plan hold as for every request.

**Answers** come as comments of the App: one with what the command printed, and for a
request that started, another with the task once it has ended. The middle of a
very long answer is left out, and `denden task` at a terminal shows all of a task. A task
that ends more than a week after its request is not reported any more, and
`/denden task ask-NUMBER` still shows it. Answers are public, so what looks like a key is
removed, and nobody is notified by a name in them.

**Nothing that counts is kept beside GitHub and the tasks.** The task is named after the comment, as
`ask-NUMBER`, so a request starts one task however often it is read. A hidden first line
says which request an answer is for, and counts only in a comment by the App's own
account. If an answer comes back under another account, the publisher takes no more
requests, because it would repeat itself. When GitHub or the server does not answer, it
looks again. An answer can appear twice if GitHub shows the first one late.

Code: `internal/ask`.

<a name="proposals"></a>
## Proposals

[The plan](roadmap.md#who-decides-what-is-built) says what needs a proposal. `Propose` takes a
repository at a commit, and a request or none. A request from the top of [a page](watching.md)
is for this project at the server's commit, with a cap of 2 dollars; a server that does not
know its commit takes none. Requests are text only; [photos](ideas.md#projects-that-are-not-code)
are an idea. Whoever drafts is shown [the page it was written on](watching.md) as data: context,
not permission.

A document of more than 16 KiB is not read whole: a model picks parts by their headings, up to
100 KiB, and the ones left out are named. The draft, on a plan
[chosen as for writing a change](#choosing-an-implementation), has one to five changes, each
allowed at most 12 dollars. Claude reserves at most 1 dollar for picking parts and 1 for a
draft. The model reads what an earlier proposal was answered. A person decides: yes or no ends
it, asking for more or a text goes back to the model, and putting it off asks again as a new
question, last in the list. After twelve questions without a decision it ends as not approved.

**Denden may ask instead of guessing.** If a request could mean different work, or makes no
sense, the draft is one short question, and the one option is to drop it. An answer in words
goes back to the model, and dropping it ends the request as not approved. A question is never
approved, so it starts nothing.

**A question about a request from the box expires.** Left unanswered for a week, by the database's
clock, it leaves For you and the whole request is cancelled, saying that the question was not
answered: send it again if you still want it. Each time it is asked has its own week. Expiry is no
answer: no model is asked and nothing is started. The request's text stays, and no case on Trouble
or alert follows. Proposals, other decisions, questions about other requests, and questions asked
before this change wait without a limit.

Code: `internal/propose`, `internal/decision`, `internal/task`, `internal/scheduler`.

<a name="a-yes-starts-the-changes"></a>
### A Yes Starts The Changes

A yes starts the changes, however old the proposal and wherever it was asked for. The publisher
starts each as its own request once the last is on `main`, and stops at the first that does not
get there. If a step
ended with a checked version but no pull request, the publisher silently waits 24 hours after
it ended, by the database's clock, for a person to land that version. Then it says that the
later steps are not started, and never starts them, because somebody may have asked for them
another way.

No step starts twice, and a task of its name that asks for something else stops it. A proposal
for another repository is left to whoever serves that one. What the person wrote beside the yes
goes into each request, and so into its public pull request. Because a worker says what was
decided, the publisher checks: at most five changes, at most 12 dollars each. A yes opens
nothing else: each change is checked, reviewed, and lands or waits for a person
[like any other](#landing-ordinary-changes). Once the publisher has seen a hand-landed step on
`main`, it asks GitHub about it again only once after each restart. It looks at the 200
requests that changed last, so an approval waiting behind that many would be forgotten.

Code: `internal/ask`.

<a name="choosing-what-comes-next"></a>
### Choosing What Comes Next

`"planning": {"daily": 12}` in `.denden/project.json` lets the publisher start twelve changes of
its own accord in 24 hours; without it, none. It asks for a choice only when at most one other
change goes on and nothing that it chose does; a waiting proposal or a [held](#holding-a-request)
request does not count, a change waiting for the owner's answer does. It asks at most once an
hour, and in the last 24 hours, by the database's clock, at most once more than it may start changes. The setting is that of the
publisher's commit, and a program built from none starts nothing. The choice, the plan it reads
and its change start from the current `main`, even if Den is behind.

The publisher asks for no choice and starts no chosen change while every model plan with a
reading is used up or, at its pace so far, runs out before a window of it resets. A reading is
made only when its plan is used, so one that is an hour old holds nothing back unless it says
that the plan is used up until a later reset. A choice already made keeps its usual time limit,
proposals to the owner go on, and the log says once when the wait begins.

1. **Record.** The choice gets what became of the last 25 changes, and the titles of this
   repository's open pull requests, not a stranger's, which would let them steer it. The choice
   becomes public, so it sees the words only of requests from a GitHub comment or from Denden
   itself. Of others, such as from the box, it gets the title once there is a pull request, and
   otherwise only that it failed. If three changes that Denden chose wait for a person, it asks
   for nothing. A public request without a pull request counts as done if a person landed its
   last version on `main`. The same holds for changes that go on.
2. **Findings.** Of those 25 requests, the ones whose words were public show three kinds. In
   three of them a test failed GitHub's check, or a task failed in the same way; more than five
   tests failing at once are left out, as one broken change explains them. Or a kind of task
   became much dearer or slower: of the latest 8 requests with it, the median cost or time is at
   least half as much again as that of those before, and at least 20 cents or two minutes more,
   with 5 known numbers on each side. A request does not count for the cost if an attempt of that
   kind reported no usage, nor for the time if a task of that kind ran and its time is not known,
   as with a cancelled one. Or three changes were left to somebody else for the same reason: one
   stopped without a pull request, Denden did not land it, or a last repair came to nothing. What
   is so on purpose, such as a wait for an approval, is none. Two requests are enough for a task's
   failure that, as far as the requests looked at show, no program but the running release had,
   and it comes before those with more requests. The choice sees the first five findings, with
   what was said last. Once a repair is on `main`, only requests that began with it count, and
   they have to be as many again. For the second kind they alone are then
   the latest, so 5 of them need a known number.

   A test that failed the check on a commit that then passed it, within one request, fails by
   chance. Once is enough, and these come first. They come from public finished requests among
   the 200 that changed last, and are kept three days from the passing check, by the database's
   clock. One counts only while the request's last version is on `main`, the package the log
   names still has the test in a `_test.go` file, that file is unchanged since it failed, and no
   repair of it is on `main` since. Repairs older than the 25 changes then count too. What was
   found in a finished request's tasks is remembered while choices look at that request, or until a restart.
3. **Pick.** A model picks one piece from [where things stand](standing.md), the roadmap and the
   decisions, or says that nothing fits. It has to quote the words that decide on the piece; a
   quote that the roadmap or that page does not hold, or on which work failed twice among those
   changes, is refused. It can instead name a finding to repair, before the plan, if it still
   wastes work. The repair looks for the cause first, adds no feature, raises no limit, makes no
   test check less, and leaves out no check or review. A rise that larger requests explain, or
   what a person has to decide on purpose, is not picked. After two repairs, on `main` or not, a
   finding is not taken again. If it is still there, the publisher asks once for a
   [proposal](#proposals) on it, capped at 5 dollars, for the owner to decide: at most once a
   day, and not while another proposal goes on or a repair waits to be landed.
4. **Word.** A title that an earlier request had is refused, and so is a request that may change
   a file in a folder holding the rules for writing, publishing and asking. The request also
   asks to take a piece of the plan out of [where things stand](standing.md), so that it is not
   picked again, and can say [what will show that it works](#asking-on-github), in a line that
   the publisher takes out before it starts the change if it could not check it.

The choice's contract cannot check the quote, so the publisher looks it up on `main` before it
starts the request [like any other](#developing-a-change), capped at 9 dollars. A choice is
capped at 3 dollars, the daily proposal at 5, the
[review of the design](#asking-whether-the-design-still-holds) at 3 and the daily
[check of the pieces](#asking-whether-the-pieces-are-there) at 6, so twelve changes a day count
at most 161 dollars, approvals not included. Either provider can pick and word.

What the plan does not decide is not picked, and at most proposed to the owner. Only the model is asked whether a piece belongs to
an open milestone, is free, costs no money and needs nothing from the owner, or whether a
finding is a fault at all: several changes may have broken a test on purpose.

If the last choice, less than a day old, succeeded and picked nothing, the publisher asks for one
[proposal](#proposals), capped at 5 dollars, on what the owner has to decide to bring the open
milestone furthest, and names the earlier ones of this kind so that it asks for something else. It
is named after the choice, such as `undecided-2026123020`; there is at most one in 24 hours,
counting those on findings, and none while any proposal is unfinished or three changes that
Denden chose wait for a person.

A choice is named after its hour, such as `next-2026123020`, and its change after the choice,
so nothing starts twice. One made for an older `main` is started only if less than 24 hours
old; one for an unmoved `main` is started even after days. If nothing was picked, the choice
failed, or the quote was not found, the same commit is not weighed again for a day; once `main`
moves, the next hour may choose again. The publisher sees the latest 200 choices and changes of
this kind.

Code: `internal/planning`, `internal/ask`.

<a name="asking-whether-the-design-still-holds"></a>
### Asking Whether The Design Still Holds

A task can ask the [questions of alignment](design-reviews.md) about what landed. The publisher asks
once a day, and no command or page does. **Nothing acts on its answer yet:** a person or a session
reads it in Den and with `/denden task`.

- **When.** Only where Denden [may start work of its own accord](#choosing-what-comes-next). At most
  once in 24 hours, whatever became of the last one, and only if at least 20 commits are on `main`
  since its head. It neither waits for changes that go on nor holds them up, and it does not count
  towards the changes of a day.
- **What.** The head is `main` as it is then, and the base is the head of the last review, also of one
  that failed, so that a range that cannot be judged is not tried for ever. If more than 100 commits
  landed since, the base is the commit that stands 100 before the end of the range, and the log says
  how many were left out. Where branches were merged, the range from that commit can hold more than
  100. The first review begins 40 first parents back from `main`.
- **How.** It is named after its hour, such as `upkeep-2026123020`, so two desks start one. Its origin
  is Denden, and its cap is 3 dollars, counted on the plan.

`ReviewAlignment` takes a repository, a base and a head, which are full commit IDs on `main`;
whoever asks sees to that, and nothing checks it. A program gathers the commit subjects, the
table of questions at the head, `AGENTS.md`, `docs/decisions.md` and `docs/standing.md` whole
with their differences, and then the `.proto` and Go differences (no tests or `gen/`), at most
300 KB; files that do not fit are left out whole and named or counted. One question asks
whether those three documents keep up with each other and with what landed. It
fails without the table, if the base is no ancestor of the head, for more than 200 commits, or
for text that is not UTF-8. A model of either provider then answers every question once: it
holds, something is only missing, the idea is broken, or it cannot be told. At most three
answers may find something wrong, each with one or two sentences of evidence, a file that was
shown, and the smallest repair. Nothing wrong is a good result.

Code: `internal/upkeep`, `internal/ask`.

<a name="asking-whether-the-pieces-are-there"></a>
### Asking Whether The Pieces Of The Plan Are There

A job that succeeded does not say that the [piece of the plan](roadmap.md#updates-without-a-gap) it
was meant for is there, so a task can judge that from evidence. The publisher asks once a day, and no
command or page does. **Nothing acts on its answer yet:** a person or a session reads it in Den and
with `/denden task`.

- **When.** Only where Denden [may start work of its own accord](#choosing-what-comes-next), and at
  most once in 24 hours, whatever became of the last one. It neither waits for changes that go on nor
  holds them up, and it does not count towards the changes of a day.
- **What.** The repository of the project and `main` as it is then. If `main` is still the commit of
  the last check and that one succeeded or still goes on, nothing is started.
- **How.** It is named after its hour, such as `pieces-2026123020`, so two desks start one. Its origin
  is Denden, and its cap is 6 dollars, counted on the plan.

`CheckPieces` takes a repository and a full commit ID on `main`; whoever asks sees to that. A program
reads `docs/roadmap.md` at that commit. A section with a line that begins with `Kind:` is a piece,
a development goal or an operational goal. Its evidence is each of its `Seen:` lines, and each
section of a document that its `Done when:` or `Holds while:` line links to. A link that leads to
no section is left out. The words and the evidence of one piece have at most 60 KB; what does not fit
is left out whole and its source named. No piece, more than 12, a piece without a name, of another
kind or without the one line that fits its kind, or a document of more than 1 MB fails the task for good.

A model of either provider then judges each piece on its own. A development goal is not started,
partly there or done, an operational goal holds or does not, and either may be unknown. The verdict
says why. Unless it is not started or unknown, it has a source that was shown and a quote of at most
300 bytes that stands there, apart from white space. Unless it is done or holds, it names what is
missing. The model is told to judge only what was shown: a description shows that something was built
or decided, not that it was seen to work. What was gathered names no commit and no time, so a
verdict is [reused](#views) while neither the words nor the evidence of its piece change. So it
says what they showed, and nothing about the time since.

Code: `internal/upkeep`, `internal/ask`.

<a name="decisions"></a>
### Decisions

`Decide` takes a brief and returns the response: one of its options, putting it off, asking
to be told more, or a text of the person's own, which can also go with the others. A brief does
not know what is decided, so alerts and reports can use it too.

[The page](watching.md) shows the brief, and its form goes to `internal/decision`. Denden may
not change either by itself, nor what proposes and what starts the changes. It may change the
other pages, where a script or template could still show a brief wrongly or answer in a
person's name. Only the two reviews and the check would see that.

- **What was seen is what is decided.** The form names a task, whose question never changes.
  Another version of a proposal is another task.
- **Once.** A task takes one answer. An identical reply from the same respondent is accepted
  again and starts nothing. A conflicting answer is refused.
- **Not from another website.** The server takes the form only from a page of the same origin,
  as the browser says, which it does only over https and on the machine itself. So the form
  does not work elsewhere.

**Who may answer: every [person](#who-may-do-what),** except for a yes that is left to [the
owner](#the-owners-approval). A worker cannot, even one that is taken over. Any person may
ask for the same changes, with a higher cap, without a proposal, so a yes without a
signature opens nothing more. The answer in the task says only that it came from a page. Who
gave it is in the record of what people did.

Code: `internal/decision`.

<a name="first-model-provider"></a>
## First Model Provider

The first model implementation runs the unmodified Claude Code program under
the operator's own subscription, within that subscription's limits. Denden never
collects, stores, or shares anyone's Claude login: each operator supplies their
own credential to their own worker. Anyone offering Denden to other people needs
API keys instead. Other providers are other implementations of the same
contracts.

**Asking a model.** Every implementation that uses a model asks it through one
small interface, in `internal/model`, which the Claude Code program and the
Codex program satisfy.
A question has a JSON schema, and the output is read as a typed value. An answer
also names the models that gave it, as reported, and says what it cost, if that
is known, also when it comes with an error. Both are recorded before anything
else is done with the answer. The error says what the task does next: wait,
because a usage limit was reached or the login is refused; fail, because asking
again cannot help, as when the answer would cost too much; or try again, after
any other failure.

**Changing files.** The program can also be asked to change the files of one
directory. It then has tools to read, search, and write there, in its restricted
mode, and none that runs a program or reaches the network. [Writing](developing.md)
uses this. The container tests have the real program, in the version that the image pins,
obey a scripted model that tries to read, search, and write outside its directory, also
through a link, and to run a command. Each is refused.

A question is one request whose cache nothing would read, so the program is run with prompt
caching off. An edit reads its cache again within minutes, so it keeps one that lasts five
minutes, which costs less to write than the hour that the program asks for on a plan.

An editor is also told which files it may not change: those of the head that
[writing](developing.md) would refuse for this request, and the test harness. The
program then refuses to edit or write them while the model still works, which can
choose another way. A path with a character that means something in such a rule
is left out, and so are the last rules if all do not fit into one argument. A new
file in a guarded folder is not in the list. So this only warns early, and the
check of the patch decides, as before. The container tests try it with the real
program too.

What the program prints is limited, and what it says went wrong is cut short and
stripped of the login before it is stored or logged.

**Codex** runs under the operator's ChatGPT plan and only answers questions. Its
tools that run programs, reach the network, or start other agents are turned off,
and its sandbox lets it write nothing. It reports tokens and no price or model
name, so an answer counts against a task's cap as a fixed charge, not as a
measured cost. A review worker has asked it about one real change; the tests use output
that the real program printed for made-up answers. OpenAI
[recommends API keys for automation](https://learn.chatgpt.com/docs/auth/ci-cd-auth)
and describes a plan login as an advanced workflow for trusted, private runners.
The login is never put in this repository or in GitHub's checks.
Its program is always asked for high reasoning effort, and the versions of the
implementations that ask it end in `.1` to set those attempts apart from earlier ones.

**The plan ceiling.** A plan is shared with its owner's other work, so before
Codex is asked, its program is asked how full each window of the plan is, which
uses none of it. At the ceiling, 80% unless a worker is given another and never
above 90%, the task waits until the window resets, and the plan is read again at
least every hour. It also waits if the program cannot say how full a window is.
One answer can still pass the ceiling after the check. The worker setting
`DENDEN_CODEX_PLAN_CEILING` sets it.
In a window of a week, or of a length that the program does not say, the search for defects
that another plan may take stops 2 points below
a ceiling of more than 2%, so that Claude [stands in](#a-second-opinion-while-a-plan-is-used-up)
for it while Codex still gives what else it is asked for, such as its opinion on landing.
Those points are not held for that opinion alone: the other work that Codex is asked for,
such as a write or a proposal, can still use them up. Then there is no opinion, and the change waits for the owner.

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

Code: `internal/model`, `internal/claude`, `internal/codex`, `internal/program`, `internal/runas`.
