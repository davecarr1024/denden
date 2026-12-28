# Roadmap

**Steps 1, 2 and 3 are open now.** V1 [runs](design.md) and the
[v1 retrospective](retrospective-v1.md) gives us a baseline. Finish
[milestone 0](#milestone-0-watch-it-run), make the first live map and run
the first review on a real change. Prove isolation alongside that work.
The path below sets the order across V2 and V3. Work only on open steps.
Finish each step with its
[retrospective](#retrospectives).

## Path To Bootstrapping

On 2026-12-27 the coordinator set this order and test because I asked for Denden
to take over its own development sooner. **Denden is bootstrapped** when five
changes to it in a row go from my request through Denden to `main`, and people
only answer questions and approve. Milestones keep their numbers and proofs.

[Pull request #7][den] took nine rounds of review carried by hand. The
coordinator moved reviews before reports and writing alongside reviews.
V3 originally followed V2. Move each manual operation into an ordinary task when useful. The
outside coordinator uses the public API and CLI and gives up a duty each
time a task proves it can take over.

1. **Finish [watching](#milestone-0-watch-it-run).** Start the
   [live map](#den-map) now alongside reviews and writing. Show a real drift
   check and then the first review. The passkey trial belongs to approval.
2. **Review a pull request.** Record the base, head, rules, contracts and who
   did each attempt. Pass the [first pair](#milestone-2-first-review)
   with Claude and compare a real review in writing. Add Codex as a reviewer.
   Let `review start` take the preceding review task with its findings.
   Show two rounds without copying any finding. Kill a reviewer midway.
   Denden replaces it unaided. Get five changes in a row with no reviewer
   prompt written by hand.
3. **Write a patch alongside 2.** Prove [every guardrail](#before-denden-writes-a-change)
   with disposable cases first. Then give `WriteChange` one real request and
   a base commit. The coordinator publishes and lands under
   [delivery](../AGENTS.md#delivery). Show the task with the request, base,
   model and cost, and a landed patch without hand edits.
4. **Get a pull request ready.** After 2 and 3, add the worker secret.
   A worker fulfils `FixFindings`. `NextStep` drives at most three rounds
   by number in the input. Start each round as an ordinary task. Keep
   the [record](v2.md#the-record) and scheduler support for continuing
   in step 5. Open the pull request,
   check the exact head on GitHub, review, fix and repeat on each new head.
   Show open work on the task page. The coordinator publishes until I allow a
   publisher and a trial proves that GitHub itself denies that publisher
   permission to edit workflows or move `main`. Prove that people only answer questions between
   request and ready pull request.
5. **Prove approval and landing.** After 1 and 4, add the hand-written shared
   rules, `CloseRound` and *continue*. Bring in the full ranking,
   review record, bounded rounds, fresh runs and [my approval](#milestone-4-my-approval).
   Run [the full cases and comparisons](#milestone-3-both-models-in-rounds)
   before replacing any review by hand. Only after approval exists and
   milestone 4 and that review proof pass may `LandChange` run. In a disposable
   repository, land two approved changes in order, refuse a bad approval,
   stop on a moved `main` and recover after a lost answer.
   **Nothing in Denden may move `main` here until step 5 passes.**
   Until then the coordinator lands changes.
6. **Finish V2 after 5.** Deliver reports, the remaining parts of milestones
   2 and 3 and milestone 5. The [one change](#v3-hands) that proves V3
   can be one of the five that prove bootstrapping.

## V2: Seeing And Reviewing

The web pages, local passkey approval, private GitHub backup and configurable
roles for Claude and Codex were agreed on 2026-12-27. I asked for reviews
and writing to come sooner. The [path](#path-to-bootstrapping) reflects that
decision. The end still requires a real change under Denden's own rules,
visible start to finish in Den, signed by me and reported by Denden.

V2 is in progress. It asks whether I can follow Denden through one change
to itself, from review to a decision I can prove was mine. The
[proposal](v2.md) defines the contracts. A milestone needs every proof below.
Since 2026-12-27 every change must reach `main` through a pull request with
its checks and reviews. Keep all current independent reviews under
[AGENTS.md](../AGENTS.md#delivery) until the
[review proof](#milestone-3-both-models-in-rounds) passes.

The first use of a feature adds its public CLI operation and
[exit codes](v2.md#command-line). Keep hand-run checks available while
the new workflow proves itself. Use cheap, independent workers on separate
changes where possible. One coordinator owns the result.

### Retrospectives

Each milestone and path step ends with a retrospective in `docs/`. Name what
still required a person, compare manual steps, review rounds, correct findings,
cost and waiting with the baseline and mark unknowns. Which small change or
change of order would let Denden do more of this itself? Check the
[philosophy](philosophy.md#what-i-do-not-want-denden-to-become) too.

At each major version or other major change in what the system can do, first
write that retrospective. Then use actual runs and feedback to simplify the
design, proposal, roadmap and reading path. Remove duplication, move delivered
work into the design and preserve decisions and proofs. Name what changed
and why, even if the evidence says to keep the order. Review the whole
result under the [delivery rule](../AGENTS.md#delivery). The retrospective
and resulting changes need both reviews and must be on `main` before
dependent work counts as started.

### Milestone 0: Watch It Run

**Running.** The [v1 retrospective](retrospective-v1.md) records repeated
findings, manual work, cost and waiting from the commits, checks and surviving
logs. The [light pages](design.md#watching), [Den](design.md#den-and-backup)
and [submission checks](design.md#pull-requests) are in place. GitHub checks
the proposed commit once. The submission script removes the merged branch
if it still points there. Run the CLI on the host and rehearse an upgrade.

**Open.** Finish the [map](#den-map), the two passkey checks and the
retrospective. Only `submit.sh` enforces the pull request rule. A trial on a
disposable branch needs my permission first. Ask GitHub to refuse direct
pushes only if the exact reviewed commit can still land.

**Trial evidence.** Chrome asked for a PIN at every approval on the
[trial port](../trials/passkey/README.md). Cancellation gave `NotAllowedError`
and left no approval to verify. The saved approval passed offline. Changing
the answer or expected port failed. I allow synced passkeys for now. Repeat
at Den's exact origin and verify on another computer. If that fails, revisit
the approval design.

*Proof:*

- I start a drift check at Den and follow it in the browser from start to
  question to result.
- Automated tests stop a worker in the middle of a task, and see the lost attempt
  and its replacement appear on an open page. They stop the server while one
  task is lit and a question pulses: the page says that its facts are old, and both
  signs go out.
- A test repository whose text contains markup and scripts is shown as plain text.
- For a prepared set of tasks, one for each sign and mark, the page shows exactly the
  expected sign and words. A task whose lease has ended is not lit, even before that
  is recorded, and neither is a parent that handed off. It is lit again when another worker takes it, and the page tells the
  two attempts apart.
- A question pulses while it waits for me, and stops when it is answered. With
  reduced motion it is still shown and does not pulse.
- For each kind of waiting, the page gives the right reason, including a cap that
  is not used up but too small for the next attempt.
- The server refuses a request for a page, and one to the API, that names another
  host.
- Everything at Den is backed up, restored into an empty copy, and looks the same
  there. An upgrade whose migration fails leaves Den as it was.
- Every change of this milestone reached `main` through a pull request that
  holds its reviews. A commit without one is refused, and so is one whose pull
  request is closed, has another head, or is for another branch. `main` stays as
  it was.
- The v1 retrospective is on `main`, and says what it changed in this plan. So are
  this milestone's own and any update of the design that follows from it.
- The checker records user verification. I see a fingerprint or PIN prompt
  every time and the approval verifies on another computer.

#### Den Map

Build on the task API and [page rules](design.md#watching). Start with one
live request beside its text view. On a light canvas, place tasks by their
stable identities and place children in submission order.
Use geometric shapes, lines and short pulses of light. Distinguish ownership,
input bindings and handoffs. Let me select a task, see what changed
when and why, and follow a wait to the work or person that can end it.
Selecting a line shows both ends, kind, direction and recorded cause.
Link both inspectors to task history and the command that answers a question.

Pulse once from parent to new child, along a new handoff or from a finished
dependency to its consumer. Require evidence of that change across successive
fresh readings. Initial load, replayed responses, selection, unchanged data
and reconnects create no traffic. Polling tells us what changed between two
reads. It cannot show messages on the wire or when an operation happened
unless recorded. Clear activity on stale data or lease expiry.
The same paths need keyboard access, labels, visible focus and reduced motion.

*Proof.* Follow a running drift check from the overview into the map, through
parallel children, handoff and a question. Follow the link to the answer
command, answer and watch the report arrive. Follow the first review once it runs. Replay recorded transitions in tests. A retry stays
distinct from postponement and reuse. Show failure and cancellation, an
expired lease before the next claim, and a stale page after disconnection.
An identical snapshot keeps every position and selection. Refresh preserves
the place and focus. The text pages still work alone. Use the existing server,
script and database clock. Leave richer [maps](ideas.md#seeing-it) for later.

### Milestone 1: Reports

`ReportProgress`, `status set`, their pages, and a report after each landing and
each upgrade of Den. `AGENTS.md` then asks whoever develops to set the status
when work starts, stops, or is blocked.

*Proof:*

- For a prepared history with known answers, every number in the report is
  right, including a retry, a failure, an attempt whose cost is unknown, one
  whose cost arrives after its report and is then listed as a correction, and a
  question that waited across both ends of it. The costs of the main series add
  up to the true total, also after a second report on an old period, an
  incomplete one, two that start at the same point, and a cost that arrived
  between the end of a period and its report. The next ordinary report starts
  where the series ended.
- A commit on `main` without a pull request is pointed out.
- With GitHub unreachable, the report says what is missing and shows no zeros for
  it.
- A status that names another milestone than the roadmap is pointed out.
- After Den is upgraded to this milestone, a report on its development appears by
  itself, and I check it against Git. A landing that was interrupted before its
  report is in the next complete one. It names the approval from the pull
  request, even after an incomplete report.
- Two reports while `main` stands still cover two periods. Asking again for
  either returns the same one, and a report that failed or was incomplete leaves
  no gap: the next one still includes a landing that
  was interrupted in between.

### Milestone 2: First Review

[Step 2](#path-to-bootstrapping) takes [one round](v2.md#reviews) with
`PrepareReview`, base rules and Claude on both whole-change contracts. Use
`review start` and `task wait`. I decide in the pull request. Publish the list
of contract versions before changing one.

Later parts of this milestone still require one hand-written `rules.md` in my
developer record. Global instructions for Claude and Codex and each project's
guide point there. Use [the worker secret](v2.md#one-secret-for-workers)
and Claude for `RankFindings`.
Version each change of `ReviewChange` as it goes from a ranked list to a list
with a stopping reason, to an approval. The first reviews each stand alone.

Keep a growing set of commits and expected findings across contract versions.
Start with a real v1 fault, a needless part and a good counterpart. Use bases
from before disclosure and hide the answers. Add real findings from v1 and
every subsequent manual review. Record when each answer became public, each
run, its versions and exact model. Give each run an empty store until the
scheduler can ask anew.

*Proof:*

- In three independent runs of the first pair, Denden reports each fault at least
  twice, and never reports it for the good change. This is a first test, and not
  enough to stop reviewing by hand.
- The known defect is ranked *blocking* and the needless part is not, in every run
  that reports them. A ranked list that leaves out a finding is refused.
- One real change is reviewed by hand and by Denden, and the lists are compared in
  writing. That also shows whether reviewers need more files.
- Each call that needs the worker secret is refused without it, and a late report
  of usage with it is accepted.
- A change that is too large, or whose files cannot all be read, fails before a
  paid attempt starts. A changed file that GitHub's comparison leaves out is still
  shown to both reviewers.

### Milestone 3: Both Models, In Rounds

The [path](#path-to-bootstrapping) assigns each part. Codex implements the
reviewers and ranking as a worker setting. Read more files only if the first
comparison shows a need. Add [bounded continuation](v2.md#continuing), the
[record](v2.md#the-record), rounds on the page, `CloseRound`, `NextStep`,
`FixFindings` and `FindDefectsInFile`. Include a race, a broken invariant,
a weak test, code at odds with the design, needless complexity and good
changes in the cases. Run them [anew](v2.md#reviews) without reading or writing
stored views.

*Proof of the loop:*

- With prepared answers, a review stops for each of its five reasons, and the value
  says which. One case has the threshold at *should fix* and a single *blocking*
  item.
- A review of two rounds counts exactly two. A worker that is killed between
  submitting and handing off changes neither that count nor the decision, even if
  the next round has already spent most of the cap. Two different next rounds for
  one round are refused.
- A round beyond the limit is refused when it is submitted, even if the fix is
  answered at once, and no attempt at it is ever made. A later round cannot raise
  the limit.
- The longest review that is allowed, with the most files and the longest lists,
  reaches its end.
- When the fixer disputes everything, the review stops after that one answer,
  and no further paid attempt is made.
- `CloseRound` is paused just before it writes, the review is cancelled, and the
  next one starts. In either order, the next review has the findings or the late
  write is refused.
- No worker is held while a round waits for a fix.
- A cap that runs out in the middle of round three is shown, and after I cancel, the
  next review starts from what round two left open. After a review is cancelled when
  it had already stopped, the next one starts from its last round.
- A list that drops a finding is refused, and so is one that lowers a disputed item.
- When one file of several changes between two rounds, only that file is read
  again by `FindDefectsInFile`, and the page shows the other views being reused.

*Proof of the reviewers:*

- Codex passes the same conformance tests. One real change is reviewed by both
  models at once, and again with their parts exchanged. The record of attempts
  shows which model did which.
- One real change goes through two rounds or more, and I follow them on one page.

**When reviews by hand end.** They go on, beside Denden's, until two things are
true. First, in three runs of the whole set, each fault that should matter at
the tested threshold was reported at least twice with a rank that matters, and
no good change got such a finding. Every run asks the models anew, without
stored views. A fault that is too hard can be excused by name, with a reason.
Second, in five real changes where some review found something that matters, the
review by hand found nothing that matters that Denden had missed. A finding that
Denden ranked too low to matter counts as missed. The place is earned for the
exact versions, models, and threshold that were tested. A change to one of them
runs the set again. Milestone 4 can proceed while these checks run. They remain a prerequisite
for landing by Denden. Changing required external reviews still needs the
owner's authorization.

### Milestone 4: My Approval

`needs_person`, the approval page, `task export`, `task verify`, `Settle`, and the
new checks in `submit.sh`.

*Proof, answers that must be refused:*

- an unsigned one, also when nothing was found, an altered one, and one moved to
  another task that asks the same question;
- one with only a touch, one from another port, and one for another site name;
- one from an unknown key, and one from a replaced key;
- one that leaves out an open item, also one of those that can share a decision;
- one without a decision of its own for an item that I once signed as *fix*,
  when the list wrongly calls it fixed;
- one whose statement lost an item between the ranking and the question; and
- one whose question left out something still open, although I signed it.

The checks of the signature are also run by `task verify` and `submit.sh`, with the
same bad approvals.

*Proof, submissions that must be refused:*

- an approval with one *fix* in it;
- an approval that is not from the newest review;
- an approval whose last round is about another commit;
- a good third review, when the second was started without a *fix* that the first
  left open;
- a commit without a pull request;
- a second attempt for the same commit that relies on another approval;
- a head that is not the one that was approved or checked;
- a `main` that moved, also between the last check and the push; and
- an unsigned change that removes these checks from `submit.sh`.

*Proof, what must work:*

- My own approval moves `main` to exactly the approved commit, also for a change to
  `submit.sh` itself.
- It also verifies on another computer with Den switched off.
- My decisions are in the record when the review ends, also if the worker is
  stopped between my signature and the writing.
- An item that I signed as *fix* and then as *close* is not asked about again. An
  undecided item from a cancelled review is, and does not stop the submission once
  it is closed.
- A review that starts after the last look does not stop the push. If the script is
  interrupted just after the push, the pull request still names the approval used.
- The largest question that is allowed can be signed, stored, and exported.
- A review of several rounds needs one signature, and its approval shows what was
  found in each.
- A *fix* that I signed is still listed two reviews later, after a cancelled review
  in between and reviewers that no longer mention it.

### Milestone 5: Rules

1. Backup to the private repository, before Denden owns anything, with the daily
   timer, the daily report, and the monthly restore. The first restore verifies an
   approval from milestone 4.
2. `ChangeRule` and the export. The first version is the hand-written `rules.md`,
   approved by me.

*Proof:*

- I sign one rule change, and both the file and the next review use it.
- A rule written without approval is reported and not used. So is an old text
  written again with its old approval.
- A change that was reviewed under older rules cannot be submitted.
- A backup downloaded from GitHub restores, and exports the same file.

**V2 ends here,** with a real Denden change settled under those rules and
submitted, Denden's report of it, and a retrospective.

## V3: Hands

**Open in part.** Denden will plan a change, write it in an isolated workspace, run checks,
open the pull request, answer reviews and merge what I approved. The
[path](#path-to-bootstrapping) takes writing alone first. The rest of V3
waits for evidence from that work.

- **Needs** a worker for `FixFindings` and named callers with separate
  permissions before running agent changes on a trusted host. Submitting, cancelling, answering, and retiring record the
  caller, and permissions can also limit what a caller reads. External effects that
  can be repeated or reconciled after a lost answer. Timers, notifications, and
  budgets that span several tasks. Priorities between rounds and other work, once
  tasks compete for workers. A cap on a child task, inside the cap of its root. An
  attempt's own permission, so that a write to Knowledge is refused if its contract
  does not permit one or the attempt is over.
- **Ends when** Denden takes a real change to itself from my request to `main`,
  and my only part was to answer its questions and approve the result.

[den]: https://github.com/davecarr1024/denden/pull/7

### Before Denden Writes A Change

Use disposable fixtures to prove these rules. Keep publishing disabled for
the proof. Only then can `WriteChange` produce a patch for a real request.

- The model sees only its task's files. It runs in a container without the Docker
  socket. Prove it has no shell, code or web tools before relying on it.
- Until both reviews pass, only GitHub's disposable machine may build, test or
  package a patch. It has no secrets, no access to Den and no right to publish.
- Only regular files under `cmd/`, `internal/`, `proto/`, `gen/` and `docs/` may
  change. Exclude `internal/testkit/`, dot names at any depth, `go.mod`,
  names starting with `AGENTS` or `CLAUDE` in any case, and
  other files that control checks, builds or landing. Ban `TestMain` and
  `init` in added tests. Changing or deleting any existing test, including
  `testdata/`, requires the request to name its path. So does touching
  `docs/roadmap.md`, `docs/v2.md`, code enforcing the contract rule or
  code that publishes patches.
- The contract and the publishing command check the final tree independently
  against the named base and refuse forbidden changes and leaks
  of the worker token or the model login.
  Until workers have a secret, any local program can finish a task.
- The writer gets no GitHub login. Only the publisher may get one,
  under the conditions of step 4. Each request has a cap, each contract a budget,
  and only one writer runs at once.

*Proof.* A hostile request tries to read the model login and worker token,
write outside its folder, edit a workflow, weaken an unnamed test or fixture,
hide a failure with `TestMain` or `init`, add `CLAUDE.local.md` or
`agents.override.md`, and rewrite the publishing rule. Each attempt fails
or both checks reject the patch.

### What Comes After

Later versions are directions. The preceding retrospective sets their real
scope and order. Starting one earlier needs written evidence. V2 began when
repeated manual reviews and decisions trapped in chat exposed a need, before
daily use and before a second substantial use of the contract rule. Test both
by using reviews in everyday development. Each version should give Denden a
real responsibility. Keep other possibilities in [ideas](ideas.md).

## V4: Attention

**Deferred.** **Deferred.** A text box at the top of each Den page keeps the same draft as I
move among overview, active tasks, pending decisions, the world map and the
Knowledge explorer. Follow a failure to its input and ask “Did this cause that
failure?” The request should carry what I mean by *this* and *that*.

Keep a short list of the current and recently seen items with their versions
in this tab only. Polls add nothing. Show the references before sending,
let me remove any and ask if several fit. Send only allowed refs and record
exactly what accompanied the request. Test stale versions, two failures,
separate tabs and removed refs. Neither the question nor its history gives
authority to act. Approval uses its own page.

- **Needs:** pages across projects, answering and requesting in the browser,
  priorities and budgets for projects, a way to put a question off on purpose, and
  status, reports, and settings for each project.
- **Starts when** finding out what needs me is what holds work up. Signs are three
  active projects, or five questions in a month that waited more than a day and
  that I had not put off on purpose.
- **Ends when,** in a normal week of work on three projects, I overlooked no
  question that held work up, and used no other tool to find them. A question
  that I put off on purpose is marked so, and does not count.

## V5: Improvement

Denden reviews its own work as a background project with a small budget of its
own, and proposes changes as experiments that can be undone.

- **Needs:** comparisons before and after a change, and work that gives way to
  anything more urgent. It never gains authority by proposing something: rules,
  limits, and approvals stay mine.
- **First,** the experiments compare implementations and settings on the known cases.
  More detailed telemetry is added only when such a comparison lacks something. V5
  does not depend on V4 beyond priorities, so the one whose condition is met first
  may come first.
- **Starts when** Den holds enough history to judge one proposed improvement. For a
  frequent task that may be two weeks, and for a rare one half a year.
- **Ends when** one change that Denden proposed is measured, and kept or undone on
  that evidence.

## V6: Reach

Separate ideas, none of them planned. One is promoted when its evidence appears,
and gets its proof then. These are the larger ones, and [ideas](ideas.md) has the
full list.

| Direction | Evidence |
| --- | --- |
| Kubernetes and more machines | Reports show work waiting because one machine is full or off. |
| Self-hosted models | One passes a contract's conformance test and replay. |
| Choosing among implementations automatically | Recorded results show where a cheaper one is good enough. |
| Approximate reuse of views | Reports show the same work repeated for differences that do not matter. |
| Private text | A project needs it. Encrypted backups come first. |
| Several people | Someone else needs to decide something. |
| [Practice incidents](ideas.md#replay-and-practice) | V3 has ended, and three failures of Denden itself have a known cause and recorded evidence. |
| [Real incidents](ideas.md#incidents-and-reliability) | There is a real service to look after. |

## V1: Tasks

**Done.** Each layer uses only those below it and has its own proof.
The [design](design.md) explains what each layer means.

### Layer 1: Platform

A trivial service keeps its data after a crash and works with two copies.

1. Go module, `make all`, the 100% coverage gate, and CI that GitHub requires
   before a change reaches `main`.
2. A Protocol Buffers API skeleton and a service with health and readiness
   checks, structured logs, and a clean stop.
3. PostgreSQL with migrations run as a separate step.
4. Docker Compose, and tests that kill and restart real containers.
5. Test harnesses for the database, the service, and the container cluster.

The trivial service that proved this was replaced by Knowledge.

### Layer 2: Knowledge

Two racing writers cannot silently overwrite each other.

`KnowledgeService`, which stores versioned items with typed values,
links and sources. A writer names the version it replaces, so a racing writer is
refused rather than overwritten, and a repeated request changes nothing.

Importing repositories and browsing from the command line moved to layer 4d,
where the demo gives them something real to import.

### Layer 3: Views

A value derived from knowledge is computed once, reused, and explains each
reuse or rebuild.

1. Contracts, declared as annotated Protocol Buffers methods.
2. `ViewService`, which finds, stores, retires, fetches and lists views. When
   writers race, the first stored value wins and everyone receives it.
3. `view.Get`, which reuses a view or computes it, and says why.
4. The contracts of status drift, as definitions only. Their implementations
   came with the task layer.

### Layer 4a: Task Rules

Child tasks and handoffs work in memory and survive randomized crash and ordering tests.

1. `task.Apply`, one pure function that decides every change to a tree of tasks:
   children, dependencies, handoffs, attempts, leases, money, human answers,
   cancellation, and reuse of views. Storing the views, and going on with
   tasks that a server with another contract version had to leave, belong to
   layer 4b.
2. `tasktest`, a scheduler in memory with a simulated clock, which prints a
   timeline when a test fails.
3. Tests that run random commands against random trees and check that the rules
   in the design always hold.

### Layer 4b: Distributed Tasks

Killing workers and schedulers loses and duplicates nothing.

1. `TaskService`, which applies the rules inside PostgreSQL transactions. Any
   number of servers may run it. Each also ends expired leases, and goes on with
   tasks that a server with other contract versions had to leave.
2. `internal/work`, the SDK: typed `Submit`, `Await`, `Bind` and `HandOff`, and a
   worker that claims tasks, renews leases, and stops cleanly.
3. `denden work`, which runs a worker.
4. `worktest`, which runs workers against real or simulated schedulers, and
   container tests of the proof: a killed worker, a paused worker, and a killed
   server.
5. A test holds a retirement open across a claim. The task keeps its answer,
   and only a fresh attempt after retirement can store a replacement view.

### Layer 4c: Models And Humans

One contract is fulfilled by a program, a model, a person, and a composition.

1. Four ways to compare claims with facts: rules, Claude through the unmodified
   Claude Code program, a person, and a group of tasks that judge one project
   each. One conformance test runs them all, and the scheduler refuses findings
   that quote no claim from any of them.
2. A cap for each root task, enforced before a paid attempt starts.
3. Waiting instead of failing when a subscription's usage limit is reached.

Ordinary checks use recorded answers and never call a model.

### Layer 4d: End-To-End Demo

Facts and claims are imported from pinned repositories. A question is answered
later, with no worker running, and the report arrives. V1 ends here.

1. Status drift: `CheckDrift` reads public repositories at pinned commits, stores
   what it found as knowledge, compares, asks a person which findings are real,
   and writes a report.
2. A command line to start, inspect, answer and cancel tasks, and to browse
   knowledge and views.
