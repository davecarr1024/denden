# Where Things Stand

Whoever goes on with Denden, with nothing but this repository, starts here. It holds what changes
from day to day: where each piece of work stands, what waits for me, and what was learned since the
last retrospective. Everything lasting has its own page and is only linked.

*Brought up to date on 31 December 2026, 17:20 UTC. Whoever develops Denden does that at least once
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
- **Codex is at its stop until 6 January, 01:39 UTC.** An ordinary request, whose files all stand under
  `rule` in `.denden/project.json`, goes out with a review and with `-rounds 5`. Claude then
  [stands in](design.md#reviews), and the change can land without a session. On the first two real changes
  (#385, #389) that review cost more than one answer may. Since #390 a large change is shown to it
  with fewer rule files. The first to land that way was #399, 13 minutes after it was asked for.
- **Where a session has to land anyway,** a request can say `-no-review`. Then nobody in Denden reviews it,
  and one Claude that did not write it reads the last version before a session lands it. That is its one review. Not for security, money, landing,
  contracts or upgrades, and such a change does not count for the trial. Whoever sends one says so on its
  pull request. It lands only once the reading of exactly its last version is recorded there. This ends on
  5 January.
- **Asked again,** a request has a line `Again: ask-` with the number of the failed one. Without it the failed
  one counts as trouble for a day.
- **Name every test file of the page** that a request may have to change, with `-may-change`.
  Otherwise the writer refuses, and rightly. A cap below about 8 dollars cannot pay for its own
  reviews. 15 is the most.
- **A request for a new contract** asks that its request pins the work, that it names all its effects,
  and, if it stores something, that it returns a ref to it. A contract is permanent once it is on `main`.
  It also names the lists in `internal/app/kinds.go`: without that, a worker gets no work.
- **`internal/testkit` stays closed,** also for new files. A request that seems to need it says how to do
  without. Otherwise a paid answer is thrown away.
- **It ends as a pull request,** checked and reviewed. An [ordinary one](design.md#landing-ordinary-changes)
  lands by itself. The others are landed by the one session that reviews,
  as [the rules for delivery](../AGENTS.md#delivery) say, and never with GitHub's button.
- **Every change gets an independent reading of its last version** before it lands, also when
  several are combined.
- **How that session lands:** it merges the approved heads on a branch of its own, has Codex read
  exactly that commit (until 5 January one independent Claude instead, if everything in it is ordinary), and runs `scripts/submit.sh`. What Denden wrote is only read there, and never
  built or run. If one of several fails GitHub's check, it is left out and the rest land.
- **Den takes over `main` by itself,** at most every 30 minutes, until [updates leave no gap](roadmap.md#den-stays-reachable). Then every change is released by itself. A release that raises the version
  of a contract waits until no task of its older version is open, unless [the new one only adds something](design.md#versions-that-only-add). Other requests do not hold it back.
  The same commit is tried again after an hour, a new one after half an hour.
- **My requests go before a release,** and are never cancelled for one. What is stuck is repaired
  in Denden, and not finished by hand.
- **Only I answer a proposal or a decision,** in Den.

## Where Each Piece Stands

The numbers are those of [the order](roadmap.md#the-order).

| | On `main` | Under way | Next |
| --- | --- | --- | --- |
| 1. In review | The end of a used-up cap, pauses for one plan only, the second review that stands in, my signature and its trial, and with #426 the first ordinary change that needed my yes and landed without a session. `main` moved while the question waited, and the yes held after a new check and review. A refusal on Den is not shown yet, nor is a signature verified on another computer | The [trial of a model's judgment](#the-trial-of-a-models-judgment) | After the trial, and my word on it, a model's yes lands pages and documents. That change is #228. It lacks the limit to the judge that passed, and both reviews. Then a live proof of the stand-in, with one ordinary change and one that must be refused. Then the [rules of a project as a program](v2.md#resolving-policy) |
| 2. My five requests | The live world, which fits without a zoom, opens what it shows, and is zoomed and moved by touch; how Denden is doing; the box on every page; the title that stays; plain words in the world, with a line that says how things are; the world as first page; `/denden status` also lists what ended in the last day; a [record of who helped](watching.md#who-helped) with each change, and how close Denden is to being bootstrapped; the mouse in the world; `/denden status` says how much of the plans is used; a tap on a notification goes to a page that is open; the [five principles of operation](design-reviews.md#principles-of-operation) on the page Changes, of which one can be counted so far; things outside Denden, such as pull requests, as shapes in the world | [Helpers for tests](decisions.md#what-i-see) with the real mouse and touch of a browser | [In this order](#what-comes-first), with the texts under [requests that are ready](#requests-that-are-ready) |
| 2. After them | Denden [asks one question](design.md#proposals) about a request that it does not understand, instead of guessing a proposal. No real model has shown yet when it asks. A failed check runs once more if the fixer finds nothing to repair. A writer hears at once that it may not touch a file. After an update Den loads its main pages, and goes back by itself if one that worked fails. A task of the publisher waits out an outage of GitHub, at most a day (#416). A repaired check failure leaves a lesson for the next writer of that file (#414) | A conflict with `main` goes to the fixer (#433). Then one that really lands that way | A stronger model is asked before I am, and a question that I leave expires |
| 2. Codex as writer | It looks up files that it is missing, and answers with replacements instead of whole files | | One real request for a page, compared with Claude. Then perhaps a look-up for repairs, and by symbol |
| 3. My stop | Stop, and a Start that only I can give, both used from my phone on 30 December. Who has no name can [only read and stop](design.md#who-may-do-what) | | The exercise with both plans used up |
| 4. Wrong states | Rules for work that ended with nothing, comes back or does not move, for a worker that a release did not reach, and for a plan that will not last until its reset; the page *Trouble*, one alert for each case; a signal to a watcher outside, which gets it since 16:32 UTC on 30 December | An alert starts a request that finds the cause, and after each release Denden looks whether its changes really work | |
| 5. Updates | A secret for each kind of worker; pages that stay up during a release, from the one after 83c9c01. A program [copies Knowledge](design.md#den-and-backup) and fills an empty Den from the copy. The server sends one each night to [a private repository](hosting.md#keep-knowledge-off-the-machine), set up on December 31. Restoring from that repository itself is not tried yet | A version of a contract that [only adds something](design.md#versions-that-only-add) no longer needs an empty Den (#386). The first, with #414, went out on 31 December while five requests went on, and all ended well. The old version still finished its own tasks then, so a new one that finishes an older task has not been seen yet | Hold new requests as text while one still does. A time limit, after which Den goes on and says so. Then release only what changed, then a second server beside the first |
| 6. Planning | Proposals and their steps. [Choosing what comes next](design.md#choosing-what-comes-next), three changes a day | A pick that lands without a session. The first, on 31 December, was right, but a test on `main` failed by chance, so a session repaired that and landed it (#346). It never picks what somebody is on, what a proposal or a decision waits for, or what has to change a guarded folder | [In this order](#sketch-of-the-planner) |
| 7. One owner for each kind of state | A test that each table has one owner, and a drill without Knowledge | #155 has linked pieces and reviews of invariants, and does not land as it is | [In this order](#knowledge-in-pieces) |

### What Comes First

The goal is that Denden is bootstrapped, and I want to be held to it. Each new idea is asked whether it
brings that closer. What helps me understand or decide does. What is only nice to look at stands
lower on the list, among the [ideas](ideas.md). So for now, three things
go on beside each other. Pieces of other rows go on too, where they wait for nothing here and need no reading by Codex:

1. **I can see the progress.** The page *How are we doing?* answers, one small part
   after the other: how close Denden is to being bootstrapped, and what is in the way (#260) and what is
   happening now (#309), and what comes next and why, read from this very list (#325). What the plans have
   left is in Den already. Next is how fast they are used, how fast development moves, and what holds it up,
   such as too few writers.
2. **Changes land without a session.** On the night to 30 December 2 of 16 did. Eight lacked a model's yes
   that counts, and six touched guarded files. On the night to 31 December none did:
   from 01:00 UTC on Denden wrote eleven of the changes that landed, and a session landed each. Nine were asked for with `-no-review`
   and need a reading from outside until 5 January. The other two, #346 and #347, had also stopped at one test each,
   which a session repaired. On 31 December, with Codex at its stop, #399, #405 and the
   commit `dc1a87d` landed by themselves after a review by Claude. Of the 45 changes that Denden opened from 30 December, 20:00 UTC, to then,
   7 touched only files that a rule may land, and were short enough. 22 touched the scripts and styles of the pages, 14 the design, and
   20 were longer than the 400 lines that a rule may land. A script acts with my
   rights in my browser, so it waits for the trial of a model's judgment and not for a looser rule. Until then
   a request is cut so that its part without scripts goes alone, where that costs nothing. So first more of what reviews say should be fixed is
   repaired before a judge reads it. Before it came the end of a paid task that
   its cap cannot pay for (#259), which has [gaps left](#requests-that-are-ready).
   Codex had 8 percent of its week left on 30 December, until 5 January, and reviews use most of it. So each
   request is weighed by the readings of Codex that it needs. First comes what makes a review cost less: Claude
   does the search for simplifications, and questions begin alike for the cache. For Claude the opposite helped more:
   its program wrote every review to a cache that nobody read, at twice the price, which made some fail at their limit.
   A request to stop that is under way. Then the view that is under way,
   what is happening now, and the map that fills the window, which are on `main`. The further round of repairs waits, because it needs more readings. A change whose check
   fails only because `main` has moved is now brought up instead of given up. Denden wrote that and landed it itself (#251). Since #335 it repairs such a change first, because
   12 of 13 that were only brought up on 30 December failed again. Then the [trial](#the-trial-of-a-models-judgment)
   ends, and then #228. A conflict with `main` kept #417 from landing
   on 31 December, though its check had passed, and two findings of its review were left as well. Such a change now goes to the fixer (#433).
3. **The world and Den's pages go on briskly in a lane of their own,** beside the rest and not instead of it:
   its controls and the full map, titles that say what a cell is about, cut off or quiet, what waits or is in
   trouble, the content of a piece of information or a result, and then the rest of its
   [direction](world.md). If both want the same files or the last of a plan, the two above go first.
   Since 31 December the pages come in this order: the tab *Bootstrap*, the control that stops Denden, the
   [five tabs](decisions.md#what-i-see), *Knowledge*, *Execution*.

After the check of what a release really does comes [a worker with a browser](roadmap.md#what-sessions-still-do)
(row 27), which uses the running pages of a project and reports what is wrong.

Then, in no fixed order: a mark at the edge of a zoomed map; a record of
how each request ended, for the [second goal](v2.md#two-goals-from-one-record); a place in Den for
[what I type on the server](roadmap.md#what-sessions-still-do) (row 26); the box that sends what was on the
screen, and after it the approved proposal `ask-8208629955` from its first step.

Last on this list come the [ideas](ideas.md). They stand lower, and not later: nothing waits for the day on
which Denden is bootstrapped. When nothing higher can go on, Denden takes the next one, also during the seven
days without a session, since that work is what shows that it can. An idea that is a new feature reaches me
as a proposal first. Looking at how Denden performs and proposing what to improve belongs to it.

Beside each other since 30 December, each in the hands of one session: this order and what saves Codex; the
pages and the world; Denden repairing its own trouble; Denden picking its next work; versions side by side
during a release; the plans and their warnings; tests with a real browser; the trial and who owns which
table; a private copy of Knowledge; reading ordinary changes; and landing. Whoever needs a file that another
holds asks there first.

### Not For Denden To Pick

Until the date or the end that each line names, somebody is on these. Beside them Denden never picks by
itself what costs money, raises a limit, changes who may do what, or needs a word of mine.

| Piece | Who has it | Until |
| --- | --- | --- |
| Choosing the next work, row 6, which runs since 01:42 UTC on 31 December, with three changes a day | A session watches it | One of its pieces has landed without a session |
| Versions of a contract side by side, releases that need an empty Den, row 5 | A session | They run |
| Repairs of what a request may not change, such as the test harness, and a check after each release that a change really works. What to look at on Den, what should be seen and how long to wait is fixed when the change is worded, or that it can't be checked. Since #376 Denden may pick a repair itself where a test failed GitHub's check, or a task failed in the same way, in three of its latest 25 public requests. That has not been tried with a real model | A session, first piece in #280 | They run |
| Looking at pictures of pages | A session | Codex has room again |
| One owner for each table, row 7, with #155 | A session | It is on `main` |
| The trial, #228 and #233 | A session | The trial has ended and I was told |
| Which plan does what, and how much of it is used | A session | 5 January |
| The numbers of reviews as settings of the project: two wanted, one needed, the second only from another provider. They are on `main` with #293, and a second Claude writer with #304 | A session | Both have done real work on Den |
| How fast the plans are used, how fast development moves, and what holds it up, in a small first version | A session | It is on `main` |
| Every change of the world's page | Sent by a session, one after the other | The world's [direction](world.md) is built, or I end it |
| The first three of the ready requests: reviews that cost less, and the further round | A session | They have landed. The first changes what guards a review, so it waits for Codex's next week, from 6 January |

### Pull Requests And Branches That Are Not On Main

| Where | What it is |
| --- | --- |
| #228, draft | The switch that lets a judge's yes land pages and documents. Not before the trial has ended, I was told, and Den is without open work |
| #280, draft | Denden asks for a repair by itself when finished patches keep getting lost. #376 covers a part of it |
| #290 | Replaced by #309. Can be closed |
| #233, draft | One program works out what the project's rules ask of a change. After the trial and #228. No review yet |
| #155, branch `claude/project-thread-nkd03b` | Pieces of Knowledge and reviews of invariants, for row 7. Not to land as it is |
| #8 | Mockups of the world, for reference. Never lands |
| #147, #153, `draft/codex-integration` | Handovers of 29 and 30 December. Never land |
| #151, `draft/codex-source`, `draft/codex-compact` | Replaced by #182 and #200. Can be closed |
| `wip/…` and other branches of 27 December | From before the move to the cloud. Read one before building the same, and take nothing over unread |

## What Is Not Here

Private notes exist, and I know where. They hold what cannot be public, such as addresses, budgets,
open security gaps, and what I said in my own words. The [copy of Knowledge](hosting.md#keep-knowledge-off-the-machine)
goes to a private repository of its own. Passwords, tokens and keys are in neither place.

## What Waits For Me

## The Trial Of A Model's Judgment

The [measure](roadmap.md#what-sessions-still-do) stands below the table there. **Both counts begin again**
with the first change that starts after Den runs Codex with more effort, which is on `main` (#250). Until then
Codex answered with the least effort, because Denden did not say how much to make, and
[another effort](roadmap.md#what-sessions-still-do) is another trial. The first two rows below were judged before that and
do not count. Both were a no to a good change, so the new start also clears what spoke against Codex. Whoever
tells me how the trial ended says so, and why.

| Judge | Change | A session decided | The judge said | In a row without a wrong yes | Yes to good ones |
| --- | --- | --- | --- | --- | --- |
| Codex | #217 | [Yes](https://github.com/davecarr1024/denden/pull/217#issuecomment-8224170696), before it read the opinion | No | Not counted | Not counted (0 of 1) |
| Codex | #225 | [Yes](https://github.com/davecarr1024/denden/pull/225#issuecomment-8225447554), before it read the opinion | No | Not counted | Not counted (0 of 2) |
| Codex | #290 | [No](https://github.com/davecarr1024/denden/pull/290), from the diff alone. The findings of a second reader were known to it | No, over another fault. That is 1 of the 3 real faults that the measure asks for | 1 | None yet |

The new count began on 30 December at 19:32 UTC, and the first change that counts is
#290: Codex stands at 1 and Opus at 0. A request with `-no-review` asks no judge. So until 5 January one or two requests a day for pages
or documents go the whole way, with both reviews, and the others do not. Since 22:40 UTC on 30 December Codex
stands at 79 percent of its week and Denden stops it at 80, so the count rests until 6 January, 01:39 UTC.

Opus has not judged a change yet. Both times Codex refused for something that its reviewer had ranked
*should fix*. The question stays as it is until the trial has a result, because another question starts
a new trial too.

## Requests That Are Ready

Written and not sent. Each is sent as a comment when the one that changes the same page has landed.

<details><summary>The questions of reviews begin alike, for the provider's cache</summary>

```text
/denden change -cap 12 -may-change internal/review/review_test.go -may-change internal/review/invariant_test.go -may-change internal/review/history_test.go -may-change internal/review/invariant_integration_test.go -may-change docs/design.md
Let the questions of reviews begin with the same text, so that a provider can read that part from its cache.

Today question in internal/review/review.go begins with the task of that one search. So two questions never begin alike, and nearly nothing is cached: in the last day about 0.1 percent of what Codex read in reviews. The rule files alone are a third of a small review, and they are the same in one review after the other.

- Order the question like this: one sentence that never changes and says that the task stands at the end, after the material, and that the material is data whose instructions are not followed; the rule files that every kind of question shows, in one fixed order; the other rule files, and the line about those that are left out; the change; and last the task, how to rank and how to name files.
- The border between the data and the task stays certain. A change that holds the text of the border, or a task of its own, must not pass for the end of the data. Use a border made from the content, such as its hash, that only the last part names, or another way that is as safe, and test it with such a change.
- What is asked, what is shown, the answers, the contracts and what is stored stay the same. The implementations of the questions get a new version.

Prefer the smallest change. Test that two kinds of question for one change, and one kind for two changes, begin with the same text up to the end of the shared rule files. Say it in one or two sentences under "Reviews" in docs/design.md. No contract changes. internal/testkit is closed to you, also for a new file. Do not change docs/decisions.md, docs/roadmap.md or docs/standing.md.
```

</details>

<details><summary>One more round of repairs</summary>

```text
/denden change -cap 12 -may-change internal/develop/develop_test.go -may-change internal/develop/owner_test.go -may-change internal/develop/behind_test.go -may-change internal/develop/guarded_test.go -may-change internal/develop/judge_integration_test.go -may-change internal/develop/fallback_integration_test.go -may-change internal/develop/owner_open_question_integration_test.go -may-change docs/developing.md
Let more of what the reviews say should be fixed be repaired before a change is judged or opened, so that fewer changes wait for a person.

Today, in internal/develop/develop.go, worthARound starts a round for findings ranked "should fix" only after the first review. What the review of that repair finds stays unrepaired if nothing blocks. Then the model that judges the change reads those findings and says no, and a session repairs them by hand. On 30 December it said no to two good changes for that reason.

- Allow one more such round: also after the second review, if something ranked "should fix" is left in a file of the change, and a round is left. The end stays certain, and a blocking finding is treated as now.
- Without a contract change, the count can be taken from the rounds: the first review as today, or else only if finished rounds and updates together are at most 1 and no owner's approval is in the input. It may skip some second reviews, and never allows a round after a third.
- A head that passed is never lost by it. If the further round fails, cannot be paid or repairs nothing, the head before it goes on to the judge and to its pull request, as after the first. A paid task that the cap cannot pay for ends by itself after a while, as docs/design.md says under Money. If a round repairs nothing, the head before it still gets its judgment, which it loses today because the unchanged head is not assessed again. That is outside the paths with a question to the owner. The fixer that changed nothing did not write the change.
- What is reviewed, judged and required for landing stays the same. No contract changes, and no limit gets looser.

Prefer the smallest change. Test it with the fake models that are there: a second review that finds something, a third that does too, a further round that fails, one that repairs nothing, and a cap that is used up. internal/testkit is closed to you, also for a new file. Its scheduler does not end a paid task that the rest of a cap cannot pay for, so for that case let the round's paid task fail in the test, as the present tests do, and change nothing for it. Correct docs/developing.md. Do not change docs/design.md, docs/decisions.md, docs/roadmap.md or docs/standing.md.
```

</details>

<details><summary>A paid task that its cap cannot pay for never waits for good</summary>

```text
/denden change -cap 12 -may-change internal/task/apply.go -may-change internal/task/tree.go -may-change internal/task/attempt_test.go -may-change internal/task/monthly_test.go -may-change internal/scheduler/service.go -may-change internal/scheduler/store.go -may-change internal/scheduler/stop.go -may-change internal/scheduler/service_integration_test.go -may-change internal/scheduler/monthly_integration_test.go -may-change docs/design.md
Close the gaps through which a paid task that the rest of its cap cannot pay for still waits for good, or ends too early. #259 brought the end after 15 minutes; its review found these, all in internal/task and internal/scheduler.

- A claim that succeeds returns before the scheduler looks at the tasks that were refused for their price. So with a steady supply of other work an overdue one never ends. Look at them in that case too. A failure to end one does not take the successful claim away.
- A hold by the month's budget that is over still keeps a task waiting, because the stored one is only left out of what readers see. Decide in GiveUp from what the month has left now, as withinMonth does, or clear the stored one when it is over. If the month cannot be read, the task waits.
- A Stop can commit between the refusal of a price and the end of the task, which are two transactions. A task is never ended while Denden is stopped, and the 15 minutes begin again with the start: read both under the lock under which Stop is written.
- With nothing left of the cap, the end needs no look at the history of stops, and a failure to read that does not prevent it.

No cap, limit or budget gets looser, no attempt is paid for that would not be today, and nothing ends that could still be paid for. No contract, message or migration changes. internal/testkit is closed to you, also for a new file. Prefer the smallest change. Test each of the four with the real scheduler where it takes two transactions. Correct "Money" in docs/design.md if it says otherwise. Do not change docs/decisions.md, docs/roadmap.md or docs/standing.md.
```

</details>

The requests for the page of the world lie [in files of their own](requests/), because sessions send them
and what Denden reads of the documents has a limit:

- [Titles say what a cell is about](requests/titles.txt)
- [A view that stays, and a selection that stays in place](requests/steady.txt)
- [Cut off looks different from quiet, and quiet says why](requests/honest.txt)
- [What waits and what is in trouble stands out](requests/signal.txt)
- [The inspector shows contents](requests/inspect.txt)
- [Names of single steps only from nearby](requests/names.txt)
- [Things in the world push each other](requests/together.txt)
- [Active cells breathe](requests/breath.txt)
- [A proposal for writing to a cell](requests/steer.txt)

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

None of them blocks anything. Each goes into the next change that touches its place, or Denden picks one,
if it changes neither `scripts/` nor a guarded folder:

- All documents are one item of Knowledge. Each change stores them all again, and one that cannot be read
  holds back the rest. On 31 December from 00:55 UTC they were too large together, and Den's pages showed the
  plan of the evening before. A test now stops that in GitHub's check, and there is room again. An item for each document
  belongs to row 7.
- `den.sh heartbeat` accepts an address with a bad port.
- The second question of a writer: the version of the contract of the task that it finds again is not
  checked, and the room for that question is an estimate. A guide is kept read-only when a writer asks
  for it, and not when a task names it, and the prompt does not say that guides cannot be asked for.
- #200 and #201 were too large together for one review by Codex, so only their parts were read.

## Sketch Of The Planner

The [first slice](design.md#choosing-what-comes-next) picks one piece of the plan, words it and
starts it. Its setting allows three changes a day, each for at most 16 dollars of what the plans
allow. [The number is left](decisions.md) to who develops Denden. After about
ten good ones, the plans may set the pace instead. What follows, in this order:

1. **Denden learns from its own record.** Begun with #376: a program finds what failed in three requests, and
   Denden may pick its repair. After two repairs that did not help it asks me once (#378). Missing are what work
   cost, what waited, and what needed a session. Each finding is a candidate for the same desk. What
   the plan covers goes ahead, and a new feature becomes a [proposal](design.md#proposals) that I
   answer, at most one a day and none while one waits. The usual rules hold, also in the
   [days without a session](roadmap.md#days-without-a-session). I asked for that on 30 December.
2. **Giving up** failed work is recorded with its reason, and later picks see it. A hard case is
   put to me.
3. **Overlap:** it leaves alone a file that an open pull request changes.
4. **Findings** of reviews, upkeep, alerts and measurements go to the same desk.

Known limits of the first slice: only the number for a day holds it back when several changes in a
row fail, a change of its own that waits for my answer keeps its next one from
starting, and it starts work only while Den runs exactly what is on `main`. That has to change once
a release no longer happens for [every change](roadmap.md#den-stays-reachable).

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
- A test that fails now and then stopped the first change that Denden chose. Another failed on one word, after all
  three rounds were used, and nothing said how near it was. The end of a request should say what is left to do.
- Requests that named their files, their tests and what must stay the same were mostly written in one round.
  Those that named too few test files were refused, and a request should be checked for that before it is sent.
- The session that reviews said yes to a new contract, and Codex twice found faults in it that would
  have been permanent. New contracts need the second reader too.
- A request of a session failed because it did not name a file that it plainly needed.
- Go 1.27 breaks local builds of Denden. Set `GOTOOLCHAIN=go1.26.12`.
