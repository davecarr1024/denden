# Roadmap

**Now: V2. Milestones 0 to 3 are worked on together, and landing ordinary
changes from milestone 4.** V1 is done. Everything here
that is not marked as done is a plan. The [design](design.md) says what runs, and
the [proposal](v2.md) how the planned parts work. Milestones 4 to 6 give results,
rules, and proofs; their mechanisms are settled when each starts, from the
retrospectives so far.

## The Goal

**Denden is bootstrapped when it can sustain its own development without a
development session.** I set priorities, answer questions and approve what
needs my decision. Denden must be able to take over from there, including
planning, repair, review, delivery, documentation and recovery. This remains
open.

**What the sessions had to do to get here defines what is required.** Everything that they
did to build Denden, up to that point, has to be something that Denden does. That is more
than writing changes. It is also what keeps a project on track: checking its invariants,
keeping its rules and its design in Knowledge, reviewing the design and whether the work
still fits the goal, holding retrospectives, and improving the plan from what they find.
[The table below](#what-sessions-still-do) lists what is left, and the history of this
repository is the test that nothing is missing from it.

Two things matter equally.

1. **Doing the work.** Follow every request over a declared period spanning
   multiple releases and ordinary interruptions. Include failures, abandoned
   work, retries, time waiting, cost and every intervention, including work a
   session chose, narrowed or held back. Count outcomes per original request.
   Record start and end revisions and dates. An intervention shows a gap.
2. **Knowing how to do it.** From a fresh installation with restored
   Knowledge, recover the project's policies, configuration, decisions,
   current state and open work without a developer's memory. Demonstrate
   that a change also updates its dependent documents and rules. Check
   that the next review uses the right versions. [Track the sources and
   remaining gaps](bootstrap-knowledge.md).

See the [worked alignment review](alignment.md) for a pinned baseline and a way to split the next review.

Compare the live period with the development history from a pinned revision.
Use the whole range and also a recent range. Include protected changes,
scheduler and contract changes, upgrades, testing, documentation and recovery.
For each kind, distinguish a static permission check, a rehearsal, and a
delivered live request. Report what was omitted and why. Repeat the comparison
at each retrospective. A short run of easy changes cannot establish autonomy.

### The Order

Each step takes over something for which Denden still depends on a session:

| | Step | What Denden no longer depends on |
| --- | --- | --- |
| 1 | [Claude and Codex are interchangeable](#claude-and-codex-are-interchangeable), and the scheduler picks | One provider's quota |
| 2 | This plan is the one that everybody works from | What a session remembers |
| 3 | Alerts on my phone | My looking at Den again and again |
| 4 | [Decisions are settled](v2.md#settling-a-decision) with the authority that they need | A session that lands changes |
| 5 | A planner chooses and words the work | A session that cuts it up |
| 6 | Knowledge of the project, in small linked pieces | A session that explains the context each time |
| 7 | [Upgrades without a stop](#den-stays-reachable) | Somebody who watches over each release. It moves up if restarts disrupt work often |

Step 6 begins with the pieces, then the reviews of invariants, design, and goal together with
what starts them, then retrospectives, and last the settings, once Knowledge refuses a write
that nobody approved.

Steps 4 to 7 are finished one after another, each as a slice that works from end to end on
Den, before the next one begins. Several half-built systems help nobody, and quota that is left
over is no reason to start one. What guards authorization and checks stays as it is meanwhile.

### Claude And Codex Are Interchangeable

Every other step is paid from these two plans. Any task that one of them does, the other can
do. The [scheduler chooses](design.md#choosing-an-implementation) from
how much of each plan is left under its ceiling and when it resets. Today the ChatGPT plan has
far more room, so Codex should get most of the work. When a plan runs out, work falls back to
the other instead of stopping, by the [rules for fallbacks](v2.md#falling-back). What still
keeps the two apart, in this order:

1. **Codex could not add a file.** *Built, and not used on Den yet.* It may add
   files where the request may write, under the rules that already hold for Claude's.
2. **Codex cannot look around.** It sees the files that the request names and, [as far as they
   fit](developing.md), the tests beside them and the names that their packages declare. With that it wrote #138 and #142, which
   landed by themselves on 29 December 2026. Both change tests, and #142 also a document. It
   has not written a change to the program from the start yet: it said what
   it was missing, most recently code of another package, and the scheduler gave those to Claude. So it keeps
   answering without tools, but one answer may be to ask for more: a search, or files by
   name, a bounded number of times and within the cap. The lookup is a task of its own, done
   by a program, and so is the next question. No worker runs that loop inside itself.
3. **The scheduler did not weigh what is left of each plan.** *In use on Den for writing:* it
   [compares the readings](design.md#choosing-an-implementation) and picked Codex first each
   time so far. What it records does not yet give every reason, such as a cap that ruled a
   plan out.
4. **Only Codex drafts proposals,** and only the worker's setting says who reviews. Every
   contract that asks a model gets an implementation of both.
5. **Two providers review each change,** so one that is used up holds up landing. For an
   [ordinary change](design.md#landing-ordinary-changes), a second and independent review by
   Codex may stand in while Claude is out. Every other change waits for both, so what Codex
   wrote still gets Claude's independent review.

After that, writing, reviewing, planning, and judging risk all work alike: a task says
[what it needs](v2.md#any-model-can-do-any-work), a worker says what it offers, and no task
names a provider.

*Proof:* the same set of past requests is given to each of them alone, and the share that ends
in a passed check is close. Then one real request is refused by the plan of the first and
finished by the other, and its task shows both attempts and why each was chosen. An ordinary
change lands while Claude is out, and its record names the review that stood in.

### What Sessions Still Do

This is what is left to build. The [order](#the-order) of the large steps is above:

| | What a session does today | What takes it over | State |
| --- | --- | --- | --- |
| 1 | Chooses the next piece of work from this plan, cuts it to size, and words the request | A planner. It reads this plan, `main`, and how the last requests ended, and words the next one, or says that nothing planned is left. It names the part of the plan that decides the work. What the plan does not decide becomes a [proposal](design.md#proposals). It sizes a request to its problem: #101, #109 and #110 were dropped as too big, and nothing in the loop had said so | Next. Wording steps is there, for proposals |
| 2 | Reads and lands what is not [ordinary](design.md#landing-ordinary-changes), looks for ways that a change to a guarded part could be abused, and reads afterwards what landed by itself | [Settling a decision](v2.md#settling-a-decision): a rule approves what is obvious, then a model, then a stronger one, then I. Pull requests are its first use. Findings are judged too: of Codex's on large changes, about a third were worth a change | Next, beside 1 |
| 3 | Starts the next piece of work, when nothing else runs and the plans have room | The desk that starts the steps of a proposal, with the readings of both plans | After 1 |
| 4 | Decides what becomes of a request that failed or grew too big for its problem: ask again more simply, or drop it | The planner, which is shown such endings. A hard case is settled like any decision | After 1 and 2 |
| 5 | Repairs an open pull request after a late finding | A request that goes on from an open pull request | Open. #115 was written by hand for #114 |
| 6 | Keeps this plan, the design, and the code true to each other | The files on `main` stay the source, and [the sync](knowledge-sync.md) that reads them brings their pieces into Knowledge. Each piece of the design links to the code it describes. [One idea](v2.md#pieces-from-documents) for that takes no model. A program sees which pieces a change touches, and a model compares only those. What no longer fits becomes a change of the text or of the code | The sync of whole documents is there. Breaking them into linked pieces is written and not on `main` |
| 7 | Notices that a landing, a deployment, or Den itself is stuck, starts again what stalled, and watches spending and dates | A check that Denden runs of itself, whose finding becomes a request, or a question to me | Open |
| 8 | Tells me what happened and what needs me: at once if work waits for my answer, and the rest in one summary | Alerts on my phone, then [reports](#milestone-6-reports-backups-and-rules) | Alerts are built, and wait for a trial on my phone |
| 9 | Holds the [retrospectives](#finishing-a-milestone), and changes the plan by what they find | A request of its own, from the records of the requests. What it finds becomes changes of this plan | Open |
| 10 | Repairs Denden when it cannot repair itself | Going back to the last version that worked, by itself. The server does this for a failed start | Partly there |
| 11 | Turns what I say in passing into work: a wish, a complaint, a correction of the plan | A box in Den for a text that belongs to no question. The planner sorts it into a request, a proposal, or a change of this plan, and says which. It asks back when the text is unclear | Open. It needs 1 |
| 12 | Changes what no request can open today: `scripts/`, `internal/testkit/`, the workflow, the Dockerfile, `compose.yaml`, `go.mod`, `.denden/project.json`, `AGENTS.md`, and the README | The same writers. A request may open such a file, and [the approval path](v2.md#settling-a-decision) decides about it like any other | After 2 |
| 13 | Knows what was decided and learned, and why, and looks there before asking me. A newer decision replaces an older one | [Knowledge](bootstrap-knowledge.md), which the planner, the writers, and the reviewers are given | All documents are stored as one item, and one invariant as its own. They are to become [small linked items](v2.md#what-the-design-rests-on). Decisions are [on a page](decisions.md). Lessons are not stored |
| 14 | Checks that a change keeps the project's invariants, that the design as a whole still holds, and that the work still fits the goal | Reviews of their own, given the invariants, the design, and the goal from Knowledge. [One such review](alignment.md) was done as an example. What they find becomes a request, a proposal, or a change of this plan | A check of the invariant about workers is there. The rest is begun and not on `main`. It lands with what starts it |
| 15 | Checks, before work starts, that it is not done or under way, and which open changes touch the same files | A program that compares a new request with the open ones, the open pull requests, and `main`. The planner drops, joins, or orders them | Open. With 1. A proposal of 29 December asked for what #118 had built |
| 16 | Carries a new decision to all the work that it affects | Recording a decision lists the unfinished requests it bears on, and the planner settles each | Open. After 1 and 13 |
| 17 | Corrects what was believed or reported wrongly | A claim keeps its evidence. A review that refutes it changes the document, and tells whoever was told | Open. With 14 |
| 18 | Finds out what the repository does not say, by looking it up, measuring, or trying the real program | Tasks of their own: one looks something up and keeps the source, one runs a named measurement in isolation. No writer gets a network | Open |
| 19 | Fits together changes that conflict | A change that does not fit a `main` that moved goes to the fixer, instead of to a person | Partly there: one that still fits is brought up to date, also when its first check failed on an old base |
| 20 | Looks at a change as it will run: how the server starts it, and what a page looks like | Reviewers get the files of the deployment for changes that need them. A check draws the changed pages, and a model looks at them | Open. In #114 this found an alert that a trial copy would have sent |
| 21 | Makes sure that something works on Den after its release, not only that it landed | Each request says what will show that it works, and a check after the release looks for that | Open. With 7 |
| 22 | Prepares what only I can do | One list in Den: each entry with its current steps, its date if it has one, and what waits for it. A program checks it once it is done | Open. With 8 |
| 23 | Keeps what Denden depends on up to date | A regular request, once 12 opens the files that name the versions | Open. After 12 |
| 24 | Keeps what Den knows safe if its machine is lost | A task of Denden's own that puts Knowledge into a [private repository](v2.md#backup-away-from-the-machine), at intervals or after enough has changed, and a restore that is tried | Open. The cloud keeps daily copies of the disk |

Rows 1 to 4 turn this plan into a stream of work without a session. A session that has to do something for Denden says which row it was, in the
pull request. If it fits none, the table gets a new row. So the comparison above finds its
interventions already sorted.

**Nothing dead gets merged.** Each step is something that Denden uses as soon as it runs on
Den. A switch that is off is a step that is not done: it is turned on soon after it lands, or
taken out again. What only a later step needs comes with that step. What the next step would
replace is not built.

**Every step keeps the two planes apart.** Workers stay small, atomic, and interchangeable.
What runs next, who runs it, and what happens when a plan is used up is said by contracts and
decided by the scheduler, [never by a worker](v2.md#falling-back).

### The Proof Run

The goal is shown by a stretch in which no session does anything for Denden. It starts when all
of this is true:

- Rows 1 to 4, 6 to 9, 12 to 17, 19, 21, 22, and 24 are in use on Den, and each has done its job at least once on real
  work, with the record to show it.
- Work goes on when either plan is used up.
- An upgrade that fails goes back by itself, and Den says so.
- I can stop all of it from my phone, and spending stays inside its limits without a session.
- The sessions have handed over: nothing that they know and Denden needs is only with them.

It lasts seven days and at least five releases, with one planned failure among them, such as a
worker that is stopped or a version that does not start. I may ask, answer, and approve. The
sessions may look, and write down what they see. Whatever a session has to do is noted with its
row, is repaired as a missing feature, and starts the seven days again.

*Measured from Denden's own records,* for every request in that time, also the dropped ones:

| Measure | Reached when |
| --- | --- |
| What a session did | Nothing |
| Requests that ended well, of all that began | Reported. No request waits without a reason that Den shows |
| Work that Denden chose, of all that landed | More than half |
| Kinds of work, against [the history](#the-goal) | Also protected files, a migration, and a repair of Denden itself |
| How often I was asked, and how often without need | Reported |
| Use of both plans for each accepted change | Reported, beside that of the five landings |
| Promises to me that were missed | Within their budget, and no answer lost |

I agreed to seven days and five releases as the test. The retrospective after the run says
whether they were enough.

### Den Stays Reachable

I lost an answer to a proposal on 29 December 2026 because Den was unavailable when I sent
it. That fits the upgrade that ran from 01:00:39 to 01:03:08 UTC: the next answer to that
proposal was recorded at 01:03:36. Den stops at every upgrade, for part of the two to three
minutes that one takes, and there can be two an hour. In this order:

1. **An answer is never lost.** It is recorded, or the page says that it may not be, and
   sending it again is safe. #119 built that for a page that stays open. A draft is still
   lost if the page is loaded again or closed.
2. **Upgrades without a stop,** for versions that can work side by side: a second server
   starts on the same database, gets the requests once it is ready, and then the first one
   finishes its own and stops. Both run on the machine that Den has. A second machine would
   cost more and is not planned.
   - *It changes how Den upgrades.* Today the new version starts on a copy of the data, and
     that copy becomes Den. The rehearsal stays, but its copy is thrown away, because two
     copies must never both take answers. The way back is then the older server on the same
     data, so a migration may only add.
   - *Proof:* answers sent all through an upgrade are each recorded once, no page fails, and
     a new version that does not get ready changes nothing.
   A question that waits for days must not hold one up either, as [it can
   today](design.md#the-owners-approval).
3. **A short stop remains** for a change to the data that both versions cannot use. The page
   says that Den is being upgraded, instead of only failing, and nothing that I typed is lost.

### The First Five Landings

Keep the earlier test as evidence of what one delivery loop could already do.
Its conditions were as follows.

- Each is a change that I wanted for its own sake, not a throwaway case.
- Denden uses the behavior that an earlier one shipped to make a later one.
- One request is pinned to its base before the preceding counted change lands, so
  `main` has moved, and a new head is checked and approved.
- A hand edit, a command run by hand, or a step of a coordinator starts the count
  again.
- At least one of the five was repaired by Denden itself, after a failed check or a
  finding.
- At least one was asked for in a sentence or two, without naming files or tests, because
  otherwise somebody else has done the planning.

**Five in a row on 28 December 2026:** #105, #106, #107, #108, and #111 landed one after
another with no step by hand, and show the list:

- Each repairs or improves something that got in the way that day.
- #105 told the writer to weigh a way that a request prescribes against its purpose. #108
  and #111 were written with that rule.
- #106 and #107 were begun before #105 landed. Both were brought up to it, checked, and
  reviewed again.
- Denden repaired #105, #107, and #108 itself after findings.
- #106 was asked for in two sentences, without naming a file or a test.

**What speaks against it:**

- A session asked for all five. The earlier test required my own requests.
- They took nine requests. [The table](#moving-development-onto-denden) says what became of
  the other four.
- #104, one of those, was ready before #105 landed. A session held it back until the five
  were through, because landing it by hand between them would have started the count again.
- #111 is the third try at one wish. After the first two, a session thought of a simpler
  one, so planning well is still work for a session.

| Milestone | Needs | Status |
| --- | --- | --- |
| [0. Watch it run](#milestone-0-watch-it-run) | V1 | Nearly done |
| [1. The live world](#milestone-1-the-live-world) | the pages of 0 | Built |
| [2. Write, check, fix](#milestone-2-write-check-fix) | V1 | Open |
| [3. First review](#milestone-3-first-review) | steps 1 and 2 of 2 | Open |
| [4. A ready pull request](#milestone-4-a-ready-pull-request) | 2 and 3 | Landing ordinary changes is brought forward |
| [5. My approval, and landing](#milestone-5-my-approval-and-landing) | 4 | |
| **Bootstrapped** | 4 | Open. [Sustained development and recovery of project knowledge](#the-goal) |
| [6. Reports, backups, and rules](#milestone-6-reports-backups-and-rules) | 5 | |

One loop comes first: write, check, fix. Review joins it, then my approval, then
landing. More reviewers, many known cases, and rules for rounds grow after the
loop works. This takes in the writing half of V3, because reviewing by hand is
what slows Denden down most.

**Low cost is a goal of the whole project,** for models and for machines: the least
that gives a result I accept, by planning well and by running only what is needed.
It must not slow the first loop. It is built in this order:

1. *From the start:* every attempt records its model, tokens, and cost, and caps
   hold for each request and each month. Later choices rest on these records.
2. *Milestones 2 to 4:* failed checks are fixed before a review is paid for, and
   the smallest model that passes the known cases is preferred.
3. *Milestone 6:* reports show the cost of an accepted change, counting failed and
   repeated work.
4. *V3:* budgets across requests decide what starts, and so does how much of each plan
   is used. Workers run only while there is work for them.
5. *V5 and V6:* Denden proposes cheaper implementations and proves them on the known
   cases, then chooses among them by itself.

**Until a milestone takes a duty over,** whoever coordinates development does it
by hand, through the public API and command line like anyone else. The
[delivery rules](../AGENTS.md#delivery) hold for every change.

### Moving Development Onto Denden

Bootstrapping ends when all development of Denden happens on Denden. The sessions
that build it today are a bridge. It uses the same Claude and ChatGPT plans that they do,
but Denden decides what to spend them on, which should cost less. The handover has
three stages:

1. **The first change.** Until Denden has made one change to itself, sessions build
   everything.
2. **Denden first.** Each new piece of work goes to Denden if it can do it. What
   still needs a session is written down here with the reason, and that list of missing
   features decides what is built next. Each retrospective goes through the list. What a
   session uses is not measured, so it is written as unknown.
   The requests to Denden are on Den's page of changes and in their pull requests, and
   their tasks record the cost. The table below holds those up to #74. From then on, one is
   added only if it failed or somebody had to step in, with the reason.
   Requests are made [on GitHub](design.md#asking-on-github), so nobody has to be at
   Den's terminal to start one or to see how it ended.

   | Asked for | Task | Pull request | Rounds | Steps by hand after the request |
   | --- | --- | --- | --- | --- |
   | `denden version` | not noted | #35 | 1 | Review and landing |
   | Plan use is not shown as money | `ask-8149176004` | #41 | 1 | Review and landing |
   | Fixes that Codex's review of #38 asked for | `ask-8149238366` | #42 | 1 | Review and landing, merged with #40 |
   | Reviewers see every file that a commit touched | `ask-8149426731` | none | | Asked again: the patch touched a guarded file that the request did not name |
   | The same, with that file named | `ask-8149621957` | #45 | 1 | Review and landing, merged with others |
   | Two gaps in publishing | `ask-8149427071` | none | | Asked again, for the same reason |
   | The same, with that file named | `ask-8149622247` | #46 | 1 | Review and landing, merged with others |
   | The writer knows the guarded folders | `ask-8149621655` | #47 | 2, for formatting | Review and landing, merged with others |
   | Stricter reading of plans and of Codex's events | `ask-8149678341` | #49 | 2, for formatting | Review and landing, merged with others |
   | Five faults of the live map | `ask-8149703614` | #50 | 2, for a wrong test | Review and landing, merged with others |
   | Go files are formatted before a patch is taken | `ask-8150395308` | #54 | 1 | Review and landing, merged with others |
   | Wrong flags are refused early | `ask-8150395627` | #57 | 2 | None: `main` moved under it, and a merge had a conflict. Asked again |
   | Two small faults that reviews of older changes found | `ask-8150411872` | #56 | 1 | Review and landing, merged with others |
   | The same wrong flags, on the current `main` | `ask-8151752191` | #61 | 2, for a failed check | Landing. The first that both providers reviewed before it opened |
   | A model's error is not lost if its usage cannot be reported | `ask-8152267676` | #63 | 1 | Landing |
   | A failed repair round is counted | `ask-8152857463` | #66 | 2, for a finding that the writer disputed | Landing, merged with others |
   | A page that lists Denden's changes, the trial for landing | `ask-8153364175` | #68 | 1 | Landing |
   | That page shows failed repairs and skipped reviews | `ask-8156397816` | #70 | 1 | None. The first that landed by itself |
   | How long each attempt took | `ask-8158416410` | #73 | 1 | None |
   | A skipped review is called that | `ask-8158416081` | #74 | 1 | None. It ran together with #73, and was brought up to it, checked, and reviewed again |
   | The writer looks for clashing names and missing imports | `ask-8163445760` | none | | Asked again, which became #96: GitHub showed a pushed branch late, and the request failed for good |
   | Publishing waits until GitHub shows the branch | `ask-8163560965` | none | | Asked again: the request named a file of the test harness, which nothing opens |
   | The same, without that file | `ask-8164403491` | #95 | 2 | Landing, because publishing is closed, merged with #92 |
   | A finished step of a proposal costs no more calls to GitHub | `ask-8164887634` | #100 | 2 | Landing, because the desk that takes requests is closed |
   | A check waits for a branch that is missing | `ask-8164887928` | #101, closed | 3 | Dropped: the request measured the wait from when the task was made, and a check is made long before its head. #95 had mended the cause, so another try was not worth it |
   | A request that permits a file which nothing opens is refused before it costs anything | `ask-8165893202` | #104 | 2 | Landing, because the writer's own code is closed |
   | The page of changes keeps what it read | `ask-8166629969` | none | | Asked again: a test that the request did not name stood against it, and the writer said so |
   | The same, with those tests named | `ask-8166665819` | #109, closed | 3 | Dropped: 575 lines for a small problem. A simpler wish became #111 |
   | A fixer can say that a request cannot be done | `ask-8166480581` | #110, closed | 3 | Dropped: too much for a case that has not happened |

   A request stays inside what Denden may write: `cmd/`, `internal/`, `docs/`, and the
   contract files that it names, with the code generated from them. The README comes next,
   for a request that names it.

3. **Denden by default.** As we work toward [the goal](#the-goal), all work
   starts as a request to Denden. A session is an exception, for repairing Denden
   when it cannot repair itself.

### Who Decides What Is Built

- **What this plan has already decided** goes ahead without asking me again.
- **A new feature** starts as a [proposal](design.md#proposals) that I approve in Den. It
  is one page, with what I gain, what speaks against it, and what may be used for it.
- **Pull requests are not for me to read,** except for the few that
  [only I may decide](v2.md#settling-a-decision), as a short brief in Den. Until that is built,
  a session lands what is not ordinary.

Only I answer a proposal, never a session. The first one is to be about being told on my
phone that a decision waits.

### Finishing A Milestone

A milestone or a version is finished when its proof passes, its shipped behavior
has moved from the proposal into the design, and these two are on `main`, reviewed
like any change:

1. **A retrospective** in `docs/`, like those that the [README](../README.md) lists:
   what was still done by hand, repeated, wrong, or slow; what it cost in money, review rounds, and waiting; what
   is unknown; and whether Denden is turning into
   something [unwanted](philosophy.md#what-i-do-not-want-denden-to-become).
   Check each project invariant against the versions in force during the
   period. For each, record supporting and contrary evidence, a verdict
   (holds, violated, or unverified), and follow-up work. For worker
   composition, trace a real handoff and a failure from task submission to
   completion. Name which code chose the implementation and handled retry,
   and which code performed the work. Exchange one implementation and
   repeat. Missing evidence stays unverified.
2. **An update of the design and this plan:** would Denden, as designed, be usable
   for a project like developing Denden, and what gets it bootstrapped sooner? It
   removes what use has shown to be unnecessary, or says that nothing changes.

Only fixes, and milestones that already run beside this one, go on meanwhile.

## V2: Denden Develops Itself

### Milestone 0: Watch It Run

**Goal:** I can watch a task in a browser, on a copy that I rely on.

**Done:** the [v1 retrospective](retrospective-v1.md), the
[pages](watching.md), [Den](design.md#den-and-backup) with backup, restore,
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
  began has a pull request with its reviews. GitHub refuses a push to `main`
  without a pull request.
- A test holds a retirement open while a worker claims the same question. The task
  keeps its answer, and no view of it is stored.

### Milestone 1: The Live World

**Goal:** I can inspect every part of Denden in tables, and then in the first
[world view](v2.md#the-world-view), from recorded state only.
It needs only the pages and the public API, so it is built beside everything else.

**Steps:**

1. **Done:** [tables](watching.md) of tasks, execution, knowledge, and views, and
   counts on the overview. They come first because they show everything soonest.
2. **Done:** a stable region for each root request, with its tasks inside, distinct shapes
   and states, and different lines for ownership, inputs, and handoffs.
3. **Done:** a pulse for each change that was observed, and none for anything else.
4. **Done:** an inspector: what the selected thing is, what changed when and why, what can
   end its wait, and links to its page and to the command that answers a question.

5. **Done:** knowledge on the map: the versions that tasks stored, and the tasks whose
   input names them. What a task reads for itself is not recorded yet.
6. **Done:** the [retrospective](retrospective-live-world.md) and update.

*Still open:* the part of the proof that needs me, following a drift check and then a
real change on the map at Den. It comes with the first change and holds nothing up.

The overview makes one list call for each root request today, and the map as many.
It must not get worse.

*Proof:*

- After a drift check, the tables show its tasks, attempts, workers, stored views, and
  what it wrote to Knowledge. An empty Denden says so in each of them.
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
2. *Done:* **Den runs a model worker.** It is optional,
   and the choice survives an upgrade and a restore. Each attempt records the build
   of the worker and the exact model, as far as the program reports it. What a
   model program prints when it fails is cut short and cleaned before it is stored
   or logged.
3. **Denden's GitHub login:** a private GitHub App for this repository only. Before
   Den gets its key, a trial shows that the App can neither push to `main` nor
   merge a pull request, and cannot change a workflow file.
4. [`WriteChange`, `PublishChange`, and `CheckChange`](v2.md#writing-and-publishing):
   a model without a shell returns a patch, which is published to a check-only
   branch, and GitHub checks it. Writing and publishing are separate workers, so
   the model's worker never holds the key to GitHub. Denden opens the pull request.
   A command `change check` does the same for any commit. `submit.sh` reuses the
   successful check of a head that Denden published.
5. [The loop](v2.md#the-loop), `DevelopChange`, driven by `CloseRound` and
   `NextStep`: a failed check returns its bounded, cleaned log to `FixFindings` as
   a blocking item, without paying for a review, and counts against the same cap
   and round limit. Still missing: the loop ends and says so when the cap does not cover
   another round; today that round waits. This was to come before the second change, but
   rounds have cost far less than their cap, so it has not mattered yet.
6. **A cap for each month** over all requests, which the server enforces before a
   paid attempt starts. It comes before the first paid run.
7. **Protect the authority:** the [workers' secret](design.md#the-workers-secret), which a
   model's program cannot read, and one dedicated writing worker with one slot. Both
   are built.
8. **A faster check:** every round waits for it: it took 44 of the 58 minutes of the first
   five landings. Much of it was waste, now cut: the simulated scheduler tried every task
   at every claim, the server compressed even the smallest answers, and the tests of Den
   upgraded one copy at a time while the machine mostly waited for Docker. The tests of
   publishing are now the longest of the unit and database tests, and mostly wait between
   polls.
9. **No check of a head that is already behind.** If `main` has moved, a repair is brought up
   to it before it is published. Built.

**The order from here:** contracts, which most features need, are done. Denden may change
`proto/` if the request names it, and the code from it is generated, not written by the
model. So are step 9 and the round for a finding ranked *should fix*. Next is the rest of what
[landing](#milestone-4-a-ready-pull-request) lacks. The next request that suits it is worded
in a sentence or two, which needs nothing built. Step 8 is done beside all this, because
every request waits for the check. The stop in step 5 comes when a cap is first reached.

The coordinator gets the pull request reviewed, and lands it.

*Proof:*

- A head that does not compile reaches a checked replacement with no hand edit,
  also when a worker restarts while the check runs.
- A lost answer to the push, before the run is visible, starts no second run. A
  check that fails outside the change is run again, a bounded number of times.
- Scripted hostile answers try to read the worker secret, write outside their
  folder, edit a workflow, a generated file by hand, or an unnamed test, add `TestMain` or
  `init` to a test, put the model's own login in the patch, add `CLAUDE.local.md`,
  and rewrite the publishing rules. Each is refused.
- A good and a bad commit are checked, and `main` moves for neither.
- Each call that needs the worker secret is refused without it, and a late usage
  report with it is accepted. Two writing tasks run one after the other.
- A model program that fails with a secret in its message leaves no trace of it.
- A round beyond the limit, or one that what is left of the cap does not cover, is
  not started, and the loop says which.
- One real request ends in a patch on `main` without edits by hand. Its task shows
  the request, base, model, and cost.

### Milestone 3: First Review

**Goal:** Denden [reviews one head once](v2.md#the-first-round), beside the reviews
by hand, and then joins the loop. It is built beside milestone 2.

**Steps,** of which 1 is [built](design.md#reviews), without the trial of the size
limit on a real large change:

1. `PrepareReview`, `FindDefects`, and `FindSimplifications`, answered first by Codex,
   on a pinned repository, base, and head, with `review start`
   and `task wait`. Try the size limit first, with a real large change. An unfinished
   `PrepareReview` is on the branch `wip/prepare-review`.
2. **The first real job,** *done:* the changes that landed without Codex, from #11 to #39,
   in pieces that fit the size limit. No finding that was ranked blocking held in what runs
   today; the useful ones became #42, #53, #54, #55, and #56. A later change that lands
   without both is an exception to the [rule of two reviews](../AGENTS.md#delivery), and adds
   its number here until it has them. None is open.
3. **Review joins the loop.** *Built with Codex:* `DevelopChange` has its checked head
   [reviewed](developing.md), and what matters goes to Denden's own fixer
   and not to a session. *Built with Claude too:* a [second opinion](design.md#reviews) on
   the same head, as a question of its own that knows nothing of the writing. The worker
   that writes also answers it, so it is Claude's word on a change that Claude wrote, and
   the independent one is Codex's.
4. **First known cases:** small changes with a known fault, and good ones that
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

**Goal:** Denden goes from my request, or from a pull request made by hand, to one
that is [ready](v2.md#ready) for my decision.

**Result:** the [loop](v2.md#the-loop) reviews each checked head and fixes what
matters. A second provider reviews. Denden describes the pull request
from recorded facts, and brings it up to a moved `main`, which is
[*built*](developing.md). The rounds show on the
task page and in the world. The known cases grow from real findings.

A stricter write policy no longer changes what an existing contract version accepts, which
is [a limitation](developing.md) today.

**Landing ordinary changes comes before passkeys.** I decided on 2026-12-28 that Denden may
merge its own ordinary changes. Who may land is to be a setting of an organization, a
project, and a person, and only the project's is built now:

1. Both providers review the head that is opened. *Built.*
2. [`LandChange`](design.md#landing-ordinary-changes) looks at everything, and with the
   setting at `person` only says what is in the way. *Built.* Only code that shows things is
   ordinary at first.
3. The [worker secret](v2.md#one-secret-for-workers) runs on Den, because without it anyone
   who reaches the server could make up a review. *Done.*
4. The pull request itself says who reviewed the change and what they found, as
   [AGENTS.md](../AGENTS.md) asks of every change. *Built.*
5. One real change of Denden's gives "the project has a person land every change" as the
   only reason why it did not land. *Done with #68.*
6. I let Denden's App past the ruleset `main-owner`. *Done.* The other ruleset, which asks
   for the check and forbids deleting `main` or moving it back, lets nobody past.
7. Whoever coordinates sets `denden`, and watches the first landing until Den runs it.
   *Done* with #70, which took eight minutes from the request. The design says [how to
   stop it](design.md#landing-ordinary-changes).
8. More becomes ordinary. Every folder that decides how Denden develops is closed by a list
   in the code, so [the goal](#the-goal) cannot be reached before one of them is open.
   `internal/drift/` is open, and so is `internal/develop/` without `write.go`, now that
   `LandChange` checks two things that it took from there on trust: that a commit was
   reviewed only once, and that nobody widened what the request may change. A change also
   waits for a person if it deletes a file, drops a test, or is over 400 lines.
   The pages and the steps of a change have documents of their own, which are open too:
   #85 could not land by itself because of three lines in the design.
   The rest of the list stays closed until [a decision about it can be
   settled](v2.md#settling-a-decision), `internal/cli/` too,
   because it reads the cap and the permitted files of a request on GitHub.
9. A finding ranked *should fix* gets a round before the change is opened, if one is left and
   the finding names a file of the change. In #70 it cost a request of its own. Only the
   first review starts such a round, so that a change comes to an end. Built.

A finding that is only minor is no reason for a request of its own. It waits for the next
change to the same place.

**Brought forward,** for my ChatGPT plan: a worker [can ask
Codex](design.md#first-model-provider), which stops at a ceiling of the plan.

*Proof:*

- A new request reaches its first review and a ready pull request, with no pull
  request or review prompt made by hand.
- With prepared answers, the loop stops for each of its reasons and says which. A
  worker killed between submitting a round and handing off changes neither the
  number of rounds nor the decision, and a later round cannot raise the limit.
- Codex passes the same conformance tests as Claude, including scripted hostile
  answers. A combined list that drops a finding is refused.
- A change of documents with a required review missing is not ready. So is a change
  when only the writer's provider can answer.
- `main` moves during one request, and a new checked and reviewed head results. A
  conflict goes to the fixer.
- Between five real requests and their ready pull requests, people only answer
  questions.
- An ordinary change goes from my request to running on Den with no step by hand.

### Milestone 5: My Approval, And Landing

**Goal:** I sign with a passkey, what I signed can be checked anywhere, and Denden lands
even a change that [only I may decide](v2.md#settling-a-decision), but only with that.

**First, two passkey checks.** A trial on another port, on the branch
`passkey-trial`, worked: Chrome asked for a PIN, a cancelled
request left nothing to verify, and another answer or port was refused. Still to show: the same at Den's own address, and verification on another
computer. If they fail, this milestone changes. Synced passkeys may approve changes
for now.

*Built:* a change of Denden's own that only I may approve
[waits for my signed yes](design.md#the-owners-approval) and then lands. My public key is in
the standards since 2026-12-29, because I want this path to work from end to end before the
[next part](decisions.md#the-goal) begins. So a change can land with my yes while some of the
proofs below are missing, and the first one is watched. Still open are:

- a trial in a throwaway repository, and verification on another computer;
- a copy off the machine, and an approval in it that verifies;
- a change made by hand that lands this way, and one to `submit.sh`;
- the known cases that [end reviews by hand](#when-reviews-by-hand-end). Until then every other
  change that is not ordinary is still read and landed by hand.

**Result:** [approvals](v2.md#approvals-only-i-can-make),
[one landing path](v2.md#submitting) for `submit.sh` and `LandChange`, a
[copy off the machine](v2.md#backup-away-from-the-machine) before Denden lands
anything, and [Den upgrading itself](v2.md#upgrading-den). `LandChange` is tried in
a throwaway repository first, and counts as proven here only when these proofs pass
and reviews by hand [have ended](#when-reviews-by-hand-end).

None of this holds up ordinary changes. They have no approval that a copy off the machine
would have to keep, two reviewers stand in for the reviews by hand, and their first
landing is watched. A trial elsewhere would need a second Den, because a publisher serves
one repository.

*Proof of approval:*

- **Answers refused:** unsigned, altered, for another list of findings, or moved to
  another task; with only a touch; from another port or site name; or from an
  unknown or replaced key. A second open question for a head is refused.
- **Landing refused:** no approval; another change (the same change on a newer `main` is
  checked and reviewed again, and keeps its approval); a blocking finding not
  judged wrong; no pull request; a failed check; a moved `main`; no copy off the
  machine; a second attempt after a recorded one that names another approval; and
  an unsigned change that removes these checks.
- A change made by hand is reviewed, approved, and landed. So is a change to
  `submit.sh` itself, and `main` moves to exactly the approved commit.
- The approval verifies on another computer with Den switched off.
- I answer *fix* and the review is cancelled at once. Nothing can land from that.
- A change with several rounds needs one signature.

*Proof of landing and upkeep:*

- `LandChange` lands two approved changes in order, and recovers after a lost
  answer without landing twice. When `main` has moved, the loop brings the
  change up to it by itself, and it asks me if it cannot.
- A downloaded copy of the backup restores, and an approval in it verifies.
- After a landing, Den runs the new commit with no one acting. A failed upgrade
  shows as needing me. After a refusal for lack of space, a later upgrade succeeds
  without a command by hand, and the newest verified backup remains.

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

The proof holds for the tested reviewer contracts, prompts, models, and threshold,
and a change to any of them starts it again. Whether the reviews by hand then
really end is my decision. An ordinary change lands without one already, so it counts for
[the goal](#the-goal). Any other counts only once they have ended.

### Milestone 6: Reports, Backups, And Rules

**Goal:** I can see what happened, losing the machine loses at most a day, and all
my projects share their rules. The three parts do not depend on each other.

**Result:** [daily backups](v2.md#backup-away-from-the-machine) and a monthly
restore; [reports and status](v2.md#reports); and
[shared rules](v2.md#shared-rules), written by hand first.

*Proof:*

- A scheduled backup downloaded from GitHub restores, and an old approval verifies.
- For a prepared history, every number in a report is right, including retries,
  late and unknown costs, and a source that does not answer. A commit on `main`
  without a pull request is pointed out.
- I sign one rule change, and the next review uses it. A rule without a valid
  approval is not used, and a change reviewed under older rules cannot land.

**V2 ends here.**

## What Comes After

These are directions. The retrospective before each decides its contents and order,
and I can start one early by writing down the evidence. Each should hand a real
duty over to Denden. Everything further away is in [ideas](ideas.md).

### V3: Several Changes At Once

- **Needs:** V2. Named callers with separate permissions, timers and notifications,
  budgets across requests, caps on children, limits per contract, and priorities. A
  landing queue, which checks several approved changes together and says which one broke
  the check.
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
