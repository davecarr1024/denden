# Watching Denden

The server also serves web pages, in light colors, which are a client of the public API.
Whatever glows or moves on them stands for something recorded.

**On a phone,** which is a window up to 49.99rem wide or up to 30rem high, the top of every
page is one slim bar, also on the page that stops Denden and on **Who did what**. A wider and
higher window shows the name, what needs you, the tabs and the box of a request instead,
except over the map of the world, which fills its window below this bar.

**The tabs** are *World*, *For you*, *Bootstrap*, *Knowledge* and *Execution*. The other pages
keep their addresses, and each marks the tab that it belongs to: *Bootstrap* for *Changes* and
the overview, *Execution* for *Tasks*, *Knowledge* for *Views* and *For you* for *Trouble*.
The page that stops Denden marks none. The tab's page leads to each of them by one line, and
the control in the corner to the one that stops Denden.

- **The bar** has the sign of Denden, which leads to the first page, the name of the page, a
  button for the menu, and one for a request.
- **The menu** holds the tabs, with the present page marked, the time of the reading on a page
  that is kept current, and the name of the running copy. The request button opens the box,
  ready to write in. Both open under the bar, over the page, one at a time. Escape, a tap
  beside it, its button and, with scripts on, going back close it. With scripts on, a tap on
  the page beside it does nothing else. The request button shows that the box holds text.
  Sending closes the box.
