# Where Things Stand

Whoever goes on with Denden, with nothing but this repository, starts here. It holds what changes
from day to day: where each piece of work stands, what waits for me, and what was learned since the
last retrospective. Everything lasting has its own page and is only linked.

*Brought up to date on 30 December 2026, 14:45 UTC. Whoever develops Denden does that at least once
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
| 1. In review | The end of a used-up cap, pauses for one plan only, the second review that stands in, my signature and its trial | The [trial of a model's judgment](#the-trial-of-a-models-judgment) | After the trial, and my word on it, a model's yes lands pages and documents. That change is written and waits. Then a live proof of the stand-in, with one ordinary change and one that must be refused. Then the [rules of a project as a program](v2.md#resolving-policy) |
| 2. My five requests | The live world without a zoom, that opens what it shows; how Denden is doing; the box on every page; the title that stays | Plain words in the world (`ask-8223667349`) | In this order: the world as [first page](#requests-that-are-ready), [zoom and tap](#requests-that-are-ready), a record of who helped with each change, the board of the way to being bootstrapped, then the box that sends what was on the screen, and after that the approved proposal `ask-8208629955` from its first step |
| 2. After them | | | Say *I do not know*. Refuse a cap that cannot pay for its reviews. Send a conflict with `main` to the fixer |
| 2. Codex as writer | It looks up files that it is missing, and answers with replacements instead of whole files | #215 closes gaps in both | One real request for a page, compared with Claude. Then perhaps a look-up for repairs, and by symbol |
| 3. My stop | Stop, and a Start that only I can give | | The exercise with both plans used up |
| 4. Wrong states | Three rules, the page *Trouble*, one alert for each case; a signal to a watcher outside | I set up the watcher and give its address to the server | Small repairs of the rules. Then an alert starts a request that finds the cause |
| 5. Updates | | A release that needs an empty Den waits by itself | Hold new requests as text meanwhile. A time limit, after which Den goes on and says so. Then release only what changed, then a second server beside the first |
| 6. Planning | Proposals and their steps | | See [the sketch of the planner](#sketch-of-the-planner) |
| 7. One owner for each kind of state | A test that each table has one owner, and a drill without Knowledge | | #155 has linked pieces and reviews of invariants. Its [last comment](https://github.com/davecarr1024/denden/pull/155#issuecomment-8224416576) says what is right, what has to change, and the order |

### Pull Requests And Branches That Are Not On Main

| Where | What it is |
| --- | --- |
| #215 | In review, and about to land |
| #155, branch `claude/project-thread-nkd03b` | Pieces of Knowledge and reviews of invariants, for row 7. Not to land as it is |
| `claude/project-thread-dvjfaz` | The planner, for row 6. Written before #148, compiles, five of its tests failed, no review |
| #8 | Mockups of the world, for reference. Never lands |
| #147, #153, `draft/codex-integration` | Handovers of 29 and 30 December. Never land |
| #151, `draft/codex-source`, `draft/codex-compact` | Replaced by #182 and #200. Can be closed |
| `wip/…` and other branches of 27 December | From before the move to the cloud. Read one before building the same, and take nothing over unread |

## What Waits For Me

- **For the watcher outside:** setting its address on the server. Den runs #209 since
  14:47 UTC on 30 December. [How](hosting.md#hear-when-den-is-silent)
- **After the trial:** whether a model's yes may land pages and documents. I am told the result first.
- **Two suggestions** that are not built until I say yes: the sessions leave the last fifth of
  Claude's plan to Denden, and an alert comes when a plan is on its way to run out.
- **A private repository** for the copy of Knowledge, and for what cannot be public.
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

Opus has not judged a change yet.

## Requests That Are Ready

Written and not sent. Each is sent as a comment when the one before it has ended, because they
change the same pages.

<details><summary>The world as the first page</summary>

```text
/denden change -cap 12 -may-change internal/pages/pages_test.go -may-change internal/pages/pages_integration_test.go -may-change internal/pages/window_test.go -may-change internal/pages/browser_test.go -may-change internal/pages/away_test.go -may-change internal/pages/doing_test.go -may-change internal/pages/tables_test.go -may-change internal/pages/tables_integration_test.go -may-change internal/pages/alerts_integration_test.go -may-change internal/pages/wish_test.go -may-change internal/app/knowledge_away_integration_test.go -may-change internal/app/tasks_integration_test.go
Make the world view the first page of Den. The owner tried it on the phone and likes it.

- The address / shows what /world shows now, and the name in the header leads there. /world, with and without a task in its address, goes on working, because links and bookmarks use it.
- What / shows now, the overview, gets an address of its own, /overview, and a tab with that name, so that nothing on it is lost. Links to it are corrected.
- / still answers with 200 and does not redirect, because the checks of the installation ask for it. test/home/home_test.go is closed to you: keep what it expects of /, and say so if that is not possible.
- If Knowledge is away, / still opens, as today.

Change nothing else on either page. Prefer the smallest change. Tests that ask for the overview at / ask for it at its new address, and change only in that. Describe it in docs/watching.md. Do not change docs/decisions.md or docs/roadmap.md.
```

</details>

<details><summary>Zoom and tap in the world</summary>

```text
/denden change -cap 15 -may-change internal/pages/world_test.go -may-change internal/pages/world_narrow_test.go -may-change internal/pages/world_whole_test.go -may-change internal/pages/world_left_out_test.go -may-change internal/pages/world_faults_test.go -may-change internal/pages/world_outline_test.go -may-change internal/pages/world_waiting_test.go -may-change internal/pages/window_test.go -may-change internal/pages/window_integration_test.go -may-change internal/pages/browser_test.go
Let the owner move the map of the world view by touch, as in a game: two fingers zoom, one finger moves a zoomed map, and a tap goes to a part.

The owner's picture for this view: each request is a small living cell, made of the parts of a diagram. It lives by how it arranges itself and behaves. The look stays as it is now: no new decoration, colors or effects.

- Keep every motion that is there: the pulses, the growing and fading, and shapes that glide to a new place. People like this view for them. They go on while the map is zoomed.
- The map goes on arranging itself and fits the screen without any zoom. Zooming is only looking closer. There are no buttons for it.
- Two fingers zoom around the point between them. A wheel with Ctrl, or a trackpad's pinch, does the same. The zoom stays between the whole map and a size at which one task fills much of the map, and the map can't be lost beyond its edge. While the whole map shows, one finger scrolls the page as now.
- A tap on a cluster goes to it, so that it fills the map and names its tasks. A tap on a task still opens the inspector, and one that waits for the owner still opens For you. A tap on empty space goes back to the whole map, and so does Escape.
- After 30 seconds without a touch, a key or a pointer, the map goes back to the whole and follows the live work. It does not while the inspector is open.
- While somebody looks closer, a new reading does not move what they look at, other than to fade or end it. If it ends, the map goes back to the whole.
- By keyboard, a cluster's name can be chosen with Enter to go to it. Reduced motion goes there at once. The browser's own magnification keeps working outside the map.

No new dependency, no call to the server, and no write. Prefer little code: one position and one scale for the whole map. Test touch with two fingers, a tap on a cluster, on a task and on empty space, the way back after 30 seconds with a clock of the test, and a reading that arrives meanwhile, at a phone's size. Describe it in docs/watching.md. Do not change docs/decisions.md or docs/roadmap.md.
```

</details>

## Findings Put Off

None of them blocks anything. Each goes into the next change that touches its place:

- `denden watch`: beyond 20 open requests the rest never gets a turn, its memory grows with each
  request, its help lost a space, and it picks the task that explains a request by another rule than
  `/denden status`.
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
