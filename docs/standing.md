# Where Things Stand

Whoever goes on with Denden, with nothing but this repository, starts here. It holds what changes
from day to day: where each piece of work stands, what waits for me, and what was learned since the
last retrospective. Everything lasting has its own page and is only linked.

*Brought up to date on 1 January 2027, 18:30 UTC. Whoever develops Denden does that at least once
on each day with work. A decision of mine counts as kept only once it is in this repository.*

<a name="read-first"></a>
## Read First

1. [The goal and its measure](roadmap.md#roadmap-the-goal): Denden is bootstrapped when it works dependably
   with me and without a development agent. The mark is seven days with five releases, and
   [counted all the time](roadmap.md#days-without-a-session).
2. [What I decided](decisions.md), with what is not confirmed and what is only an idea.
3. [The order](roadmap.md#the-order): one list, worked from the top.
4. [What sessions still do](roadmap.md#what-sessions-still-do): each row is a missing feature.
5. [What runs](design.md), [what is proposed](v2.md), and [how Den is run](hosting.md).

<a name="how-work-goes"></a>
## How Work Goes

- **Ask Denden first.** A request is a [comment on a pull request](design.md#asking-on-github), so
  far on #134, or a text in the box in Den. `/denden status` lists what is unfinished and what ended in the last
  day, and `/denden task ID` shows one request with its costs. Both answers are public, so never
  ask for a request that I sent from the box: its name begins with `wish-`.
- **All sessions together keep at most one request under way.** Look at `/denden status` first. Denden picks up to twelve
  changes a day itself, but only while at most one other goes on, so a full queue keeps it from choosing. Leave to it
  what the plan or its findings already hold. My own requests go first. If it stands still although it could choose,
  that is a fault to find, and no gap to fill by hand.
- **A request goes out with a review** and with `-rounds 5`. If its files all stand under `rule` in `.denden/project.json`, it
  can land without a session. If Codex is at its stop, Claude [stands in](design.md#reviews).
- **Codex's week** ends on 8 January, 01:16 UTC. On 1 January 20 percent of it was used at 17:00 UTC and 26 at 18:23.
  From there about 8.6 percent a day lasts until then, and reviews alone use two to three times that. Without #614 it reaches its
  stop around 3 January, and Claude stands in for all of its reviews, also of what is hard to undo.
- **A fault in an open pull request of Denden** is repaired with `/denden repair` [there](design.md#asking-on-github).
- **Codex writes only what fits:** at most 32 files and 512 KiB. So a request names with `-may-change` the tests that it
  really touches and not all of a folder.
- **Asked again,** a request has a line `Again: ask-` with the number of the failed one. Without it the failed
  one counts as trouble for a day.
- **Name a test file** that a request has to change, with `-may-change`.
  Otherwise the writer refuses, and rightly. A cap below about 8 dollars cannot pay for its own
  reviews. 15 is the most.
- **Documents say what a person has to know,** and nothing else. A request asks for a sentence there only then,
  and lets it replace or shorten what is there. On 31 December `design.md` grew from 85 to 129 KB and
  `watching.md` from 28 to 75, because each request added and none removed.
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
  exactly that commit (one independent Claude instead, if everything in it is ordinary), and runs `scripts/submit.sh`. What Denden wrote is only read there, and never
  built or run. If one of several fails GitHub's check, it is left out and the rest land.
- **Den takes over `main` by itself,** at most every 30 minutes, until [updates leave no gap](roadmap.md#den-stays-reachable). Then every change is released by itself. A release that raises the version
  of a contract waits until no task of its older version is open, unless [the new one only adds something](design.md#versions-that-only-add). Other requests do not hold it back.
  The same commit is tried again after an hour, a new one after half an hour.
- **My requests go before a release,** and are never cancelled for one. What is stuck is repaired
  in Denden, and not finished by hand.
- **Only I answer a proposal or a decision,** in Den.

<a name="where-each-piece-stands"></a>
## Where Each Piece Stands

The numbers are those of [the order](roadmap.md#the-order).

| | On `main` | Under way | Next |
| --- | --- | --- | --- |
| 1. In review | The end of a used-up cap, pauses for one plan only, the second review that stands in, my signature and its trial, and with #426 the first ordinary change that needed my yes and landed without a session. `main` moved while the question waited, and the yes held after a new check and review. A refusal on Den is not shown yet, nor is a signature verified on another computer | The [trial of a model's judgment](#the-trial-of-a-models-judgment) | After the trial, and my word on it, a model's yes lands pages and documents. That change is #228. It lacks the limit to the judge that passed, and both reviews. Then a live proof of the stand-in, with one ordinary change and one that must be refused. Then the [rules of a project as a program](v2.md#resolving-policy) |
| 2. My five requests | The live world, which fits without a zoom, opens what it shows, and is zoomed and moved by touch; how Denden is doing; the box on every page; the title that stays; plain words in the world, with a line that says how things are; the world as first page; `/denden status` also lists what ended in the last day; a [record of who helped](watching.md#who-helped) with each change, and how close Denden is to being bootstrapped; the mouse in the world; `/denden status` says how much of the plans is used; a tap on a notification goes to a page that is open; the [five principles of operation](design-reviews.md#principles-of-operation) on the page Changes, of which one can be counted so far; things outside Denden, such as pull requests, as shapes in the world | [Helpers for tests](decisions.md#what-i-see) with the real mouse and touch of a browser | [In this order](#what-comes-first) |
| 2. After them | Denden [asks one question](design.md#proposals) about a request that it does not understand, instead of guessing a proposal. No real model has shown yet when it asks. A failed check runs once more if the fixer finds nothing to repair. A writer hears at once that it may not touch a file. After an update Den loads its main pages, and goes back by itself if one that worked fails. A task of the publisher waits out an outage of GitHub, at most a day (#416). A repaired check failure leaves a lesson for the next writer of that file (#414) | A conflict with `main` goes to the fixer (#433). Then one that really lands that way | A stronger model is asked before I am, and a question that I leave expires |
| 2. Codex as writer | It looks up files that it is missing, answers with replacements instead of whole files, and wrote and repaired a real change of a page (#527) | | Perhaps a look-up for repairs, and by symbol |
| 3. My stop | Stop, and a Start that only I can give, both used from my phone on 30 December. Who has no name can [only read and stop](design.md#who-may-do-what). One request can be [held](design.md#holding-a-request) by the server (#473), and held, let go on and stopped [from the map](watching.md), which nobody has tried where Den runs | The rest of the steps of a proposal that I approved | The exercise with both plans used up |
| 4. Wrong states | Rules for work that ended with nothing, comes back or does not move, for a worker that a release did not reach, and for a plan that will not last until its reset; the page *Trouble*, one alert for each case; a signal to a watcher outside, which gets it since 16:32 UTC on 30 December | An alert starts a request that finds the cause. After a release Denden [looks whether a change really works](design.md#asking-on-github) (#537), which was not seen on Den yet | |
| 5. Updates | A secret for each kind of worker; pages that stay up during a release, from the one after 83c9c01. A program [copies Knowledge](design.md#den-and-backup) and fills an empty Den from the copy. The server sends one each night to [a private repository](hosting.md#keep-knowledge-off-the-machine), set up on December 31. Restoring from that repository itself is not tried yet | A version of a contract that [only adds something](design.md#versions-that-only-add) no longer needs an empty Den (#386). The first, with #414, went out on 31 December while five requests went on, and all ended well. The old version still finished its own tasks then, so a new one that finishes an older task has not been seen yet | Hold new requests as text while one still does. A time limit, after which Den goes on and says so. Then release only what changed, then a second server beside the first |
| 6. Planning | Proposals and their steps. [Choosing what comes next](design.md#choosing-what-comes-next), up to twelve changes a day. Programs that find what became dearer or slower (#465), and why changes were left to somebody else (#461). A task that asks the nine questions of [alignment](design-reviews.md) about what landed (#471). The choice uses what the first two find (#479), and the third is asked once a day (#497), but nothing acts on its answer yet | A pick that lands without a session. The first, on 31 December, was right, but a test on `main` failed by chance, so a session repaired that and landed it (#346). The second, the box that says from which page a request was sent (#458), met a fault in the scheduler that was on `main` already, so a session repaired that (#457) and landed both. It never picks what somebody is on, what a proposal or a decision waits for, or what has to change a guarded folder | [In this order](#sketch-of-the-planner) |
| 7. One owner for each kind of state | A test that each table has one owner, a drill without Knowledge, and a test that the core uses no application (#447) | Two [more rules](design.md#rules-on-trial) in reviews: what can pass by itself is no permanent failure, which blocks, and nothing says more than is known, which starts a repair. #155 has linked pieces and reviews of invariants, and does not land as it is | [In this order](#knowledge-in-pieces) |

<a name="what-comes-first"></a>
### What Comes First

The goal is that Denden is bootstrapped, and I want to be held to it. Each new idea is asked whether it
brings that closer. What helps me understand or decide does. What is only nice to look at stands
lower on the list, among the [ideas](ideas.md). So for now, three things
go on beside each other. Pieces of other rows go on too, where they wait for nothing here and need no reading by Codex:

1. **I can see the progress.** The page *How are we doing?* answers, one small part
   after the other: how close Denden is to being bootstrapped, and what is in the way (#260) and what is
   happening now (#309), and what comes next and why, read from this very list (#325). *Bootstrap* also shows
   how fast the plans are used, how long a change takes, and what holds it up.
2. **Changes land without a session.** On the night to 30 December 2 of 16 did, and on the night to
   31 December none. After Claude stepped in for Codex's reviews, 15 landed by themselves on 31 December, one of them (#426)
   with my signed yes, by GitHub's record of who pushed to `main`. Most of what else landed was written by Denden
   too, but a session read and landed it. What keeps a change from landing alone, counted on the 45 that Denden opened from
   30 December, 20:00 UTC, to the afternoon of 31 December:
   - 22 touched scripts and styles of the pages. A script acts with my rights in my browser, so it waits for the
     [trial](#the-trial-of-a-models-judgment) and then #228, and not for a looser rule. Until then a request is cut so that
     its part without scripts goes alone, where that costs nothing.
   - 14 touched the design, and 20 were longer than the 400 lines that a rule may land. Only 7 touched nothing but files that a rule may land and were short enough.
   - A request with `-no-review` never lands alone.

   On the night to 1 January both writers stood still from 01:17 to 01:32 UTC, because nobody had sent a request and Denden
   had used up its three choices of 24 hours. Since #518 they are twelve, and since #582 Denden
   starts none of them while both plans run short. What I said yes to on 1 January is all on `main` since 17:04 UTC. The first
   choice after that came at 17:52 UTC: to repair a test that fails by chance. What
   counts next is how many of its choices land without a session. #535 waits for two more [daily looks](design-reviews.md), to see
   whether their findings are worth a repair.

   What stopped changes on the way is repaired: a paid task that its cap cannot pay for (#259, #455), a check that
   failed only because `main` had moved (#251, #335), a conflict with `main` (#433), and a finding that
   should be fixed after the second review (#445). Reading costs Claude half
   since #439, because its program no longer writes a cache that nobody reads.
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
[what I type on the server](roadmap.md#what-sessions-still-do) (row 26); and the approved
proposal `ask-8208629955` from its first step.

Last on this list come the [ideas](ideas.md). They stand lower, and not later: nothing waits for the day on
which Denden is bootstrapped. When nothing higher can go on, Denden takes the next one, also during the seven
days without a session, since that work is what shows that it can. An idea that is a new feature reaches me
as a proposal first. Looking at how Denden performs and proposing what to improve belongs to it.

**Who does what since 1 January,** each in the hands of one session. Whoever needs a file that another holds asks there
first, and nobody waits for my opinion on what is not [mine to decide](../AGENTS.md#how-sessions-work):

| Lane | Now | Next |
| --- | --- | --- |
| Order and documents | The main points and the day's decisions in the documents, and why Denden stands still if it does | One request at a time for what Denden does not pick |
| The world and the pages | [One smooth zoom](world.md#zoomed-out-to-projects) out to the project | The body of a project with one branch, its panel and its tab, then the word *job* |
| Planning | Watching what Denden picks. A trial that judges the seven pieces of [updates without a gap](roadmap.md#den-stays-reachable), and on which nobody acts yet ([why](v2.md#what-a-project-is)) | The Git work of a choice out of the loop that starts everything, then #535 |
| Invariants | [Recovery with a bound](design.md#rules-on-trial), and verdicts for what sessions write (#605) | One policy of recovery for all workers (#613), which is read and waits for my yes. Today a third error within seconds ends a task |
| Who may act | The server checks at each write to Knowledge that the calling task may do it (#612). It is read and waits for my yes | The same for GitHub |
| Self-repair | A failure that came with the running release is repaired sooner (#617). It is read and waits for my yes | Denden's own picks say what will show that they work |
| Speed and observability | Both savings are measured. A check takes 314 seconds at the median, and took 391 (#592). Codex reads 87,000 tokens in its search for defects, and read 110,000, though the changes grew (#568). Since #619 a reviewer is shown the patch of a single commit once, and not twice, which is not measured yet | The daily look at the design |
| Claude and Codex | While Codex would run out early, Claude alone searches ordinary changes for defects (#614). It is read and waits for my yes. OpenAI's cache can't help, because each run gets a key of its own | Whether Codex hands back fewer writes since #539. It has answered none since |
| Reading, and landing | One session reads and another lands | |

<a name="not-for-denden-to-pick"></a>
### Not For Denden To Pick

Until the date or the end that each line names, somebody is on these. Beside them Denden never picks by
itself what costs money, raises a limit, changes who may do what, or needs a word of mine.

| Piece | Who has it | Until |
| --- | --- | --- |
| Choosing the next work, row 6, which runs since 01:42 UTC on 31 December, with up to twelve changes a day | A session watches it | One of its pieces has landed without a session |
| Versions of a contract side by side, releases that need an empty Den, row 5 | A session | They run |
| Repairs of what a request may not change, such as the test harness. A failure that came with a release is being added to [what Denden may repair itself](design.md#choosing-what-comes-next) | A session | It is on `main` |
| Looking at pictures of pages | A session | A worker with a browser does it (row 27 of the [table](roadmap.md#what-sessions-still-do)) |
| The rules about recovery and about who may act, with #605 | A session each | They are on `main` |
| The judging of pieces of the plan, and the names for them in the [roadmap](roadmap.md#den-stays-reachable) | A session | The trial has ended |
| The trial, #228 and #233 | A session | The trial has ended and I was told |
| Which plan does what, and how much of it is used | A session | It is measured what #530 and #539 changed |
| Every change of the world's page | Sent by a session, one after the other | The world's [direction](world.md) is built, or I end it |

<a name="pull-requests-and-branches-that-are-not-on-main"></a>
### Pull Requests And Branches That Are Not On Main

| Where | What it is |
| --- | --- |
| #228, draft | The switch that lets a judge's yes land pages and documents. Not before the trial has ended, I was told, and Den is without open work |
| #233, draft | One program works out what the project's rules ask of a change. After the trial and #228. No review yet |
| #155, branch `claude/project-thread-nkd03b` | Pieces of Knowledge and reviews of invariants, for row 7. Not to land as it is |
| #8 | Mockups of the world, for reference. Never lands |
| #147, #153, `draft/codex-integration` | Handovers of 29 and 30 December. Never land |
| #151, `draft/codex-source`, `draft/codex-compact` | Replaced by #182 and #200. Can be closed |
| `wip/…` and other branches of 27 December | From before the move to the cloud. Read one before building the same, and take nothing over unread |

<a name="what-is-not-here"></a>
## What Is Not Here

Private notes exist, and I know where. They hold what cannot be public, such as addresses, budgets,
open security gaps, and what I said in my own words. The [copy of Knowledge](hosting.md#keep-knowledge-off-the-machine)
goes to a private repository of its own. Passwords, tokens and keys are in neither place.

<a name="what-waits-for-me"></a>
## What Waits For Me

<a name="the-trial-of-a-models-judgment"></a>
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
#290: Codex stands at 1 and Opus at 0. A request with `-no-review` asks no judge. The count
rested while Codex was at its stop, from 30 December, 22:40 UTC, to 1 January, 01:16 UTC.

Opus has not judged a change yet. Both times Codex refused for something that its reviewer had ranked
*should fix*. The question stays as it is until the trial has a result, because another question starts
a new trial too.

<a name="requests-that-are-ready"></a>
## Requests That Are Ready

<<<<<<< main
Written and not sent:

- [The daily review asks whether the documents keep up](requests/documents.txt)

Since #582 Denden starts nothing of its own while all plans are used up or heading to run out. The idle world says so (#615).
=======
Since #582 Denden starts nothing of its own while all plans are used up or heading to run out. The world does not name that wait yet,
so it can show a next start that does not come.
>>>>>>> change

Of [the world's direction](world.md#order-of-work) the [zoom out to projects](world.md#zoomed-out-to-projects) comes first now. These pieces are
open too: things that push each other, a text that I write to a
cell, a lock that keeps the view where I put it, a tint for each kind of work, and a map that says since when it is cut off.

Denden's first [daily look](design-reviews.md) at its own design, on 1 January, found three things. An earlier child with another
contract was taken for the right one, which is repaired. A publisher set up without a way to
ask about a hold would land what is held, which #577 ends; the server always gives it one.
The choice of work on a chance failure asks Git from inside the loop that starts everything else, which is taken out next.

<a name="knowledge-in-pieces"></a>
## Knowledge In Pieces

For row 7. What #155 has right: one item for each section of a document, linked, with a new version
only for what changed, and no model; and a review that judges one statement each, side by side,
quotes its evidence, and records where it ended. It stores invariants as Knowledge, and that has to
change, because they are [state of the project](v2.md#who-owns-what). The order:

1. A review is shown only the sections of the long documents that concern its change, by their
   [names that stay](v2.md#pieces-from-documents) (#568). Of these documents a review is shown a fifth
   at the median, which saves about 44,000 tokens a question. The choice of work reads parts of them already, and
   for writers it would save little now.
2. The pieces of the documents in Knowledge, without the rules, once something needs their versions.
3. The review of the project, with what starts it. First one trial with a real model, for quality
   and cost, at about 11 to 17 answers a review.
4. Refusing writes to Knowledge that nothing settled.
5. Retrospectives, from the records of the requests.
6. Knowledge as a service of its own.

<a name="findings-put-off"></a>
## Findings Put Off

None of them blocks anything. Each goes into the next change that touches its place, or Denden picks one,
if it changes neither `scripts/` nor a guarded folder:

- All documents are one item of Knowledge. Each change stores them all again, and one that cannot be read
  holds back the rest. On 31 December from 00:55 UTC they were too large together, and Den's pages showed the
  plan of the evening before. A test now stops that in GitHub's check, and there is room again. An item for each document
  belongs to row 7.
- `den.sh heartbeat` accepts an address with a bad port.
- Three leftovers around the choice of work, which go with #535: `TestADeskThatCannotFindOutWhatToReviewTriesAgain` loses
  one read, and the choice now uses that up; the [names that a status answer shows](design.md#asking-on-github) in the
  design do not match `madeName`; and [watching](watching.md) says that a finding is always something that failed.
- Giving up a task that the month's budget held adds up the month once for each such task, under the lock of
  paid claims (#455). It matters only under a budget for a paid API, and there is none.
- The second question of a writer: the room for that question is an estimate. A guide is kept read-only
  when a writer asks for it, and not when a task names it.
- #200 and #201 were too large together for one review by Codex, so only their parts were read.

<a name="sketch-of-the-planner"></a>
## Sketch Of The Planner

The [first slice](design.md#choosing-what-comes-next) picks one piece of the plan, words it and
starts it. Its setting allows twelve changes a day, each for at most 16 dollars of what the plans
allow. [The number is left](decisions.md) to who develops Denden. After about
ten good ones, the plans may set the pace instead. What follows, in this order:

1. **Denden learns from its own record.** A program finds what failed in three requests (#376), what became dearer or slower
   and why changes were left to a session (#479), and Denden may pick the repair. After two repairs that did not help it asks me
   once (#378). Missing is what waited. What the plan covers goes ahead, and a new feature becomes a
   [proposal](design.md#proposals) that I answer, at most one a day and none while one waits (#525). The
   usual rules hold, also in the [days without a session](roadmap.md#days-without-a-session).
2. **Giving up** failed work is recorded with its reason, and later picks see it. A hard case is
   put to me.
3. **Overlap:** it leaves alone a file that an open pull request changes.
4. **Findings** of reviews, upkeep, alerts and measurements go to the same desk. Those of the daily review of the design do with #535,
   not yet on `main`.

Known limits of the first slice: only the number for a day holds it back when several changes in a
row fail, and a change of its own that waits for my answer keeps its next one from
starting. A repair that it chose less than a day ago starts even if somebody has repaired the
fault since.

<a name="notes-for-the-next-retrospective"></a>
## Notes For The Next Retrospective

Since [the last one](retrospective-first-landings.md), in the order in which they happened:

- A change that landed by hand while a request ran made that request start over. Landing several
  together costs one check instead of many.
- Requests that listed every wish got hundreds of lines for small problems. Ask for the simplest
  bound. Nothing in the loop says *too big for the problem*. On 1 January one folded line on Bootstrap grew to
  548 lines in four rounds (#567), and nearly all findings were about machinery that nobody needed. Asked again with a limit
  of 150 lines and no reading of its own, it landed by itself.
- Findings of the second review alone started no repair.
- Both reviewers missed that a trial copy of Den, with its real data, would alert the real phone.
  Reviewers see the patch, and not how it runs.
- A test that had failed once for lack of time was landed all the same, and then broke other changes.
  Such a test needs clear room under load, and not one pass.
- A failure that `main` caused ended requests that were right. The loop cannot say *this is not mine*.
- On two changes of the rules for landing, one reviewer found nothing and the other found real
  faults. So whoever reads such a change alone looks for abuse first, and a person's yes stands beside that reading.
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
