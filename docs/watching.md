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
- **The world** draws the requests of the overview as a map, with as many list calls.
  Each request is a region, and each task in it a shape that differs for each sign.
  A knowledge version has a shape too, once in each request, if it is among the first 20 that
  the request's tasks name, in the order in which those tasks were submitted.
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
  Above the list is [a summary of the evidence](#the-evidence-behind-development-tallies).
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
  that this server lacks. If the reason is not known, the page says so.
- **Old facts.** A visible page asks again every two seconds. If no answer comes for a
  few seconds, or the page was hidden, it says that its facts are old and puts out every
  light until it has new ones.

What keeps the pages safe is [in the design](design.md#watching).

## The Evidence Behind Development Tallies

The page of changes sums up its own list, anew at each reading and from nothing else. It
covers the changes among the 200 most recently changed root requests, not all work on a
repository, and says when older requests were left out. It gives no score of autonomy.

Each request is counted once, by what its record says:

- **Self-landed:** it records a commit that it put on `main`.
- **Opened with no landing recorded:** it has a pull request and no such commit. A landing
  that was refused is one of these, and says nothing of who landed it since, if anyone.
- **Stopped without a pull request,** **failed** without a recorded one, **cancelled**, or
  **unfinished**. An open request is never counted as abandoned.
- **Ended, but what came of it cannot be read.**

Apart from these, and overlapping them, it counts a repair or update that failed after a
head had passed, also if that head landed. It also counts documented repeat requests,
abandonments, and outside coordination. No record of a task holds these, so they come from
a few [notes in the program](../internal/pages/evidence.go), each on one repository and one
exact task or pull request. The notes are retrospective testimony about the comparison
below, so where the page shows none, it is unknown whether there were any. Who planned or
rescued a change is unknown unless a source says so. A request, a priority, an answer, or
an approval is not by itself help with development. Every count links to its requests.

### The Comparison Of 28 December 2026

This is what the [roadmap](roadmap.md#the-goal) and its
[table of requests](roadmap.md#moving-development-onto-denden) say, kept here because the
rows of that day leave the page in time. It is told after the fact and is not task evidence.

- #105, #106, #107, #108, and #111 landed one after another with no step by hand. A
  session asked for all five.
- They took nine requests. Denden repaired #105, #107, and #108 itself after findings.
- #104 was ready before #105 landed. A session held it back, because landing it by hand
  between the five would have started the count again. It landed by hand
  (`ask-8165893202`).
- The first try at one wish (`ask-8166629969`) opened no pull request and was asked again.
  The second (`ask-8166665819`) was #109, dropped as too large for a small problem. The
  third and simpler one, which a session thought of, was #111.
- #110 (`ask-8166480581`) was dropped separately, as too much for a case that had not
  happened.

For #112 to #116 the repository's documents say nothing. What was asked, what came of it,
any repairs, and any help are missing evidence, not zero.
