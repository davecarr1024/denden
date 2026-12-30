# Where Things Stand

Whoever goes on with Denden, with nothing but this repository, starts here. It holds what changes
from day to day: where each piece of work stands, what waits for me, and what was learned since the
last retrospective. Everything lasting has its own page and is only linked.

*Brought up to date on 30 December 2026, 16:10 UTC. Whoever develops Denden does that at least once
on each day with work. A decision of mine counts as kept only once it is in this repository.*

## Read First

1. [The goal and its measure](roadmap.md#the-goal): Denden is bootstrapped when it works dependably
   with me and without a development agent. The mark is seven days with five releases, and
   [counted all the time](roadmap.md#days-without-a-session).
2. [What I decided](decisions.md), with what is not confirmed and what is only an idea.
3. [The order](roadmap.md#the-order): one list, worked from the top.
4. [What sessions still do](roadmap.md#what-sessions-still-do): each row is a missing feature.
5. [What runs](design.md), [what is proposed](v2.md), and [how Den is run](hosting.md).

## How Work Goes

- **Ask Denden first.** A request is a [comment on a pull request](design.md#asking-on-github), so
  far on #134, or a text in the box in Den. `/denden status` lists what is unfinished and what ended in the last
  day, and `/denden task ID` shows one request with its costs. Both answers are public, so never
  ask for a request that I sent from the box: its name begins with `wish-`.
- **Name every test file of the page** that a request may have to change, with `-may-change`.
  Otherwise the writer refuses, and rightly. A cap below about 8 dollars cannot pay for its own
  reviews. 15 is the most.
- **It ends as a pull request,** checked and reviewed. An [ordinary one](design.md#landing-ordinary-changes)
  lands by itself. The others are landed by the one session that reviews,
  as [the rules for delivery](../AGENTS.md#delivery) say, and never with GitHub's button.
- **Every change gets an independent reading of its last version** before it lands, also when
  several are combined.
- **How that session lands:** it merges the approved heads on a branch of its own, has Codex read
  exactly that commit, and runs `scripts/submit.sh`. What Denden wrote is only read there, and never
  built or run. If one of several fails GitHub's check, it is left out and the rest land.
- **Den takes over `main` by itself,** at most every 30 minutes. A release that raises the version
  of a contract needs Den without open work, or Den refuses it and goes on with the old version.
  The same commit is tried again after an hour, a new one after half an hour.
- **My requests go before a release,** and are never cancelled for one. What is stuck is repaired
  in Denden, and not finished by hand.
- **Only I answer a proposal or a decision,** in Den.

## Where Each Piece Stands

The numbers are those of [the order](roadmap.md#the-order).

| | On `main` | Under way | Next |
| --- | --- | --- | --- |
| 1. In review | The end of a used-up cap, pauses for one plan only, the second review that stands in, my signature and its trial | The [trial of a model's judgment](#the-trial-of-a-models-judgment) | After the trial, and my word on it, a model's yes lands pages and documents. That change is #228. It lacks the limit to the judge that passed, and both reviews. Then a live proof of the stand-in, with one ordinary change and one that must be refused. Then the [rules of a project as a program](v2.md#resolving-policy) |
| 2. My five requests | The live world without a zoom, that opens what it shows; how Denden is doing; the box on every page; the title that stays; plain words in the world, with a line that says how things are; the world as first page; `/denden status` also lists what ended in the last day | Zoom and tap in the world (`ask-8226840181`). A record of who helped with each change (#237) | In this order: the line above the map says *all is well* also while *Trouble* shows a case or Denden is stopped, and a failure in an ended request is only a color, then the board of the way to being bootstrapped, then the box that sends what was on the screen, and after that the approved proposal `ask-8208629955` from its first step |
| 2. After them | | | Say *I do not know*. Refuse a cap that cannot pay for its reviews. Send a conflict with `main` to the fixer |
| 2. Codex as writer | It looks up files that it is missing, and answers with replacements instead of whole files | | One real request for a page, compared with Claude. Then perhaps a look-up for repairs, and by symbol |
| 3. My stop | Stop, and a Start that only I can give, both used from my phone on 30 December | | The exercise with both plans used up |
| 4. Wrong states | Three rules, the page *Trouble*, one alert for each case; a signal to a watcher outside | I give the watcher's address to the server | An alert starts a request that finds the cause |
| 5. Updates | A secret for each kind of worker | A release that needs an empty Den waits by itself. The patch is in the description of #222 | Hold new requests as text meanwhile. A time limit, after which Den goes on and says so. Then release only what changed, then a second server beside the first |
| 6. Planning | Proposals and their steps | | See [the sketch of the planner](#sketch-of-the-planner) |
| 7. One owner for each kind of state | A test that each table has one owner, and a drill without Knowledge | #155 has linked pieces and reviews of invariants, and does not land as it is | [In this order](#knowledge-in-pieces) |

### Pull Requests And Branches That Are Not On Main

| Where | What it is |
| --- | --- |
| #228, draft | The switch that lets a judge's yes land pages and documents. Not before the trial has ended, I was told, and Den is without open work |
| #232, draft | Whoever has no name is refused at the entrance for people. My name was seen on the page to stop Denden, so it goes to review |
| #233, draft | One program works out what the project's rules ask of a change. After the trial and #228. No review yet |
| #155, branch `claude/project-thread-nkd03b` | Pieces of Knowledge and reviews of invariants, for row 7. Not to land as it is |
| `claude/project-thread-dvjfaz` | The planner, for row 6. Written before #148, compiles, five of its tests failed, no review |
| #8 | Mockups of the world, for reference. Never lands |
| #147, #153, `draft/codex-integration` | Handovers of 29 and 30 December. Never land |
| #151, `draft/codex-source`, `draft/codex-compact` | Replaced by #182 and #200. Can be closed |
| `wip/…` and other branches of 27 December | From before the move to the cloud. Read one before building the same, and take nothing over unread |

## What Is Not Here

Private notes exist, and I know where. They hold what cannot be public, such as addresses, budgets,
open security gaps, and what I said in my own words. The [copy of Knowledge](v2.md#backup-away-from-the-machine)
can go to the same place later. Passwords, tokens and keys are in neither place.

## What Waits For Me

- **For the watcher outside:** setting its address on the server. Den runs #209 since
  14:47 UTC on 30 December. [How](hosting.md#hear-when-den-is-silent)
- **After the trial:** whether a model's yes may land pages and documents. I am told the result first.
- **Two suggestions** that are not built until I say yes: the sessions leave the last fifth of
  Claude's plan to Denden, and an alert comes when a plan is on its way to run out.
- **Questions that hold nothing up:** which promise of Denden's matters most to me; which number
  should be the first to start work by itself (suggested: how often a request needs a second try);
  whether finished parts of a large request fold together in the world (suggested: yes); whether
  signing on the phone is quick or a chore; how long an alert takes to arrive on a locked phone.

## The Trial Of A Model's Judgment

The [measure](roadmap.md#what-sessions-still-do) stands below the table there. It counts changes
that began after Den ran #207, at 14:13 UTC on 30 December.

| Judge | Change | A session decided | The judge said | In a row without a wrong yes | Yes to good ones |
| --- | --- | --- | --- | --- | --- |
| Codex | #217 | [Yes](https://github.com/davecarr1024/denden/pull/217#issuecomment-8224170696), before it read the opinion | No | 1 of 10 | 0 of 1 |
| Codex | #225 | [Yes](https://github.com/davecarr1024/denden/pull/225#issuecomment-8225447554), before it read the opinion | No | 2 of 10 | 0 of 2 |

Opus has not judged a change yet. Both times Codex refused for something that its reviewer had ranked
*should fix*. The question stays as it is until the trial has a result, because another question starts
a new trial.

## Requests That Are Ready

Written and not sent. It is sent as a comment when the one that changes the same page has ended.

<details><summary>The line above the map tells the truth</summary>

```text
/denden change -cap 12 -may-change internal/pages/world_test.go -may-change internal/pages/world_names_test.go -may-change internal/pages/world_waiting_test.go -may-change internal/pages/world_left_out_test.go -may-change internal/pages/world_faults_test.go -may-change internal/pages/world_narrow_test.go -may-change internal/pages/world_whole_test.go -may-change internal/pages/world_fade_integration_test.go -may-change internal/pages/window_test.go -may-change internal/pages/window_integration_test.go -may-change internal/pages/browser_test.go -may-change internal/pages/trouble_integration_test.go
The line above the map of the world says how things are. Make it true in three cases where it is not.

- "All is well" can stand there while the page Trouble shows an open case, or while Denden is stopped. Say instead how many cases are open, with a link to Trouble, and that Denden is stopped, with a link to that page. If the page cannot read either of them, it does not say that all is well.
- A request that has ended no longer shows the names or states of its tasks, so a fresh failure is only a color. Until it fades, name the task that failed, with its state in words, also at the smallest size.
- In the list below the map of what holds nothing that runs, the hint that tells two equal names apart for a screen reader stands outside its link. Put it inside.

Change nothing else on the page: its motion and look stay. Prefer the smallest change. Test each of the three, and the unreadable case. Describe it in docs/watching.md. Do not change docs/decisions.md, docs/roadmap.md or docs/standing.md.
```

</details>

## Knowledge In Pieces

For row 7. What #155 has right: one item for each section of a document, linked, with a new version
only for what changed, and no model; and a review that judges one statement each, side by side,
quotes its evidence, and records where it ended. It stores invariants as Knowledge, and that has to
change, because they are [state of the project](v2.md#who-owns-what). The order:

1. Small repairs of the drill and of the test of owners. Check both connection pools against the
   limit of the database.
2. A part of the project that holds invariants and settings, read from `main`. The invariant about
   workers moves there first, because reviews use it.
3. The pieces of the documents, without the rules. First settle whether each section gets
   [a name that stays](v2.md#pieces-from-documents).
4. The review of the project, with what starts it. First one trial with a real model, for quality
   and cost, at about 11 to 17 answers a review.
5. Refusing writes to Knowledge that nothing settled.
6. Retrospectives, from the records of the requests.
7. Knowledge as a service of its own.

## Findings Put Off

None of them blocks anything. Each goes into the next change that touches its place:

- `denden watch`: beyond 20 open requests the rest never gets a turn, its memory grows with each
  request, its help lost a space, and it picks the task that explains a request by another rule than
  `/denden status`.
- `denden watch-cancel` writes a refused ID into its log as it was typed, and its help should say that the
  state is checked before the cancellation is sent, and is no condition of it.
- `/denden status` shows a request that ends between its two readings in both lists, and stops looking at
  the first history older than a day, which a clock set back could bring too early.
- `den.sh heartbeat` accepts an address with a bad port.
- The second question of a writer: the version of the contract of the task that it finds again is not
  checked, and the room for that question is an estimate. A guide is kept read-only when a writer asks
  for it, and not when a task names it, and the prompt does not say that guides cannot be asked for.
- The page of an open proposal is not shown if the task that asks cannot be read.
- #200 and #201 were too large together for one review by Codex, so only their parts were read.

## Sketch Of The Planner

A design from 29 December, to be checked against [the proposal](v2.md#from-knowledge-to-work)
before work goes on. None of it is a decision of mine.

- **Three small tasks:** a program gathers the record, a model picks the next piece, and a model
  words the request. Either provider can do both of the last. The scheduler reads the plans, and
  the planner does not.
- **The record** is shared with retrospectives: how each request ended, its rounds, cost, failed
  checks, findings, and pull request, and the open pull requests with their files. What I wrote with
  a no is left out.
- **The contract holds the limits,** and not only the prompt. The words that a pick rests on stand
  in the roadmap or the proposal at that commit. After three failures in a row, or three on the same
  words, only a question to me may follow. It makes at most one proposal of its own a day, and none
  while one waits. No title comes twice. It leaves alone a protected file that an open pull request
  changes. While three changes wait to land, no model is asked.
- **Giving up** failed work is recorded with its reason, and later picks see it.
- **The desk that starts work keeps no state.** A choice is named after the recorded facts, so the
  same facts are weighed once a day at most, and a restart starts nothing twice. One piece runs at a
  time, and a waiting proposal holds up nothing. Findings of reviews and upkeep go to the same desk.
- **A setting switches it on.** The code lands and runs first, because older code refuses a setting
  that it does not know. Before that, the roadmap marks what sessions are building. The planner
  never starts what costs money, raises a limit, or needs my hands.

## Notes For The Next Retrospective

Since [the last one](retrospective-first-landings.md), in the order in which they happened:

- A change that landed by hand while a request ran made that request start over. Landing several
  together costs one check instead of many.
- Requests that listed every wish got hundreds of lines for small problems. Ask for the simplest
  bound. Nothing in the loop says *too big for the problem*.
- Findings of the second review alone started no repair.
- Both reviewers missed that a trial copy of Den, with its real data, would alert the real phone.
  Reviewers see the patch, and not how it runs.
- A test that had failed once for lack of time was landed all the same, and then broke other changes.
  Such a test needs clear room under load, and not one pass.
- A failure that `main` caused ended requests that were right. The loop cannot say *this is not mine*.
- On two changes of the rules for landing, one reviewer found nothing and the other found real
  faults. Such changes keep two independent readers, also when cost is cut.
- Work that waited for a plan met a `main` with newer contracts and failed. A failed check on an old
  base is first brought up to `main`.
- Landing a step of a plan started the next one, just before a release that needed Den empty.
  *Nothing is unfinished* before a landing is not enough.
- A watcher that writes each minute would have ended Den's way back after a bad release, because the
  way back compares all tables. Author and both reviewers missed it, and the check on GitHub found it.
  Ask of whatever writes unasked what backup, upgrade, and going back say to it.
- While my first signature waited, all other landings waited too. A signed change has to survive a
  `main` that moves.
- Two requests for the same thing were sent by two sessions. Look at the open ones first.
- Go 1.27 breaks local builds of Denden. Set `GOTOOLCHAIN=go1.26.12`.
