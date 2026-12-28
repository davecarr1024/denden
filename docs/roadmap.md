# Roadmap

Current: the **[path to bootstrapping](#path-to-bootstrapping)**. It takes parts of
V2 and V3 in the order given there. Work only on its open steps.

| Version | Question | Status |
| --- | --- | --- |
| [V1: Tasks](#v1-tasks) | Can a program, a model, a person, or a group of tasks stand in for each other? | Done |
| [V2: Seeing and reviewing](#v2-seeing-and-reviewing) | Can I watch Denden work, and can it review its own changes with decisions that are provably mine? | In progress, in the order of the path |
| [V3: Hands](#v3-hands) | Can Denden make a change, not only judge one? | Next, with writing only |
| [V4: Attention](#v4-attention) | Can I run several projects from one place without watching any of them? | Later |
| [V5: Improvement](#v5-improvement) | Can Denden use its own history to get better at its work? | Later |
| [V6: Reach](#v6-reach) | Can it use more machines, models, people, and kinds of data? | Not planned |

Later versions are directions, not promises. Each has a condition for starting,
and the retrospective of the version before it decides its real contents and
order. The numbers in the conditions are guides, so that they can be checked. I can
start a version earlier by writing down the evidence that it is time. Every other
idea is kept in [ideas](ideas.md).

From v2 on, each version should hand a real responsibility over to Denden, and
make it more useful before the next one begins. The [philosophy](philosophy.md)
says why, and a retrospective also asks whether Denden is turning into something
listed there as unwanted.

## Path To Bootstrapping

On 2026-12-27 the coordinator set this order and test because I asked for Denden
to take over its own development sooner. **Denden is bootstrapped** when five
changes to it in a row go from my request through Denden to `main`, and people
only answer questions and approve. Milestones keep their numbers and proofs.

1. Finish milestone 0. Only step 5 depends on the passkey trial.
2. Start with the [first review](#milestone-2-first-review), then add Codex.
   Five changes in a row need no reviewer prompt written by hand. A reviewer
   killed midway is replaced unaided. Pass earlier findings to `review start`
   without the record. Two rounds pass without anyone copying a finding.
3. Alongside 2, prove [every guardrail](#before-denden-writes-a-change) before
   `WriteChange` produces any patch. The coordinator opens the pull request.
   A patch lands without hand edits and its task names the request, base, model
   and cost.
4. Add the worker secret and the loop of writing, checking, reviewing and fixing,
   up to three rounds. The task page shows open work. The coordinator opens pull
   requests until I allow a separate publisher and a trial proves that GitHub
   itself refuses that publisher permission to move `main` or edit workflows.
   Until then we cannot prove that people only answer questions between the
   request and the ready pull request.
5. Add the shared rules, the record, `CloseRound`, *continue*, and milestone 4.
   Before reviews by hand can end, [milestone 3](#milestone-3-both-models-in-rounds)
   needs the full set, three runs asking anew (item 4), and five comparisons by
   hand. Land two approved changes in order. Refuse a bad approval, stop if
   `main` moves and recover after a lost answer.
6. Reports, the rest of milestones 2 and 3, and milestone 5.

**`LandChange` is forbidden until approval exists. Nothing in Denden may move
`main` until step 5 is complete.** The coordinator lands each change until then.

Steps 1 to 3 are open. Step 4 needs 2 and 3, step 5 needs 1 and 4, and step 6
follows 5. Each step ends with a [retrospective](#v2-seeing-and-reviewing).

## V2: Seeing And Reviewing

The [v2 design](v2.md) explains the parts. A milestone is done when its proof
passes.

**A strong requirement for every milestone and version:** each change reaches
`main` through a [pull request](v2.md#pull-requests), and none goes there
directly. This has held since 2026-12-27. A milestone whose changes did not is
not done.

**Every milestone, and every step of the path, ends with a retrospective** in
`docs/`, and with the changes to the design and this roadmap that follow from it. It
may also conclude that nothing in the plan changes. All of it is reviewed twice,
like any change, and is on `main` before anything that needs it counts as started;
the [path](#path-to-bootstrapping) says what needs what. Its main question: which
additional feature or change of order would let Denden take over its own development
sooner? It names what was done by hand that Denden could do.

| Milestone | Status |
| --- | --- |
| 0. Watch it run | In progress: the v1 retrospective, the pages, and Den are done |
| 1. Reports | |
| 2. First review | Open, in part |
| 3. Both models, in rounds | |
| 4. My approval | |
| 5. Rules | |

Two independent reviews are run by hand for every change, as `AGENTS.md` says,
until Denden's own have [earned their place](#milestone-3-both-models-in-rounds).

### Milestone 0: Watch It Run

1. Save what is left of the v1 review logs, which `review.sh` deleted at that
   time. Then write the v1 retrospective, a short `docs/retrospective-v1.md`,
   from the commits, checks, and logs, which also says what could not be
   recovered: what was repeated, found, done by hand, and slow. It may change
   the next steps. It also records the numbers that V3 will be compared with:
   manual steps, cost, waiting, and correct findings, or says which are unknown.
2. The overview page and the task page, with the [few signs](v2.md#watching) that
   show what each task is doing, with two reasons for waiting that v1 did not
   show: a price above what is left of the cap, and a contract version that only
   another server has.
3. Den starts with Docker on a fixed port. The command line runs outside the
   container. I can back up and restore Den locally and rehearse an upgrade.
4. Make pull requests a rule and not only a habit: `submit.sh` refuses a commit
   that is not the head of an open one to `main`, and deletes the branch once
   GitHub shows it as merged, GitHub refuses direct pushes if it can do so and
   still accept the exact commit, and `review.sh` covers the whole pull request
   and puts its findings there. GitHub then checks the exact commit once, and
   not a merge of it as well.
5. Try a passkey with me, at `http://localhost:7391`, so that Den keeps running. The
   port changes only the signed origin. If the passkey fails, the end of v2 has to
   change, but the pages do not wait for it.
6. The [retrospective of this milestone](#v2-seeing-and-reviewing), and what it changes,
   if anything, in the design and this roadmap.

On 2026-12-27 the trial reported user verification. The approval passed its
offline check. Changing the text or the port made it fail. The key can
sync. Whether to accept a synced key for real approvals is still open.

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
- The trial approval shows that a fingerprint or PIN was used, and verifies on
  another computer.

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

Step 2 of the [path](#path-to-bootstrapping) takes this without the worker secret,
the shared rules and `RankFindings`. Reviewers read `AGENTS.md` at the base
commit and rank their findings. The [merge rule](v2.md#reviews) keeps every one.

1. The shared rules, written by hand as one `rules.md` in my developer record. The
   global instruction files of Claude and Codex, and each project's own guide,
   point to it instead of repeating the review rule.
2. The worker secret.
3. The list of published contract versions, before one changes.
4. `PrepareReview`, both reviewers of the whole change and `RankFindings`, answered
   by Claude, `review start`, and `task wait`. The rules are read from a named
   commit. There is one round, every review stands alone, and `ReviewChange`
   returns the ranked list. I decide in the pull request for now. `ReviewChange`
   gets a new version in each of the next two milestones.
5. A set of known cases, which only grows. Each is a small change with a known
   fault, or a good one that should attract no finding that matters. It starts
   with a pair made from a defect that v1 really had, with a needless part
   added. Real findings follow, from v1 and from every review by hand since.
   They are built on a base from before the fault was described, and nothing
   that a reviewer sees names it. Each run is stored with the versions that made
   it, and the exact model, which is also the evidence that V5 will need. A case
   holds the commits and the fault, not the input of one contract version, so that it
   outlives a new version. It also says when its answer became public, because a later
   model may have learned it. Each run starts with an empty store, so that none
   reuses another's views, until milestone 3 brings a better way.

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

Step 2 of the [path](#path-to-bootstrapping) takes only Codex as a reviewer and
rounds started by hand with the earlier findings. Step 5 takes the record,
`CloseRound`, *continue*, item 4 and the proof that reviews have earned their place.

1. Codex is a second implementation of the reviewers and the ranking, chosen by a
   setting. Reading more files is added only if milestone 2 showed the need.
2. *Continue* in the scheduler, with its limit, and the rounds on the task page.
3. The record, `CloseRound`, `NextStep`, `FixFindings`, and `FindDefectsInFile`.
   `ReviewChange` returns the last round's list and why it stopped, until
   `Settle` arrives.
4. The set of known cases covers at least a race, a broken invariant, a weak test,
   code that differs from its design, needless complexity, and good changes. Its
   runs [ask anew](v2.md#reviews), which the scheduler learns here: no stored view is
   reused, and none is stored.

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
runs the set again. None of this need hold up milestone 4.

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

Denden plans a change, writes it in an isolated workspace, runs the checks, opens
the pull request, answers the review, and merges what I approved. The
[path](#path-to-bootstrapping) takes `WriteChange` and the loop first. Named
callers, timers, budgets across tasks, and the rest of what V3 needs come later.

- **Needs:** a worker that fulfils `FixFindings`, which people and agents' sessions
  do in v2. Named callers with separate permissions, because Denden now runs code
  that agents wrote. Submitting, cancelling, answering, and retiring record the
  caller, and permissions can also limit what a caller reads. External effects that
  can be repeated or reconciled after a lost answer. Timers, notifications, and
  budgets that span several tasks. Priorities between rounds and other work, once
  tasks compete for workers. A cap on a child task, inside the cap of its root. An
  attempt's own permission, so that a write to Knowledge is refused if its contract
  does not permit one or the attempt is over.
- **Starts** beside V2 with `WriteChange` only. On 2026-12-27 the coordinator
  brought writing forward because [pull request #7][den], which added Den, took
  nine rounds of review carried by hand.
- **Ends when** Denden takes a real change to itself from my request to `main`,
  and my only part was to answer its questions and approve the result.

[den]: https://github.com/davecarr1024/denden/pull/7

### Before Denden Writes A Change

Each rule must be proved before step 3 produces a patch.

- The model sees only its task's files. It runs in a container without the Docker
  socket. Prove it has no shell, code or web tools before relying on it.
- Until both reviews pass, only GitHub's disposable machine may build, test or
  package a patch. It has no secrets, no access to Den and no right to publish.
- Only regular files under `cmd/`, `internal/`, `proto/`, `gen/` and `docs/` may
  change. Exclude `internal/testkit/`, dot names at any depth, `go.mod`,
  `AGENTS.md` and `CLAUDE.md`. New tests are welcome. Changing or deleting an
  existing test needs its path in the request.
- The contract and the publishing command must each check the resulting tree
  against the named base and refuse a leaked worker token or a forbidden change.
  Until workers have a secret, any local program can finish a task.
- The writer gets no GitHub login. Only the publisher may get one,
  under the conditions of step 4. Each request has a cap, each contract a budget,
  and only one writer runs at once.

*Proof:* a hostile request tries to read the token, write outside its folder, edit
a workflow, weaken an unnamed test and add an `AGENTS.md` file. Each attempt fails
or both checks refuse the patch.

## V4: Attention

One place that shows every project, and where I can act and not only look.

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

## Gaps In V1

What v1 lacks for running my development, and where it arrives.

| Gap | Arrives |
| --- | --- |
| Seeing what is happening, and why something waits | V2, milestone 0 |
| A lasting installation, separate from development copies | V2, milestone 0 |
| Reports on Denden and its development | V2, milestone 1 |
| Denden's status as knowledge | V2, milestone 1 |
| A repeatable review of a change | V2, milestone 2 |
| Work that repeats until it is good enough | V2, milestone 3 |
| Workers told apart from everyone else | V2, milestone 2 |
| Proof that a person, and not an agent, decided | V2, milestone 4 |
| Backup away from the machine | V2, milestone 5 |
| My rules as knowledge | V2, milestone 5 |
| A CLI with one shape, and exit codes for scripts | V2, with each command |
| Named callers and permissions | V3 |
| Changing repositories, timers, and notifications | V3 |
| Acting in the browser, and views across projects | V4 |
| Settings by organization, person, project, and path | V4, as far as projects need it |
| Detailed telemetry | V5, if a comparison needs it |
| Private text | V6 |

## V1: Tasks

Each layer uses only the layers below it, and is done when its proof passes.
The [design](design.md) explains what each layer means.

| Layer | Status | Proof |
| --- | --- | --- |
| 1. Platform | Done | A trivial service keeps its data when killed and restarted, and works with two copies running. |
| 2. Knowledge | Done | Two racing writers cannot silently overwrite each other. |
| 3. Views | Done | A value derived from knowledge is computed once, reused, and explains each reuse or rebuild. |
| 4a. Task rules | Done | Child tasks and handoffs work in memory and survive randomized crash and ordering tests. |
| 4b. Distributed tasks | Done | Killing workers and schedulers loses and duplicates nothing. |
| 4c. Models and humans | Done | One contract is fulfilled by a program, a model, a person, and a composition. |
| 4d. End-to-end demo | Done | Facts and claims are imported from pinned repositories. A question is answered later, with no worker running, and the report arrives. V1 ends here. |

### Layer 1: Platform

Delivered:

1. Go module, `make all`, the 100% coverage gate, and CI that GitHub requires
   before a change reaches `main`.
2. A Protocol Buffers API skeleton and a service with health and readiness
   checks, structured logs, and a clean stop.
3. PostgreSQL with migrations run as a separate step.
4. Docker Compose, and tests that kill and restart real containers.
5. Test harnesses for the database, the service, and the container cluster.

The trivial service that proved this was replaced by Knowledge.

### Layer 2: Knowledge

Delivered: `KnowledgeService`, which stores versioned items with typed values,
links and sources. A writer names the version it replaces, so a racing writer is
refused rather than overwritten, and a repeated request changes nothing.

Importing repositories and browsing from the command line moved to layer 4d,
where the demo gives them something real to import.

### Layer 3: Views

Delivered:

1. Contracts, declared as annotated Protocol Buffers methods.
2. `ViewService`, which finds, stores, retires, fetches and lists views. When
   writers race, the first stored value wins and everyone receives it.
3. `view.Get`, which reuses a view or computes it, and says why.
4. The contracts of status drift, as definitions only. Their implementations
   came with the task layer.

### Layer 4a: Task Rules

Delivered:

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

Delivered:

1. `TaskService`, which applies the rules inside PostgreSQL transactions. Any
   number of servers may run it. Each also ends expired leases, and goes on with
   tasks that a server with other contract versions had to leave.
2. `internal/work`, the SDK: typed `Submit`, `Await`, `Bind` and `HandOff`, and a
   worker that claims tasks, renews leases, and stops cleanly.
3. `denden work`, which runs a worker.
4. `worktest`, which runs workers against real or simulated schedulers, and
   container tests of the proof: a killed worker, a paused worker, and a killed
   server.

### Layer 4c: Models And Humans

Delivered:

1. Four ways to compare claims with facts: rules, Claude through the unmodified
   Claude Code program, a person, and a group of tasks that judge one project
   each. One conformance test runs them all, and the scheduler refuses findings
   that quote no claim from any of them.
2. A cap for each root task, enforced before a paid attempt starts.
3. Waiting instead of failing when a subscription's usage limit is reached.

Ordinary checks use recorded answers and never call a model.

### Layer 4d: End-To-End Demo

Delivered:

1. Status drift: `CheckDrift` reads public repositories at pinned commits, stores
   what it found as knowledge, compares, asks a person which findings are real,
   and writes a report.
2. A command line to start, inspect, answer and cancel tasks, and to browse
   knowledge and views.
