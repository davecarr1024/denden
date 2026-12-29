# Watching Denden

The server also serves web pages, in light colors, which are a client of the public API.
Whatever glows or moves on them stands for something recorded.

- **The overview** starts with counts, of which those of tasks and money are about the
  open requests. Below, it shows what waits for a person, the open requests with what they spent
  and may spend, [how much of each plan is used](design.md#plan-readings), and the ten requests
  that ended last.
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
- **The world** draws what is live in the requests of the overview, as a map, with as many
  list calls. It shows a task while a worker runs it and its lease holds, a question while it
  waits for a person, also when nothing runs, and an ended task for less than 60 seconds
  after it ended. Ages are by the database's clock, so reloading changes nothing. An ended
  shape fades with age. Other waiting tasks, one whose lease has ended, and a parent that
  only handed off are not drawn. A request with nothing to draw has no region. Lines join
  only what is drawn, and *Holds up* links to the pages of the tasks that are not.
  A task ended when the attempt that ended it did. One that ended without an attempt takes
  the latest end among what caused it, or its submission if that is later. One cancelled
  while it waited has no such time, so it leaves at once.
  *Nothing running* is said only of a fresh, complete reading with nothing to draw. Before
  the map is drawn it says that it is loading, and with old facts that what runs is not
  known. Of the ended requests only ten are read: if all ten are there and the last may
  have changed within 60 seconds, the map says that it may be incomplete. When what was
  selected leaves the map, the inspector is cleared.
  Each request is a region, and each task in it a shape that differs for each sign.
  A knowledge version has a shape too, once in each request, if it is among the first 20 that
  the request's drawn tasks name, in the order in which those tasks were submitted.
  The request's name says how many others are left out. Those have no shape and no lines.
  While the page is open, an earlier task may come to name a new version, which then takes the
  place of another.
  Lines that were recorded before appear with it without a pulse.
  Lines differ for a submitted child, an input from a sibling, a handoff, a reused
  view, and knowledge that a task stored or was given. A pulse runs along a line once, only for a change seen between two fresh
  readings: a new child, a handoff, an input that became complete, a reused view, or knowledge
  stored or given.
  With less motion, what changed is marked instead. Selecting a shape or line shows its
  record, and for a question what it holds up. No shape moves while the page is open;
  *Fit* and reloading arrange the map anew.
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

## Phone Alerts

[For you](#watching-denden) can have this device alerted when a decision is ready. It takes
Chrome on Android, and Den under its public name over `https`, with
[private access](hosting.md) connected. [How alerts work](design.md#alerts) is in the design.
The list and the answers need neither alerts nor JavaScript, except a yes that needs your
passkey: that needs JavaScript.

- **Enable.** Tap *Enable alerts* and allow notifications. They are on once the page says
  *Alerts are on for this device*.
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

### Acceptance On A Phone

This trial is by hand, and **has not been recorded as passed.** On a real Android phone, in
Chrome:

1. Connect private access, open *For you*, and enable alerts.
2. Close every Den tab.
3. Let a decision become ready.
4. Check that the alert says only *Den needs a decision* and has no answer buttons.
5. With private access still connected, tap the alert.
6. Check that the page shows that decision's question, and that it is still unanswered.

Record the date, the phone's Android and Chrome versions, and what was seen.
