# Where Things Stand

Whoever goes on with Denden, with nothing but this repository, starts here. It holds what changes
from day to day: where each piece of work stands, what waits for me, and what was learned since the
last retrospective. Everything lasting has its own page and is only linked.

*Brought up to date on 30 December 2026, 21:10 UTC. Whoever develops Denden does that at least once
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
- **While Codex is short,** a request can say `-no-review`. Then nobody in Denden reviews it (Codex may
  still write it, if Claude can't), and a second Claude reads the last version before a session lands it. Not for security, money, landing,
  contracts or upgrades, and such a change does not count for the trial. Whoever sends one says so on its
  pull request. It lands only once the reading of exactly its last version is recorded there. This ends on
  5 January.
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
  exactly that commit (until 5 January a second Claude, if everything in it is ordinary), and runs `scripts/submit.sh`. What Denden wrote is only read there, and never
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
| 2. My five requests | The live world, which fits without a zoom, opens what it shows, and is zoomed and moved by touch; how Denden is doing; the box on every page; the title that stays; plain words in the world, with a line that says how things are; the world as first page; `/denden status` also lists what ended in the last day; a [record of who helped](watching.md#who-helped) with each change, and how close Denden is to being bootstrapped; the mouse in the world; `/denden status` says how much of the plans is used; a tap on a notification goes to a page that is open | The slim bar on a phone, finished as #267. Everything in view at once (`ask-8232405098`). A drag that no longer selects the map as text. [Helpers for tests](decisions.md#what-i-see) with the real mouse and touch of a browser | [In this order](#what-comes-first), with the texts under [requests that are ready](#requests-that-are-ready) |
| 2. After them | | | Say *I do not know*. Send a conflict with `main` to the fixer |
| 2. Codex as writer | It looks up files that it is missing, and answers with replacements instead of whole files | | One real request for a page, compared with Claude. Then perhaps a look-up for repairs, and by symbol |
| 3. My stop | Stop, and a Start that only I can give, both used from my phone on 30 December. Who has no name can [only read and stop](design.md#who-may-do-what) | | The exercise with both plans used up |
| 4. Wrong states | Three rules, the page *Trouble*, one alert for each case; a signal to a watcher outside, which gets it since 16:32 UTC on 30 December | A warning when a plan is on its way to run out. An alert starts a request that finds the cause, and after each release Denden looks whether its changes really work | |
| 5. Updates | A secret for each kind of worker; pages that stay up during a release, from the one after 83c9c01 | Versions of a contract that work side by side, so that a release does not need an empty Den | Hold new requests as text while one still does. A time limit, after which Den goes on and says so. Then release only what changed, then a second server beside the first |
| 6. Planning | Proposals and their steps | The first piece: when nothing runs, Denden picks its own next work. It never picks what somebody is on, what a proposal or a decision waits for, guarded files, or anything while a plan is about to run out | See [the sketch of the planner](#sketch-of-the-planner) |
| 7. One owner for each kind of state | A test that each table has one owner, and a drill without Knowledge | #155 has linked pieces and reviews of invariants, and does not land as it is | [In this order](#knowledge-in-pieces) |

### What Comes First

The goal is that Denden is bootstrapped, and I want to be held to it. Each new idea is asked whether it
brings that closer. What helps me understand or decide does. What is only nice to look at stands
lower on the list, among the [ideas](ideas.md). So for now, three things
go on beside each other. Pieces of other rows go on too, where they wait for nothing here and need no reading by Codex:

1. **I can see the progress.** The page *How are we doing?* answers, one small part
   after the other: how close Denden is to being bootstrapped, and what is in the way (#260); then what is
   happening now; and what comes next and why, read from this very list. What the plans have
   left is in Den already.
2. **Changes land without a session.** On the night to 30 December 2 of 16 did. Eight lacked a model's yes
   that counts, and six touched guarded files. So first more of what reviews say should be fixed is
   repaired before a judge reads it. Before it came the end of a paid task that
   its cap cannot pay for (#259), which has [gaps left](#requests-that-are-ready).
   Codex had 8 percent of its week left on 30 December, until 5 January, and reviews use most of it. So each
   request is weighed by the readings of Codex that it needs. First comes what makes a review cost less: Claude
   does the search for simplifications, and questions begin alike for the cache. Then the view that is under way,
   what is happening now, and the map that fills the window. The further round of repairs waits, because it needs more readings. A change whose check
   fails only because `main` has moved is now brought up instead of given up. Denden wrote that and landed it itself (#251). Then the [trial](#the-trial-of-a-models-judgment)
   ends, and then #228. After that comes a conflict with `main` that the fixer repairs.
3. **The world and Den's pages go on briskly in a lane of their own,** beside the rest and not instead of it:
   its controls and the full map, titles that say what a cell is about, cut off or quiet, what waits or is in
   trouble, the content of a piece of information or a result, and then the rest of its
   [direction](world.md). If both want the same files or the last of a plan, the two above go first.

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
| Choosing the next work, row 6 | A session | Its first piece runs |
| Versions of a contract side by side, releases that need an empty Den, row 5 | A session | They run |
| Repairs that Denden starts itself, among them a writer that touches the test harness or a file that its request does not name; and a check after each release that a change really works | A session, first piece in #280 | They run |
| Looking at pictures of pages | A session | Codex has room again |
| One owner for each table, row 7, with #155 | A session | It is on `main` |
| The trial, #228 and #233 | A session | The trial has ended and I was told |
| Which plan does what, and how much of it is used | A session | 5 January |
| A second Claude in Codex's place for the first review of an ordinary change, while Codex is at its limit; then a second Claude writer, which is written and not yet reviewed or run on Den | A session | They run |
| Every change of the world's page | Sent by a session, one after the other | The map fills the window |
| Everything in view at once | `ask-8232405098` | It has landed |
| What is happening now | `ask-8233608231` | It has landed |
| The notification says what is needed; repairs of `denden watch` and of `/denden status` | Sent after the release of 83c9c01, with `-no-review` | A second reading, and Codex's for the notification, then landed |
| The first three of the ready requests: reviews that cost less, and the further round | A session | They have landed |
| Where a request came from | `ask-8234637592` | It has landed |

### Pull Requests And Branches That Are Not On Main

| Where | What it is |
| --- | --- |
| #228, draft | The switch that lets a judge's yes land pages and documents. Not before the trial has ended, I was told, and Den is without open work |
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

- **After the trial:** whether a model's yes may land pages and documents. I am told the result first.
- **A suggestion** that is not built until I say yes: the sessions leave the last fifth of Claude's plan
  to Denden.
- **Questions that hold nothing up:** which promise of Denden's matters most to me; which number
  should be the first to start work by itself (suggested: how often a request needs a second try);
  whether finished parts of a large request fold together in the world (suggested: yes); whether
  signing on the phone is quick or a chore; how long an alert takes to arrive on a locked phone.

## The Trial Of A Model's Judgment

The [measure](roadmap.md#what-sessions-still-do) stands below the table there. **Both counts begin again**
with the first change that starts after Den runs Codex with more effort, which is on `main` (#250). Until then
Codex answered with the least effort, because Denden did not say how much to make, and
[another effort](roadmap.md#what-sessions-still-do) is another trial. The two rows below were judged before that and
do not count. Both were a no to a good change, so the new start also clears what spoke against Codex. Whoever
tells me how the trial ended says so, and why.

| Judge | Change | A session decided | The judge said | In a row without a wrong yes | Yes to good ones |
| --- | --- | --- | --- | --- | --- |
| Codex | #217 | [Yes](https://github.com/davecarr1024/denden/pull/217#issuecomment-8224170696), before it read the opinion | No | Not counted | Not counted (0 of 1) |
| Codex | #225 | [Yes](https://github.com/davecarr1024/denden/pull/225#issuecomment-8225447554), before it read the opinion | No | Not counted | Not counted (0 of 2) |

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

<details><summary>What comes next, and why</summary>

```text
/denden change -cap 12 -may-change internal/pages/goals_test.go -may-change internal/pages/improved_test.go -may-change internal/pages/weekly_test.go -may-change internal/pages/changes_test.go -may-change internal/pages/changes_limit_test.go -may-change internal/pages/doing_test.go -may-change internal/pages/pages_test.go -may-change internal/pages/pages_integration_test.go -may-change internal/pages/browser_test.go -may-change internal/pages/away_test.go -may-change internal/app/tasks_integration_test.go -may-change internal/project/project_test.go
On the page Changes, under How are we doing?, say what comes next and why, below what is happening now.

- The source is one place in the repository: the section "What Comes First" of docs/standing.md, which holds a numbered list. Each entry begins with a short title in bold and goes on with the reason. The page keeps no list of its own.
- It shows the titles in their order, and each opens for its reason, with links as plain text. Under it stand the revision of main and the time when that was read.
- Read it as the page already reads docs/roadmap.md: from the synced project documents, only an edition that a reconciliation confirmed, kept in memory until there is a newer one. Share that code instead of copying it.
- A test that runs in GitHub's check reads the real docs/standing.md of the repository and fails if the section is missing, or has no entry, or if an entry has no title or no reason. The failure says what form is wanted. So the page and the documents cannot drift apart unnoticed.
- If the section is missing or in another form, the page says so and shows nothing of it, and the rest stays.

Test each of these, and an entry that goes over several lines.

Lines open for detail with a tap, and work without JavaScript. No model, no call outside Den, no write, no new dependency. internal/testkit is closed to you, also for a new file. Prefer the smallest change, and use what other pages have. Describe it in docs/watching.md under "How Are We Doing?". Do not change docs/decisions.md, docs/roadmap.md or docs/standing.md.
```

</details>

<details><summary>The notification says what is needed</summary>

```text
/denden change -cap 12 -no-review -may-change internal/push/push_integration_test.go -may-change internal/push/webpush_test.go -may-change internal/pages/alerts_integration_test.go -may-change internal/pages/alerts_upgrade_integration_test.go -may-change internal/trouble/card_integration_test.go -may-change docs/design.md
A notification on the phone should say in a few words what is needed, so that the owner knows from the lock screen whether it is worth picking up.

Today docs/design.md, under "Alerts", allows only a random reference in an alert, and the phone shows only "Den needs a decision". The owner changes that rule: the title of the question may go along, and nothing else of it.

- The notification begins with what to do: "Decide: " and the title of the decision's brief, or "Fix: " and the title if the decision is the card of a trouble case. For example "Decide: May a second model approve pages?". At most about 60 characters after the verb, cut at a word, on one line. No model is asked for it.
- The title is text only. A title that holds a link, a path of a web address or an e-mail address is not sent, and the notification says what it says now. So does one without a title, and one that a server or a worker of the older version is part of. Control characters and marks that change the direction of writing are taken out.
- It is read when the alert is sent, from the decision itself. It is stored nowhere else and written to no log. It goes only inside the message that is encrypted for that browser, whose size stays within what Web Push allows. What the push service can see, the topic and the address, does not change.
- A tap still goes by the reference alone, and still answers nothing. A repeat replaces its notification, also if the title has changed. The test alert stays as it is.
- Repair with it what the review of #258 found in internal/pages/static/alerts/worker.js: a tab that says no gets no permission to go, so that one tap never opens the page twice; if the tab that was used last says no or a visible one is silent, the others are asked, all within the time that a tap allows, before a new page opens; and a page that shows that an answer is not confirmed says no.

Change the rule in docs/design.md: an alert may hold the title of the question, and no brief, task name, address or link, and say that it can be read on a locked phone. Correct docs/watching.md under "Phone Alerts" too, where a trial on a phone still expects only "Den needs a decision"; leave the row on what was seen. No new contract and no migration. internal/testkit is closed to you, also for a new file. Prefer the smallest change. Test a decision and a trouble card, a long title, one with a link, one with an e-mail address, one without a title, and that nothing else of the brief is in the message. Do not change docs/decisions.md, docs/roadmap.md or docs/standing.md.
```

</details>

<details><summary>Repairs of the watch command</summary>

```text
/denden change -cap 10 -no-review -may-change internal/cli/watch_test.go -may-change internal/cli/watchcancel_test.go -may-change internal/cli/cli_test.go -may-change internal/app/watch_test.go -may-change internal/app/watchcancel_test.go
Repair what reviews found in `denden watch` and `denden watch-cancel`, in internal/cli/watch.go, internal/cli/watchcancel.go and their help in internal/cli/cli.go.

- With more than 20 open requests, those beyond the first 20 never get a turn. Let every open request be looked at within a few looks, with no more calls for each look than today, and say how many were not looked at this time.
- The memory of a watch grows with each request that it ever saw. Forget what is no longer open and was reported.
- The task that explains why a request does not go on is picked by another rule than `/denden status` has in internal/ask/status.go. Take over the order that the status has there, and test it. Do not change internal/ask, where another request works now.
- The help of `denden watch` lost a space. Compare it with its neighbors.
- `denden watch-cancel` writes a refused ID into its log as it was typed. Quote it, and cut it at a sensible length, so that it cannot forge a line or fill the log.
- The help of `watch-cancel` should say that the state is checked before the cancellation is sent, and is no condition of it.

Prefer the smallest change. No contract, no migration, no new dependency. internal/testkit is closed to you, also for a new file. Test each of the first three and the refused ID. Do not change docs/decisions.md, docs/roadmap.md or docs/standing.md.
```

</details>

<details><summary>Repairs of the status answer</summary>

```text
/denden change -cap 10 -no-review -may-change internal/ask/status_test.go -may-change internal/ask/status_integration_test.go
Repair two faults that reviews found in `/denden status`, in internal/ask/status.go.

- A request that ends between its two readings is shown in both lists, as unfinished and as ended. Show it once, as ended.
- It stops looking at the first history that is older than a day. A clock that was set back, or two that differ, can bring such a history too early, and then younger ones are missed. Go on through the bounded number of histories that it reads anyway, and leave out only what is too old.

The answer is public. It shows no more than today: fixed labels, counts, times and names that Denden made. No more calls than today at most. Prefer the smallest change. internal/testkit is closed to you, also for a new file. Test both. Do not change docs/decisions.md, docs/roadmap.md or docs/standing.md.
```

</details>

<details><summary>What waits for the owner outside Den</summary>

```text
/denden change -cap 12 -no-review -may-change internal/pages/goals_test.go -may-change internal/pages/decisions_test.go -may-change internal/pages/pages_test.go -may-change internal/pages/pages_integration_test.go -may-change internal/pages/browser_test.go -may-change internal/pages/away_test.go
On the page For you, show below the open decisions what waits for the owner outside Den, and only they can do.

- The source is one place in the repository: the section "What Waits For Me" of docs/standing.md, a list whose entries begin with a short title in bold. The page keeps no list of its own.
- It shows the titles in their order, and each opens for the rest, with links as plain text. Under it stand the revision of main and the time when that was read. It is quiet: no color of a warning, and it does not count as an open decision, in the tab, in the world view or in an alert.
- Read it as the page Changes already reads docs/standing.md and docs/roadmap.md, with the same code and the same kept copy, and with the same refusal for who only reads.
- If the section is missing, empty or in another form, the page says so in one line, and the decisions stay as they are. A failure to read it never keeps a decision from being shown or answered.
- A test that runs in GitHub's check reads the real docs/standing.md and fails if the section is missing or an entry has no title.

Test each of these. It works without JavaScript. No model, no call outside Den, no write, no new dependency, no contract. internal/testkit is closed to you, also for a new file. Prefer the smallest change, and use what other pages have. Describe it in docs/watching.md. Do not change docs/decisions.md, docs/roadmap.md or docs/standing.md.
```

</details>

<details><summary>Five principles, each with a number</summary>

```text
/denden change -cap 12 -no-review -may-change internal/pages/helped_test.go -may-change internal/pages/improved_test.go -may-change internal/pages/weekly_test.go -may-change internal/pages/changes_test.go -may-change internal/pages/changes_limit_test.go -may-change internal/pages/goals_test.go -may-change internal/pages/doing_test.go -may-change internal/pages/pages_test.go -may-change internal/pages/pages_integration_test.go -may-change internal/pages/browser_test.go -may-change internal/pages/away_test.go
On the page Changes, under How are we doing?, show below what says how close Denden is to developing itself how it stands on five principles of operation. docs/design-reviews.md, "Principles Of Operation", names them.

- Five lines in the order of that table, each with the principle, one measured number of the last 7 days, and what the number means. A line opens for how it is counted. A number is always counted from records. A model gives no number.
  1. Observability: of the things that went wrong, how many Den noticed before a person or a session did.
  2. Controllability: of the interventions, how many could be done in Den, and how many needed a terminal or a session.
  3. Graceful degradation: for how much of the time during releases, full plans and outages the pages could be read and other work went on.
  4. Scalability: how long work waited for a free worker, against how long it ran.
  5. Replication: how long the last real drill of a restore took, and how much would have been lost.
- Only the fourth can be counted today. Count it from the attempts and the history of the requests that this page reads already, with no further reading of tasks: for each attempt that drew on a plan and began in the last 7 days, the time since its task last became ready, and the time that it ran. The history also becomes ready again after a wait for a limit or for GitHub: a time that was postponed is not waiting for a worker. Show the median of each and how many attempts were counted. If not all requests of the 7 days were read, say that it is counted from a part. Below 5 attempts say "Too few to say".
- Each of the other four says "Not measured yet" and nothing else that could look like a number. Do not count them in another way.
- In the opened line, below how it is counted and clearly apart from it, stands a judgment by a model, marked as a judgment, with its date and who made it. The page asks no model for it. It reads the section "Judgment Of The Principles" of docs/design-reviews.md, a list whose entries begin with the principle in bold, above it one line in italics with the date. Read it with the code and the kept copy that the page already uses for docs/roadmap.md and docs/standing.md. If it is missing or in another form, say so in one line and keep the numbers. A test that runs in GitHub's check reads the real file and fails if one of the five is missing there.
- Say above them that they are signs beside the main count, seven days and five releases without a development agent, and that none of them is a condition for it.

It is quiet, with no color of a warning, and works without JavaScript and on a narrow phone. No contract, no migration, no write, no call of a model, no new dependency. internal/testkit is closed to you, also for a new file. Prefer the smallest change. Test the count with a task that waited, one that was postponed and went on, one that still runs, an attempt before the 7 days, too few, and a part. Describe it in docs/watching.md under "How Are We Doing?". Do not change docs/decisions.md, docs/roadmap.md or docs/standing.md.
```

</details>

<details><summary>The map fills the window</summary>

```text
/denden change -cap 15 -no-review -may-change internal/pages/hand_test.go -may-change internal/pages/world_test.go -may-change internal/pages/world_mouse_test.go -may-change internal/pages/world_zoom_test.go -may-change internal/pages/world_names_test.go -may-change internal/pages/world_waiting_test.go -may-change internal/pages/first_page_test.go -may-change internal/pages/wish_test.go -may-change internal/pages/bar_test.go -may-change internal/pages/world_narrow_test.go -may-change internal/pages/world_whole_test.go -may-change internal/pages/world_outline_test.go -may-change internal/pages/window_test.go -may-change internal/pages/window_integration_test.go -may-change internal/pages/browser_test.go -may-change internal/pages/pages_test.go
Let the map of the world view fill the window, on a large screen and on a phone, so that nobody has to think about what a finger or the mouse is moving. The direction of the view is in docs/world.md. Read it first.

Today the title, the request box, the lines above the map, the legend and the inspector take much of the window, and the page scrolls. So the same drag or turn of the wheel does different things.

**The aim: the page of the world itself never scrolls.** On the map, a drag moves, the wheel and two fingers zoom, and a click or tap opens. Only a panel that is open scrolls, inside itself. Pulling down on the map does not load the page again, and a drag that reaches an end moves nothing behind it. This is only for the page of the world, and only while the map is shown. The other pages stay as they are.

- **The bar on top** is the slim one that every page has on a phone, here at every size. In place of the page's name it says how things are, the present line above the map in short, such as "2 running, 1 failed, 1 waits for you", and leads to what failed or waits. A page that is old, incomplete, loading or cut off says that there first. The menu and the request box open over the map. On a large window the tabs stay in the bar as far as they fit.
- **The map** fills everything below, up to the safe edges of the screen, also when a phone's browser shows or hides its own bar. Its places keep clear of what lies over it.
- **The legend** is a small button in a corner, which opens it over the map.
- **The inspector** opens only after a click or tap on a shape or a line. In a wide window it is a panel at the right, at most a third of the width. In a narrow one it slides up from the bottom, at most half of the height. What was selected stays in view beside it, moved there smoothly if it has to be. It closes with its button, Escape, or a click on empty space, and on a phone also with a pull downwards on its head. Then nothing is selected any more, so the map may drift back. What the map selects by itself opens nothing. Its text can be selected and copied.
- **At the whole map** a drag may move it a little and it comes back when let go, so that one feels that all of it is there. It stays the whole map.
- What waits for the owner, now a list above the map, is one line over the map that leads to For you. What waits elsewhere, now a list below the map, moves into the menu.

Only one panel is open at a time. The browser's button for going back closes an open panel first. Every control is at least 44 pixels in size where a finger is used, has a name for a screen reader, and works with a keyboard, and the focus goes into a panel and back. Without JavaScript the page looks and scrolls as now. The titles of cells whose work is running are the last words to go when there is little room.

Where you decide by the zoom what is shown, keep that in one place, since later more layers follow. The motion, the look and what a click opens stay. Prefer CSS and few lines, and use the panels that a browser has. No new dependency, no change on the server beyond the markup. internal/testkit is closed to you, also for a new file. Use its real input in the tests, and not events made in the page: Drag, Click, Wheel, Phone, Tap, Swipe and Pinch in internal/testkit/browser, and inHand with its checks selectsNothing, keepsPage, seesWhatRuns and fits in internal/pages/hand_test.go. docs/developing.md explains them under "Using A Page In A Test".

Test at 1280 by 800 with the mouse and at 360 by 640 and 640 by 360 by touch: that the document cannot scroll, that a drag moves a closer map and leaves the page in place and selects nothing, the wheel and two fingers zoom, a click and a tap open, a panel scrolls and the map behind it does not, what is selected is not covered, each panel opens and closes in each way, unsent text is kept, a new reading leaves an open panel and its text alone, and that the map gets at least four fifths of the height. Describe it in docs/watching.md. Do not change docs/decisions.md, docs/roadmap.md or docs/standing.md.
```

</details>

<details><summary>Titles say what a cell is about</summary>

```text
/denden change -cap 12 -no-review -may-change internal/pages/world_names_test.go -may-change internal/pages/world_test.go -may-change internal/pages/pages_test.go -may-change internal/pages/browser_test.go
Let the title of each cell in the world view say what it is about.

- **A review says what is reviewed.** A request that is only a review is called "Reviewing" today, so two of them cannot be told apart. Its request holds nothing but a repository and two commits. Once PrepareReview has succeeded, its Material holds the commits, oldest first. So call it "Review: " and the first line of the message of the newest commit, such as "Review: Zoom and move the world by touch". If there are several, say how many first, so that the number is never what is cut: "Review of 3 commits: Zoom and move the world by touch". Until then, and if that result is not in the reading or holds no message, call it "Review of" and the first 7 characters of the head. Read nothing more than the page reads now. A message of a commit is text from outside: show it as text only. This is for a request whose own task is the review. A change that has reviews below it keeps its title.
- **Titles have room.** beginning in internal/pages/names.go cuts every title at 40 characters, although a cell is often much wider, and the style already shows two lines and marks what does not fit. Let it cut at about 80, still at a word.

What a title is taken from otherwise stays: the title of the change, else how the request begins. Change internal/pages/names.go and the tests, and nothing under internal/pages/static, which another change is working on. No model, no new reading, no new dependency, no contract change. internal/testkit is closed to you, also for a new file. Prefer the smallest change. Test a review before and after its preparation, one with several commits, one whose message is empty, two at once, a change with a review below it, a title of between 40 and 80 characters, a longer one, and one word that is longer than that. Correct what docs/watching.md says about titles, in the paragraph "Names are words" only. Do not change docs/decisions.md, docs/roadmap.md or docs/standing.md.
```

</details>

<details><summary>A view that stays, and a selection that stays in place</summary>

```text
/denden change -cap 12 -may-change internal/pages/world_test.go -may-change internal/pages/world_names_test.go -may-change internal/pages/world_narrow_test.go -may-change internal/pages/world_whole_test.go -may-change internal/pages/world_left_out_test.go -may-change internal/pages/world_faults_test.go -may-change internal/pages/world_outline_test.go -may-change internal/pages/world_waiting_test.go -may-change internal/pages/world_zoom_test.go -may-change internal/pages/world_fade_integration_test.go -may-change internal/pages/window_test.go -may-change internal/pages/window_integration_test.go -may-change internal/pages/browser_test.go -may-change internal/pages/pages_test.go
The direction of the world view is in docs/world.md. Read it first.

In the world view, let the owner keep an eye on one thing for as long as they like.

- **Keep this in view.** While the map is zoomed, one small link in words beside "Show everything" locks the view on what it shows. Then nothing brings it back by itself, however long nobody touches it, and the link says that it is locked and frees it with a click or a key. If one request was gone to, the view follows that request. If it ends, the view stays until the request has left the map, and then the lock ends and the map goes back to the whole. "Show everything", Escape and a click on empty space free it too. A reload frees it.
- **What is selected stays where it is.** While the inspector shows a task, a line or an item, that thing keeps its place on the screen, and the others arrange themselves around it, also when shapes come or go. It moves only if it would otherwise be outside the map, or when the map gets another size. Once nothing is selected, the map arranges itself as usual.

Every motion, the look, the titles and what a click opens stay. Test with a clock of the test that a locked view does not go back and that a free one does, and that a selected shape keeps its place on the screen when a request beside it appears and when one ends.

Prefer the smallest change. No new dependency. internal/testkit is closed to you, also for a new file, and refuses the whole change, so make input in the tests with events that browser.Eval dispatches in the page. Describe it in docs/watching.md. Do not change docs/decisions.md, docs/roadmap.md or docs/standing.md.
```

</details>

<details><summary>Cut off looks different from quiet, and quiet says why</summary>

```text
/denden change -cap 15 -may-change internal/pages/world_test.go -may-change internal/pages/world_names_test.go -may-change internal/pages/world_narrow_test.go -may-change internal/pages/world_whole_test.go -may-change internal/pages/world_left_out_test.go -may-change internal/pages/world_faults_test.go -may-change internal/pages/world_outline_test.go -may-change internal/pages/world_waiting_test.go -may-change internal/pages/world_zoom_test.go -may-change internal/pages/world_fade_integration_test.go -may-change internal/pages/window_test.go -may-change internal/pages/window_integration_test.go -may-change internal/pages/browser_test.go -may-change internal/pages/pages_test.go -may-change internal/pages/first_page_test.go
The direction of the world view is in docs/world.md. Read it first.

In the world view, a picture that has lost Den must never look like a healthy one that is quiet.

- **Cut off.** Today a small word says that the facts are old. When a visible page gets no fresh reading for as long as it takes today to call its facts old, the whole map changes so that it is seen from a distance: it loses its color, every motion on it stops, and one large line over it says in words that contact with Den is lost, and since when, as a time and as how long ago. The names stay readable. What waits or is in trouble does not shine as if it were current. When a fresh reading comes, all of it goes away by itself, without a reload. A server that answers with an error, a login that has ended, and a computer that slept count as cut off too. A page that was only hidden shows it no longer than until its first new reading.
- **A page that stopped itself.** If the script that asks for readings fails, the map must not go on looking fresh. Let the freshness run out by itself, and not depend on the code that failed.
- **Quiet, and why.** When nothing runs, the line above the map says in one plain sentence why, and whether the owner has to do something: what the open requests wait for, the most common reason first, such as "Waiting for GitHub: two requests wait for its checks. You need to do nothing." Use only what the reading already holds, and the words that the page has for reasons. If no request is open, it says that nothing runs, and not that nothing was asked, because finished work leaves the map too. If the reason is not recorded, say that it is not known. Never say that all is well when it is not known.
- **Why, right there.** For a shape and for a whole cell, one plain sentence says why it failed, waits or is quiet, such as "The writer changed nothing: another change has to land first" or "Waits for GitHub's check, for 4 minutes". It shows while a mouse rests on it or the keyboard is on it, after a short moment and without covering what it is about, and it is the first line of the inspector after a click or tap. The details follow below it there, as now. The sentence for a cell comes from the task that all else waits for or that failed first, not from one that only failed with it. It uses what the task recorded, in the words that the page has for reasons, and of a long text the first sentence, cut at a word. It is text from outside, shown as text only. If no reason is recorded, it says so.

Color is never the only sign, and a screen reader is told once when contact is lost and once when it is back. The map, its motion and what a click opens stay as they are while readings are fresh. Test a server that stops answering and comes back, one that answers with an error, a script that fails, each reason for quiet, and the sentence for a task that failed itself, one that failed with another, one that waits, a cell, a long text, and one without a reason, by mouse, by keyboard and by touch.

Prefer the smallest change. No new dependency. internal/testkit is closed to you, also for a new file, and refuses the whole change, so make input in the tests with events that browser.Eval dispatches in the page. Describe it in docs/watching.md. Do not change docs/decisions.md, docs/roadmap.md or docs/standing.md.
```

</details>

<details><summary>What waits and what is in trouble stands out</summary>

```text
/denden change -cap 15 -may-change internal/pages/world_test.go -may-change internal/pages/world_names_test.go -may-change internal/pages/world_waiting_test.go -may-change internal/pages/world_left_out_test.go -may-change internal/pages/world_faults_test.go -may-change internal/pages/world_narrow_test.go -may-change internal/pages/world_whole_test.go -may-change internal/pages/world_outline_test.go -may-change internal/pages/world_fade_integration_test.go -may-change internal/pages/window_test.go -may-change internal/pages/window_integration_test.go -may-change internal/pages/browser_test.go -may-change internal/pages/pages_test.go -may-change internal/pages/trouble_integration_test.go -may-change internal/pages/world_zoom_test.go
The direction of the world view is in docs/world.md. Read it first.

In the world view, a request that waits for the owner and one that is in trouble must be seen at once. These two matter most on the map.

- In trouble means that the page Trouble has an open case whose task belongs to the request. Use that report as it is, and make no second rule for trouble. A request that ended fades as now, also while its case is open.
- Each of the two has its own color for its whole outline, and beside its name a small sign and a word, so that color is never the only hint. Both can be read from a distance, across a desk, and at every size of the map and when it is zoomed. If a request has both, trouble comes first. Everything else stays calm beside them, as now. Color the outline and not the inside: the inside of a cell will later get a faint tint for its kind of work, so choose colors that stay clear on a pale warm and a pale cool ground.
- The word leads there with a click or a key: to the decision under For you, or to Trouble.
- An open case whose request is not on the map, such as one that has faded, stands above the map with the questions, with its title and a link to Trouble, for as long as it is open. So nothing is lost when a request fades.
- The line above the map never says that all is well while a case is open, while Denden is stopped, or while either cannot be read. It says which of them holds, with a link.
- Until an ended request fades, the task of it that failed is named, with its state in words, also at the smallest size.
- In the list below the map of what holds nothing that runs, the hint that tells two equal names apart for a screen reader stands outside its link. Put it inside.

The motion, the titles and what a click opens stay as they are otherwise. A mark at the edge of a zoomed map for what is out of view comes later and is not wanted now. Prefer the smallest change. internal/testkit is closed to you, also for a new file. Test each point, both at a phone's size and in a crowded map, and a report that cannot be read. Describe it in docs/watching.md. Do not change docs/decisions.md, docs/roadmap.md or docs/standing.md.
```

</details>

<details><summary>The inspector shows contents</summary>

```text
/denden change -cap 12 -may-change internal/pages/world_test.go -may-change internal/pages/world_names_test.go -may-change internal/pages/world_whole_test.go -may-change internal/pages/world_narrow_test.go -may-change internal/pages/window_test.go -may-change internal/pages/window_integration_test.go -may-change internal/pages/browser_test.go -may-change internal/pages/pages_test.go -may-change internal/pages/world_zoom_test.go
The direction of the world view is in docs/world.md. Read it first.

In the world view, let the owner see what a piece of information or a result really is. A click on an item of Knowledge, on a line between tasks, or on a task that has a result shows its content in the inspector, in place.

- Read only, and no model is asked. Show content that the server holds already, at the exact version that the work used, and say what it is and where it came from in plain words before the content.
- Text is shown as text. A change shows its title, what it says, and its files, each opened on a click. A value of another type is shown as its fields with their names. A long content opens in steps and never loads whole at once.
- What the pages keep back today, such as what is marked as private, stays kept back here, and the inspector says that something is not shown.
- If the content is gone or cannot be read, it says so.

The map, its motion and what a click opens stay as they are otherwise. Prefer the smallest change, and use what other pages have for showing values. internal/testkit is closed to you, also for a new file. Describe it in docs/watching.md. Do not change docs/decisions.md, docs/roadmap.md or docs/standing.md.
```

</details>

<details><summary>Names of single steps only from nearby</summary>

```text
/denden change -cap 10 -may-change internal/pages/world_test.go -may-change internal/pages/world_names_test.go -may-change internal/pages/world_narrow_test.go -may-change internal/pages/world_whole_test.go -may-change internal/pages/world_left_out_test.go -may-change internal/pages/world_faults_test.go -may-change internal/pages/world_outline_test.go -may-change internal/pages/world_waiting_test.go -may-change internal/pages/world_zoom_test.go -may-change internal/pages/world_fade_integration_test.go -may-change internal/pages/window_test.go -may-change internal/pages/window_integration_test.go -may-change internal/pages/browser_test.go -may-change internal/pages/pages_test.go
The direction of the world view is in docs/world.md. Read it first.

In the world view, let zoom show more, and not only larger. This is the first piece of that.

- Seen as a whole, the map names the requests and not their tasks. Named even then are a task that waits for the owner and one that failed, and what is selected. The other shapes keep their signs, so that one sees what kind they are and what state they are in.
- Coming closer, the names of the tasks appear, once there is room to read them. They come and go gently, and with reduced motion at once. The step between the two has some slack, so that names do not flicker at the border.
- The room that the names leave goes to the shapes and to the titles of the requests, which can be read from a distance. No name that is shown is cut if it is whole now, and no line runs through a title.
- A screen reader and the keyboard reach every task and its name at every zoom, as now.

That holds for a small map too, with one or two requests. Keep the choice of what is shown at which zoom in one place, since more levels follow. The motion, the look and what a click opens stay.

Prefer the smallest change. No new dependency. internal/testkit is closed to you, also for a new file, and refuses the whole change, so make input in the tests with events that browser.Eval dispatches in the page. Describe it in docs/watching.md. Do not change docs/decisions.md, docs/roadmap.md or docs/standing.md.
```

</details>

<details><summary>Things in the world push each other</summary>

```text
/denden change -cap 15 -may-change internal/pages/world_test.go -may-change internal/pages/world_names_test.go -may-change internal/pages/world_narrow_test.go -may-change internal/pages/world_whole_test.go -may-change internal/pages/world_left_out_test.go -may-change internal/pages/world_faults_test.go -may-change internal/pages/world_outline_test.go -may-change internal/pages/world_waiting_test.go -may-change internal/pages/world_fade_integration_test.go -may-change internal/pages/window_test.go -may-change internal/pages/window_integration_test.go -may-change internal/pages/browser_test.go -may-change internal/pages/pages_test.go -may-change internal/pages/world_zoom_test.go
The direction of the world view is in docs/world.md. Read it first.

In the world view, nothing jumps and things push. Today the shapes of the tasks glide to their new places, while outlines and names jump there at once, and a new arrangement can move everything.

- One gentle simulation moves the shapes, the outlines with their names and counts, and the ends of the lines, on one clock. What belongs to a request always moves together: its shapes stay inside its outline, and its lines end at its shapes.
- A new shape pops in beside the shape that submitted it and pushes its neighbours. They push the outline, which stretches to hold them, and the outline pushes the requests beside it. So a cause is seen before its effect. Several new shapes in one reading come together.
- When something has ended and faded, the others settle back into the room.
- Places carry over from one reading to the next. Nothing is arranged afresh, except on the first reading and when the map gets another size, and then everything glides there. What runs keeps the top, as now.
- It comes to rest in about a second after the last change, and then nothing is computed until the next one. A reading without news moves nothing. The same places come out of the same readings, without chance.
- Everything still fits the screen without a zoom, nothing overlaps at rest, and no name is cut that is whole now.
- What is selected keeps its place on the screen, and the others give way around it. A locked view stays locked. With reduced motion everything is at its place of rest at once. The inspector, the zoom and what a click hits work during a move. The look, the titles and what a click opens stay.

Keep it cheap on a phone with the largest map that is drawn, and add no dependency. Replace the code that arranges today rather than adding a second way beside it. The owner watches this view all day, from a distance, so it stays light over many hours. internal/testkit is closed to you, also for a new file. Test in the browser: a new shape is there before its outline has grown; halfway through a move an outline holds its shapes and a line ends at its shape; a request beside it gives way and settles back; it rests; and a reading without news moves nothing. Describe it in docs/watching.md. Do not change docs/decisions.md, docs/roadmap.md or docs/standing.md.
```

</details>

<details><summary>Active cells breathe</summary>

```text
/denden change -cap 10 -may-change internal/pages/world_test.go -may-change internal/pages/world_names_test.go -may-change internal/pages/world_narrow_test.go -may-change internal/pages/world_whole_test.go -may-change internal/pages/world_left_out_test.go -may-change internal/pages/world_faults_test.go -may-change internal/pages/world_outline_test.go -may-change internal/pages/world_waiting_test.go -may-change internal/pages/world_zoom_test.go -may-change internal/pages/world_fade_integration_test.go -may-change internal/pages/window_test.go -may-change internal/pages/window_integration_test.go -may-change internal/pages/browser_test.go -may-change internal/pages/pages_test.go
The direction of the world view is in docs/world.md. Read it first.

In the world view, one sees from a distance which cells are being worked on.

- The outline of a request of which a task runs moves gently, as if it breathed: slowly, by very little, and never together with the others in step. The outline alone moves, and the names stay still.
- A request of which nothing runs stands still and is a bit dimmer. Its title stays easy to read. One that waits for the owner or is in trouble is never dimmed.
- It breathes only by a fresh reading that shows a running attempt whose lease holds. When contact is lost, or nothing runs, nothing breathes.
- With reduced motion nothing breathes, and a sign and a word show what runs, as they do in any case.

The page is open all day, so let the browser do it with a style alone, without a script that computes each frame, and stop it while the page is hidden. The other motions, the look, the titles and what a click opens stay. Test what breathes, what does not, and that it stops with old facts and with reduced motion.

Prefer the smallest change. No new dependency. internal/testkit is closed to you, also for a new file, and refuses the whole change, so make input in the tests with events that browser.Eval dispatches in the page. Describe it in docs/watching.md. Do not change docs/decisions.md, docs/roadmap.md or docs/standing.md.
```

</details>

<details><summary>A proposal for writing to a cell</summary>

```text
/denden propose -cap 2
The direction of the world view is in docs/world.md. Read it first.

On each cell of the world view, the owner wants a small control bubble for that request alone: hold it, go on, stop it, and a text box. The use: they watch the view beside other work, see that a request goes the wrong way, stop it from going on, and say what they meant. The text becomes a recorded event, appears as a new piece in the cell, and changes what the work does next, so that the effect of a comment can be seen.

Say in the proposal:
- How a comment reaches work that has begun, although the inputs of finished steps are fixed and stay so. Which step reads it, and what happens to a step that runs now.
- Whether starting to type offers to hold the request, and whether holding ends the step that runs, with what that costs. The suggestion is yes to both.
- Who may do it: a named person at the entrance for people, and never a worker. Each act is recorded with the name.
- That caps, reviews, checks and approvals hold as before. A comment skips none of them and raises no cap.
- That it counts as the owner's own steering, apart from a development agent's help, in the record of who helped.
- What becomes public. The box warns today that its text can become public on GitHub. Say for a comment what stays in Den alone, what a pull request, a commit or a public answer may show, how a model that writes public text is kept from quoting it, and what the bubble tells the owner about that before they send.
- What a lost or repeated click does.

Start with the smallest step that is of use alone. Do not build a second way beside Stop, cancel and the decisions that are there. Nothing on the map may move without something recorded.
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
- The session that reviews said yes to a new contract, and Codex twice found faults in it that would
  have been permanent. New contracts need the second reader too.
- A request of a session failed because it did not name a file that it plainly needed.
- Go 1.27 breaks local builds of Denden. Set `GOTOOLCHAIN=go1.26.12`.
