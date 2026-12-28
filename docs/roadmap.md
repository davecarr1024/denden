# Roadmap

**Now: V2, milestones 0 to 3.** V1 is done. Everything here that is not marked as
done is a plan. The [design](design.md) says what runs, and the [proposal](v2.md)
how the planned parts work.

## The Goal

**Denden is bootstrapped** when five changes to Denden in a row go from my request
through Denden to `main`, and no person or coordinating session does any step of
them except asking, answering, and approving. This comes before everything else
here.

*Proof:*

- The five run one after another. Each is a change to code or documents that I
  wanted for its own sake, not a throwaway case.
- One depends on behavior that an earlier one of the five shipped, so Den was
  upgraded in between.
- During another, `main` moves, and Denden produces a new head that is checked and
  approved.
- A hand edit, a command run by hand, or a step of a coordinator starts the count
  again.

| Milestone | Needs | Status |
| --- | --- | --- |
| [0. Watch it run](#milestone-0-watch-it-run) | V1 | Nearly done |
| [1. The live world](#milestone-1-the-live-world) | the pages of 0 | Open |
| [2. Write, check, fix](#milestone-2-write-check-fix) | V1 | Open |
| [3. First review](#milestone-3-first-review) | steps 1 and 2 of 2 | Open |
| [4. A ready pull request](#milestone-4-a-ready-pull-request) | 2 and 3 | |
| [5. My approval, and landing](#milestone-5-my-approval-and-landing) | 4 | |
| **Bootstrapped** | 5 | |
| [6. Reports, backups, and rules](#milestone-6-reports-backups-and-rules) | 5 | |

One loop comes first: write, check, fix. Review joins it, then my approval, then
landing. More reviewers, many known cases, and rules for rounds grow after the
loop works. This takes in the writing half of V3, because reviewing by hand is
what slows Denden down most.

**Until a milestone takes a duty over,** whoever coordinates development does it
by hand, through the public API and command line like anyone else. The
[delivery rules](../AGENTS.md#delivery) hold for every change.

### Finishing A Milestone

A milestone or a version is finished when its proof passes, its shipped behavior
has moved from the proposal into the design, and these two are on `main`, reviewed
like any change:

1. **A retrospective** in `docs/`, like the [one for v1](retrospective-v1.md): what
   was still done by hand, repeated, wrong, or slow; what it cost in money, review
   rounds, and waiting; what is unknown; and whether Denden is turning into
   something [unwanted](philosophy.md#what-i-do-not-want-denden-to-become).
2. **An update of the design and this plan:** would Denden, as designed, be usable
   for a project like developing Denden, and what gets it bootstrapped sooner? It
   removes what use has shown to be unnecessary, or says that nothing changes.

Only fixes, and milestones that already run beside this one, go on meanwhile.

## V2: Denden Develops Itself

### Milestone 0: Watch It Run

**Goal:** I can watch a task in a browser, on a copy that I rely on.

**Done:** the [v1 retrospective](retrospective-v1.md), the
[pages](design.md#watching), [Den](design.md#den-and-backup) with backup, restore,
and a rehearsed upgrade, and the [pull request rule](design.md#pull-requests) in
`submit.sh`.

**Open steps:**

1. **A retirement can be missed,** because Denden compares two times and not the
   order of commits: an attempt that starts while a view is being retired can store
   the withdrawn answer again. Compare which retirement the attempt could see when
   it was claimed. All servers need the new version before this is closed.
2. **GitHub does not require a pull request,** only `submit.sh` does. I have agreed
   to a ruleset so that `main` takes changes only through pull requests. It is
   tried on a throwaway branch first, which must show that the exact reviewed
   commit can still land.
3. The retrospective and update.

*Proof:*

- I start a drift check at Den and follow it in the browser to its result.
- Tests stop a worker, and see the lost attempt and its replacement on an open
  page. They stop the server: the page says that its facts are old, and no sign
  stays lit.
- For a prepared set of tasks, each shows exactly the expected sign, words, and
  reason for waiting. Outside text is shown as plain text, and another host name is
  refused.
- A backup restores into an empty copy that looks the same. A failed upgrade
  leaves Den as it was.
- `submit.sh` refuses a commit that is not the head of an open pull request to
  `main`, and `main` stays as it was. Every change of this milestone since the rule
  began has a pull request with its reviews.
- A test holds a retirement open while a worker claims the same question. The task
  keeps its answer, and no view of it is stored.

### Milestone 1: The Live World

**Goal:** the first [world view](v2.md#the-world-view), from recorded state only.
It needs only the pages and the public API, so it is built beside everything else.

**Steps:**

1. A stable region for each root request, with its tasks inside, distinct shapes
   and states, and different lines for ownership, inputs, and handoffs.
2. A pulse for each change that was observed, and none for anything else.
3. An inspector: what the selected thing is, what changed when and why, what can
   end its wait, and links to its page and to the command that answers a question.

The overview makes one list call for each root request today. The map must not
make that worse.

*Proof:*

- I follow a drift check, and later a change, through parallel children, a
  handoff, and a question, answer it, and see the result arrive.
- Tests replay recorded transitions: retry, postponement, reuse, failure, and
  cancellation look different. An ended lease goes dark, and so does everything
  when the server stops.
- An identical reading moves nothing. Loading, reconnecting, and selecting cause no
  pulse, and a refresh keeps places, selection, and focus.
- The keyboard reaches everything, every sign has words, and the text pages work
  without the world.

### Milestone 2: Write, Check, Fix

**Goal:** from my request, Denden reaches a head that passes every check, and
fixes its own failures.

**Steps,** of which 1 and 2 also serve milestone 3:

1. The list of [published contract versions](v2.md#compatibility), before one
   changes.
2. **Den runs a model worker.** It is optional, `den.sh` does not start it today,
   and the choice survives an upgrade and a restore. Each attempt records the build
   of the worker and the exact model, as far as the program reports it. What a
   model program prints when it fails is cut short and cleaned before it is stored
   or logged.
3. **Protect the authority:** the [worker secret](v2.md#one-secret-for-workers), the
   model process as another user than its worker, and one dedicated writing worker
   with one slot.
4. **Denden's GitHub login:** a private GitHub App for this repository only. On a
   throwaway branch, a trial shows that GitHub refuses it on a protected branch and
   on workflow files. Until [milestone 5](#milestone-5-my-approval-and-landing),
   GitHub must refuse it on `main`.
5. [`WriteChange`, `PublishChange`, and `CheckChange`](v2.md#writing-and-publishing):
   a model without a shell returns a patch, which is published to a check-only
   branch, and GitHub checks it. A command `change check` does the same for any
   commit, and `submit.sh` reuses a successful check of the exact head.
6. [The loop](v2.md#the-loop), `DevelopChange`, driven by `CloseRound` and
   `NextStep`: a failed check returns its bounded, cleaned log to `FixFindings` as
   a blocking item, without paying for a review, and counts against the same cap
   and round limit. The scheduler learns to fail a step that the cap cannot pay
   for.

The coordinator opens the pull request, gets it reviewed, and lands it.

*Proof:*

- A head that does not compile reaches a checked replacement with no hand edit,
  also when a worker restarts while the check runs. No second run is started for
  the same head.
- A hostile request tries to read the model's login and the worker secret, write
  outside its folder, edit a workflow, a generated file, or an unnamed test, add
  `CLAUDE.local.md`, and rewrite the publishing rules. Each fails, or both path
  checks refuse the patch.
- A good and a bad commit are checked, and `main` moves for neither.
- Each call that needs the worker secret is refused without it, and a late usage
  report with it is accepted. Two writing tasks run one after the other.
- A model program that fails with a secret in its message leaves no trace of it.
- A round beyond the limit ends before a paid attempt, and a step that the cap
  cannot pay for ends with that reason.
- One real request ends in a patch on `main` without edits by hand. Its task shows
  the request, base, model, and cost.

### Milestone 3: First Review

**Goal:** Denden [reviews one head once](v2.md#the-first-round), beside the reviews
by hand, and then joins the loop. It is built beside milestone 2.

**Steps:**

1. `PrepareReview`, `FindDefects`, and `FindSimplifications`, answered by Claude,
   with `review start` and `task wait`. Try the size limit first, with a real large
   change.
2. **First known cases:** small changes with a known fault, and good ones that
   should attract no finding that matters. The first pair is made from a defect
   that v1 really had, with a needless part added. Cases are built on a base from
   before the fault was described, and each run records versions and exact models.

*Proof:*

- In three independent runs of the first pair, each fault is reported at least
  twice, and never for the good change. The defect is ranked *blocking* and the
  needless part is not.
- Two commits that cancel out private text show it to both reviewers. So does a
  merge that drops a change of `main`, as a removal.
- A change that is too large, or cannot be read completely, fails before a paid
  attempt. A file that GitHub's comparison leaves out is still shown.
- A reviewer that is killed midway is replaced without anyone acting.
- One real change is reviewed by hand and by Denden, the lists are compared in
  writing, and that shows whether reviewers need more files.

### Milestone 4: A Ready Pull Request

**Goal:** Denden goes from my request to a pull request that is ready for my
decision.

**Steps:**

1. The loop [reviews each checked head](v2.md#the-loop) and fixes what matters,
   with the further reasons to stop.
2. Codex as a second implementation of the reviewers, with its own quota handling,
   and the [check that models were independent](v2.md#models-and-quota).
3. The publisher opens the pull request and writes its description from recorded
   facts. When `main` has moved, it applies the change to the new one, and a
   conflict goes to the fixer.
4. The rounds side by side on the task page and in the world.
5. More known cases: real findings from v1 and every review since.

*Proof:*

- With prepared answers, the loop stops for each of its
  [reasons](v2.md#the-loop), and the value says which.
- A worker killed between submitting the next round and handing off changes neither
  the number of rounds nor the decision. A later round cannot raise the limit, and
  the largest allowed limit, with the longest lists, reaches its end.
- When the fixer disputes everything, nothing further is paid. A combined list that
  drops a finding is refused.
- With the writer's model the only reviewer available, or a model unrecorded, the
  head is not marked ready. A used-up Claude or Codex quota postpones the step.
- With the publisher's login, GitHub refuses a change to a workflow, and until
  landing may start, a push to `main`.
- `main` moves during one request, and a new checked and reviewed head results.
- Between five real requests and their ready pull requests, people only answer
  questions, and no review prompt is written by hand.

### Milestone 5: My Approval, And Landing

**Goal:** I sign with a passkey, what I signed can be checked anywhere, and only
then does Denden land a change and upgrade itself.

**Steps:**

1. **First, two passkey checks.** A first trial on another port worked: Chrome asked
   for a PIN, a cancelled request left nothing to verify, and another answer or
   port was refused. Still to show: the same at Den's own address, and verification
   on another computer. If they fail, this milestone changes. Synced passkeys may
   approve changes for now.
2. [`Approve`](v2.md#approvals-only-i-can-make), the approval page, `task export`,
   `task verify`, and my enrolled keys with their fingerprints committed.
3. [One checker and one landing path](v2.md#submitting) for `submit.sh` and
   `LandChange`.
4. **[A copy off the machine](v2.md#backup-away-from-the-machine):** a backup with the
   signed approvals reaches a private repository before Denden lands what they
   approve.
5. **Den upgrades itself:** a timer on the host, which needs no model, runs
   `den.sh up` when `main` has moved. `den.sh` keeps a few old images and versions,
   never removing the running one or the one needed to go back.
6. `LandChange`, which the loop submits after my approval, first in a throwaway
   repository. It may land here only when the proof of approval has passed,
   reviews by hand [have ended](#when-reviews-by-hand-end), the proof of landing
   has passed, and I have [let its login](v2.md#submitting) move `main`.

*Proof of approval:*

- **Answers refused:** unsigned, altered, or moved to another task; with only a
  touch; from another port or site name; from an unknown or replaced key; and one
  whose statement lacks a finding of the final list.
- **Submissions refused:** no approval; an approval of another head; a commit
  without a pull request; a second attempt that names another approval; a failed
  check; a `main` that moved, also between the last look and the push; and an
  unsigned change that removes these checks from `submit.sh`.
- `submit.sh` moves `main` to exactly the approved commit, also for a change to
  itself. The approval verifies on another computer with Den switched off.
- I answer *fix* and the review is cancelled at once. That head has no approval
  and cannot land.
- A change with several rounds needs one signature, and the largest allowed
  question can be signed, stored, and exported.

*Proof of landing and upkeep:*

- In the throwaway repository, `LandChange` lands two approved changes in order,
  refuses a bad approval, and recovers after a lost answer without landing twice.
  When `main` has moved, the loop starts another round by itself.
- A downloaded copy of the backup restores, and an approval in it verifies.
- After a landing, Den runs the new commit with no one acting. One upgrade with
  little disk space fails safely or succeeds, keeping the volume and the last
  checked backup.

#### When Reviews By Hand End

They go on, beside Denden's, until two things are true:

- **The known cases** cover at least a race, a broken invariant, a weak test, code
  that differs from its design, needless complexity, and good changes. In three
  runs of the whole set, each fault that should matter was reported at least twice
  with a rank that matters, and no good change got such a finding. A fault that is
  too hard can be excused by name, with a reason.
- **Five real changes** in which some review found something that matters, and the
  review by hand found nothing that matters that Denden had missed or ranked too
  low.

The place is earned for the exact versions, models, and threshold that were
tested, and a change to one runs the set again. Whether the reviews by hand then
really end is my decision, and they must have ended before the five changes of
[the goal](#the-goal) count.

### Milestone 6: Reports, Backups, And Rules

**Goal:** I can see what happened, losing the machine loses at most a day, and all
my projects share their rules. The three steps do not depend on each other.

**Steps:**

1. **Backups:** a [daily upload and a monthly restore](v2.md#backup-away-from-the-machine).
2. **Reports:** [`ReportProgress`](v2.md#reports) and `status set`, their pages, and
   a report after each landing and upgrade, and daily.
3. **[Shared rules](v2.md#shared-rules):** one `rules.md` in my developer record,
   written by hand first, then `ChangeRule` and the export.

*Proof:*

- A scheduled backup downloaded from GitHub restores, and an old approval verifies.
- For a prepared history, every number in a report is right, including a retry, an
  unknown or late cost, and a wait across both ends. Costs in the main series add
  up to the true total. With GitHub unreachable, the report says what is missing
  and shows no zeros for it.
- A commit on `main` without a pull request is pointed out.
- I sign one rule change, and the file and the next review use it. A rule without a
  valid approval is reported and not used. A change reviewed under older rules
  cannot be submitted.

**V2 ends here.**

## What Comes After

These are directions. The retrospective before each decides its contents and order,
and I can start one early by writing down the evidence. Each should hand a real
duty over to Denden. Everything further away is in [ideas](ideas.md).

### V3: Several Changes At Once

- **Needs:** V2. Named callers with separate permissions, timers and notifications,
  budgets across requests, caps on children, limits per contract, and priorities.
- **Ends when** two requests for Denden go to `main` side by side, the second
  survives that the first moved `main`, both stay inside one budget, and a caller
  without the right to land is refused.

### V4: Attention

One place that shows every project, where I can act and not only look: overview,
tasks, questions, world, and Knowledge under one banner, with a general input box
that knows what I am looking at. It shows those references before it sends them,
and gives no right to act.

- **Needs:** pages across projects, answering and requesting in the browser,
  project priorities and budgets, putting a question off, and status and reports
  for each project.
- **Starts when** finding out what needs me holds work up: three active projects, or
  five questions in a month that waited over a day and that I had not put off.
- **Ends when,** in a normal week on three projects, I overlooked no question that
  held work up, and used no other tool to find them.

### V5: Improvement

Denden reviews its own work in the background, with a small budget, and proposes
changes as experiments that can be undone. Rules, limits, and approvals stay mine.

- **Needs:** comparisons before and after a change, on the known cases, and work
  that gives way to anything more urgent. It does not need V4.
- **Starts when** Den holds enough history to judge one proposed improvement.
- **Ends when** one change that Denden proposed is measured, and kept or undone.

### V6: Reach

Separate ideas, none planned. One is promoted when its evidence appears.

| Direction | Evidence |
| --- | --- |
| Kubernetes and more machines | Work waits because one machine is full or off. |
| Self-hosted models | One passes a contract's conformance test and the known cases. |
| Choosing implementations automatically | Results show where a cheaper one is good enough. |
| Approximate reuse of views | The same work is repeated for differences that do not matter. |
| Private text | A project needs it. Encrypted backups come first. |
| Several people | Someone else needs to decide something. |
| [Practice incidents](ideas.md#replay-and-practice) | Three failures of Denden have a known cause and recorded evidence. |
| [Real incidents](ideas.md#incidents-and-reliability) | There is a real service to look after. |

## V1: Tasks

**Done.** Can a program, a model, a person, or a group of tasks stand in for each
other? The [design](design.md) explains each layer.

| Layer | Proof that passed |
| --- | --- |
| Platform | A service keeps its data when killed, and works with two copies running. |
| Knowledge | Two racing writers cannot silently overwrite each other. |
| Views | A derived value is computed once, reused, and explains each reuse or rebuild. |
| Task rules | Children and handoffs survive randomized crash and ordering tests. |
| Distributed tasks | Killing workers and schedulers loses and duplicates nothing. |
| Models and humans | One contract is fulfilled by a program, a model, a person, and a composition. |
| End-to-end demo | A question is answered later, with no worker running, and the report arrives. |
