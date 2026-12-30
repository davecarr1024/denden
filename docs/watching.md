# Watching Denden

The server also serves web pages, in light colors, which are a client of the public API.
Whatever glows or moves on them stands for something recorded.

- **The overview** starts with counts, of which those of tasks and money are about the
  open requests. Below, it shows what waits for a person, the open requests with what they spent
  and may spend, [how much of each plan is used](design.md#plan-readings), and the ten requests
  that ended last. The knowledge items and the stored views are counted apart, each within
  a second. A count that fails or takes longer reads *not available*, and the rest of the
  overview shows as usual.
- **For you** lists the questions that wait for a person, the oldest first. One with a
  [brief](design.md#decisions) has a page made for a phone: the facts at a glance, a
  picture of the stages, the rest to be opened, links, and the ways to respond, which are its
  options, *Not now*, *Tell me more*, and a text. *Not now* puts it at the end of the list.
  With scripts on, a changed page cannot replace a draft. If sending or the
  redirect fails, the answer stays in the form on this tab. Check the decision
  in the new tab offered before trying again.
  With scripts on, the text typed there, and nothing else, is also kept in the tab's session
  storage, under its decision. It comes back if the tab shows that decision again with an
  empty text field, such as after a reload, and it is never sent by itself. It is forgotten
  once the answer is confirmed, or once the tab sees that the decision no longer waits.
  If the browser cannot keep an edit, such as when storage is full, no older text comes back
  in its place. Closing the tab, or a browser that refuses storage, can still lose it.
  Below the list, a wish can be written and sent, which Denden makes a
  [proposal](design.md#proposals) from; it needs no script, and what is written can become
  public on GitHub.
- **The world** draws what is live among the requests of the overview as a map, with as
  many list calls. A task is shown while a running attempt at it holds its lease, while it is
  a question that waits for a person, and for less than 60 seconds after it finished, by the
  database's clock. A finished shape fades with age. A wait, an expired lease or a handoff is
  no finish. A finish with no recorded time of its own, such as of a task that handed off,
  takes that of what ended it. A task that failed for want of budget takes it from its
  request's history, which is then read too. A task that never ran ended when it was submitted, or when
  what it waited for did, and one cancelled while it waited leaves without fading.
  Each request with a shown task is a region, and each such task in it a shape that differs
  for each sign. Lines join only what is shown.
  *Nothing running* is said only by a fresh and complete reading with no task to show. Until
  the script has judged the reading the page says that it is loading, and old facts say that
  they are old. Only the ten requests that ended last are read, so if the last of those ten
  that has a time of its finish finished within 60 seconds, the map says that it may be
  incomplete. If none of them has one, the history of the last says when it was cancelled.
  A history that cannot be read leaves the rest of the map, which says that it may be
  incomplete.
  A knowledge version has a shape too, once in each request, if it is among the first 20 that
  the request's shown tasks name, in the order in which those tasks were submitted.
  The request's name says how many others are left out. Those have no shape and no lines.
  While the page is open, an earlier task may come to name a new version, which then takes the
  place of another.
  Lines that were recorded before appear with it without a pulse.
  Lines differ for a submitted child, an input from a sibling, a handoff, a reused
  view, and knowledge that a task stored or was given. A pulse runs along a line once, only for a change seen between two fresh
  readings: a new child, a handoff, an input that became complete, a reused view, or knowledge
  stored or given.
  With less motion, what changed is marked instead. Selecting a shape or line shows its
  record, and for a question what it holds up, also what is not on the map. When what is
  selected leaves the map, the inspector is cleared. A reading that shows the same shapes
  moves none. Shapes may move when the set of shown shapes changes, and *Fit* and reloading
  arrange the map anew.
  A task stored a version if its contract permits storing knowledge and its value
  names the version, although it may have found it stored already. A server that does
  not know the task's version of the contract cannot tell, and shows nothing as stored
  by it. A task was given a version if its complete input names it.
- **The changes** are the requests for a change among the 200 requests that changed last:
  what was asked for, what came of it, with the pull request or the commit on `main`, the
  rounds, how many findings the reviewers had, and a repair or review that failed. An
  unfinished one also says what it is doing, such as writing, waiting for the check, or
  being reviewed, since when that step no longer waited for another, and why nobody works
  on it if nobody does. Each of the ten that ended last says how long it took from its
  submission to its end, and what the attempts of all its tasks cost, in the words of a task's
  page: the money, and for each plan what counts against the cap. Older ones leave both empty.
  Above the list, [How are we doing?](#how-are-we-doing) has a link straight down to it, and
  between the two are [what improved](#what-improved) and [week by week](#week-by-week).
- **A table for each part.** *Tasks* has the state and reason of each task. *Execution*
  has every attempt at them, and what each worker does now, worked out from those attempts
  because Denden keeps no list of workers. *Knowledge* has the latest version of each item,
  and *Views* the stored values, also retired ones. An item and a view have pages with
  their contents. Tables stop at about 200 rows and say so: the latest tasks and views, and the
  first items by name.
  Which knowledge a task read is not recorded, so no page shows it: the map shows
  only what a task was given.
- **A task's page** shows its place among the others of its request, its reasons, input,
  outcome, attempts, cost, and transitions. A question shows the command that answers it, and
  one with a brief also links to its own page.
  Each attempt shows the tokens that its models read and wrote, as here and in `denden task`,
  with the parts that the provider named: cached, written to a cache, and reasoning. A part
  that is not named is not known.
  Here, on the map, and in `denden task`, a task's cost counts as money only the attempts
  that name no plan, and gives for each plan what counts against the cap; a request's total
  against its cap adds up both.
- **Signs.** A running attempt is lit while its lease holds by the database's clock. A
  parent that handed off is not lit, but its child may be. A question pulses until it is
  answered, unless the system asks for less motion. Every sign also has words.
- **Reasons for waiting:** a value from another task, unfinished children, a person, a
  postponement and its end, a price above what is left of the cap, or a contract version
  that this server lacks. A *plan wait* lists the affected plans and their
  retry times. The scheduler can still try another eligible plan.
  If the reason is not known, the page says so.
- **Old facts.** A visible page asks again every two seconds. If no answer comes for a
  few seconds, or the page was hidden, it says that its facts are old and puts out every
  light until it has new ones.

What keeps the pages safe is [in the design](design.md#watching).

## How Are We Doing?

The top of *Changes* is a read-only view of the bootstrap goal, narrow enough for a phone. It
asks whether Denden can develop itself without a session. The answer is *Not measured yet*:
Denden records no evidence that is tied to a sign of the roadmap, and the page infers no pass
from releases or ended requests.

- **Source.** Everything said about the goal is read from `docs/roadmap.md` in the synced
  project documents, and the page names the source revision and the version. The page keeps
  no list of goals of its own, calls no model, and fetches nothing from outside Den.
- **Checked editions.** The latest version is shown only if a
  [reconciliation](knowledge-sync.md#reconcile-a-change) at its source revision recorded or
  confirmed it. Otherwise, as after an edit by hand, the section says so and shows nothing
  of it.
- **Sections.** *The Goal*, up to its first subsection, *What Stays Firm*, and *Days Without
  A Session* are shown as plain text. A section that the roadmap lacks is named as missing.
  Each item of a list and each row of a table is a sign. A measure stays beside its
  threshold, and other long entries open on a tap.
- **Failures.** If the documents are not synced, cannot be read within two seconds, or
  hold a roadmap over 256 KiB, the section says so, and the list of changes is still shown.
  A version that was read is kept in memory and used again until there is a newer one.

## What Improved

Below the goals, *Changes* lists what Denden wrote for its own project and ended with a pull
request, by the day in UTC on which Denden landed it, the newest first. Each pull request is
listed once, under its title if that was read, and links to the page of its request. Open and
failed requests are in the list of changes only.

- **Landed by Denden,** or **left for a person to land.** Den does not record whether the
  person did, so such a change has no day.
- **Coverage.** The day and the title are read only of the ten requests that ended last, with
  what the list reads for their time and cost. Others stand under *Without a day*. Only
  requests among the 200 that changed last are read, and work that a session did outside
  Den's records is missing. Landing on `main` is no verified deployment.

## Week By Week

Below what improved, *Changes* sums up weeks from Monday to Sunday in UTC, the newest first,
from the current one back to that of the oldest finish with a known day. It uses the same
changes and reads nothing more.

- **Finished** counts each pull request that Denden landed, once, in the week in which it
  landed. **Solo** counts those that Denden wrote and landed, which is every finish with a
  known day, so a complete week reads 100%. A week without finishes has no share. Help that
  Den does not record, and what sessions finished by themselves, are not seen.
- **Unknown** counts the changes without a day that may belong to the week, from the week of
  their submission on. A change left for a person may belong to any later week, because
  whether and when it landed is not recorded. One that Denden landed cannot belong to a week
  after its request ended or, if it was not read in detail, after the earliest end among
  those that were. A week with any unknown is *incomplete*: it gives confirmed counts and no
  share. Among more than 200 requests, every week is incomplete, and how many are unknown is
  more than can be counted.
- **Tokens** of a finish are the input plus output of every attempt in the trees of its
  requests, each attempt once: retries, failed rounds, repairs, and reviews. Cached and
  reasoning parts are within those two. They are *not known* if a tree was not read, if an
  attempt that had a plan, a reservation, or a named model has no report, if money was
  reported without tokens, or if there is no report at all. A report of no tokens and no
  money is a measured zero; a worker whose run was stopped before its provider counted may
  report that too. A failed or stopped request that opened no pull request is linked to no
  change, so its tokens are in none. A late report shows at a later reading.
- **Average** is the sum of those tokens over the number of finishes, rounded to the nearest
  token. It is given only for a week that is over, is complete, and has the tokens of every
  finish. Otherwise the page says for how many finishes they are known.

## Phone Alerts

[For you](#watching-denden) can have this device alerted when a decision is ready. It takes
Chrome on Android, and Den under its public name over `https`, with
[private access](hosting.md) connected. [How alerts work](design.md#alerts) is in the design.
The list and the answers need neither alerts nor JavaScript, except a yes that needs your
passkey: that needs JavaScript.

- **Enable.** Tap *Enable alerts* and allow notifications. They are on once the page says
  *Alerts are on for this device*.
- **Test.** While alerts are on, tap *Send test alert*, then look at the phone for *Den test
  alert — no action needed.* Only this device is sent one, and no decision has to wait. The
  page can say that the push service accepted it, not that it arrived. Tapping the alert only
  closes it.
  - If the page says that the test could not be confirmed, try again.
  - If it says that this device can no longer be alerted, tap *Turn off alerts*, then
    *Enable alerts*.
- **Disable.** Tap *Turn off alerts*. If Denden cannot be reached, the device is off all the
  same, and the server drops it once the push service says that it is gone.
- **Recover.**
  - After a failed or partial setup, tap *Enable alerts* again.
  - If notifications are blocked, allow them in Chrome's settings for the site, then tap
    *Enable alerts*.
  - If alerts stop although the page says they are on, turn them off and enable them again.
    The server may have dropped this device, for example after its secret changed.
  - A decision that was already alerted is normally not sent again to a device that stays
    enrolled.
    Look at *For you* for what still waits.

### Trying A Test Alert On A Phone

To see whether alerts reach a phone, without waiting for a decision: connect private access,
open *For you* in Chrome, enable alerts, tap *Send test alert*, and leave Chrome. Look for
the test alert, and tap it: it should close and open nothing. This has not been recorded as
tried on a real phone, and it does not replace the trial below.

### Acceptance On A Phone

This trial is by hand. On a real Android phone, in Chrome:

1. Connect private access, open *For you*, and enable alerts.
2. Close every Den tab.
3. Let a decision become ready.
4. Check that the alert says only *Den needs a decision* and has no answer buttons.
5. With private access still connected, tap the alert.
6. Check that the page shows that decision's question, and that it is still unanswered.

Record the date, the phone's Android and Chrome versions, and what was seen.

| Date | Seen | Not known |
| --- | --- | --- |
| 2026-12-29 | A proposal was ready at 11:41:28 UTC. The alert was on the phone in the minute from 11:43, said only *Den needs a decision*, and had no answer buttons. Chrome adds *Unsubscribe* itself. The page of that decision was open in the same minute, with no answer on the part that was seen | The versions of Android and Chrome, whether other Den tabs were closed, when Den sent the alert and when it arrived, and what opened the page |
