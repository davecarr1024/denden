# Roadmap

Current: **V2, milestone 0**, not started. Work only on the current milestone.

| Version | Question | Status |
| --- | --- | --- |
| [V1: Tasks](#v1-tasks) | Can a program, a model, a person, or a group of tasks stand in for each other? | Done |
| [V2: Seeing and reviewing](#v2-seeing-and-reviewing) | Can I watch Denden work, and can it review its own changes with decisions that are provably mine? | Next |
| [V3: Hands](#v3-hands) | Can Denden make a change, not only judge one? | Later |
| [V4: Attention](#v4-attention) | Can I run several projects from one place without watching any of them? | Later |
| [V5: Improvement](#v5-improvement) | Can Denden use its own history to get better at its work? | Later |
| [V6: Reach](#v6-reach) | Can it use more machines, models, people, and kinds of data? | Not planned |

Later versions are directions, not promises. Each has a condition for starting,
and the retrospective of the version before it decides its real contents and
order.

## V2: Seeing And Reviewing

The [v2 design](v2.md) explains the parts. A milestone is done when its proof
passes.

| Milestone | Status |
| --- | --- |
| 0. Watch it run | Next |
| 1. Reports | |
| 2. First review | |
| 3. Both models | |
| 4. My approval | |
| 5. Rules | |

Two independent reviews are run by hand for every change, as `AGENTS.md` says,
until milestone 3 is done. Denden's own reviews are extra until then.

### Milestone 0: Watch It Run

1. Home on a fixed port, with the command line outside the container, a local
   backup and restore, and the rehearsed upgrade.
2. The overview page and the task page.
3. Move Denden's own changes to pull requests, in `submit.sh` and `AGENTS.md`, and
   have `review.sh` cover everything that will be pushed. GitHub then checks the
   exact commit once, and not a merge of it as well.
4. Two small things that later milestones need and that cannot wait: save the v1
   review logs, and try a passkey with me, at Home's address and port. If the
   passkey fails, the end of v2 has to change, but the pages do not wait for it.

*Proof:*

- I start a drift check at Home and follow it in the browser from start to
  question to result.
- Automated tests stop a worker in the middle of a task, and see the lost attempt
  and its replacement appear on an open page. They stop the server, and the page
  says that its facts are old.
- A test repository whose text contains markup and scripts is shown as plain text.
- For each kind of waiting, the page gives the right reason, including a cap that
  is not used up but too small for the next attempt.
- The server refuses a request for a page, and one to the API, that names another
  host.
- Everything at Home is backed up, restored into an empty copy, and looks the same
  there. An upgrade whose migration fails leaves Home as it was.
- One real pull request reaches `main` through `submit.sh`.
- The trial approval shows that a fingerprint or PIN was used, and verifies on
  another computer.

### Milestone 1: Reports

`ReportProgress`, `status set`, their pages, and a report after each landing and
each upgrade of Home.
`AGENTS.md` then asks whoever develops to set the status when work starts, stops,
or is blocked.

*Proof:*

- For a prepared history with known answers, every number in the report is right,
  including a retry, a failure, an attempt whose cost is unknown or arrives after
  the period, and a question that waited across both ends of it.
- With GitHub unreachable, the report says what is missing and shows no zeros for
  it.
- A status that names another milestone than the roadmap is pointed out.
- After Home is upgraded to this milestone, a report on its development appears by
  itself, and I check it against Git. A landing that was interrupted before its
  report is in the next one.
- Two reports while `main` stands still cover two periods. Asking again for
  either returns the same one, and a report that failed or was incomplete leaves
  no gap: the next one still includes a landing that
  was interrupted in between.

### Milestone 2: First Review

1. A short `docs/retrospective-v1.md` from the v1 commits, checks, and review logs.
   It records the numbers that V3 will be compared with: manual steps, cost,
   waiting, and correct findings, or says which are unknown.
2. The shared rules, written by hand as one `rules.md` in my developer record. The
   global instruction files of Claude and Codex, and each project's own guide,
   point to it instead of repeating the review rule.
3. The worker secret.
4. The list of published contract versions, before one changes.
5. `PrepareReview`, both finders answered by Claude, `review start`, and `task
   wait`. The rules are read from a named commit. I decide in the pull request for
   now, so every round stands alone and `ReviewChange` returns the review findings.
   It gets a new version when `Settle` arrives.
6. A pair of small changes. One has a defect like one that v1 really had and a part
   that is clearly not needed. The other has neither. They are built on a base from
   before these documents, and nothing that a reviewer sees names either fault.

*Proof:*

- In three independent runs of the pair, Denden reports each fault at least twice,
  and never reports it for the good change. Until then the milestone stays open.
- One real change is reviewed by hand and by Denden, and the lists are compared in
  writing. That also shows whether reviewers need more files.
- Each call that needs the worker secret is refused without it, and a late report
  of usage with it is accepted.
- A change that is too large, or whose files cannot all be read, fails before a
  paid attempt starts. A changed file that GitHub's comparison leaves out is still
  shown to both reviewers.

### Milestone 3: Both Models

Codex is a second implementation of both finders, chosen by a setting. Reading
more files is added only if milestone 2 showed the need.

*Proof:* Codex passes the same conformance test, and the same test with the pair
of changes, for both contracts. One real change is reviewed by both models at
once, and again with their parts exchanged. The record of attempts shows which
model did which.

From here on, Denden's review replaces the ones run by hand.

### Milestone 4: My Approval

`needs_person`, the approval page, `task export`, `task verify`, `Settle`, and the
new checks in `submit.sh`.

*Proof, answers that must be refused:*

- an unsigned one, also when nothing was found, an altered one, and one moved to
  another task that asks the same question;
- one with only a touch, one from another port, and one for another site name;
- one from an unknown key, and one from a replaced key;
- one that leaves out a review finding; and
- one whose question left out something still open, although I signed it.

The checks of the signature are also run by `task verify` and `submit.sh`, with the
same bad approvals.

*Proof, submissions that must be refused:*

- an approval with one *fix* in it;
- an approval that is not from the newest round;
- a good third round, when the second was started without a *fix* that the first
  left open;
- a second attempt for the same commit that relies on another approval;
- a head that is not the one that was approved or checked;
- a `main` that moved, also between the last check and the push; and
- an unsigned change that removes these checks from `submit.sh`.

*Proof, what must work:*

- My own approval moves `main` to exactly the approved commit, also for a change to
  `submit.sh` itself.
- It also verifies on another computer with Home switched off.
- A round that starts after the last look does not stop the push. If the script is
  stopped just after it, the next report names the approval that was used,
  also after an incomplete report.
- The largest question that is allowed can be signed, stored, and exported.
- A *fix* is still open two rounds later, after a cancelled round in between and
  reviewers that no longer mention it.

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
the pull request, answers the review, and merges what I approved.

- **Needs:** named callers with separate permissions, because Denden now runs code
  that agents wrote. External effects that can be repeated or reconciled after a
  lost answer. Timers, notifications, and budgets that span several tasks.
- **Starts when** ten real changes, in any project, have been reviewed by Denden
  and compared with the v1 retrospective on manual steps, cost, waiting, and
  correct findings.
- **Ends when** Denden takes a real change to itself from my request to `main`,
  and my only part was to answer its questions and approve the result.

## V4: Attention

One place that shows every project, and where I can act and not only look.

- **Needs:** pages across projects, answering and requesting in the browser,
  priorities, and status, reports, and settings for each project.
- **Starts when** Denden works on three projects, or when reports show that five
  questions in one month waited more than a day for me.
- **Ends when,** in a normal week of work on three projects, no question waited
  more than a day, and I used no other tool to find what needs me.

## V5: Improvement

Denden reviews its own work as a background project with a small budget of its
own, and proposes changes as experiments that can be undone.

- **Needs:** telemetry in more detail than tasks and reports hold, comparisons
  before and after a change, and work that gives way to anything more urgent. It
  never gains authority by proposing something: rules, limits, and approvals stay
  mine.
- **Starts when** Home holds three months of tasks and reports.
- **Ends when** one change that Denden proposed is measured, and kept or undone on
  that evidence.

## V6: Reach

Separate ideas, none of them planned. One is promoted when its evidence appears,
and gets its proof then.

| Direction | Evidence |
| --- | --- |
| Kubernetes and more machines | Reports show work waiting because one machine is full or off. |
| Self-hosted models | One passes a contract's conformance test and replay. |
| Choosing among implementations automatically | Recorded results show where a cheaper one is good enough. |
| Approximate reuse of views | Reports show the same work repeated for differences that do not matter. |
| Private text | A project needs it. Encrypted backups come first. |
| Several people | Someone else needs to decide something. |
| Incident and debugging skill | There is a real service to look after. |

## Gaps In V1

What v1 lacks for running my development, and where it arrives.

| Gap | Arrives |
| --- | --- |
| Seeing what is happening, and why something waits | V2, milestone 0 |
| A lasting installation, separate from development copies | V2, milestone 0 |
| Reports on Denden and its development | V2, milestone 1 |
| Denden's status as knowledge | V2, milestone 1 |
| A repeatable review of a change | V2, milestone 2 |
| Workers told apart from everyone else | V2, milestone 2 |
| Proof that a person, and not an agent, decided | V2, milestone 4 |
| Backup away from the machine | V2, milestone 5 |
| My rules as knowledge | V2, milestone 5 |
| A CLI with one shape, and exit codes for scripts | V2, with each command |
| Named callers and permissions | V3 |
| Changing repositories, timers, and notifications | V3 |
| Acting in the browser, and views across projects | V4 |
| Settings by organization, person, project, and path | V4, as far as projects need it |
| Detailed telemetry | V5 |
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