- **What needs you** shows in the header at every size, also in the closed bar: how many
  questions wait for a person, which leads to For you, and how many open cases of
  [Trouble](#trouble) need the owner, which leads to their place there. Where nothing waits
  there is no sign. Each is read for at most a second, and one that cannot be read says that it
  is not known, as Trouble does if Denden did not look lately and has no case that needs them. Cases
  from a look that is not recent are marked as perhaps out of date. On the page that stops Denden
  and **Who did what**, it is as it was when the page was loaded. In the bar, old facts show
  too.
- **While Den is updating,** every page but **Who did what** says so under the bar.
- **It gives way.** It leaves while the page scrolls down, and returns at a move up, at the
  top, when something in it gets the focus, and when what needs you changes. It stays while
  the menu or the box is open.

Without JavaScript the menu and the box still open, and the bar stays.

**In the lower right corner** of every page but the one that stops Denden, a small control says
**Working**, **Stopped** or **Not known**, the last also while the facts of the page are old.
While it says Working, a tap and then **Stop** in its panel stop Denden; otherwise, without
JavaScript, and on **Who did what**, which may not ask, it is a link to the page Stop, where
only the owner starts Denden again. For who may only read, it says the same and is always that
link.
It stays in reach over the map of the world: it stands beside an inspector at the right and,
on a narrow window, above one at the bottom, and an open legend ends above it there.

**A request** can be written at the top of every page, and Denden makes a
[proposal](design.md#proposals) from it. In a wide window the box stays in view with the tabs
while the page scrolls. It is one line at rest and grows to a few lines while it is written in. Once it is in
use, it says that what is written can become public on GitHub, and that sending it lets its
proposal count up to 2 dollars. It takes 1333 characters, so that a text in any common language
that fits is within the 4000 bytes of a request. It says so too, because a browser cuts a longer
paste without a word. **The page goes along** with a request, and the box says so before it is
sent, also without scripts: which page of Den it is, the task, decision or item that the
page's address names, and the short name of a task or decision, if that can be read. Over the
map of the world it is the page alone, not what is selected there. The server keeps nothing
else of the address, and leaves out one that is not a page of Den. It is context for whoever
drafts the proposal, and gives no permission. It is as private as the request's own words.
The same text sent again from another page starts no second proposal, and the first page
stands. Once it is taken, For you says so and links to
where it is prepared. While it is prepared, For you shows how it begins. If that fails or is
cancelled, also after its proposal was drafted, For you shows it under Failed or cancelled
requests, with its outcome, as long as it is among the requests that the page reads. Sending needs no script, and going back in the browser
does not empty the box. With scripts on, a half-written request is kept in the tab's
session storage, so that it is still there after a reload, on another page, and on coming
back. A request that was sent and not confirmed is kept with its key, so that sending the same
text again starts no second proposal. Both are forgotten once a page says that it was taken. A
browser that refuses storage, or closing the tab, loses them. The page that stops Denden and
**Who did what** have the box too, but not the script that keeps a text: they neither show nor
keep what the tab holds. A server that does
not know which commit it was built from shows no box.

**The first page,** at `/`, is the world, described below, and the name in the header leads
there. It stays at `/world` too, so that links and bookmarks go on working. Either address may
name a task, as in `/world?id=…`.

- **The overview,** at `/overview`, which *Bootstrap* links to, first says [what holds work back
  now](#what-holds-work-back). Then come counts, of which those of tasks and money are about the
  open requests. Below, it shows what waits for a person, the open requests with what they spent
  and may spend, [how much of each plan is used](design.md#plan-readings), and the ten requests
  that ended last. The knowledge items and the stored views are counted apart, each within
  a second. A count that fails or takes longer reads *not available*, and the rest of the
  overview shows as usual.
- **For you** lists the questions that wait for a person, the oldest first. One with a
  [brief](design.md#decisions) has a page made for a phone: the facts at a glance, a
  picture of the stages, the rest to be opened, links, and the ways to respond, which are its
  options, *Not now*, *Tell me more*, and a text. *Not now* puts it at the end of the list.
  The page of an unanswered feature proposal says beside the text, also without JavaScript,
  that development agents can only see GitHub, that a note beside *Yes* goes into every change
  request, where anyone can read it on the pull request, and to leave out private details. That
  promises nothing about who can read other replies. Other decisions and signed approvals do not
  show it. When the task that asks an open question cannot be read, the page still shows the
  question and its form, with these careful words, whoever asked.
- **Acting on one request.** The inspector of a task of an unfinished request has, for whoever
  [may act](design.md#who-may-do-what), *Hold*, or *Go on* if it is held, and *Stop this
  request*. They are about that request alone, unlike *Stop* in the corner, which stops all of
  Den. *Stop this request* does nothing until a second button is tapped, which says that it ends
  the request for good, that the work of a running step is lost, and that what already happened
  outside Den is not undone. New readings keep that button, and selecting something else or
  closing the inspector drops it. It cancels as `denden cancel` does, and the task records that
  a person stopped it from the page. If Den does not confirm a send, the inspector says that the act may
  not have been taken and that trying again is safe, and then shows what is recorded. Each act
  is listed on *Who did what*. None changes a cap, review, check or approval, or lands anything.
- **A [held request](design.md#holding-a-request)** says *Held* in words on its cluster of the
  world, also where there is no room for its name, and *Held, one step still finishing* while a
  step of it runs. It stays on the map as long as it is held and unfinished. The inspector of its
  tasks says *Held by* who *since* when, and shows the name as *…* to whoever may only read. The
  sentence above the map counts a held request with nothing running as held, not as waiting. After
  24 hours, *For you* lists it under *Waits for you* with how long and a link to it on the map, and
  it counts in what waits for you, until it goes on or ends. No phone alert is sent for it.
  With scripts on, a changed page cannot replace a draft. If sending or the
  redirect fails, the answer stays in the form on this tab. Check the decision
  in the new tab offered before trying again.
  With scripts on, the text typed there, and nothing else, is also kept in the tab's session
  storage, under its decision. It comes back if the tab shows that decision again with an
  empty text field, such as after a reload, and it is never sent by itself. It is forgotten
  once the answer is confirmed, or once the tab sees that the decision no longer waits.
  If the browser cannot keep an edit, such as when storage is full, no older text comes back
  in its place. Closing the tab, or a browser that refuses storage, can still lose it.
  Below the open decisions, [what waits outside Den](#what-waits-outside-den) is listed.
- **The world** draws what is live among the requests of the overview as a map, with as
  many list calls. A request fades as a whole, and not part by part. While it goes on, all
  its recorded tasks stay at full strength: those that ended, run, wait, or are blocked.
  Nothing planned that is not yet submitted is shown. When the request itself has ended, all
  of it fades together for 60 seconds, by the database's clock, and then it is gone. A wait,
  an expired lease or a handoff is no end. An end with no recorded time of its own, such as
  of a request that handed off, takes that of what ended it. One that was cancelled while it
  waited, or a task that failed for want of budget, takes it from the history, which is read
  only if the end of the request depends on such a task. A task that never ran ended when it
  was submitted, or when what it waited for did.
  Each shown request is a region, and each of its tasks a shape that differs for each sign,
  with its state in words. One that is held up is hollow. Lines join only what is shown.
  **The map fills the window** while it is shown and scripts are on, at every size, and the
  page under it never scrolls. The slim bar of a phone stays above it at every size. Only an
  open panel scrolls, and pulling down on the map does not load the page again. One panel is
  open at a time: the inspector, the legend, the menu or the box of a request. Going back
  closes it. A box that somebody writes in when the map comes opens as that panel, and when
  the map goes in a wide window it stands at the top again, with its text, the focus and what
  is selected in it. A legend that was open when the map went is closed when the next map
  comes. In place of the page's name, **the bar over the map** says how many tasks run, in how many
  requests one failed, and how many questions wait, first saying that the facts are old or
  the reading incomplete. It leads to a task that failed, else to For you, else to the
  overview. A window of at least 70rem also shows the tabs in the bar, as many as fit; the
  menu has all of them.
  **At a glance,** one line, which a screen reader still hears above the map, says how many requests are being worked on, which
  is that a task of theirs runs, how many wait with nothing running and no question, in how
  many requests on the map a task failed, and how many questions wait for a person. Only with
  no such wait, failure or question does it say that all is well. A failure that has left the
  map is not counted. A reading that is loading, old, or incomplete says that instead, and an
  incomplete one says why.
  **Names are words.** A request is named by the title of its change once one is written, else
  by the first line of its text, else by what its task does. A step of a proposal keeps the
  title of the step. A request that is only a review is named *Review:* and the first line of
  the message of its newest commit, or, of several, such as *Review of 3 commits:* and that
  line. Until the review is prepared, and if the reading has no such message, it is *Review
  of* and the first 7 characters of its head. A title, first line, or message longer than
  80 characters is cut, at a word if it can be. A task is named by what it does, such as *Writing the
  change*, and one under a contract that the page does not know by the contract's short name
  in words. The map and the list of what waits show no task identifiers. The inspector does,
  and where two names are the same, a screen reader is told them too, also in the label of a
  line.
  **What goes on comes first.** Requests that have not ended have the top of the map, and
  decide how large it is drawn. Those that ended stand below, at the smallest size, and the
  map takes a smaller size if they have no room there.
  **What waits for a person** in an open request stands above the map, also when nothing
  runs: what is asked, and which task of which request asks, the oldest first. Of more than
  three, the three oldest are shown, with how many more For you has. Over a map that fills
  the window it is one line, with what the oldest asks, which leads to For you. In the map, a question is larger than any
  other shape and has a ring around it, so that neither color nor motion is needed to see it.
  Either one leads to the question on For you. A decision with a brief is shown there by
  itself, in full and with its ways to respond, at `/for-you?id=…`. A question that is
  answered at a terminal is found in the list there.
  A region has room for 40 tasks: questions come first, then what runs, then what waits or
  is blocked, then the rest, each in the order of submission. The request's name says how
  many others are left out.
  A shape that waits for you opens For you, and every other one the inspector.
  A task that was tried more than once has a mark such as *2×* at the upper left of its shape,
  where tasks have their names, with the number that [How It Went](#how-it-went) gives, and its
  inspector then lists those tries, each with its implementation, how long it took and why it
  ended. Where names are hidden, only the selected task keeps its mark.
  Below the map, or in the menu where the map fills the window, a request of which nothing
  runs says what it waits for: a question, or else
  a task that does not merely wait for the values of others.
  The inspector says for a task how the text of its request begins, the first 80 characters,
  if that request asked for a proposal or for a change.
  For the first task of a request, it first tells of the whole request: the sentence and the
  lines of [How It Went](#how-it-went).
  For any other step that succeeded, it says under the name **what came of it**, from the value
  that the step returned: a written or repaired change by its title, its first sentences of
  reasons, its files and lines; a review by how many findings it has and the first three, each
  with its weight, file and first sentence; GitHub's check by its verdict and the first failure;
  an assessment, a choice, an answer or a landing with its reason in one sentence. Of any other
  value it says only that there is a result. One line below says what the step was given: the
  finding, request, commit or question in its first words, of several findings how many and the
  first, and up to three documents, linked if they are Knowledge items. A first sentence that is very long is cut at a word.
  *Nothing running* is said only by a fresh and complete reading with no request that goes
  on or ended within 60 seconds. Until the script has judged the reading the page says that
  it is loading, and old facts say that they are old. Only the ten requests that ended last
  are read, so if the last of those ten that has a time of its finish finished within 60
  seconds, or none has one, the map says that it may be incomplete. A history that cannot be
  read leaves the rest of the map, which says that it may be incomplete.
  A knowledge version has a shape too, once in each request, if it is among the first 20
  shapes of versions and of things outside Denden that the request's shown tasks name, in the
  order in which those tasks were submitted.
  The request's name says how many others are left out. Those have no shape and no lines.

  **Things outside Denden** come from what the request's tasks recorded, and nothing else: the
  text that it began with, which says whether it came from the box, from a comment on GitHub, or
  that this is not known, as the request's name tells; each run of GitHub's check; the pull
  request; and the commit on `main`. A commit that was only published gets no shape. Each thing
  has one shape in a request, a pointed tag with a sign and a short name. The first task whose
  value names it made it, and a task whose complete input names it was given it. At the whole map
  a thing takes no room: its task has a small mark at the upper right that counts them, which
  goes while the things themselves are shown. The shapes and their lines,
  solid to the task that made it and dashed to one that was given it, come in when somebody looks
  closer at the request, and keep their places while the map is zoomed. A click or tap opens the
  inspector with what it is, its state or verdict,
  its title or the beginning of its text, the tasks, and a link that opens in a new tab if an
  `https://` address is recorded. A commit on `main` records no address, so it has no link.
  A reader sees no text and no link where the address is kept back.
  While the page is open, an earlier task may come to name a new version, which then takes the
  place of another.
  Lines that were recorded before appear with it without a pulse.
  Lines differ for a submitted child, an input from a sibling, a handoff, a reused
  view, and knowledge that a task stored or was given. A pulse runs along a line once, only for a change seen between two fresh
  readings: a new child, a handoff, an input that became complete, a reused view, or knowledge
  stored or given.
  With less motion, what changed is marked instead. **The inspector** opens only after a click
  or tap on a shape or line: at the right of a window of at least 50rem, at most a third of
  it, and else from the bottom, at most half of its height. The map moves what was selected,
  a shape with the name below it, to where it is seen beside it. It says which
  implementation works or worked on a task, and leaves out the worker's ID; a person is named. Its button, Escape, going back, a click on empty space, and
  on a phone a pull downwards on its head close it, and then nothing is selected. A new
  reading leaves it, its scrolling and the text selected in it alone while what it says
  stays the same. The legend opens from a button in a corner of the map. Selecting a shape or line shows its
  record, except that the shape of a question leads to For you. The map selects a question by
  itself when the address names nothing else, and a line or the inspector can lead to one. The
  inspector then says what it holds up, also what is not on the map. When what is
  selected leaves the map, the inspector is cleared.
  The map arranges itself for the room that it has, and all of it is in the window without
  any zoom by the reader. On a map that is drawn smaller, a request's name keeps its size on the
  screen: the shapes of a request stand lower to make room for it. Where that is not enough for
  a name, the requests are made larger for their names if the map is then drawn no smaller. A
  name without room is cut after a whole word. Looked at closely, the request has its shapes and outline as at full size.
  **Looking closer** is by touch or mouse. Two fingers zoom around the point between them,
  and the wheel over the map zooms towards the pointer, from the whole map to a size at which
  one task fills much of it.
  While the map is zoomed, all that is on it is only drawn larger or smaller with it, also
  what else keeps its size on the screen. Names are placed once the zoom rests: when a finger
  of the two is lifted, or when they or the wheel stop for a short moment. A new reading
  that comes meanwhile is shown then.
  A finger, or a mouse that drags the background, moves a closer map, as far as what is drawn
  reaches, also the things around a request and the outline that holds them, and the pointer
  shows that it can. The whole map gives a little under a drag and
  comes back when it is let go. A drag opens nothing. A tap or click on a request, or its name, goes to it, so
  that it fills the map and names all its tasks, also those of a crowded map; a request that
  fills the map already is brought to its middle and not made larger, unless the map is drawn
  smaller than it is. A name that was left out stands whole beside its shape, below it, at a
  side or above, in at most two lines. Where there is no such room, the steps of that request
  move apart, as far as the window is wide and onto nothing of another request, until the map
  looks closely at it no more. Where not all names then have room, what is selected gets it
  first, then what runs, waits for a person or failed, then the others from the newest. Such a
  name may be cut after a whole word, and only a word longer than the window is broken. One
  without any place is not seen, so that it lies on nothing, and coming closer shows more. A
  mouse that rests on the shape of a cut or unseen name, and a screen reader, get all of it. A zoom
  or a drag goes to
  no request, but names all tasks of the request nearest the middle of the window. A tap or click on a task or a line does what it always does, and one on empty
  space, Escape, or the link *Show everything* in the corner of a closer map goes back to the
  whole map. By keyboard, Enter on the name of a request goes to it. The map glides there, or
  with less motion is there at once. The browser's own magnification works everywhere outside
  the map, and by its menu or keys also on it.
  Going to a request shows all of it, with the things outside Denden, no larger than its
  tasks, below its name and within its outline, or else, where the letters would be too small,
  has its tasks in the middle; in a new arrangement a thing keeps its place beside its task if
  that is still free.
  While the map is closer, its motion goes on, and what is drawn keeps its place and size.
  A task that arrives takes a free place in its request, and a new request takes free room,
  also what an ended one has left, or else stands below the others. A request that grows may
  reach over its neighbour until the map is whole again, and past any side of the map, which
  can be dragged that far. The map goes back to the whole when the request that was gone to
  ends or leaves, when the window's width changes, when the room grows past what the closer
  map covers, and after 2 minutes without a touch, a key, a move of the pointer over the page
  or a turn of the wheel, unless something is selected in the inspector. That is what the
  reader selected, until it leaves the map or the inspector is closed; what the map selects by
  itself does not count.
  Each request is a round cluster, in which a task stands
  near the one that submitted it. The clusters share the width and height of the map, over
  which the inspector lies. With little work the shapes are large, with more they are smaller. In the most
  crowded map only tasks that run or wait for a person are named, and the words for the states
  are not drawn; the inspector has both. If even that is too much, the map is arranged at
  that size in a larger room of the window's proportions and drawn smaller, so that all of it
  is in the window. There a question keeps its size on the screen, the names of tasks and the
  counts are not drawn, and the name of a request is left out where it has no room for a
  word; a screen reader still finds them all. One tap or click on a shape other than a
  question goes to its request, at a size at which everything has its name, and opens the
  inspector for that shape. A cluster too wide to be round takes the map's width, and its outline then
  has straight sides and round corners.
  **The name of a request stands within its outline,** every line of it and the counts below
  it, as high as it fits. A line takes the width that the outline has at its height, and a
  name takes up to three lines. It goes down, clear of shapes and the names of tasks, only as
  far as it needs. Where no clear place holds all of it, it is cut after a whole word, best
  where a phrase ends, and a mouse that rests on it and a screen reader still get all of it.
  Only a cell with no clear place at all has its name over a shape or the name of a task.
  The names move neither shapes nor cells.
  It is arranged again when shapes arrive or leave, when a task comes to ask or no longer
  does, and when its room changes, such as when a phone is turned,
  and in a crowded map also when which shapes are named changes. A shape stays near where it
  was where it can, and else moves there smoothly, or at once with less motion. But once the
  width or height differs by more than a quarter from what the places were made for, each
  request is arranged anew. The same shapes in the same room stay where they are. Moving is
  no pulse. Reloading arranges the map anew.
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
  *Changes* begins with a link to [Bootstrap](#how-are-we-doing), and above the list is
  [what improved](#what-improved) and the weekly pace. *Bootstrap* shows these and the list too.
  - **The latest first.** The 15 requests that changed last show at once. The others are
    folded below them, under a line that says how many there are. A link to one of them, or a
    search in the page by a browser that can do it, opens the fold. What a reader opened stays
    open when the page is read again, and the keyboard stays on the link or the line that opens
    a fold. If the address names a request and newer ones push it below the 15, the fold opens,
    once for that address.
  - **On a narrow screen,** below 50rem, each request is a block: what was asked for as its
    title, then its state and what came of it, then the other facts in small print, each after
    its name. An empty fact is left out, and nothing scrolls sideways. In a wider window the
    list is a table.
- **Who works on what.** *Execution* begins with a line for each step that runs: the worker,
  the step, the request, and for how long. A tap opens that attempt, with links to its task and
  to World. Steps of one request that the same words describe are one line, which says how many
  they are and for how long the longest runs. Opened, it lists each with its worker, its time and
  the same details and links. From the name of its task it also says how deep a step is below
  the request, and in which repair round. It counts the other workers seen in the same reading
  whose latest attempt was made by the version of Denden that made the latest attempts, by the
  commit that an attempt records, and calls them workers of the latest version. Some of them may
  have been replaced. If no commit is recorded, it gives no number. It also says how the attempts of the last 24 hours ended, or of less if the
  reading does not reach back a day. If older requests were left out of the reading, these numbers are
  given as "at least", and it does not say that nobody was at work, or that the other workers
  did nothing. A handed-off attempt counts as a result, and a broken one as tried again
  unless its task ended with it. A worker whose latest three attempts all failed is named, if
  the last of them ended within the time that is covered. A reader sees no names, so workers
  are neither counted nor named. Folded below are *Every worker*, with what each does now, and
  *Every attempt*. After a cut-short reading, *Every worker* gives each number of attempts as
  "at least", and says "none seen running" instead of "nothing". Denden keeps no list of
  workers, so they are worked out from the attempts.
- **A table for each part.** *Tasks* has the state and reason of each task. *Knowledge* has the
  latest version of each item,
  and *Views* the stored values, also retired ones. *Execution* links to *Tasks*, and *Knowledge*
  to *Views*. An item and a view have pages with
  their contents. Tables stop at about 200 rows and say so: the latest tasks and views, and the
  first items by name.
  Which knowledge a task read is not recorded, so no page shows it: the map shows
  only what a task was given.
- **A task's page** shows its place among the others of its request, its reasons, input,
  outcome, attempts, cost, and transitions. A question shows the command that answers it, and
  one with a brief also links to its own page.
  The raw result and input are folded, below a link to the pull request if the result names one,
  and in a window narrower than 50rem each attempt is a block that names its facts.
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

<a name="what-holds-work-back"></a>
## What Holds Work Back

The first section of the overview, which *Bootstrap* has below its plans, says in one sentence
what holds work back now, and since when. It says the first of these that is true:

1. Denden is stopped, since when, with a link to `/stop`.
2. No request is open. It says when the last one ended, with a link to it on the map.
3. Something waits, though other work may run: the cause that holds the most open requests,
   and how long the longest has waited. The other causes follow, one quieter line each. Of two
   that hold as many, the one that has waited longest comes first.
4. Nothing waits, and it says how many requests are at work. If none is, and none has a wait
   with a cause, such as one that has only just become ready, it says that instead.

Each cause links to at most five of its requests on the map, and counts the others. Times are
in whole minutes.

An open request waits if no task of it runs, by a lease that has not ended, and a wait in its
[story](#how-it-went) still goes on. Of several such waits, the one that began first counts.
`internal/pace` decides the cause from the wait and the contract of the task that waits:

| Cause | The wait |
| --- | --- |
| you | for a person |
| a plan's limit, or money | for a budget, with when it can go on if the task knows |
| a free writer | for a worker, to write or repair a change |
| a free reviewer | for a worker, by a model that reviews or judges a change |
| another free worker | any other for a worker |
| GitHub's check | for something outside, by the check of a change |
| the landing | for something outside, to assess or land a change |
| something outside | any other for something outside |

A wait for other tasks of the request is no cause, because those have their own. Nor is a
wait for a worker of less than a minute, since workers look for work every few seconds.

A [held request](design.md#holding-a-request) waits for none of these. It is still open, so the
section does not say that nothing is asked; if every open request is held, it says that only held
requests are open, and how many. One whose step still runs is at work until that ends. The time
for which a request was held, also earlier, is not counted as time lost to any cause, and a
question of a held request is not counted for the suggestion to answer.

If whether Denden is stopped, a history, or the last ended request cannot be read within a
second, the section says only that this is not known now. While Den is updating it is left
out, because the line above the page says that.

A try that only looks whether something is over is no work, also while it runs. A try to publish,
check, assess or land a change that follows one that only looked leaves the request waiting for
its first minute.

Reading the documents into Knowledge and recording who helped are Denden's own upkeep, every few
minutes. They count as no request here.

**Time lost.** *Bootstrap* alone then says what cost time in the last 24 hours, added up over all
requests, so that requests that wait at the same time each count, and the sum can come near the
whole day or pass it. There is one line for each cause, the one that cost the most first, such as
*a free writer: 3 h 20 min in 6 requests, about 33 min each*. The last part is the mean, to the
nearest minute, and is left out with one request.
`internal/pace` counts it from the stories of the requests that were open at any time in those
hours. A moment of a request is lost to a cause if no try of it was running and a wait with that
cause was open; of several, the one that began first counts. A cause under ten minutes has no line.

Below the lines, *Nothing was asked for 1 h 50 min of these 24 hours* says how long no request was
open. This is time of the day and not of requests, so it is not compared with the causes. Under
ten minutes it is not said.

A suggestion follows a fixed rule and no model, and changes nothing by itself. At most one stands
beside the first line, for the cause that cost the most, and one beside the sentence about
nothing asked.

| Beside | If | Suggestion |
| --- | --- | --- |
| a free writer, 2 hours or more | at least 10 percent of the plan that the latest writer used will be [unused at its reset](design.md#plan-readings) | one more writer could have shortened these waits, if the server has room for it |
| you | a question waits now | how many do, with a link to *For you* |
| nothing was asked | no request is open | to ask for something, with a link to what comes next |

The stories of ended requests are kept in memory. A view reads at most ten that are not kept, of
the 1000 that changed last, within a second. While some are missing, the section says how many, as
in *12 requests of the last 24 hours are not read yet*, gives no suggestion, and leaves out how
long nothing was asked. The number has those that could not be read, also open ones, or have no
recorded end, and those left for a later view that are shown to be of the day: by their own times,
or by a request listed after them. If there is no such number, it says *Not all of the last 24
hours is read yet*. If the 1000 do not reach back a day, it says *More than 1000 requests ended in
the last 24 hours, and not all are read*. Times are counted to the last whole minute.

Once the day is whole, what the section says is kept in memory until the minute of its reading is
over, so it can be that much behind, also in the questions that wait. Nothing is kept from someone
who may only read, or shown to them from what was kept.

**How long a change takes.** Below the time lost, *Bootstrap* says how long a change took, such
as *A change took 1 h 5 min from its request to main, the middle of 14. The middle until a
request ended is 50 min, and from then until main 15 min. Middles need not add up.* The middle is
the median.

- **Which changes.** Requests for a change that the [record of who helped](#who-helped) names
  for a landing in the last 24 hours. The record holds only this project. A request whose name
  it does not keep, such as one that a person chose, is not counted, nor is one that is still
  open, or no longer among the 1000 ended requests that changed last. One with no time of
  submission, or a landing before it, is left out and not counted as quick.
- **The two parts.** The first is from the submission to the request's end, the second from then
  until the change was on main: the wait for somebody to read and land it. If the request
  landed it itself, the first ends at the landing and the second is nothing, shown as *under
  1 min*. Each part is the median of its own times, so the two need not add up.
- **An end that is not read.** A request may have ended more than a day before its change
  landed. It counts in the whole time. For its end the page reads its history, of at most ten
  such requests that it has not read already. If there are more, or one cannot be read, an end is
  missing. The page then does not divide the time, since leaving out the longest waits would make
  the second part look short.
- **Not known.** With fewer than three such changes it says how many there were and no middle.
  While the record of who helped or the requests of the day are not all read, it says nothing
  about how long a change took.

<a name="how-it-went"></a>
## How It Went

The page of a request, which is a task that no other task asked for, says right below its
state how it went. It begins with one sentence on the result: that it landed, and as which
commit; that it was left for a person to land, with the pull request if the result names one,
and then the first reason why it did not land by itself and how many more there are; after how
many rounds it stopped, and why; that a proposal was answered with yes, and with how many
steps, or was not approved; that a review gave its findings; for a request that is itself a
question, its answer; that it was cancelled; or that it failed, and why. What this sentence
and the page *Changes* both say of a success is in the same words. While it goes on, the
sentence names what runs now, or says that nothing does. Where the records do not say what
came of it, the sentence says that this is not known.

If a pull request was left for a person and the [record of who helped](#who-helped) names the
request and its commit on `main`, a second sentence says that the change landed later, as which
commit, and by whom if the record says so. The page and the map go by what the server has kept of
the record and never wait for it, so it can take another reading to appear, and whoever may not
see texts is not told.

Of a change that stopped without passing its check, the page then names at most five failed
tests and places in files from the log of that check, and how many more, or says that the log
names none, and links to the run if it is one of this project's at GitHub. *Changes* says only
how many failed tests the log names, and whoever may not see texts is told neither.

Below it there is one line for each step that did something, oldest first, and each leads to
its task:

- what it did, in the words of the world view, and the models that answered, or else GitHub
  or Knowledge if that did it, or the person who answered;
- how many tries it needed, if more than one, and how long they took;
- how long it waited and for what, for each sort of wait that added up to more than a
  minute: other tasks, a worker, a time or something outside such as GitHub's check, a plan
  or money, or a person. Looking again at the same thing is waiting, not another try;
- for a question, what was answered and by whom, if that is recorded;
- that it failed or was cancelled, and why in a word.

What still goes on is said in whole minutes. Steps that only plan or hand on are left out,
and one line says how many. What is not recorded is left out too, and a reader who sees no
texts sees none here. **What happened,** with every change of state, is folded below. The
page of any other task has no such section.

**A question within a request that was answered** is called by its answer, such as *You said:
yes*, here and on the map, in place of the name and of who and what in its line. *You* is an
answer given on Den's pages. One given in another way names who was recorded, such as *ann
said: yes*. A request that is itself a question is then named by what it asks.

**The map's inspector** of the first task shows the same sentence, failures of the check and
lines, above what it says of that task. A line whose task is on the map selects it there and brings it into sight,
and any other leads to the page of its task. The map reads no history, so its lines leave out
each wait and time that only the history records, such as how long a question waited.

## Watching From A Session

A development session can follow the requests of Den from a terminal, and
[cancel one](#cancelling-from-a-watch) on purpose. `denden watch` only
reads the [public API](#watching-denden), of the server that the other commands use
(`DENDEN_SERVER_URL`, or Den). It starts no worker, calls no model, changes nothing on the
server, and runs no longer than its terminal does.

**Start** it in the foreground, and append its lines to a private log, outside any
repository:

```sh
umask 077
denden watch >> ~/den-watch.log
```

It looks every 10 seconds. `-every 30s` takes another interval, from 2 seconds to 5 minutes.
**Stop** it with Ctrl-C. A stopped watch writes no line, so a quiet log does not show that
one is running.

**Which requests.** A root task counts if its name has a form that the request box gives
(`wish-…`) or a comment on GitHub (`ask-NUMBER`), or is a step of such a proposal
(`…-step-N`), which is a request of its own. Anyone can submit under such a name, so it does
not show who asked.

**Read the log** with `tail -f ~/den-watch.log`. Each line is JSON, with `at`, when this
machine observed it, and `event`:

- **`request`** is a request seen for the first time, or one whose `state`, `wait` or `task`
  differs from its last line. `root` is its root task and `state` that task's state. `task`
  is the task that the line is about, where one is known. An unchanged request has no new line.
- **`wait`** is that of the task on which the request waits most directly, in the order in
  which `/denden status` ranks them. A line without it has a running `task`, has ended, or
  has no known reason. The waits, the most direct first:
  - `owner`: a person has to decide or answer.
  - `plan_timer`: a plan wait, until a time or for another plan. Another plan may take the
    task earlier.
  - `timer`: a postponement until a time.
  - `queued`: ready, and not yet taken.
  - `monthly_budget` or `budget`: the month's budget or the request's cap has too little left.
  - `other_server`: only a server with another version of a contract can go on.

  A running task comes before all of these: while one holds its lease, the line has its
  `task` and no `wait`. One whose lease has expired comes after `queued`.
- **A failure** is `"state":"failed"`, with the task that caused it, or else the root. No
  wait is a failure.
- **`disconnected`** and **`recovered`**: the server could not be read, and then could again.
- **`partial`** and **`covered`**: from a `partial` line until the next `covered` or
  `partial`, the looks leave something out, as its `reasons` say. `open_list_full`: more
  than 100 root tasks of any kind are unfinished, and only those that changed last are
  listed. `requests_unread`: more than 20 requests had to be read, or one could not be.
  `not_looked_at` says how many of those that had to be read were not at this look, and a new
  `partial` line follows when that number changes. A look reads first those not tried for
  longest, so each has its turn within a few looks. It does not count what
  `open_list_full` leaves out.
- **`gap`**: the 50 root tasks that ended last are all others than at the look before, so
  some may have ended unseen.

**What it can miss.** It compares looks, so it does not see every transition between two of
them. At its start, of what has ended it sees only what is among those 50 root tasks of any
kind. That a request has no newer line never means that it is complete.

**Inspect** the task that a line names with `denden task ID`, and `denden questions` for what
waits for a person. Unlike the log, they show inputs, outcomes and explanations. The lines
of a watch hold only the fields above: no request text, error, server address, input or
result.

### Cancelling From A Watch

`denden watch-cancel ROOT STATE CATEGORY` records a deliberate cancellation beside what was
observed. `ROOT` is the `root` of a line and `STATE` its `state`, quoted if it is
`"handed off"`. `CATEGORY` is `wrong-scope`, `repeated-failure`, or `no-longer-wanted`. For
example, watch, inspect, and then cancel:

```sh
umask 077
denden watch >> ~/den-watch.log                 # In one terminal.
tail -n 5 ~/den-watch.log                       # In another.
denden task ask-12
denden watch-cancel ask-12 running repeated-failure >> ~/den-watch.log
```

It reads the root again and refuses, with a `cancel_refused` line that says `why`, a child
(`not_a_root`), a root whose name is of no form that the watch [shows](#watching-from-a-session)
(`not_a_request`), a root that is `missing`, `unread` or `ended`, an `unknown_state`, and a
`changed_state`. In a `cancel_refused` line, a `root` that is not a short name of such a
form is quoted in ASCII, and cut after 100 bytes, which `...` marks. Otherwise it writes these lines, and asks Den once to cancel that root and
everything below it, as `denden cancel` does:

- **`cancel_intent`**, before it asks. If this line cannot be written, it does not ask. `call`
  is a random ID, which the reason that Den records holds too.
- **`cancel_reply`**: `reply` is `received`, with the `state` that Den answered, or `unknown`
  if the answer was lost or was an error.
- **`cancel_observed`**: the `state` of the root when it is read once more, or `unknown`.

A `cancelled` state has `cancelled_by`. It is `this_call` only if the task's record holds the
`call`, and else `not_shown`. The command succeeds only with `this_call`. Otherwise it says
why on standard error. It never tries again, so read the task before you do anything.

**A reread is not a lock.** The task can change or end between the read and the arrival of
the cancellation. Only an end leaves it as it is. A task whose state has merely changed, such
as from ready to running, is still cancelled with everything below it, whatever `STATE` said.
The check is of the state alone, not of what happens below the root. A cancellation whose reply
was lost may still be on its way, so a
root that is read as running can be cancelled after. A worker learns of it only when it next
asks to keep its lease, so work, spending or an effect outside Den may already be under way,
and is not undone.

It cancels only when somebody runs it: no rule of the watch does. It answers no decision,
raises no cap, and starts no replacement. It needs no permission of its own, and does not
limit who may use `denden cancel`.

**The log is yours.** It is a file on this machine. Nothing rotates, expires or uploads it, so
delete it when you no longer need it. `umask 077` keeps a new file from other users, and does
not change one that exists. A written line was handed to the system, not forced to disk, so
a crash of the machine can lose it. A full disk can leave part of a line. Anyone who can write
the file can change it, so it is no audit record. It holds task IDs, which whoever submitted a
task chose. Den's history of the task stays the record of what happened.

## What Waits Outside Den

*For you* also shows, below the open decisions, what only the owner can do and does outside
Den. It reads the section *What Waits For Me* of `docs/standing.md` and keeps no list of
its own.

- **Form.** The section is empty, or a list and nothing else. It holds only what needs the owner
  now, and an entry leaves it as soon as that is done or answered. Each begins with a short title in
  bold that says what to do, and goes on in indented lines. A test reads the real file, so GitHub's check fails
  if the section is missing or in another form.
- **What is shown.** Nothing, if the section is empty. Otherwise the titles in their order. Each opens for the rest, with links as plain
  text, also without JavaScript. Below stand the revision of `main` and when it was recorded.
- **Quiet.** These are no decisions. They are not counted in the tab's title, in the world or
  in an alert, and have no color of a warning.
- **Source.** It is read as the [goal](#how-are-we-doing) is: from a checked edition of the
  synced project documents, kept in memory until there is a newer one, and not shown to who
  only reads.
- **Failures.** If the section is missing or in another form, or the documents cannot
  be read within two seconds, one line says so, and the decisions are shown as usual.

## How Are We Doing?

The tab *Bootstrap*, which links to *Changes* and to the overview, is a read-only view of the bootstrap goal, narrow enough
for a phone. It asks whether Denden can develop itself without a session: with its owner, and
without a development agent. From top to bottom it has the plans, as on the overview; a picture
of what the [record of who helped](#who-helped) says, with the strict count; the rest of what
this section describes, folded; and then what improved, the weekly pace and the list of
changes, as on *Changes*. What a reader opened stays open when the page is read again.
*Changes* itself reads none of the plans, the record, the principles, what happens now, what
comes next or the goal. No sign of the roadmap is marked as met, and each still reads *Not
measured yet*.
After the time until a window resets, the plans say about how much of the whole plan will be
unused or short of where Denden stops by then, or *just enough*, unless that is not known or the
reading is too old to choose by. A window that has reached the percent where Denden stops says
*used up until then* in place of that.

- **The picture** has three rows over the same days, **Worded**, **Written** and **Landed**: the
  last 14 days up to the latest recorded landing, the latest at the right, and none before the
  record's first change. Each day has a bar in each row, as high as the changes that landed on
  it, on one scale for all rows. Its parts are **filled** for the changes whose step was done
  without a development session, **hatched** where the record does not know, and **outlined**
  where a session did it, or a person did a step that the row asks of Denden. *Worded* means
  that a person or Denden worded the request, and no session did; *Written*, that Denden wrote
  every commit; *Landed*, that Denden landed it. Each is judged by itself. A recorded landing by
  an actor not known is outlined under *Landed*, because Denden lands only with a task of its own,
  which the record would have found. A change for which the record names no request, with at least
  one commit and every one by a development agent, is outlined under *Worded*, because a session
  made it of its own accord. Each row is headed by its share of the last 7 days and the number of
  changes behind it. Who reviewed a change is not in the record. A screen reader is told each
  bar's day, row and three numbers. The server draws it, and it needs no script.

- **The measure** is strict. A landed change needed no development agent only if the record
  shows that Denden wrote every commit and landed it, and that a person worded the request.
  A step of a proposal is worded by Denden, and then whoever asked for the proposal counts too.
  Unknown counts as help by an agent, also what the record leaves out. Who answered a
  proposal does not count.
- **Numbers.** Of the changes recorded as landed in the last 7 days, how many Denden wrote and
  landed by itself, for a request in a person's words, which is the strict measure, with the
  share, and how many of the others count so only because something is unknown. What held
  those back (the wording, a commit or the landing) has each of its pull requests behind it.
  A change can count in several. Beside them are the requests that a person worded, and the
  proposals that a person answered where the record says so.
- **Days without an agent's help on a landed change:** the whole days between the last change that did not meet the strict measure and the latest recorded landing, and the longest such interval since the first recorded landing. Time after the latest landing is unknown, not evidence of inactivity.
  This is not the roadmap's stretch of seven days with five releases, which also ends when an
  agent helps a request that never lands. Releases are not counted here.
- **Below the picture** stands the strict count of the last 7 days in one line, and the days
  without an agent's help in another. How the count works, what held changes back, what a person
  did and how far the record reaches are each folded under one line. Nothing after the day of
  the reading is counted.
- **The record** is read from Knowledge only, at most 100 versions that are new to the server
  for each page, within a second. Each landing is judged once, when its version is read, and
  kept in memory; of one older than a week, only its time, the judgement and how each of its
  three steps stands. While older ones
  are missing, including when the read deadline cuts a batch short, all figures are marked partial and a reload reads on. Once complete, the board is reused until the version or UTC day changes. It also says how far on main the
  record reaches and when it was last brought up to date. Without a record, or if one of the
  versions to be read cannot be, it says so, and the rest of the page is still shown.
- **Five principles of operation** stand below the record, in the order of the
  [table of design reviews](design-reviews.md#principles-of-operation). The page says that they
  are signs beside the main count, seven days and five releases without a development agent,
  and that none is a condition for it. Each line has one number of the last 7 days and what it
  means, and opens for how it is counted. A number is only counted from records.
  - Only *Scalability* can be counted. For each attempt that drew on a plan and began in the
    last 7 days it takes the time since its task last became ready, and the time that it ran,
    and shows the median of each with the number of attempts. One that still runs counts with
    the time until the reading. A wait for a plan or a budget after the task became ready
    counts as waiting too.
  - An attempt that went on after a pause or a retry is left out, and the opened line says how
    many. The history makes such a task ready when the pause begins, and does not say when it
    ended.
  - It reads nothing more for this: it counts the requests whose tasks and history the page
    has read for its other parts. If not all requests of the 7 days were among them, the line
    says that it is counted from a part. Below 5 attempts it says *Too few to say*.
  - The other four say *Not measured yet*.
  - In the opened line stands, apart and marked as such, a **judgment by a model**, with its
    date and who made it. The page asks no model. It is read, as the goal is, from the section
    *Judgment Of The Principles* of `docs/design-reviews.md`: one line in italics with the
    date, and below it a list whose entries begin with each principle in bold. If it is missing
    or in another form, one line says so and the numbers stay. A test reads the real document.
- **What is happening now** stands below the principles, with the names and states of the world.
  - A line for each open request says that it waits for you and what it asks, that it is
    running and at what, or which task it waits at and why, such as *postponed* or *held up*.
    Those that wait for you come first, then those that run. At most seven have a line, and
    the page says how many more there are. If nothing runs, one sentence says so.
  - Below are those that **ended in the last 24 hours**, the latest first: landed, left for a
    person to land, a proposal answered with yes, ended well without a change, or ended
    without a result, with the reason. Only the ten ended requests that changed last are read,
    as on the world, so the page says when that may not reach back 24 hours.
  - A line leads to its request in the list of changes below, or else to its task's page.
  - It has a second of its own. A tree or history that cannot be read takes away only what it
    would have said, here and in the list, and each is read once for both. The rows of the list
    share a second for their trees and histories, so a scheduler that does not answer is
    waited for once, not once for each row.
  - All parts of the page together wait at most 4 seconds, as an open page calls its facts
    old after 5. The plans, the rows, the record, this and the project documents each have a
    second at most. As on the overview, the page is not shown if the plans cannot be read.
- **What comes next, and why** stands below that. It is read from the section *What Comes First*
  of `docs/standing.md`, and the page keeps no list of its own.
  - The section holds one numbered list, among any other text. Each entry begins with a short
    title in bold, goes on with the reason, and continues in indented lines.
  - The titles are shown in their order, and each opens on a tap for its reason, also without
    JavaScript. Links are plain text. Under them stand the revision of main and the time when
    that was read.
  - The document is read as the goal is: only a checked edition, kept until there is a newer
    one, and they share one wait of a second with the judgment. If the section is missing or in another form, the
    page says so, shows nothing of it, and keeps the rest.
  - A test reads the real document and fails if the section is missing or in another form.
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
- **Failures.** If the documents are not synced, cannot be read within a second, or
  hold a roadmap over 256 KiB, the section says so, and the list of changes is still shown.
  A version that was read is kept in memory and used again until there is a newer one.

### Who Helped

Denden records who helped with each change on `main`, to show how much of its work it
does without a development agent, [on the tab *Bootstrap*](#how-are-we-doing). The publisher looks every
15 minutes and, if `main` has moved, asks for a `RecordHelp` task.

- **The record.** `project/davecarr1024/denden/help` in Knowledge. Each version holds what one
  task added: for each pull request that landed, its number, its commit on `main`, when
  GitHub says it was merged, and its helps. It holds no text of a request, comment or commit.
- **Progress.** The first record begins after a fixed commit, the one on `main` before the first
  change that Denden wrote, on 28 December 2026. Each later one goes on from there, about 50
  commits of `main`'s first-parent line at a time, so a long backlog takes one look for each 50. It goes on past 50 until the commit where it ends
  contains the one where the last record ended, so that nothing is recorded twice. If two
  tasks go on from the same version, the first one records, and the other ends well without.
- **Landed** is Denden if a `LandChange` task succeeded with that commit, and otherwise
  unknown: GitHub shows the same account for the owner and for an agent.
- **Wrote** is Denden for a commit that was published for a `DevelopChange` of that pull
  request. A commit that Denden did not publish is a development agent's if it has a
  `Claude-Session` line or a `Co-Authored-By` line that names a model. Any other is unknown,
  also one in Denden's name whose request is too old to be read. A commit that is in several
  pull requests of one look counts for the smallest, so that one which only merges others
  does not count their commits again.
- **Worded** is a person for a request from the box (`wish-`). For one from GitHub (`ask-`)
  it is an agent if the comment, never edited, ends with "Generated by [Claude Code]". A
  step of a proposal is worded by Denden, and the request for the proposal is judged the same
  way. Anything else is unknown, such as a task whose name a person chose. This goes by the
  name alone, and anyone who may submit a task can submit under such a name.
- **Answered a proposal** is always unknown. Nothing that the record may go by says who did.
- **How far it looks.** Only tasks of requests that changed within the 14 days before the
  landing, or since, and were made before it, are read. What they do not show is unknown.
- **Waiting.** While a `LandChange` task for the pull request has not ended, or GitHub does
  not yet show it as merged, the task waits.

A record is not judged again. The fake GitHub of the tests stands in for the real one, so
how GitHub lists and marks what was merged has not been tried there.

## What Improved

Below the goals, *Changes* lists what Denden wrote for its own project and ended with a pull
request. This part and *Weekly pace* are folded on every screen: the line that opens the first
says how many changes it lists, and that of the second how many Denden landed this week. The
list is by the day in UTC on which Denden landed it, the newest first. Each pull request is
listed once, under its title if that was read, and links to the page of its request. Open and
failed requests are in the list of changes only.

- **Landed by Denden,** or **left for a person to land.** Den does not record whether the
  person did, so such a change has no day.
- **Coverage.** The day and the title are read only of the ten requests that ended last, with
  what the list reads for their time and cost. Others stand under *Without a day*. Only
  requests among the 200 that changed last are read, and work that a session did outside
  Den's records is missing. If there are more requests than those 200, a line below the part
  says that older changes are not listed. Landing on `main` is no verified deployment.
- **Weekly pace.** Below the days, the last eight weeks, Monday to Sunday in UTC, the newest
  first, count the same changes: landed by Denden, and left for a person to land. A change
  with no day of landing counts in the week its request ended, if that is among the ten that
  ended last. Otherwise it counts in no week, and the page says how many do.
  - A week is **incomplete** if requests other than those ten may have ended in it.
  - **Tokens,** input plus output, are what the model attempts of those ten requests used
    together, of any project, with the number of requests that had such attempts. *At least*
    means that a count is missing, and *not known* that nothing was counted. A count of zero
    is taken as missing.

## What Denden Learned Lately

*Knowledge* begins with what the stored versions of the project documents show as new, each
compared with the one checked against `main` before it. Nothing is recorded for this, and no
model is asked.

- A change of `AGENTS.md` or `.denden/project.json` is a **changed rule**.
- A change of `docs/design-reviews.md` or of a `docs/retrospective` document is a **finding
  from a review**.
- A section that is new in the design or in this document is **what Denden does**: what the
  documents describe, and not proof that it works. A section that keeps its name is not new,
  also when it moves from one of the two to the other.

**A line says what is new,** in the words of the document: the first sentence that the version
before does not have, without Markdown marks, cut at a word after about 160 characters. An item,
a row of a table or a block of code is read the same way, and a new heading with no new text is
told by its words. A sentence of one or two words is told together with what follows it in its
paragraph or item, and in text that was taken out only with what was taken out too. Below, in small, stand the kind and the heading, with how many more sections
of that document changed.

- **A setting** of `.denden/project.json` is told by its name, with the old and the new value,
  such as *planning, daily: from 1 to 3*. A list is told by what was added and taken out. An
  entry that is a group of settings is told by its `name`, `title` or `effect` in quotation
  marks. Entries with none of these, or too long, are counted, as in *approval: 3 entries
  added*. A value longer than about 60 characters is not shown. A file that is no valid JSON is
  compared line by line.
- **Text that was only taken out** is told as *Taken out:* with the first sentence that is gone,
  also where another copy of it stays.
- **Text that only moved** below another heading, or now stands once more, is told as
  *Now here:* with its first sentence. A design or watching section is not told so.
- A change of nothing but order or layout says that.

Each version gives one line for each such document, the newest first, under the day in UTC on
which the version was recorded. Lines that would read the same, also opened and in what they
leave out, are one, with the later day. The
ten latest are shown, and the others are folded. A line opens in place, with the other headings,
the new or removed text up to the end of a sentence or an item, and links to the stored version
and its commit. Where something is left out, it says *The rest is in the stored version*, with a
link. It leads to the version before if all that is left out is there, and else to the new one.
A single sentence too long to show is cut at a word.
An opened text does not end in a colon: it ends before that sentence, since what it leads to is
not shown.

A page compares only a few pairs of versions that are new to the server, so older lines arrive
over some readings, and the page says so until then. A version whose check against `main` has
not ended has its check asked for again by a later page, and the version after it is compared
only then. A version that cannot be read, or that Denden has no record of checking, is left out,
and the page says so. One that cannot be read is tried again by each page. What was read of a
version that waits to be compared is kept in memory, so it is not read again meanwhile. A reader
sees none of these lines.

**Lessons** from single repairs are not among these lines. Below them the page says how many are
kept, or that none is yet, and links to the [list on Bootstrap](#lessons-from-repairs). It is
not recorded which work used a version of the documents.

**What keeps going wrong** follows. Each choice of next work is told what failed the same way in
several requests. The page shows what the latest choice with such a record was told, and when
that choice was made. If it was told of nothing, the page says so, and shows nothing that an
earlier choice was told. A choice of the contract's first version without findings has no such
record and is passed over.

- Each line says what went wrong, in how many requests, and whether that choice took it up. A
  choice that has not ended, or ended without picking anything, is said so.
- Links lead to the choice and, if there is one, to the change that it led to.
- The page does not say that a repair helped, because no record says so. A choice is not told of
  everything: one that waits for a repair to be landed, or that repairs gave up on, is left out,
  as are those beyond the first five.
- Only the latest 100 choices and their changes are looked through. If none of them has such a
  record, the page says so. A reader sees none of this section.

The table of all items is below, folded under *The stored record*. All of this waits a second in
all for what it reads besides that table's items.

## Lessons From Repairs

*Bootstrap* folds under one line, below *Weekly pace*, what was learned from repaired check
failures, who used it, and whether repairs became rarer. It is read from the lessons in
Knowledge and the recorded tasks. No model is asked, and looking changes nothing.

**The list** has each lesson, the one learned last first: the file, the tests, the commit that
passed after the repair with a link to its task, how often it was learned, and the requests
whose writers were given any version of it. A lesson is no longer given if it was not learned
again for 90 days, or its file is gone. The server has no list of the files on `main`, so it
knows a file is gone only from a change that Denden landed itself and that deleted or renamed
it.

**Two numbers** count requests for a change, each once, as a share with its count: those that
needed a repair round after a failed check, and those that ended without a pull request.
Cancelled and running requests are left out.
A round that only repairs a conflict with `main` does not count as one after a failed check.

- **Before** is the last 30 such requests that ended before the first lesson was kept.
- **After** is those that started after it. Under 30 of them, the page says *Too few to say*,
  with the count. It also says how many of them got a lesson. Requests with a lesson are never
  compared with those without, because they touch different files.
- One request is about 3 points at 30. Look again at 60. The lessons should be taken out if at
  60 the repair share is not at least 10 points lower, or the share without a pull request is
  higher. Other changes to Den in the same time can move these numbers.

A view reads only so many requests that the server has not read before, among the 1,000 that
ended and changed last, within a second. Until all that is needed is read, or if something
cannot be read, the page says that the figures are partial. If the first lesson's time or the
requests cannot be read, it gives no numbers. If Knowledge cannot be reached, this part says
so and the rest of the page shows. A reader gets the counts, shares, states and item names,
and no file paths, test names or words of requests. For them a file that is gone is not told.

## Phone Alerts

[For you](#watching-denden) can have this device alerted when a decision is ready. It takes
Chrome on Android, and Den under its public name over `https`, with
[private access](hosting.md) connected. [How alerts work](design.md#alerts) is in the design.
The list and the answers need neither alerts nor JavaScript, except a yes that needs your
passkey: that needs JavaScript.

- **Tap a decision or trouble alert.** Den brings its page forward if it is open. Otherwise
  it uses the Den window you used last; Back returns to the page you left. If that page cannot
  leave safely, or is visible and does not answer within a second, Den asks your other
  windows. If there is no window that can, a new one opens. A sleeping window wakes first. If
  it then cannot keep your text, it stays put and shows a link to open the notification
  separately. If the alert stays after the tap,
  Den could not tell that the page received it: tap it again. A tap never sends what you
  typed.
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
4. Check that the alert says *Decide:* and the title of the question, or *Fix:* for the card
   of a trouble case, or only *Den needs a decision* if the [title is not
   sent](design.md#alerts), and that it has no answer buttons. For a question that needs your
   signed yes, the alert says *Review:* in place of *Decide:*.
5. With private access still connected, tap the alert.
6. Check that the page shows that decision's question, and that it is still unanswered.

Record the date, the phone's Android and Chrome versions, and what was seen.

| Date | Seen | Not known |
| --- | --- | --- |
| 2026-12-29 | A proposal was ready at 11:41:28 UTC. The alert was on the phone in the minute from 11:43, said only *Den needs a decision*, and had no answer buttons. Chrome adds *Unsubscribe* itself. The page of that decision was open in the same minute, with no answer on the part that was seen | The versions of Android and Chrome, whether other Den tabs were closed, when Den sent the alert and when it arrived, and what opened the page |

## Trouble

**For you has what is wrong and needs you,** between what waits for an answer and what is to
be done outside Den: each open case that needs the owner, with what you can do and the same
**Give me a card** button or link to its card as on the page Trouble. One line says how many other cases Denden handles
itself, and links to that page. If Denden did not look lately, or what it found cannot be
read, For you says that this is not known.

The **Trouble** page lists what Denden [notices to be wrong](design.md#noticing-trouble),
each case with a link to a task that shows it, if it is about one. It is the detailed view of
everything. First, under **Needs you**, are the cases that
[need the owner](design.md#noticing-trouble), each with what you can do. Then come those that are
**Denden's to handle**. A heading with nothing under it is left out. Only what is still wrong is
listed there, and only what needs you is counted in the bar. Below, **Over since, from the last
day** is closed until you open it, and holds what has been made up for since, with a link to each
task and no button. If Denden could not look lately, it says since when, and never that nothing is
wrong. Who only reads sees neither the titles nor what to do, and gets no button for a card.

A case that needs you and has no card has the button **Give me a card**. A case that is
Denden's to handle asks nothing of you, so its button is folded away under **Decide this
yourself**: Denden prepares a question with choices, and you answer it under **For you**. What
you opened stays open while the page reads itself again. A case that has a card links to it, with
no fold. A phone with [alerts](#phone-alerts) on shows *Something is wrong in Den* once
for each case [that you can act on](design.md#noticing-trouble). It is the alert of the case's
card under **For you**, where you answer it. Press **Give me a card** on such a case that has none.
