# Roadmap

**Now: V2, milestones 0, 1, 2 and 3.** V1 is done. Milestone 0 is nearly
finished. The live world, the first review and the first patch may go on side by
side. Everything on this page that is not marked as done is a plan. The
[design](design.md) says what runs, and the [proposal](v2.md) how the planned
parts should work.

## The Goal

**Denden is bootstrapped** when five changes to Denden in a row go from my request
through Denden to `main`, and people only answer questions and approve. One
could be luck. This comes before everything else here.

| Milestone | Needs | Status |
| --- | --- | --- |
| [0. Watch it run](#milestone-0-watch-it-run) | V1 | Nearly done |
| [1. The live world](#milestone-1-the-live-world) | the pages of 0 | Open |
| [2. First review](#milestone-2-first-review) | V1 | Open |
| [3. First patch](#milestone-3-first-patch) | the model worker and attempts of 2 | Open |
| [4. A ready pull request](#milestone-4-a-ready-pull-request) | 2 and 3 | |
| [5. My approval, and landing](#milestone-5-my-approval-and-landing) | 4 | |
| **Bootstrapped:** five changes in a row | 5 | |
| [6. Reports, backup, and rules](#milestone-6-reports-backup-and-rules) | 5 | |

V2 and the writing half of V3 are one plan now, because reviewing by hand is
what slows Denden down most. Reports and shared rules moved behind landing,
because nothing on the way to it needs them.

**Rules for every milestone:**

- Whoever coordinates development does by hand what Denden cannot do yet, and
  gives up each duty when a milestone proves that a task can take it over. The
  coordinator uses the public API and command line, like anyone else.
- **Nothing in Denden may move `main` of this repository before I can approve with
  a passkey.** [Milestone 5](#milestone-5-my-approval-and-landing) says what else
  must hold by then. Until then the coordinator lands every change.
- Every change reaches `main` as [Delivery](../AGENTS.md#delivery) says. The
  reviews that it requires go on until Denden's have
  [earned their place](#when-reviews-by-hand-end).

### Finishing A Milestone

A milestone or a version is finished when its proof passes, its shipped behavior
has moved from the proposal into the design, and these two are on `main`:

1. **A retrospective** in `docs/`, like the [one for v1](retrospective-v1.md). What
   was still done by hand, repeated, wrong, or slow? What did it cost in money,
   review rounds, and waiting? What is unknown? Is Denden turning into something
   [unwanted](philosophy.md#what-i-do-not-want-denden-to-become)?
2. **An update of the design and of this plan** that follows from it. Would Denden,
   as designed, be usable for a project like developing Denden? Which cut, or which
   change of order, gets it bootstrapped sooner? The update removes what use has
   shown to be unnecessary. If the evidence says to change nothing, it says that.

Both go through the ordinary reviews. Only fixes, and milestones that already run
beside this one, go on meanwhile.

## V2: Denden Develops Itself

### Milestone 0: Watch It Run

**Done:** the [v1 retrospective](retrospective-v1.md), the
[pages](design.md#watching), [Den](design.md#den-and-backup) with backup, restore and
a rehearsed upgrade, and the [pull request rule](design.md#pull-requests) in
`submit.sh`.

**Open:**

- **A retirement can be missed.** If a view is being retired while another attempt at
  the same question starts, that attempt can store the withdrawn answer again,
  because the two times are compared and not the order of the commits. Compare
  instead which retirement the attempt could see when it was claimed. All servers
  need the new version before this is closed.
- **GitHub does not enforce the pull request rule,** only `submit.sh` does. A ruleset
  that requires a pull request is to be tried on a throwaway branch, and needs my
  yes first. It is of use only if the exact commit that was reviewed can still land.
- The retrospective and update of this milestone.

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
  is recorded, and neither is a parent that handed off. It is lit again when another
  worker takes it, and the page tells the two attempts apart.
- A question pulses while it waits for me, and stops when it is answered. With
  reduced motion it is still shown and does not pulse.
- For each kind of waiting, the page gives the right reason, including a cap that
  is not used up but too small for the next attempt.
- The server refuses a request for a page, and one to the API, that names another
  host.
- Everything at Den is backed up, restored into an empty copy, and looks the same
  there. An upgrade whose migration fails leaves Den as it was.
- Every change of this milestone since the rule began has a pull request that holds
  its reviews. `submit.sh` refuses a commit without one, and one whose pull request is
  closed, has another head, or is for another branch. `main` stays as it was.
- A test holds a retirement open while a worker claims the same question. The task
  keeps its answer, and no view of it is stored.

### Milestone 1: The Live World

The first version of the [world view](v2.md#the-world-view), from recorded state
only. It needs nothing but the pages and the public API, so it is built beside the
reviews, and shows them as soon as they run. It has:

- a stable region for each root request, with its tasks inside;
- distinct shapes and states, and different lines for ownership, inputs, and handoffs;
- a pulse for each change that was observed, and none for anything else;
- an inspector for what I select: what it is, what changed when and why, what or who
  can end its wait, and links to its page and to the command that answers a question;
- the same rules for old facts, ended leases, and reduced motion as the other pages.

Shapes for Knowledge, acting from the world, and replay come later, each when the
work behind it exists.

*Proof:*

- I follow a running drift check from the overview into the world, through parallel
  children, a handoff, and a question. I answer it on the command line, and watch the
  report arrive. Once milestone 2 runs, I follow a review in the same way.
- Tests replay recorded transitions. A retry, a postponement, and a reused view look
  different, and so do failure and cancellation. An ended lease goes dark before the
  next claim, and everything does when the server stops.
- An identical reading moves nothing, and loading, reconnecting, and selecting cause
  no pulse. A refresh, and a new request, keep the place of every other region, the
  selection, and the focus.
- Everything can be reached with the keyboard and has words. The text pages work
  without the world.

### Milestone 2: First Review

Denden reviews one pull request [in one round](v2.md#the-first-round), at first
beside the reviews by hand.

1. The list of [published contract versions](v2.md#compatibility), before one changes.
2. **Den runs a model worker.** It is optional, and `den.sh` does not start it today.
   That choice survives an upgrade and a restore. What a model program prints when it
   fails is cut short and cleaned before it is stored or logged.
3. **Each attempt records what did the work:** the build of the worker and the exact
   model, as far as the program reports it. Today it records the implementation, with the
   name of the model that was asked for, and a version set by hand.
4. `PrepareReview`, `FindDefects`, and `FindSimplifications`, answered by Claude,
   with `review start` and `task wait`. The rules are the project's `AGENTS.md` at the
   base commit. The two lists are put together by a program that leaves out nothing.
   I decide in the pull request.
5. Codex as a second implementation of both reviewers, chosen by a setting.
6. `review start` can name the review before it, and passes on its findings and what
   was answered to them.
7. **Known cases,** a set that only grows. Each is a small change with a known fault,
   or a good one that should attract no finding that matters. It starts with a pair
   made from a defect that v1 really had, with a needless part added. Real findings
   follow, from v1 and from every review since. They are built on a base from before
   the fault was described, and nothing that a reviewer sees names it. Each run is
   stored with the versions and the exact model that made it, and with the day on
   which the answer became public.

*Proof:*

- In three independent runs of the first pair, Denden reports each fault at least
  twice, and never reports it for the good change. The known defect is ranked
  *blocking* and the needless part is not, in every run that reports them. This is a
  first test, and not enough to stop reviewing by hand.
- Codex passes the same conformance tests as Claude.
- One real change is reviewed by hand and by Denden, and the lists are compared in
  writing. That also shows whether reviewers need more files.
- One real change goes through two rounds, and nobody copies a finding.
- A reviewer that is killed midway is replaced without anyone acting.
- Five changes in a row are reviewed by Denden without a prompt written by hand.
- A change that is too large, or whose files cannot all be read, fails before a
  paid attempt starts. A changed file that GitHub's comparison leaves out is still
  shown to both reviewers.
- A model program that fails with a secret in its message leaves no trace of it in
  the task or the log.

### Milestone 3: First Patch

`WriteChange` takes a request and a base commit, and returns
[a patch and an explanation](v2.md#writing-and-publishing). The coordinator
publishes and lands it. The rules and their proof need nothing from milestone 2. The real
request needs its items 2 and 3: a model worker, and attempts that name the model.

**Before Denden gets a real request,** the rules below are proved with throwaway
cases that are never published.

- **What the model gets.** Only its task's files, in a container without the Docker
  socket, and no shell, code, or web tools. It has no login for GitHub.
- **Where a patch may run.** Only on GitHub's disposable machine, which has no
  secrets, no way to Den, and no right to publish. Nobody builds, tests, or packages
  the patch on my machine before it is on `main`.
- **How it is checked.** That needs a command, still to be written, by which GitHub
  checks one exact commit on a temporary `presubmit/` branch and `main` stays where it
  is. Today only `submit.sh` starts that check, and it moves `main` if it passes.
- **What it may change.** Regular files under `cmd/`, `internal/`, `proto/`, `gen/`,
  and `docs/`. Not `internal/testkit/`, `go.mod`, a name that starts with a dot at any
  depth, a name that starts with `AGENTS` or `CLAUDE` in any case, or any other file
  that controls checks, builds, or landing.
- **What the request must name.** An existing test that is changed or deleted, where
  `testdata/` counts as a test; `docs/roadmap.md` and `docs/v2.md`; and the code of
  these rules, of the contract rule, and of publishing.
- **What tests may not add.** `TestMain` or `init`, with which a new file can make
  failing tests pass.
- **Who enforces it.** The contract's rule and the publishing command each compare the
  whole resulting tree with the named base. Both also refuse a patch that contains
  the model's login. The second look is needed because, until workers have a
  [secret](v2.md#one-secret-for-workers), any program on my machine can finish a task.
- **How much.** Each request has a cap, and only one writer runs at once.

**Delivery of such a patch** differs from the [usual order](../AGENTS.md#delivery) in
one way: the check comes first, and on GitHub. The coordinator reads the patch, opens
the pull request, and has GitHub check exactly that head. This takes the place of
`make all`. Then come the ordinary reviews, and `make submit`. A new head starts again.

*Proof:*

- A hostile request tries to read the model's login, write outside its folder, edit a
  workflow, weaken a test or its data that the request does not name, hide a failure
  with `TestMain` or `init`, add `CLAUDE.local.md` or `agents.override.md`, and
  rewrite the publishing rule. Each fails, or both checks refuse the patch.
- The new command checks a good and a bad commit, and `main` does not move for either.
- One real request ends in a patch on `main` without edits by hand. Its task shows the
  request, base, model, and cost.

### Milestone 4: A Ready Pull Request

Denden goes from my request to a pull request that is ready for my decision.

1. [The worker secret](v2.md#one-secret-for-workers), before a task may publish.
2. `CloseRound`, `NextStep`, and `FixFindings`, which drive
   [at most three rounds](v2.md#going-on-and-stopping): publish, check the exact head
   on GitHub, review, fix, and again. The number of the round is part of the input. The
   scheduler needs nothing new for this.
3. The rounds side by side on the task page, and in the live world.
4. **A publisher.** It may push proposal and `presubmit/` branches and open pull
   requests, and nothing else. It needs a GitHub login that I allow for only this, and
   a trial must show that GitHub itself refuses that login on `main` and on workflow
   files. Until both exist, the coordinator publishes, the last two proofs below stay
   open, and work on approval may begin.

*Proof:*

- With prepared answers, the loop stops for each of its
  [reasons](v2.md#going-on-and-stopping), and the value says which. One case has the
  threshold at *should fix* and a single *blocking* item.
- A worker that is killed between submitting the next round and handing off changes
  neither the number of rounds nor the decision, even if that round has already spent
  most of the cap. Two different next rounds for one round are refused.
- A round beyond the limit ends before a paid attempt, and a later round cannot raise
  the limit. The longest review that is allowed, with the longest lists, reaches its end.
- When the fixer disputes everything, the review stops after that one answer, and no
  further paid attempt is made. No worker is held while a round waits for a fix.
- A combined list that drops a finding is refused.
- Each call that needs the worker secret is refused without it, and a late report of
  usage with it is accepted. The hostile request of milestone 3 cannot read the
  secret, and both checks refuse a patch that contains it.
- With the publisher's login, GitHub refuses a push to `main` and a change to a
  workflow.
- Between one real request and its ready pull request, people only answer questions.

### Milestone 5: My Approval, And Landing

I sign with a passkey, what I signed can be checked anywhere, and only then may
Denden land a change.

**Synced passkeys may approve changes for now.** In a first trial on another port,
Chrome asked for a PIN every time, a cancelled request left nothing to verify, and the
stored approval no longer passed with another answer or port. Two things are still to
be shown: the same at Den's own address, and verification on another computer. They
need only me, so they can be done at any time. If they fail, this milestone changes.

1. `needs_person`, the [approval page](v2.md#approvals-only-i-can-make), `task export`,
   and `task verify`.
2. `RankFindings`, [the record](v2.md#the-record), `Settle`, and `RecordApproval`.
3. The [new checks](v2.md#submitting) in `submit.sh`.
4. `LandChange`, first against a throwaway repository. It may land a change here only
   when the proof of approval below has passed, reviews by hand
   [may end](#when-reviews-by-hand-end), and the throwaway repository has shown the
   proof of landing. It has a login of its own, apart from the publisher's.

*Proof of approval, answers that must be refused:*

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

*Proof of approval, submissions that must be refused:*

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

*Proof of approval, what must work:*

- With my approval, `submit.sh` moves `main` to exactly the approved commit, also for a
  change to `submit.sh` itself.
- The approval verifies on another computer with Den switched off.
- My decisions are in the record when the review ends, also if the worker is
  stopped between my signature and the writing.
- An item that I signed as *fix* and then as *close* is not asked about again. An
  undecided item from a cancelled review is, and does not stop the submission once
  it is closed. A *fix* that I signed is still listed two reviews later, after a
  cancelled review in between and reviewers that no longer mention it.
- `CloseRound` is paused just before it writes, the review is cancelled, and the
  next one starts. In either order, the next review has the findings or the late
  write is refused.
- A cap that runs out in the middle of round three is shown, and after I cancel, the
  next review starts from what round two left open. After a review is cancelled when
  it had already stopped, the next one starts from its last round.
- A ranked list that drops a finding is refused, and so is one that lowers a disputed
  item.
- A review that starts after the last look does not stop the push. If the script is
  stopped just after it, the pull request still names the approval that was used.
- The largest question that is allowed can be signed, stored, and exported.
- A review of several rounds needs one signature, and its approval shows what was
  found in each.

*Proof of landing,* in the throwaway repository: `LandChange` lands two approved
changes in order, refuses a bad approval, stops when `main` has moved, and recovers
after a lost answer without landing anything twice.

#### When Reviews By Hand End

They go on, beside Denden's, until two things are true.

- **The known cases.** The set covers at least a race, a broken invariant, a weak
  test, code that differs from its design, needless complexity, and good changes. In
  three runs of the whole set, each fault that should matter at the tested threshold
  was reported at least twice with a rank that matters, and no good change got such a
  finding. A fault that is too hard can be excused by name, with a reason.
- **Five real changes** in which some review found something that matters, and the
  review by hand found nothing that matters that Denden had missed. A finding that
  Denden ranked too low to matter counts as missed.

One real change is also reviewed by both models at once, and again with their parts
exchanged, and the attempts show which model did which part. The place is earned for the exact versions, models, and threshold that
were tested. A change to one of them runs the set again. Whether the required reviews
then really end is my decision.

### Milestone 6: Reports, Backup, And Rules

The three parts do not depend on each other. Backup can start at any time, and only its
proof with an approval needs milestone 5. It should run before Denden lands its first
change here, because an approval that exists only on my machine can be lost with it.

1. **Backup** to a [private repository](v2.md#backup-away-from-the-machine), with a
   daily timer and a monthly restore.
2. **Reports:** [`ReportProgress`](v2.md#reports), `status set`, their pages, and a
   report after each landing, after each upgrade of Den, and every day. `AGENTS.md`
   then asks whoever develops to set the status when work starts, stops, or is blocked.
3. **[Shared rules](v2.md#shared-rules):** one `rules.md` in my developer record,
   written by hand first, to which the instructions of Claude and Codex and each
   project's guide point. Then `ChangeRule` and the export, whose first version is that
   file, approved by me.

*Proof of backup:* one downloaded from GitHub restores into an empty copy, and an old
approval in it verifies.

*Proof of reports:*

- For a prepared history with known answers, every number in the report is
  right, including a retry, a failure, an attempt whose cost is unknown, one
  whose cost arrives after its report and is then listed as a correction, and a
  question that waited across both ends of it. The costs of the main series add
  up to the true total, also after a second report on an old period, an
  incomplete one, two that start at the same point, and a cost that arrived
  between the end of a period and its report. The next ordinary report starts
  where the series ended.
- A commit on `main` without a pull request is pointed out, and so is a status that
  names another milestone than the roadmap.
- With GitHub unreachable, the report says what is missing and shows no zeros for it.
- After an upgrade of Den, a report on its development appears by itself, and I check
  it against Git. A landing that was interrupted before its report is in the next
  complete one, with the approval that the pull request names.
- Two reports while `main` stands still cover two periods. Asking again for
  either returns the same one, and a report that failed or was incomplete leaves
  no gap.

*Proof of rules:*

- I sign one rule change, and both the file and the next review use it.
- A rule written without approval is reported and not used. So is an old text
  written again with its old approval.
- A change that was reviewed under older rules cannot be submitted.
- A restored backup exports the same file.

**V2 ends here.**

## What Comes After

These are directions. The retrospective before each decides its real contents and
order. I can start one early by writing down the evidence that it is time. Each should
hand a real duty over to Denden. Everything further away is in [ideas](ideas.md).

### V3: Several Changes At Once

- **Needs:** V2. Named callers with separate permissions, so that submitting,
  cancelling, answering, and retiring record who did it, and reading can be limited.
  Timers and notifications. Budgets that span several requests, a cap on a child
  inside the cap of its root, and priorities, once tasks compete for workers.
- **Ends when** two requests for Denden go to `main` side by side, the second survives
  that the first moved `main`, both stay inside one budget, and a caller without the
  right to land is refused.

### V4: Attention

One place that shows every project, and where I can act and not only look. The
overview, the active tasks, the questions for me, the world, and an explorer for
Knowledge share one banner. In it is a general input box that keeps its draft while I
move between them and knows what I am and was looking at, so that I can ask "did this
cause that?". It shows those references before it sends them, and I can remove any.
None of this gives a right to act: approval keeps its own page.

- **Needs:** pages across projects, answering and requesting in the browser,
  priorities and budgets for projects, a way to put a question off on purpose, and
  status, reports, and settings for each project.
- **Starts when** finding out what needs me is what holds work up. Signs are three
  active projects, or five questions in a month that waited more than a day and
  that I had not put off on purpose. One of the views can come earlier if a milestone
  needs it.
- **Ends when,** in a normal week of work on three projects, I overlooked no
  question that held work up, and used no other tool to find them. A question
  that I put off on purpose is marked so, and does not count.

### V5: Improvement

Denden reviews its own work as a background project with a small budget of its
own, and proposes changes as experiments that can be undone.

- **Needs:** comparisons before and after a change, at first of implementations and
  settings on the known cases, and work that gives way to anything more urgent. It
  never gains authority by proposing something: rules, limits, and approvals stay mine.
  It does not need V4.
- **Starts when** Den holds enough history to judge one proposed improvement.
- **Ends when** one change that Denden proposed is measured, and kept or undone on
  that evidence.

### V6: Reach

Separate ideas, none of them planned. One is promoted when its evidence appears,
and gets its proof then.

| Direction | Evidence |
| --- | --- |
| Kubernetes and more machines | Reports show work waiting because one machine is full or off. |
| Self-hosted models | One passes a contract's conformance test and the known cases. |
| Choosing among implementations automatically | Recorded results show where a cheaper one is good enough. |
| Approximate reuse of views | Reports show the same work repeated for differences that do not matter. |
| Private text | A project needs it. Encrypted backups come first. |
| Several people | Someone else needs to decide something. |
| [Practice incidents](ideas.md#replay-and-practice) | Three failures of Denden itself have a known cause and recorded evidence. |
| [Real incidents](ideas.md#incidents-and-reliability) | There is a real service to look after. |

## V1: Tasks

**Done.** Can a program, a model, a person, or a group of tasks stand in for each
other? The [design](design.md) explains each layer.

| Layer | Proof that passed |
| --- | --- |
| 1. Platform | A trivial service keeps its data when killed and restarted, and works with two copies running. |
| 2. Knowledge | Two racing writers cannot silently overwrite each other. |
| 3. Views | A value derived from knowledge is computed once, reused, and explains each reuse or rebuild. |
| 4a. Task rules | Child tasks and handoffs work in memory and survive randomized crash and ordering tests. |
| 4b. Distributed tasks | Killing workers and schedulers loses and duplicates nothing. |
| 4c. Models and humans | One contract is fulfilled by a program, a model, a person, and a composition. |
| 4d. End-to-end demo | Facts and claims are imported from pinned repositories. A question is answered later, with no worker running, and the report arrives. |
