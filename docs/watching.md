# Watching Denden

The server also serves web pages, in light colors, which are a client of the public API.
Whatever glows or moves on them stands for something recorded.

<a name="on-every-page"></a>
## On Every Page

<a name="the-bar-and-the-tabs"></a>
### The Bar And The Tabs

**On a phone,** which is a window up to 49.99rem wide or up to 30rem high, the top of every
page is one slim bar, also on the page that stops Denden and on **Who did what**. A wider and
higher window shows the name, what needs you, the tabs and the box of a request instead,
except over the map of the world, which fills its window below this bar.

**The tabs** are *World*, *For you*, [*Project*](#the-plan), *Bootstrap*, *Knowledge* and *Execution*. A tab's page
leads by one line to each other page of its tab: *Bootstrap* to *Changes* and the overview,
*Execution* to *Tasks*, *Knowledge* to *Views* and *For you* to *Trouble*.

- **The bar** has the sign of Denden, which leads to the first page, the name of the page, a
  button for the menu, and one for a request, which shows that the box holds text.
- **The menu** holds the tabs, the time of the reading on a page that is kept current, and the
  name of the running copy. Escape, a tap beside it, its button and, with scripts on, going
  back close the menu or the box.
- **What needs you** shows in the header at every size, also in the closed bar: how many
  questions wait for a person, which leads to For you, and how many open cases of
  [Trouble](#trouble) need the owner, which leads to their place there. Where nothing waits
  there is no sign. One that cannot be read says that it
  is not known, as Trouble does if Denden did not look lately and has no case that needs them. Cases
  from a look that is not recent are marked as perhaps out of date. On the page that stops Denden
  and **Who did what**, it is as it was when the page was loaded. In the bar, old facts show
  too.
- **While Den is updating,** every page but **Who did what** says so under the bar.
- **It gives way.** It leaves while the page scrolls down, and returns at a move up, at the
  top, when something in it gets the focus, and when what needs you changes. It stays while
  the menu or the box is open.

Without JavaScript the menu and the box still open, and the bar stays.

Code: `internal/pages`, `internal/pages/pages.html`, `internal/pages/static/bar.js`.

<a name="stopping-denden"></a>
### Stopping Denden

**In the lower right corner** of every page but the one that stops Denden, a small control says
**Working**, **Stopped** or **Not known**, the last also while the facts of the page are old.
While it says Working, a tap and then **Stop** in its panel stop Denden; otherwise, without
JavaScript, and on **Who did what**, which may not ask, it is a link to the page Stop, where
only the owner starts Denden again. For who may only read, it says the same and is always that
link.

<a name="asking-for-something"></a>
### Asking For Something

**A request** can be written at the top of every page, and Denden makes a
[proposal](design.md#proposals) from it. Once the box is in
use, it says that what is written can become public on GitHub, and that sending it lets its
proposal count up to 2 dollars. It takes 1333 characters, and a browser cuts a longer
paste without a word. **The page goes along** with a request, and the box says so before it is
sent: which page of Den it is, the task, decision or item that the
page's address names, and the short name of a task or decision, if that can be read. Over the
map of the world it is the page alone, not what is selected there. The server keeps nothing
else of the address. It is context for whoever
drafts the proposal, gives no permission, and is as private as the request's own words.
The same text sent again from another page starts no second proposal, and the first page
stands. Once it is taken, For you says so and links to
where it is prepared. While it is prepared, For you shows how it begins. If that fails or is
cancelled, also after its proposal was drafted, For you shows it under Failed or cancelled
requests, with its outcome, as long as it is among the requests that the page reads. **A request
whose [question expired](design.md#proposals)** is listed there with **Send again**, so you need
not type it anew. That sends its full text and the page context recorded with it, as a new request
at the server's current commit, with the same cap of 2 dollars. Sending it twice starts one. The old
request stays cancelled, its question stays unanswered, and nothing is approved or changed by
sending. Once sent, the old one leaves the list. Only who may act sees it, on a server that takes
requests. A request cancelled for another reason has no such button. Sending needs no script, and going back in the browser
does not empty the box. With scripts on, a half-written request is kept in the tab, also over a
reload and on other pages. One that was sent and not confirmed is kept too, so that sending the
same text again starts no second proposal. Both are forgotten once a page says that it was
taken. A browser that refuses storage, or closing the tab, loses them. The page that stops
Denden and **Who did what** have the box too, but they neither show nor keep what the tab holds. A server that does
not know which commit it was built from shows no box.

<a name="the-first-page-and-the-overview"></a>
## The First Page And The Overview

**The first page,** at `/`, is the world, described below, and the name in the header leads
there. It stays at `/world` too, so that links and bookmarks go on working. Either address may
name a task, as in `/world?id=…`.

- **The overview,** at `/overview`, which *Bootstrap* links to, first says [what holds work back
  now](#what-holds-work-back). Then come counts, of which those of tasks and money are about the
  open requests. Below, it shows what waits for a person, the open requests with what they spent
  and may spend, [how much of each plan is used](design.md#plan-readings), and the ten requests
  that ended last. A count of knowledge items or stored views that cannot be had in time reads
  *not available*.

<a name="for-you"></a>
## For You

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
  With scripts on, a changed page cannot replace a draft. If sending or the
  redirect fails, the answer stays in the form on this tab. Check the decision
  in the new tab offered before trying again.
  With scripts on, the text typed there, and nothing else, is also kept in the tab, under its
  decision. It comes back if the tab shows that decision again with an
  empty text field, such as after a reload, and it is never sent by itself. It is forgotten
  once the answer is confirmed, or once the tab sees that the decision no longer waits.
  If the browser cannot keep an edit, such as when storage is full, no older text comes back
  in its place. Closing the tab, or a browser that refuses storage, can still lose it.
  Below the open decisions, [what waits outside Den](#what-waits-outside-den) is listed.

Code: `internal/pages/needs.go`, `internal/pages/decisions.go`, `internal/pages/decisions.html`.

<a name="holding-and-stopping-a-request"></a>
## Holding And Stopping A Request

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
- **A request that waits for you, or is in trouble,** stands out on the world by its whole cell:
  a stronger outline, in the color of questions or of what is wrong, and *Waits for you* or
  *In trouble* beside its name, which leads to *For you* or to [Trouble](#trouble). It waits for
  you while a question of it does. It is in trouble while an open case of Trouble names one of
  its tasks, and the inspector of each of its tasks then begins with the title of the case, after
  any line on the plan. With both, the cell says *Waits for you* and the inspector says both. If Denden cannot read what is
  wrong, or did not look lately, no cell is marked as in trouble, and the line above the map says,
  in place of all is well, that it is not known whether anything is in trouble.

Code: `internal/pages/steer.go`, `internal/pages/held.go`.

<a name="the-world"></a>
## The World

- **The world** draws what is live among the requests of the overview as a map. A request
  fades as a whole, and not part by part. While it goes on, all its recorded tasks stay at full
  strength: those that ended, run, wait, or are blocked.
  No task that is planned and not yet submitted is shown: of the plan, the map has only the
  [branches of the project](#how-the-map-is-arranged). When the request itself has ended, all
  of it fades together for 60 seconds, and then it is gone. A wait,
  an expired lease or a handoff is no end.
  Each shown request is a region, and each of its tasks a shape that differs for each sign,
  with its state in words. One that is held up is hollow. Lines join only what is shown.

Code: `internal/pages/live.go`, `internal/pages/world.html`, `internal/pages/static/world.js`.

<a name="the-maps-window-bar-and-summary"></a>
### The Map's Window, Bar And Summary

  **The map fills the window** while it is shown and scripts are on, and the
  page under it never scrolls, and pulling down on it does not load the page again. One panel is
  open at a time: the inspector, the legend, the menu or the box of a request. Going back
  closes it. A box that somebody writes in when the map comes opens as that panel.
  In place of the page's name, **the bar over the map** says how many tasks run, in how many
  requests one failed, and how many questions wait, first saying that the facts are old or
  the reading incomplete. It leads to a task that failed, else to For you, else to the
  overview.
  **At a glance,** one line, which a screen reader still hears above the map, says how many requests are being worked on, which
  is that a task of theirs runs, how many wait with nothing running and no question, in how
  many requests on the map a task failed, and how many questions wait for a person. Only with
  no such wait, failure or question does it say that all is well. A failure that has left the
  map is not counted. A reading that is loading, old, or incomplete says that instead, and an
  incomplete one says why. Where it is not known whether anything is in trouble, a map that
  fills the window also says so in a few small words in its upper right corner.

Code: `internal/pages/short.go`, `internal/pages/world.html`, `internal/pages/static/world.js`.

<a name="names-questions-and-marks"></a>
### Names, Questions And Marks

  **Names are words.** A request is named by the title of its change once one is written, else
  by the first line of its text, else by what its task does. A step of a proposal keeps the
  title of the step. A request that is only a review is named *Review:* and the first line of
  the message of its newest commit, or, of several, such as *Review of 3 commits:* and that
  line. Until the review is prepared, and if the reading has no such message, it is *Review
  of* and the first 7 characters of its head. A long name is cut. A task is named by what it
  does, such as *Writing the change*. Task identifiers are in the inspector, not on the map,
  and where two names are the same, a screen reader is told them too.
  **What goes on comes first.** Requests that have not ended decide how closely the map draws
  its shapes, and those that ended have the smallest size. They stand below, or, with the
  body of the project, in the room that is left around it.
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
  that the step returned: a written change by its title, its first sentences of reasons, its
  files and lines; a repair by the failed check, the conflict with `main` or the findings that it
  was for and the files that it changed; a change brought up to `main` by the commit and whether its added and
  removed lines or else a file's mode or the like differ, and either of the two says so where it could not compare; a publication by its commit; a prepared review or a read rule by what it holds
  ready; a step that handed off by what its last step came to, if that one has words; a review
  by how many findings it has and the first three, each
  with its weight, file and first sentence; GitHub's check by its verdict and the first failure;
  an assessment, a choice, an answer or a landing with its reason in one sentence; the daily look
  at the design by how many findings it has and the first in one sentence. Of any other
  value it says only that there is a result. One line below says what the step was given: the
  finding, request, commit or question in its first words, of several findings how many and the
  first, and up to three documents, linked if they are Knowledge items. A first sentence that is very long is cut at a word.
  *Nothing running* is said only by a fresh and complete reading with no request that goes
  on or ended within 60 seconds. The map says that it may be incomplete where the ten requests
  that ended last, the only ones read, may not reach back 60 seconds, or a history cannot be read.
  **Why nothing runs** stands below it then, so that idle never looks like stuck: what ended
  last, with what came of it and how long ago; why nothing follows, which is that Denden is
  stopped, else that a plan of the writers is used up and when it resets, else that no request
  is open; how many changes Denden started by itself in 24 hours, whether its last
  choice picked something, and when it may start the next; and, to whoever can send a request,
  that work begins at the box at the top of the page. What cannot be read is left out, and if it
  cannot be read whether Denden is stopped, no reason is given. Three or more changes are counted
  by what the last choice was told was open, and by which changes left for a person are newer
  than it. The page says that they waited for a person at that choice, or, if some are newer,
  only that they were left for one. When it may start the next is left out while Denden is or may
  be stopped, while a plan of the writers is used up, and where what cannot be read may hide that
  three wait. Where the page would say when it may start the next, and the model plans are
  [heading to run out](design.md#choosing-what-comes-next), it says instead that Denden's own
  work waits for that reason, and that a request still starts.

Code: `internal/pages/names.go`, `internal/pages/came.go`, `internal/pages/stands.go`, `internal/pages/idle.go`, `internal/pages/static/world.js`.

<a name="knowledge-and-things-outside-denden"></a>
### Knowledge And Things Outside Denden

  A knowledge version has a shape too, once in each request, if it is among the first 20
  shapes of versions and of things outside Denden that the request's shown tasks name, in the
  order in which those tasks were submitted.
  The request's name says how many others are left out. Those have no shape and no lines.
  A task stored a version if its contract permits storing knowledge and its value
  names the version, although it may have found it stored already. A server that does
  not know the task's version of the contract cannot tell, and shows nothing as stored
  by it. A task was given a version if its complete input names it.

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

Code: `internal/pages/known.go`, `internal/pages/things.go`, `internal/pages/static/world.js`.

<a name="lines-and-the-inspector"></a>
### Lines And The Inspector

  Lines differ for a submitted child, an input from a sibling, a handoff, a reused
  view, and knowledge that a task stored or was given. A pulse runs along a line once, only for
  a change seen between two fresh readings: a new child, a handoff, an input that became
  complete, a reused view, or knowledge stored or given.
  With less motion, what changed is marked instead. **The inspector** opens after a click
  or tap on a shape or line and shows its record. It says which implementation works or worked
  on a task, and leaves out the worker's ID; a person is named. Its button, Escape, going back, a click on empty space, and
  on a phone a pull downwards on its head close it. The shape of a question leads to For you
  instead. The map selects a question by itself when the address names nothing else, and a line
  or the inspector can lead to one. The inspector then says what it holds up, also what is not
  on the map. When what is selected leaves the map, the inspector is cleared. The legend opens
  from a button in a corner of the map.

Code: `internal/pages/live.go`, `internal/pages/static/world.js`.

<a name="looking-closer"></a>
### Looking Closer

  **Looking closer** is by touch or mouse. Two fingers zoom around the point between them,
  and the wheel over the map zooms towards the pointer, from the whole map to a size at which
  one task fills much of it.
  A finger, or a mouse that drags the background, moves a closer map. A drag opens nothing. A
  tap or click on a request, or its name, goes to it, so that it fills the map and names all
  its tasks, also those of a crowded map. A name of a task, a document or a thing breaks only
  between words and after a hyphen. Where not all names have room, some are cut with *…* or not
  seen: coming closer shows more, and the inspector and a screen reader get all of a name.
  A zoom or a drag goes to no request, but names all tasks of the request
  nearest the middle of the window. A tap or click on a task or a line does what it always
  does, and one on empty space, Escape, or the link *Show everything* in the corner of a closer
  map goes back to the whole map. The name of a request that was gone to stands clear of that
  link, also when a question moves the link down, and the map comes less close where its lowest
  step would else leave the window.
  **A request that is looked at has its place to itself.** Its name stands above all its steps,
  and where not all of it fits at full size, at the top of the window as far as the edge of the
  map allows. Another request whose cell meets what it now covers steps back: it is very pale,
  its names are not seen, and a tap does not choose its steps or lines. That it is held, waits
  or is in trouble stays at full strength in its word, which lies above what covers it: *Waits
  for you* and *In trouble* still lead on when tapped. Nothing of it moves. A name too long for
  the window is cut, also within its first word.
  By keyboard, Enter on the name of a request goes to it. The name of one that stepped back is
  seen while the keyboard is on it, and so is a step or line that has the keyboard or was
  selected. The browser's own magnification works everywhere outside the map, and by its menu
  or keys also on it.
  The map goes back to the whole when the request that was gone to ends or leaves, when the
  window's width changes, and after
  2 minutes without a touch, a key, a move of the pointer over the page or a turn of the wheel,
  unless something that the reader selected is in the inspector. A window that only gets
  taller or shorter, as when a phone's bars slide away or its keyboard closes, leaves the
  map as close as it was. Room that the map does not cover stays empty.

  **Farther than whole,** a pinch or the wheel outwards goes on making the same map smaller,
  down to 0.42 of it, and it rests where the movement stops. Nothing is arranged anew. An
  outline around all requests appears, the cell of their project, with its name, *Denden*, and a
  line such as *4 requests at work · 1 waits for you · 1 in trouble*. Titles, names of steps and
  small numbers fade, those of running requests last, and are still read aloud. Outlines, the
  sign of a question and the words for waiting and trouble keep their size. A tap on a request
  goes to it. A tap on the project or beside it, Escape and the same 2 minutes lead back to the
  whole. A movement that begins on a closer map ends at the whole, and the next one goes farther.
  A movement that comes to rest almost at the whole leaves it whole, and two fingers that lie
  still keep the map where it is. Where a request is held and also waits or is in trouble, only
  the latter is seen this far out, and both are read aloud. Without a pointer, `-` on the map
  goes to the farthest view, also from halfway, and `+` leads back. To select a step or a line
  there by keyboard, or a line by a tap, brings the whole map back first.

Code: `internal/pages/static/world.js`, `internal/pages/static/world.css`.

<a name="how-the-map-is-arranged"></a>
### How The Map Is Arranged

  The map arranges itself so that all of it is in the window without any zoom by the reader.
  Each request is a round cluster, or a wider shape with round corners, in which a task stands
  near the one that submitted it. In the most crowded map only tasks that run or wait for a
  person are named, and the words for the states are not drawn; the inspector has both. If even
  that is too much, the map is drawn smaller: the names of tasks and the counts are not drawn,
  and the name of a request is left out where it has no room for a word; a screen reader still
  finds them all. There one tap or click on a shape other than a question goes to its request
  and opens the inspector for that shape.
  **The name of a request stands within its outline.** One that does not fit is cut, and a
  mouse that rests on it and a screen reader still get all of it.
  On a map that is drawn smaller, a request's name keeps its size on the screen: the shapes of a
  request stand lower to make room for it. Where that is not enough for a name, the requests are
  made larger for their names if the map is then drawn no smaller. A name without room is cut
  after a whole word. Looked at closely, the request has its shapes and outline as at full size.
  The map is arranged again when shapes or its room change. A shape stays near where it was where it
  can. Moving is no pulse. Reloading arranges the map anew.
  **The project itself stands in the middle,** where the reader may see the plan: a center, and a
  branch to a bubble for each row of the order, tinted where something is under way, and
  dashed where the table that says so cannot be read or lacks the row. No request lies on the center
  or a bubble. One that Denden chose from a row starts on that side, with a stem from its bubble. With
  nothing running, the body stays, and why nothing runs stands above it, out of the way while the
  map is looked at closer. Where the roadmap is read and its order is not, the center stands
  without branches. Where the roadmap was never read, the map is as if there were no body. Once it
  was, a reading that cannot read the documents keeps the center. A request that has
  ended and finds no room around the body leaves the map at once, unless something of it is
  selected.
  **Each bubble holds the title of its row,** in at most three lines, cut after a whole word. It
  has 12 pixels on the screen, 14 in a wide window, and at least 10.5 where the map is drawn
  smaller; no number is drawn. Where there is no room, also none that leaves the top free for why
  nothing runs, bubbles take fewer lines, and at last no words. The whole bubble is its link.
  Farther out the titles fade first, and the bubbles stay, within the project's outline.
  **The center and each bubble open in the inspector's panel.** A bubble shows its row and the requests
  that are not over and were chosen for it, each leading to its place on the map, and says how many
  other requests have a row that is not known. Only a change that Denden chose itself has a row:
  the one in which the words that its choice quoted stand, with runs of white space taken as one.
  Words in no row or in several match none, and nothing is guessed from a title. The center shows
  the goal in the words of the roadmap, what keeps a table of the plan from being shown, how many
  requests are not over, how many of those have no recorded place in the plan, the rows that only
  [where each piece stands](standing.md#where-each-piece-stands) has, with their requests, the
  revisions that the tables were read at and when, and a link to the plan on
  [Project](#the-plan). The panel of a task says which row its request was chosen for, or that
  none is recorded.
  **The address names what is open,** a row by the number that it is printed with, as `#row-5`. A
  reading that cannot read the plan, or comes from an older server without its words, leaves the
  open panel as it is, and the next good reading goes on with it. From farther out, a tap on the
  body opens the center and the map stays there. Without scripts, the center and the ends of the
  branches lead to the plan on [Project](#the-plan), and the panels link there. The old address `/plan` leads to the world with the center open, and a
  reader to the world.

Code: `internal/pages/body.go`, `internal/pages/planmap.go`, `internal/pages/planwork.go`, `internal/pages/world.html`, `internal/pages/static/world.js`, `internal/pages/static/world.css`.

<a name="changes"></a>
## Changes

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

Code: `internal/pages/changes.go`, `internal/pages/doing.go`.

<a name="who-works-on-what"></a>
## Who Works On What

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

Code: `internal/pages/execution.go`.

<a name="tables-and-a-tasks-page"></a>
## Tables And A Task's Page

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

Code: `internal/pages/tables.go`, `internal/pages/tables.html`, `internal/show`.

<a name="signs-waiting-and-old-facts"></a>
## Signs, Waiting And Old Facts

- **Signs.** A running attempt is lit while its lease holds by the database's clock. A
  parent that handed off is not lit, but its child may be. A question pulses until it is
  answered, unless the system asks for less motion. Every sign also has words.
- **At work or quiet.** On the map, the outline of a request of which a task runs is stronger and
  breathes, slowly and not all in step. It breathes in small steps, which the outlines take at
  the same moments, so that the map is painted anew less often. A new reading does not start the
  breath over. The outline of one that waits for you or is in trouble stays at full strength and
  does not breathe, also while a task of it runs. A request of which nothing runs stands still,
  with a dimmer outline and shapes and its title as it was. One that waits for you, is in
  trouble, is held or has ended is not dimmed in this way. Nothing breathes while the facts are
  old or the page is hidden, or if the system asks for less motion.
- **Reasons for waiting:** a value from another task, unfinished children, a person, a
  postponement and its end, a price above what is left of the cap, or a contract version
  that this server lacks. A *plan wait* lists the affected plans and their
  retry times. The scheduler can still try another eligible plan.
  If the reason is not known, the page says so.
- **Old facts.** A visible page asks again every two seconds. If no answer comes for a
  few seconds, or the page was hidden, it says that its facts are old and from what time,
  with the date if that was not today, and puts out every light until it has new ones.

What keeps the pages safe is [in the design](design.md#watching).

Code: `internal/pages/sign.go`, `internal/pages/static/live.js`.

<a name="what-holds-work-back"></a>
## What Holds Work Back

The first section of the overview, which *Bootstrap* has below its plans, says in one sentence
what holds work back now, and since when. It says the first of these that is true:

1. Denden is stopped, since when, with a link to `/stop`.
2. No request is open. It says when the last one ended, with a link to it on the map.
3. Something waits, though other work may run: the cause that holds the most open requests,
   and how long the longest has waited. The other causes follow, one quieter line each. Of two
   that hold as many, the one that has waited longest comes first.
4. Every open request is held: it says that only held requests are open, and how many.
5. Nothing waits, and it says how many requests are at work, or that none is.

If whether Denden is stopped, a history, or the last ended request cannot be read within a
second, the section says only that what holds work back is not known now.

An open request waits if no task of it runs, by a lease that has not ended, and a wait in its
[story](#how-it-went) still goes on. Of several such waits, the one that began first counts.
The causes are:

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

A wait for other tasks of the request is no cause, nor is a wait for a worker of less than a
minute.

A [held request](design.md#holding-a-request) waits for none of these, but is still open. One
whose step still runs is at work until that ends. Time for which a request was held, also
earlier, is not counted as lost to any cause, and its questions are not counted for the
suggestion to answer.
While Den is updating, the section is left out.

A try that only looks whether something is over is no work, also while it runs. A try to publish,
check, assess or land a change that follows one that only looked leaves the request waiting for
its first minute.

Denden's own upkeep, reading the documents into Knowledge, recording who helped, and once a day
[asking whether the design still holds](design.md#asking-whether-the-design-still-holds) and
[whether the pieces of the plan are there](design.md#asking-whether-the-pieces-are-there), counts
as no request here.

**Time lost.** *Bootstrap* alone then says what cost time in the last 24 hours, added up over all
requests, so the sum can pass the whole day. Each cause has a line, such as
*a free writer: 3 h 20 min in 6 requests, about 33 min each*, where the last part is the mean.
A moment of a request is lost to a cause if no try of it was running and a wait with that cause
was open; of several, the one that began first counts. A cause under ten minutes has no line.

*Nothing was asked for 1 h 50 min of these 24 hours* says how long no request was open, unless
that is under ten minutes. It is time of the day and not of requests, so do not compare it with
the causes.

A suggestion follows a fixed rule and no model, and changes nothing by itself. At most one stands
beside the first line, for the cause that cost the most, and one beside *Nothing was asked*.

| Beside | If | Suggestion |
| --- | --- | --- |
| a free writer, 2 hours or more | at least 10 percent of the plan that the latest writer used will be [unused at its reset](design.md#plan-readings) | one more writer could have shortened these waits, if the server has room for it |
| you | a question waits now | how many do, with a link to *For you* |
| nothing was asked | no request is open | to ask for something, with a link to what comes next |

A view reads at most ten ended requests that it has not kept, of the 1000 that changed last.
While some are missing, it says above any times that they are or may be too low, and shows no
suggestion and no *Nothing was asked*.

Once the day is whole, the section can be up to a minute behind, also in the questions that wait.
Someone who may only read is shown nothing that was kept so.

**How long a change takes.** Below the time lost, *Bootstrap* says how long a change took, such
as *Typically 1 h 5 min from request to main (14 changes): about 50 min until the request ended,
and about 15 min from then until main.* Each time is a median.

- **Which changes.** Requests for a change that the [record of who helped](#who-helped), which
  holds only this project, names for a landing in the last 24 hours. Not counted is a request
  whose name the record does not keep, such as one that a person chose, one still open or no
  longer among the 1000 ended requests that changed last, and one with no time of submission or
  a landing before it.
- **The two parts.** The first is from the submission to the request's end, the second from then
  until the change was on main: the wait for somebody to read and land it. If the request
  landed it itself, the first ends at the landing and the second is shown as *under 1 min*.
- **An end that is not read.** For a request that ended more than a day before its change
  landed, the page reads at most ten ends that are new to it. If there are more, or one cannot
  be read, it does not divide the time.
- **Not known.** With fewer than three such changes there is no middle. While the record of who
  helped or the requests of the day are not all read, nothing is said about how long a change
  took.

Code: `internal/pages/pace.go`, `internal/pages/pace.html`, `internal/pages/lost.go`, `internal/pace`.

<a name="how-it-went"></a>
## How It Went

The page of a request, which is a task that no other task asked for, says right below its
state how it went. It begins with one sentence on the result, such as that it landed, that it
was left for a person to land and why, or that it failed and why. While it goes on, the
sentence names what runs now, or says that nothing does. A success of another kind, such as
findings or the daily look at the design, is told in [the map's words for a
step](#names-questions-and-marks), which can be more than one sentence, any other value only as a
result that the task page shows, and only where there is no value, or a damaged one, does it say
that what came of it is not known.

If a pull request was left for a person and the [record of who helped](#who-helped) says that it
landed later, a second sentence says so. That can take another reading to appear, and whoever
may not see texts is not told.

Of a change that stopped without passing its check, the page names at most five failed tests and
places in files from the check's log. *Changes* says only how many failed tests the log names,
and whoever may not see texts is told neither.

Below it there is one line for each step that did something, oldest first, and each leads to
its task. It says what was done and by whom, the tries and waits, and any answer or failure. A
sort of wait that added up to a minute or less is left out. Looking again at the same thing is
waiting, not another try.

Steps that only plan or hand on are left out, as is what is not recorded, and a reader who sees
no texts sees none here. The page of any other task has no such section.

**A question within a request that was answered** is called by its answer, such as *You said:
yes*, here and on the map. *You* is an answer given on Den's pages. One given in another way
names who was recorded, such as *ann said: yes*. A request that is itself a question is then
named by what it asks.

**The map's inspector** of the first task shows the same sentence, failures of the check and
lines. A line whose task is on the map selects it there, and any other leads to the page of its
task. Its lines leave out each wait and time that only the history records, such as how long a
question waited.

Code: `internal/pages/story.go`, `internal/pages/ending.go`.

<a name="watching-from-a-session"></a>
## Watching From A Session

A development session can follow the requests of Den from a terminal, and
[cancel one](#cancelling-from-a-watch) on purpose. `denden watch` only
reads the [public API](design.md#task-api), of the server that the other commands use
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
  differs from its last line. `root` is its root task, `state` that task's state, and `task`
  the task that the line is about, where one is known.
- **`wait`** is that of the task on which the request waits most directly. A line without it
  has a running `task`, has ended, or has no known reason. The waits, the most direct first:
  - `owner`: a person has to decide or answer.
  - `plan_timer`: a plan wait, until a time or for another plan. Another plan may take the
    task earlier.
  - `timer`: a postponement until a time.
  - `queued`: ready, and not yet taken.
  - `monthly_budget` or `budget`: the month's budget or the request's cap has too little left.
  - `other_server`: only a server with another version of a contract can go on.

  While a task holds its lease, the line has its `task` and no `wait`. One whose lease has
  expired comes after `queued`.
- **A failure** is `"state":"failed"`, with the task that caused it, or else the root.
- **`disconnected`** and **`recovered`**: the server could not be read, and then could again.
- **`partial`** and **`covered`**: from a `partial` line until the next `covered` or
  `partial`, the looks leave something out, as its `reasons` say. `open_list_full`: more
  than 100 root tasks of any kind are unfinished, and only those that changed last are
  listed. `requests_unread`: more than 20 requests had to be read, or one could not be.
  `not_looked_at` counts those that had to be read and were not, but not what
  `open_list_full` leaves out.
- **`gap`**: the 50 root tasks that ended last are all others than at the look before, so
  some may have ended unseen.

**What it can miss.** It does not see every transition between two looks. At its start, of what
has ended it sees only what is among those 50 root tasks of any kind. That a request has no
newer line never means that it is complete.

**Inspect** the task that a line names with `denden task ID`, and `denden questions` for what
waits for a person. They show inputs, outcomes and explanations, which the log does not hold.

<a name="cancelling-from-a-watch"></a>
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
`changed_state`. Otherwise it writes these lines, and asks Den once to cancel that root and
everything below it, as `denden cancel` does:

- **`cancel_intent`**, before it asks. If this line cannot be written, it does not ask. `call`
  is a random ID, which the reason that Den records holds too.
- **`cancel_reply`**: `reply` is `received`, with the `state` that Den answered, or `unknown`
  if the answer was lost or was an error.
- **`cancel_observed`**: the `state` of the root when it is read once more, or `unknown`.

A `cancelled` state has `cancelled_by`. It is `this_call` only if the task's record holds the
`call`, and else `not_shown`. The command succeeds only with `this_call`. Otherwise it says
why on standard error. It never tries again, so read the task before you do anything.

**A reread is not a lock.** A task that changes state after the read, such as from ready to
running, is still cancelled with everything below it; only one that has ended is left as it is.
The check is of the root's state alone. After a lost reply, a root that is read as running can
still be cancelled later. A worker learns of it only when it next asks to keep its lease, so
work, spending or an effect outside Den may already be under way, and is not undone.

It cancels only when somebody runs it. It answers no decision, raises no cap, and starts no
replacement. It needs no permission of its own, and does not limit who may use `denden cancel`.

**The log is yours.** Nothing rotates, expires or uploads it, so delete it when you no longer
need it. `umask 077` does not change a file that exists. A crash or a full disk can lose a line
or part of one. It is no audit record, because anyone who can write the file can change it;
Den's history of the task is the record.

<a name="what-waits-outside-den"></a>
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

Code: `internal/pages/outside.go`.

<a name="how-are-we-doing"></a>
## How Are We Doing?

The tab *Bootstrap*, which links to *Changes* and to the overview, is a read-only view of the
bootstrap goal, narrow enough for a phone. It asks whether Denden can develop itself without a
session: with its owner, and without a development agent. From top to bottom it has the plans,
as on the overview; a picture of the [record of who helped](#who-helped), with the strict
count; the rest of what is described here, folded; and then what improved, the weekly pace and
the list of changes, as on *Changes*. What a reader opened stays open when the page is read
again. No sign of the roadmap is marked as met, and each still reads *Not measured yet*.

After the time until a window resets, the plans say about how much of the whole plan will be
unused or short of where Denden stops by then, or *just enough*, unless that is not known or the
reading is too old to choose by. A window that has reached the percent where Denden stops says
*used up until then* instead. The page is not shown if the plans cannot be read.

<a name="the-picture-and-the-count"></a>
### The Picture And The Count

The picture has the rows **Worded**, **Written** and **Landed**, over 14 days up to the latest
recorded landing, and none before the record's first change. Filled is done without a development
session, hatched is not known, and outlined is done by a session, or by a person where the row
asks for Denden.

- *Worded* means that a person or Denden worded the request, and no session did; *Written*, that
  Denden wrote every commit; *Landed*, that Denden landed it. A landing by an actor not known is
  outlined under *Landed*, and so is, under *Worded*, a change with no request in the record and
  every commit, at least one, by a development agent.
- For the strict count, a landed change needed no development agent only if Denden wrote every
  commit and landed it, and a person worded the request. A step of a proposal is worded by
  Denden, and then whoever asked for the proposal counts too. Unknown counts as help by an
  agent, also what the record leaves out. Who answered a proposal does not count.
- Days without an agent's help are counted from the last change that did not meet the strict
  measure to the latest recorded landing. Time after that is unknown, not evidence of inactivity.
- Without a record, or if one of its versions cannot be read, the page says so and still shows
  the rest.

Code: `internal/pages/helped.go`, `internal/pages/helped.html`.

<a name="principles-of-operation"></a>
### Principles Of Operation

The five stand below the record, in the order of the
[table of design reviews](design-reviews.md#principles-of-operation). Only *Scalability* can be
counted, and below 5 attempts it says *Too few to say*.

An opened line may hold a **judgment by a model**. The page asks no model. It is read, as the
goal is, from the section *Judgment Of The Principles* of `docs/design-reviews.md`: one line in
italics with the date, and below it a list whose entries begin with each principle in bold. If
it is missing or in another form, one line says so and the numbers stay.

Code: `internal/pages/principles.go`, `internal/pages/principles.html`.

<a name="what-is-happening-now"></a>
### What Is Happening Now

Each open request has a line with what it asks of you, what runs, or why it waits. Those that
wait for you come first, then those that run. At most seven have a line, and the page says how
many more there are.

Below are those that ended in the last 24 hours, the latest first. Only the ten ended requests
that changed last are read, so the page says when that may not reach back 24 hours. A line leads
to its request in the list of changes, or else to its task's page. A tree or history that cannot
be read takes away only what it would have said, here and in the list.

Code: `internal/pages/now.go`, `internal/pages/now.html`.

<a name="what-comes-next"></a>
### What Comes Next

*What comes next, and why* is read from the section *What Comes First* of `docs/standing.md`, as
the goal is, from a checked edition. It holds one numbered list, among any other text. Each entry
begins with a short title in bold, goes on with the reason, and continues in indented lines. A
title opens on a tap for its reason. If the section is missing or in another form, the page says
so, shows nothing of it, and keeps the rest.

Code: `internal/pages/next.go`.

<a name="the-plan"></a>
### The Plan And The Project

The tab *Project*, at `/project`, is the project as a whole: the world is its picture. It begins with
a summary: the first sentence of *The Goal*, how many rows of the plan have something under way, how
the pieces stand in words, of which day the latest check is and how many of them it judged, how many requests are open and how many of
them have no recorded place. It
gives no percentage, and says nothing is done because a request succeeded. The page reads only what
it shows: where the requests cannot be read, it says so and the rest stands, and without Knowledge it
says that the documents cannot be read, and keeps its links to the world, the decisions and the
invariants.

*The plan* is open at first, and stays closed once the reader closed it, until the page is loaded
again. It links to the world. It has one line for each row of [the order](roadmap.md#the-order), which says in words where
the row stands: *Under way:* and the first words of that cell, else *Next:* and those of that one, or
that no work is named under way or next. Of several lines with one number, the first that has such a
cell counts. It opens for its pieces, if it has any, and below them its requests now, what it is to
deliver, and *On main*, *Under way* and
*Next* of [where each piece stands](standing.md#where-each-piece-stands), matched by the row's
number. A row that the second table lacks says so. One that only the second table has is shown, and
not counted. A missing section, or one without its table, is named, and the rest stays.

A row whose title links to a section of the roadmap with pieces, which say their `Kind:`, lists them.
Any other row of the order says that it is not broken into pieces yet. Where the pieces could not be
looked for, as in a row that only the second table has or whose link leads to no section, it says that
they are not known. A piece shows in a drawn shape, each different without its color, and in words whether
it is not checked, not started, partly there, done or holds, does not hold, or not known. It opens to
its *Done when* or *Holds while*, its *Seen* lines, the verdict's reason, what is missing and the
quote with its source, and the day. Folded below are the sources the judge was shown, what was left
out, the commit and the model.

A state comes from the newest check of the pieces of this repository that Denden started and that
succeeded. A verdict
counts only while the piece's heading, kind and *Done when* or *Holds while* are as they were judged.
Otherwise the piece is *not checked*, with the older verdict below. Where only the dated *Seen* lines
are not those that were judged, the state stays, and the piece says that there are different notes, unless some did not
fit what the judge was given. A verdict that the check reused is said to be taken over from an earlier
check, with the day of this one. Where neither that nor the judge's attempt is recorded, the page says
so. A state that this version does not know is said as such. If Denden started checks, or 50 were
looked through, and none of those is a successful one of Denden, the page says that, and with 50,
which may hide an older one, each piece is *not known*. If the checks cannot be read, or the input of
one that may be the latest cannot, the page says so and each piece is *not known*. A piece whose
`Kind:` does not fit its *Done when* or *Holds while*, by the check's own rule, gets no verdict, and
neither of the two is shown for it.

Below are, folded, *The Goal*, *What Stays Firm*, the approvals and limits of `.denden/project.json`
in plain words (the files that a signed yes of the owner can land, and for each approval the least
step that a file needs), and the latest ten [decisions](decisions.md). A link leads to the invariants on
GitHub. *Behind it* names the revision of each document that the page shows, links the check that the
states come from, and
shows `.denden/project.json` as it is. A reader without rights sees that the documents are not for
them, as on Bootstrap.

`/project#row-5` opens a row, and `/project#piece-NAME` opens the piece of that name, also if only
a later reading has it. What is opened ends below the header. The world's
branches and panels link there. This page reads the plan and places the requests as the world does. Only this page reads
the verdicts, as the world draws no pieces.

Code: `internal/pages/project.go`, `internal/pages/verdicts.go`, `internal/pages/plan.go`,
`internal/pages/project.html`.

<a name="watching-the-goal"></a>
### The Goal

It is read from `docs/roadmap.md` in the synced project documents: *The Goal*, up to its first
subsection, and *What Stays Firm*, both on [Project](#the-plan), and *Days Without A Session* on
Bootstrap, which links there. The pages call no model and fetch nothing from outside Den.

- The latest version is shown only if a
  [reconciliation](knowledge-sync.md#reconcile-a-change) at its source revision recorded or
  confirmed it. Otherwise, as after an edit by hand, the section says so and shows nothing
  of it.
- If the documents are not synced, cannot be read within a second, or hold a roadmap over
  256 KiB, the section says so, and the list of changes is still shown.

Code: `internal/pages/goals.go`, `internal/pages/goals.html`.

<a name="who-helped"></a>
### Who Helped

Denden records who helped with each change on `main`, to show how much of its work it does
without a development agent, [on the tab *Bootstrap*](#how-are-we-doing). Every 15 minutes, if
`main` has moved, a `RecordHelp` task is asked for.

- **The record** is `project/davecarr1024/denden/help` in Knowledge. It holds no text of a
  request, comment or commit.
- **Progress.** The record begins with the first change that Denden wrote, on 28 December 2026.
  Each task adds about 50 commits of `main`'s first-parent line, so a long backlog takes several.
- **Landed** is Denden if a `LandChange` task succeeded with that commit, and otherwise
  unknown: GitHub shows the same account for the owner and for an agent.
- **Wrote** is Denden for a commit that was published for a `DevelopChange` of that pull
  request. A commit that Denden did not publish is a development agent's if it has a
  `Claude-Session` line or a `Co-Authored-By` line that names a model, or if its author's email
  is `noreply@anthropic.com`, which Claude Code sets for its sessions. Any other is unknown,
  also one in Denden's name whose request is too old to be read. A commit in several pull
  requests of one look counts only for the smallest.
- **Worded** is a person for a request from the box (`wish-`). For one from GitHub (`ask-`)
  it is an agent if the comment, never edited, ends with "Generated by [Claude Code]". A
  step of a proposal is worded by Denden, and the request for the proposal is judged the same
  way. Anything else is unknown, such as a task whose name a person chose. This goes by the
  name alone, and anyone who may submit a task can submit under such a name.
- **Answered a proposal** is always unknown.
- **How far it looks.** Only tasks of requests that changed within the 14 days before the
  landing, or since, and were made before it, are read. What they do not show is unknown.
- **Waiting.** While a `LandChange` task for the pull request has not ended, or GitHub does
  not yet show it as merged, the task waits.

A record is not judged again. The fake GitHub of the tests stands in for the real one, so
how GitHub lists and marks what was merged has not been tried there.

<a name="what-nobody-was-asked-about"></a>
## What Nobody Was Asked About

Above what improved stands *Landed without asking you*: each change that a rule could not approve and that
landed because [a model cleared it](design.md#a-models-opinion-on-landing), with that model's reason and a link to
the pull request. It reads the value of each of the latest requests and nothing below them, so it holds
more than the ten that are read in detail, and says *at least* where older requests are left out. What an
older version of Denden landed does not say what cleared it. Without such a change the part is missing.

Code: `internal/pages/changes.go`.

<a name="what-improved"></a>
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

Code: `internal/pages/improved.go`.

<a name="what-denden-learned-lately"></a>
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
kept, or that none is yet, and links to the [list on Bootstrap](#watching-lessons-from-repairs). It is
not recorded which work used a version of the documents.

**What keeps going wrong** follows. It begins with **what breaks most often**: at most five
lessons learned more than once, the most often first, each with its file, tests, how often and
when last, and a link to its item. Without one, it says how many were learned once. A lesson not
learned again for 90 days is left out. One whose file is gone may still be named or counted here,
since only the requests tell that, and they are counted on [Bootstrap](#watching-lessons-from-repairs), which
also says whether repairs became rarer.

**What the latest choice was told** is below. Each choice of next work is told what failed the same way in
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

Code: `internal/pages/learned.go`, `internal/pages/recurring.go`.

<a name="watching-lessons-from-repairs"></a>
## Lessons From Repairs

*Bootstrap* folds under one line, below *Weekly pace*, what was learned from repaired check
failures, who used it, and whether repairs became rarer. It is read from the lessons in
Knowledge and the recorded tasks. No model is asked, and looking changes nothing.

**The list** has each lesson, the one learned last first. Above it stands how many of the
lessons were given to a request that was read, unless no request could be read for it.
Each lesson's line is one sentence in the words of *What keeps going wrong* on Knowledge:
changing this file broke these tests, and how often it was learned. The line also says to how
many requests it was given, if to any, and if it is no longer given, why. A tap opens the rest:
the commit that passed after the repair with a link to its task, when it was learned last,
that it is still given, unless the lesson cannot be read, and the requests whose writers were
given any version of it. An opened lesson stays open when the page reads anew. A lesson is no
longer given if it was not learned again for 90 days, or its file is gone. The server has no
list of the files on `main`, so it knows a file is gone only from a change that Denden landed itself and that deleted or renamed
it.

**Two numbers** count requests for a change, each once, as a share with its count: those that
needed a repair round after a failed check, and those that ended without a pull request.
Cancelled and running requests are left out.
A round that only repairs a conflict with `main` does not count as one after a failed check.
One folded line below them repeats how many ended without a pull request, since the first lesson once 30 requests allow it and before it until then, and lists at most ten of those, the latest first, by title and end, except to a reader.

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

Code: `internal/pages/lessons.go`, `internal/pages/lessons.html`.

<a name="phone-alerts"></a>
## Phone Alerts

For you can have this device alerted when a decision is ready. It takes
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

Code: `internal/pages/static/alerts.js`, `internal/push`.

<a name="trying-a-test-alert-on-a-phone"></a>
### Trying A Test Alert On A Phone

To see whether alerts reach a phone, without waiting for a decision: connect private access,
open *For you* in Chrome, enable alerts, tap *Send test alert*, and leave Chrome. Look for
the test alert, and tap it: it should close and open nothing. This has not been recorded as
tried on a real phone, and it does not replace the trial below.

<a name="acceptance-on-a-phone"></a>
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

<a name="trouble"></a>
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

Code: `internal/pages/trouble.go`, `internal/trouble`.
