# Denden Design

This describes what runs. What is planned is in the [roadmap](roadmap.md), and how it
should work in the [proposal](v2.md). The [original concept](https://github.com/davecarr1024/davecarr1024/blob/main/future-project-designs/denden-origin.md)
uses some [older names](#names).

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
- A link says which items belong together, not which version was relied on.
- Repositories stay in Git. Knowledge stores their URL, commit, and the facts
  and claims taken from them.

V1 selects knowledge by explicit refs and simple link lookups. Richer
composition and automatic expansion wait for real need.

## Views

A view answers: has this contract already been fulfilled for these inputs?

- **Fingerprint.** It covers the contract, its version, and the exact inputs. It
  leaves out the implementation, because the contract rule makes implementations
  interchangeable. The view still records which one produced it, and its
  version. Different assumptions that are written into the input give different
  fingerprints. One that only an implementation makes is not seen.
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

Programs can also call `view.Get` in process. The scheduler uses the same
stored views. Two unfinished tasks can still do the same work.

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

## Tasks: Execution Rules

- **Transitions are pure.** One function, `Apply(state, command, now)`, decides
  every change. The scheduler saves the new state and its transitions in one
  database transaction. Tests use the same function with a simulated clock.
- **The database settles races.** A root task and its descendants form a tree,
  and commands on one tree are serialized by a database lock on its root. Time
  comes from the database clock. Correctness never depends on there being only
  one scheduler process.
- **Order.** A claim takes the oldest of the ready tasks that match the worker's
  offers, and passes over one that is postponed or held back by its budget.
  Among the matching offers that fit the remaining budget, the first wins.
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
- **Monthly budget.** All root tasks also share a budget for each calendar month
  in UTC, set on the server with `DENDEN_MONTHLY_BUDGET`. A claim of a billed
  attempt must fit under it too. It counts what running attempts reserved or
  have already reported, costs reported this month, and the reservations of
  attempts that ended this month without a report. Such claims take turns across
  all servers, so two cannot both take the last of it. A task over the budget
  stays Ready, held by the monthly budget. A server that does not know the
  budget does not enforce it.
- **Plan quotas.** An attempt that draws on a plan with a fixed price names it.
  It bills no money, so the monthly budget leaves it out, although its
  provider's estimate still counts against the request's cap, as a limit on
  effort. The server cannot verify this: it believes what the worker says, so
  the monthly budget is only as firm as the workers' settings.
- **No spending by default.** The cap is zero unless I set one, and without a
  monthly budget no billed attempt starts.
- **Subscription limits.** A subscription has usage limits instead of a price
  per call. Reaching one is not a failure of the task: the task waits and
  records when to try again. Such an attempt does not count towards the limit on
  attempts, so a task can wait like this for as long as it takes.
- **Human decisions.** They have no lease or timeout. An answer names the task,
  whose question and pinned evidence never change, and is accepted once. "No" is a value, not
  a failure.
- **Authority.** Current workers cannot change repositories. Model implementations
  see only allow-listed files at pinned commits, in the work that a check plans.
  Whoever can reach the API can also submit a comparison of other text, so it is
  published only on the local machine. The exact text sent is not
  stored, but can be made again from the task's pinned input and the version of
  the implementation, which both are.
  Denden allows only repositories that are already public.
- **Files of a repository.** `internal/workspace`, which [writing](#developing-a-change)
  and [publishing](#publishing) use, fetches
  exact commits without a credential and treats what they hold as hostile. An
  editor starts from the files of a head commit and only ever yields a patch
  against the base, which holds all that the head and the editor changed. The
  caller's rules say which files it may change. That patch counts once it was checked again and
  applied in a fresh workspace that no editor has reached, and only if it is byte
  for byte what git writes for its result, so that a reader sees all it does. The
  worker still has to confine the editor to its directory and end every process
  it leaves.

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
Scheduler-driven selection comes later without changing any caller.

### Restart And Recovery

The following rules let workers and servers come and go.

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

### The Workers' Secret

The server and its workers share one secret, `DENDEN_WORKER_SECRET`, and neither starts
without it. A client that does not show it may read, submit root tasks, cancel, answer
questions, and retire a view. Everything else is a worker's job: claiming, renewing, and
finishing tasks, reporting usage and readings of plans, submitting child tasks, and writing
knowledge and views. A call that is added later needs the secret until
`internal/authority` lists it as open.

This stops a program from doing a worker's job by accident or for convenience, not a
determined one: whoever may use Docker on the machine can read the secret, and so can
whoever reads Den's data directory as its owner. The publisher takes requests from GitHub
with it as well, although root tasks do not need it. The database has no such guard: its
password is public, but only the containers of one Compose project reach it.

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

## Watching

The server also serves web pages, in light colors, which are a client of the public API.
Whatever glows or moves on them stands for something recorded.

- **The overview** starts with counts, of which those of tasks and money are about the
  open requests. Below, it shows what waits for a person, the open requests with what they spent
  and may spend, [how much of each plan is used](#plan-readings), and the ten requests
  that ended last.
- **The world** draws the requests of the overview as a map, with as many list calls.
  Each request is a region, and each task in it a shape that differs for each sign.
  Each knowledge version that these tasks name has a shape too, once in each request.
  Lines differ for a submitted child, an input from a sibling, a handoff, a reused
  view, and knowledge that a task stored or was given. A pulse runs along a line once, only for a change seen between two fresh
  readings: a new child, a handoff, an input that became complete, a reused view, or knowledge
  stored or given.
  With less motion, what changed is marked instead. Selecting a shape or line shows its
  record, and for a question what it holds up. No shape moves while the page is open;
  *Fit* and reloading arrange the map anew.
  A task stored a version if its contract permits storing knowledge and its value
  names the version, although it may have found it stored already. A server that does
  not know the task's version of the contract cannot tell, and shows nothing as stored
  by it. A task was given a version if its complete input names it.
- **The changes** are the requests for a change among the 200 requests that changed last:
  what was asked for, what came of it, with the pull request or the commit on `main`, the
  rounds, how many findings the reviewers had, and a repair or review that failed. An
  unfinished one also says what it is doing, such as writing, waiting for the check, or
  being reviewed, since when that step no longer waited for another, and why nobody works
  on it if nobody does.
- **A table for each part.** *Tasks* has the state and reason of each task. *Execution*
  has every attempt at them, and what each worker does now, worked out from those attempts
  because Denden keeps no list of workers. *Knowledge* has the latest version of each item,
  and *Views* the stored values, also retired ones. An item and a view have pages with
  their contents. Tables stop at about 200 rows and say so: the latest tasks and views, and the
  first items by name.
  Which knowledge a task read is not recorded, so no page shows it: the map shows
  only what a task was given.
- **A task's page** shows its place among the others of its request, its reasons, input,
  outcome, attempts, cost, and transitions. A question shows the command that answers it.
  Here, on the map, and in `denden task`, a task's cost counts as money only the attempts
  that name no plan, and gives for each plan what counts against the cap; a request's total
  against its cap adds up both.
- **Signs.** A running attempt is lit while its lease holds by the database's clock. A
  parent that handed off is not lit, but its child may be. A question pulses until it is
  answered, unless the system asks for less motion. Every sign also has words.
- **Reasons for waiting:** a value from another task, unfinished children, a person, a
  postponement and its end, a price above what is left of the cap, or a contract version
  that this server lacks. If the reason is not known, the page says so.
- **Old facts.** A visible page asks again every two seconds. If no answer comes for a
  few seconds, or the page was hidden, it says that its facts are old and puts out every
  light until it has new ones.
- **Safety.** Reading a page changes nothing. The server refuses requests for pages and
  for the API that name another host than localhost, a numeric address, or one in
  `DENDEN_SERVER_NAMES`. Pages escape text from outside, show its control characters,
  cannot be framed, and load nothing from elsewhere.

## Plan Readings

Denden keeps the latest reading of each subscription plan: for each of its
windows, the percent used and when it resets, when it was read, and the percent at
which Denden stops asking. It counts everything that uses the plan. Workers that
hold a login report it to the server, which never lets an older reading replace a
newer one. A report that fails stops no work. The overview and `denden plans` show
it. Nothing acts on it yet, and no model is ever asked only to read it.

- **ChatGPT:** the reviewer reads it from Codex's program before each question, and
  every 15 minutes, which uses none of the plan.
- **Claude:** Claude Code says it beside an answer, so it is only as fresh as the
  last one. Denden does not ask for it in any other way, because no documented way
  without asking a model was found. Version 2.1.358 said it against a made-up
  server; that Anthropic says it to a token from `claude setup-token` is unproven.

A plan that was never read is *not known*, and so is a window that has reset since
it was read. Denden stops asking Claude only when the plan refuses, at 100%,
because that plan is for Denden alone.

## Den And Backup

[Den](../README.md#den), originally Home, runs apart from development copies.
Its Compose project, image tags and data directory keep their original names, so that an
upgrade finds the same data. Its pages show the name in `DENDEN_INSTANCE`, which Compose
sets to Den for a copy with a named database volume.
With Linux and Docker running, Den stays up. Docker's `always` policy brings back the
database, server and ordinary worker. The optional launcher starts the Linux
environment when needed on ChromeOS. It waits up to a minute for `/readyz`,
then opens the page even on failure. It never upgrades Den.

`scripts/den.sh` builds from a commit, and the old `scripts/home.sh` forwards to it. A
backup holds the database dump, each table's row count and hash, the commit, and the
page's address. It stays on this machine.

**Private workers** get a login that nothing else has. `den.sh login claude` keeps a token
of a Claude plan in Den's data directory, readable by its owner alone, and starts the
[writer](#developing-a-change). `den.sh login codex` signs in to a ChatGPT plan with a
code, keeps that login in a volume of Docker, because Codex renews it there, and starts
the [reviewer](#reviews). A backup holds neither. An upgrade first lets these
workers finish what they were paid for while Den goes on, for up to 36 minutes. Each upgrade and restore builds
that worker's image and starts it again, if the version has one. Whoever may use Docker on
the machine can read the token there. `den.sh budget` keeps the monthly budget in the same way.

`den.sh` makes [the workers' secret](#the-workers-secret) by itself and keeps it in Den's data
directory too. It is in no backup. If the file is removed, the next `den.sh up` makes another
and starts Den again with it. A server that is Den refuses the secret for development, which
is what an older `den.sh` would give it.

On [a server](hosting.md), Tailscale passes requests from the owner's devices to Den,
which still listens only on its own machine. `den.sh` reads the host name that those
devices use from `public-name` in Den's data directory, and the server accepts it. The server also
follows `main`, [deploying](hosting.md#deployments) its newest commit once that has passed
`presubmit`.

An upgrade stops Den and backs it up. It rehearses a restore and migration
in a new volume, checks the old contents and starts the server there before
switching. A failure before the switch leaves the old volume intact. After
the switch Den may have accepted new work, so going back needs an explicit
restore. The previous volume survives to the next upgrade. Upgrades must
descend from the installed commit. Complete or cancel any unfinished work
whose contract the new version lacks. See [recovery](../README.md#den).

## Pull Requests

[Delivery](../AGENTS.md#delivery) has the rules for people and agents. This is what the
scripts do for them:

- `make review` shows Codex every commit since `main` and the whole difference, including
  staged work. It keeps the report on this machine, and posts it only when told to.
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

## Developing A Change

`DevelopChange` goes from my request to an open pull request whose head passed the
check, and was reviewed. It works in rounds, and each step is a task:

1. `WriteChange` in the first round, and `FixChange` afterwards, returns a patch: the
   whole change against the base of the request. If `main` has moved, a repair is brought
   up to it before it is published, so that it is not checked twice.
2. `PublishChange` makes a head of it, and `CheckChange` returns GitHub's verdict on
   exactly that head. A failed check is a value, because a failed task would stop
   everything that depends on it.
3. `NextStep` has a head that passed [reviewed](#reviews) by both providers, and opens the
   pull request if no finding is blocking. Then it asks for it to be
   [landed](#landing-ordinary-changes). Otherwise it submits the next round. So it does,
   but only after the first review, for a finding ranked *should fix* in a file of the
   change, because asking for it later costs a change of its own. The fixer is shown the
   patch, the cleaned log of the check, and the findings that are more than minor.

**Everything a round knows is in its input,** the finished rounds included, so an
attempt that starts over decides the same. No worker is held while a check runs
elsewhere in the tree, and a worker that stops loses no patch that was paid for.

**It stops** at the last round, or when a fix changed nothing. Its value says why, unless a
head passed the check: the latest one that did is opened, whatever became of the repairs
after it, because the `NextStep` that saw it pass waits for them. If a repair failed
outright, the value says why in `repair_failed`. Its `rounds` then go up to the first one
after the opened head, although later ones may have been tried. There are three rounds
unless I ask for up to six, which is what a tree has room for.

**It keeps up with `main`.** If `main` has moved, `NextStep` has the patch brought up to it
before a head is reviewed, and again before a head without a blocking finding is opened.
The new head is another commit, so it is checked and reviewed like any other, in the same
round. That happens twice at most. After that, or if both changed the same lines, the head
is opened as it is, on its old base, and a person decides. The same happens if the new head
comes to nothing, so what passed is not lost. So several changes can be under way at once,
and usually all of them land.

**Findings are advice.** The fixer judges each of them, and says in its explanation which
it did not follow, and why. If it follows none, the change is opened as it is, and the same
head is not reviewed again. The value of `DevelopChange` holds the last review of the head
that was opened, so whoever lands it sees what is still open. A review that fails, such as
for its size, is noted there and stops nothing. One that nobody can take on, because no
reviewer runs or its plan is at its limit, makes the change wait. `-no-review` does without.

**A patch repeats its request,** and the contract refuses one that does not, so a
writer cannot widen what it may change.

**Writing.** A worker with `DENDEN_WRITE=claude` offers `WriteChange`, `FixChange`, and a
[second opinion](#reviews), one task at a time. To write, it opens a workspace of its
own and has Claude Code [change the files](#first-model-provider), from the base or from the head
that failed. The patch is the whole difference from the base, judged by the write rules
of `internal/workspace`. Before that, each `.go` file outside `gen/` that the model changed
or added is formatted as `gofmt` does, if it parses, so that a slip in layout does not cost
a round. If the request names a contract file under `proto/`, the worker also has `buf`
make its code in `gen/` again, with its own list of plugins and not the repository's. If
an edit breaks the rules, `buf` does not start. If the contract files are wrong, that
code stays as it was, and the check says what is wrong. A refused or empty patch fails the
task at once, because asking the same again would most likely cost the same for the same
answer.

**A limitation:** the contract's rule also looks at what Denden may write, so a stricter
policy changes the rule without a new version, against
the [contract rule](#the-contract-rule). Two servers of different age can then judge one patch
differently. Nothing forbidden gets out, because the publisher applies its own current
policy to every patch.

**Asking for a change:** `denden change -cap DOLLARS REPOSITORY TEXT`, which pins the
newest commit. `-may-change` names an existing test or another protected file that the
request allows to change.

**Not yet:** the reasons for not following a finding are lost if the fixer changed
nothing at all. A round that what is left of the cap does not cover is still started, and waits, *held by budget*, instead of ending with that reason. So does a review.
A head that passed waits with them, and cancelling the request gives it up; cancelling only
the round or the review that waits has it opened.

## Reviews

`ReviewChange` reviews the commits from a base to a head of a public GitHub
repository once; the base must be an ancestor of the head. It submits four tasks
and hands off to the last:

1. `PrepareReview` gathers what the reviewers see: every commit since the base,
   with its message and patch; the difference between the two trees; in full, as
   they are at the head, the files that differ or that some commit touched, also
   if the change as a whole does not keep that; and `AGENTS.md`, `CLAUDE.md`, and
   this design as they are at the base, so that a change cannot relax the rules
   of its own review. Files that the head does not have, and generated and binary
   files, are named but not shown in full. A change that does not fit in a stored
   value, about 768 KiB, fails before anything is paid for.
2. `FindDefects` and `FindSimplifications` ask a model about that material, and
   may run in parallel. No model is asked about a change of no commits. The
   answer's schema lists the material's files, if there are 1 to 250 of them, so
   a model cannot name another one and lose the answer to it. Each finding has a
   rank (blocking, should fix, or minor), a file of the material, and the
   problem.
3. `CombineFindings` puts both lists together and leaves out nothing.

A worker with `DENDEN_REVIEW` as `codex` or `claude` offers all of these and nothing
else, one task at a time, so both reviews then come from one provider. Its attempts
are recorded as drawing on that provider's plan, so they do not count against the
monthly budget. If a person asked for the review, that person decides what to do about
it.

**A second opinion.** [The loop](#developing-a-change) acts on the findings itself, so it
also asks for a `SecondOpinion` on the same material. Only the
[writer's worker](#developing-a-change) offers that one, as a question of its own that
knows nothing of the writing. So Codex and Claude both look, if the reviewer is Codex.
If one of them fails, what the other found still counts, and the result says what is
missing. `denden review` asks for no second opinion.

No known cases yet show what such reviews find or miss.

## Publishing

A publisher is a worker of its own, started with `denden publisher`. It alone holds
the private key of a GitHub App, serves one repository, and asks the App for tokens
limited to that repository and to writing contents and pull requests and reading
workflow runs. It offers five contracts:

- `UpdateChange` returns a patch against the newest `main`, in the form that git writes
  there. If that has not moved, the patch stays as it is. The task fails if `main` has all
  of the change already, or changed the same lines.
- `PublishChange` applies a patch in an isolated workspace
  under the rules for what Denden may write, makes one commit of it, and pushes it
  to `presubmit/denden-<commit>`. The commit depends only on the base, the patch,
  and its words, so asking again gives the same head and starts no second check.
- `CheckChange` reads GitHub's `presubmit` check of that head. While it runs, the
  task is postponed and holds no worker. A run that could not judge the change is
  started again on another check branch, three times at most. A failed check is a
  value, with the end of the failed jobs' logs, cleaned and at most 16 KiB.
- `OpenChange` opens the pull request from `denden/<commit>`. It asks GitHub
  whether the head passed, and does not believe its input. It fails if the pull
  request, found or just made, is at another commit. The pull request says who reviewed
  the head and what they found, as the server has it on record, or that nobody did.
- `LandChange` moves `main` to the head of an [ordinary change](#landing-ordinary-changes).

It refuses a patch whose added lines or words, as they came or as they would be
published, look like a key or token. It pushes
and opens nothing until a ruleset restricts updates of `main`, but it cannot see
who may bypass that rule. Check branches are kept.

### Landing Ordinary Changes

`NextStep` asks `LandChange` to land the pull request that it opened. That happens only if
all of this holds for exactly the opened head:

- **The project allows it.** `.denden/project.json` says who lands, `denden` or `person`,
  and lists the folders and files of an ordinary change. It is read at the commit that the
  change is based on, so no change brings its own, and Denden's writer cannot touch it.
  This repository says `denden`, for the pages, the words of the output, the drift check, and
  the steps of a change, without the program that runs the writer's model. A path that it
  does not list waits for a person, so a new folder does too. Below that is a floor in the
  code: what decides, guards, or tells reviewers what is right is never ordinary, whatever
  the file lists.
- **Two providers reviewed it,** and neither found anything blocking. `LandChange` looks
  up both tasks at the server and does not believe its input. Only the task that asked for
  both reviews can use them, so nobody can pick the best ones. The whole work may hold no
  other review of that commit. A finding that the fixer disputed still blocks.
- **Denden wrote it, as it was asked.** All of it began with a request to `DevelopChange`,
  from its first round on, and the patch answers that very request, at most on a newer
  base. So nobody can hand in a patch of their own, have the same one reviewed again until
  two reviewers find nothing, or widen on the way what the request may change.
- **It takes nothing away, and is not large.** It deletes no file, and no test function
  unless that moved to another file of its folder. It adds and deletes at most 400 lines,
  because reviewers miss more in a large change. A row that is gone from a table of cases
  is not noticed.
- **GitHub agrees.** Every run of the check for that commit passed, a ruleset still
  restricts updates of `main`, and the pull request proposes that commit for `main`, is
  open, and is no draft.
- **`main` is still at its base,** because the check and the reviews are about that. Then
  `main` moves to that very commit, never by force. GitHub refuses if `main` moved at the
  last moment, or if a rule keeps the App out.

If something does not hold, the value lists every reason, and the pull request stays open
for a person. A failure of `LandChange` does the same. If the file says `person`, that is
one of the reasons, so the others show what Denden would have done.

**To stop it at once,** take the App off the bypass list of the ruleset `main-owner` on
GitHub. That needs no landing and no working Den. Closing a pull request, or making it a
draft, keeps only that one from landing, and only until the publisher has looked, which
can be seconds after it opened. Changing the file takes effect for the changes
that start from it.

**What this does not guard against.** Den runs whatever is on `main` within about half an
hour, beside the key of the GitHub App and the logins of both providers, and a server or a
worker is one program. So an ordinary file could hold code that does what no ordinary
change may. Nothing but the two reviews and the check would see that, and reviewers can be
wrong together. Whoever reaches Den can ask for a change, which then lands after the same
reviews and check. The App also could move `main` to any commit that passed the check, if
its key were stolen.

**Not yet:** a setting of an organization or of a person. And a change that does not fit
onto a moved `main` is left to a person, instead of being given to the fixer.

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
- `/denden task ID` shows any task, and `/denden cancel ID` stops one.

These are the commands of the [command line](#services), and it runs them. A line of
three dashes ends the text, so that a signature can follow.

**Who may ask:** only the owner of the repository, as GitHub says. A comment that was
edited does not count, because others with rights here may edit it, and neither does one
that an App makes under its own account. One that an App makes for the owner counts as the
owner's, which is how a session asks. Nothing else on GitHub gives Denden work. A cap can
be at most 15 dollars, and the [monthly budget](#tasks-execution-rules) and the ceiling of a
plan hold as for every request.

**Answers** come as comments of the App: one with what the command printed, and for a
change or a review that started, another with the task once it has ended. The middle of a
very long answer is left out, and `denden task` at a terminal shows all of a task. A task
that ends more than a week after its request is not reported any more, and
`/denden task ask-NUMBER` still shows it. Answers are public, so what looks like a key is
removed, and nobody is notified by a name in them.

**Nothing is kept beside GitHub and the tasks.** The task is named after the comment, as
`ask-NUMBER`, so a request starts one task however often it is read. A hidden first line
says which request an answer is for, and counts only in a comment by the App's own
account. If an answer comes back under another account, the publisher takes no more
requests, because it would repeat itself. When GitHub or the server does not answer, it
looks again. An answer can appear twice if GitHub shows the first one late.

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
mode, and none that runs a program or reaches the network. [Writing](#developing-a-change)
uses this. The container tests have the real program, in the version that the image pins,
obey a scripted model that tries to read, search, and write outside its directory, also
through a link, and to run a command. Each is refused. What the program prints is limited, and what it says went wrong is cut short and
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

**The plan ceiling.** A plan is shared with its owner's other work, so before
Codex is asked, its program is asked how full each window of the plan is, which
uses none of it. At the ceiling, 80% unless a worker is given another and never
above 90%, the task waits until the window resets, and the plan is read again at
least every hour. It also waits if the program cannot say how full a window is.
One answer can still pass the ceiling after the check. The worker setting
`DENDEN_CODEX_PLAN_CEILING` sets it.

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
