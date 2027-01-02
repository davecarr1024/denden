# What I Decided

The decisions that hold for all work on Denden, newest first in each part. Whoever plans,
writes, or reviews looks here before asking me. Each entry says what I decided and when, in
UTC. How it works is in the document that it links to.

- **A newer decision replaces an older one.** The older one is then taken out, and Git keeps it.
- **What is not here is not decided.** The [roadmap](roadmap.md) is decided as a plan. A new
  feature is a [proposal](design.md#proposals).
- **Only what I said goes in,** in a few words that keep its limits. A guess at what I would
  say is marked as one, under [Not Confirmed](#not-confirmed).
- **This file is public.** A decision that names private things stays out.

<a name="the-goal"></a>
## The Goal

| Decided | On |
| --- | --- |
| The project is organized by seven [goals that last](roadmap.md#what-stays-firm): computational substrate, resource optimization, knowledge and context, persistent intent, human governance, operational reliability and observability. Being bootstrapped is a milestone across them and not what orders the project. Jobs attach to the goal that they serve. So the map can stay recognizable for years, and its branches grow instead of being replaced with each plan. | 2027-01-02 |
| Normal use of Denden needs no terminal. What I type on the server today gets a place in Den, with the right proof of who does it, and a record. Only the way in for an emergency stays a matter of the terminal. [How](roadmap.md#what-sessions-still-do) | 2026-12-30 |
| The state of the work is kept in this repository, so that the loss of a conversation loses nothing. [Where things stand](standing.md) | 2026-12-30 |
| Denden adapts to what already works for a person, and does not ask them to work differently. [Why](philosophy.md#keeping-what-works) | 2026-12-30 |
| Work is [one prioritized list](roadmap.md#the-order), done from the top. Nothing is planned for after a test or a date. | 2026-12-30 |
| The architecture stays fluid for now, with experiments and improvements. What has to be clear is the [goals](roadmap.md#what-stays-firm). | 2026-12-30 |
| The sessions that develop Denden own that development and its pace. They use their judgment within what was decided and these documents, find the main points there instead of asking me again, and do not wait for my opinion: I would rather react to what I can see. They may add goals and adjust them, and a real change of direction stays mine. That gives Denden itself no such right. [How](../AGENTS.md#how-sessions-work) | 2027-01-01 |
| Developing Denden is a pilot of using it, and a way to find out what it must be able to do. | 2026-12-30 |
| Den is to end up dependable, able to grow and shrink with its load, and changeable while it runs: solid deployments, monitoring, and a system that heals itself. It gets there in steps, because it already runs. | 2026-12-30 |
| Running into the limits of the plans, and work that then stands still, is a greater worry than what the plans cost. Fewer tokens come from managing and sharing context, and not from less quality. | 2026-12-30 |
| Whatever the sessions have had to do to build Denden is what Denden must be able to do. That includes checking invariants, keeping the design in Knowledge and the invariants with the project, reviews of the design and of the fit to the goal, retrospectives, and improving the plan step by step. | 2026-12-29 |
| Seven days and at least five releases in which no session does anything for Denden show that it is bootstrapped. That is [counted all the time](roadmap.md#days-without-a-session), and nothing waits for it. | 2026-12-30 |
| Until then, sessions of Claude develop what Denden can't yet. The Codex session that worked beside them hands its work over to them. Codex stays one of Denden's models and a reviewer. | 2026-12-29 |
| The architecture is a [hierarchy](v2.md#from-knowledge-to-work): policy goes down, and costs, abilities, and results come up. It is adopted now, in small additions to work that has a use already. There is no rewrite, and larger parts come in small steps. | 2026-12-29 |
| What each attempt used and led to is measured first, even while the rest is simple, because it cannot be recorded later. What a provider does not report stays unknown. | 2026-12-29 |
| Denden is bootstrapped when it works dependably with me and without a development agent. My requests, judgment, and approvals are part of its normal work, and I may choose all of what it builds. | 2026-12-29 |
| Bootstrapping comes first, and being able to look inside comes second. | 2026-12-28 |
| Low cost of models and machines is a main goal, through planning and scaling. | 2026-12-28 |

<a name="how-it-is-built"></a>
## How It Is Built

| Decided | On |
| --- | --- |
| A project is a large, structured set of facts that tasks can ask: goals of development, goals of operation, invariants, policies and guidelines, with their links. [How](v2.md#what-a-project-is) | 2027-01-01 |
| A project has a life of its own: agents and workflows judge whether jobs fulfil its requirements and bring it on. That a job succeeded does not say so. [How](v2.md#what-a-project-is) | 2027-01-01 |
| Requirements, policies, invariants and guidelines also exist for a user, as a layer above the project's. A user's rules are limits that a project can only tighten, and guidelines are defaults that it may replace. [How](v2.md#what-a-project-is) | 2027-01-01 |
| All of this about projects, and how they are drawn, is a first design. It stays loose until real use shows how it holds up. | 2027-01-01 |
| Something outside the machine notices when Den is silent, for free. | 2026-12-30 |
| At night Den has to get by without me. | 2026-12-30 |
| Subsystems become services with clear interfaces and boundaries, so that each can be tested, copied, and changed alone, and Denden can change a feature by adding or removing an implementation. | 2026-12-30 |
| Not all data of the running system may depend on one central store of Knowledge, because that is a risk to all of it. | 2026-12-30 |
| An invariant is configuration of the project, and not Knowledge. That tasks read or change something does not make it Knowledge, which is more like the results of research. Tasks read and write what a project holds, and policies guard it. This replaces the wish to move all configuration into Knowledge. [How](v2.md#who-owns-what) | 2026-12-30 |
| The goals for a service are about what its users care about: can they complete what they want to do? An alert comes when Den falls short of that over time, and at once when it is down in a way that matters. | 2026-12-30 |
| The goal of being bootstrapped leads. What gives me an accurate picture of the work, or helps me decide, brings it closer, because my guidance depends on it. An idea that does neither, and is only nice to look at, goes to the ideas and is not started. The board of the way there comes beside the first steps of the world. | 2026-12-30 |
| The page that says how Denden is doing answers, in this order: how close it is to being bootstrapped, what is happening now, the next goals and why, what was used, and what is left of the plans and of the budget. | 2026-12-30 |
| How much of each plan is used, in percent, and when it resets may be public, so that work can be planned around the limits. Amounts, accounts and names of subscriptions may not. | 2026-12-30 |
| How well Den works and how far the move of development onto Denden has come are two goals with their own meaning. Both read one record of each request: what came of it, and who helped. They are never one number, or a session's rescue would make Denden look healthier than it is. [How](v2.md#two-goals-from-one-record) | 2026-12-30 |
| I am warned when a plan is on its way to run out before it resets. | 2026-12-30 |
| Denden's signals about itself are input that it can interpret and act on, and not only alerts for me. That is how it watches and heals itself. Only the warning about the plans is under way, and the rest is [a direction](ideas.md#measurements-that-start-work). | 2026-12-30 |
| Den is never restarted by the clock. A restart needs a reason. | 2026-12-30 |
| Several instances of Den and rolling updates matter for its availability. | 2026-12-30 |
| How much work Denden starts by itself follows from a target for the use of each plan, and not from a fixed number a day or side by side. It paces itself so that the use reaches the target by the reset. The stops stay hard limits. Later several resources are balanced in the same way. Until that is built, Denden picks up to twelve changes a day. [How](roadmap.md#what-holds-a-change-up) | 2027-01-02 |
| Once an update leaves no gap, releases are no longer collected into batches: each change that lands is released by itself, as continuous delivery. | 2026-12-30 |
| Knowledge drives the system. Tasks express what it wants, with the conditions, and the scheduler picks the best way to do them. [How](v2.md#from-knowledge-to-work) | 2026-12-29 |
| Writing, reviewing, judging risk, and other work of models can move between models, as far as the scheduler can tell. [How](v2.md#any-model-can-do-any-work) | 2026-12-29 |
| The documents are kept up to date with what I decide and suggest. | 2026-12-29 |
| Knowledge is copied to a private repository, at intervals or when measurements call for it, as work of Denden's own. | 2026-12-29 |
| Den may pause for a short time in an upgrade, best shown on the page, and without losing what somebody entered. | 2026-12-29 |
| After Denden is bootstrapped comes running several projects well at once. They have priorities that I can change, and a low one does not starve unless resources are tight. [What is open](ideas.md#scheduling) | 2026-12-31 |
| The next project is unlike software development, such as [one of these](ideas.md#projects-that-are-not-code), and comes before another software project. Nothing is built for it before Denden is bootstrapped. [Why](philosophy.md) | 2026-12-31 |
| Denden gets three more invariants, to keep its architecture aligned. What can pass by itself is no permanent failure: recovery follows a stated policy, uses a bounded amount of resources, and explains its end honestly if that policy is exhausted. What Denden says of its work follows from what is recorded, and what is missing is said. The core does not know what an application is for. A test keeps the third, and reviews judge the first two. After a trial on 71 changes, a break of the first blocks a change, and a break of the second starts a repair and never stops a landing. [How](design.md#rules-on-trial) | 2027-01-01 |
| Each rule is kept by the strongest means that fits: enforced at runtime, verified by a program before landing, judged by a model, or measured in use. A model is not asked about what a program could enforce. [How](design.md#rules-on-trial) | 2027-01-01 |
| The sessions that build Denden keep the same rules for its architecture as Denden itself. | 2027-01-01 |
| Authority is enforced where the effect happens: the service that changes something checks itself that whoever calls it may do that. That a child may not declare more effects than its parent is needed, but is not enough. This has high priority. [What is open](design-reviews.md#what-a-program-could-check) | 2027-01-01 |
| A new rule is tried before it blocks, so that it is known whether it helps. Later Denden finds such rules in its own failures and tries them, and I decide which are in force. | 2027-01-01 |
| Workers are small, atomic, and interchangeable. The execution plane and the processor plane stay apart. | 2026-12-29 |
| When a plan is used up, work falls back to another way instead of stopping. Definitions of tasks and the scheduler hold that logic, and never a worker. | 2026-12-29 |
| Claude and Codex are interchangeable. The scheduler sees how much of each plan is left, and first uses the plan that would lose the most unused allowance per day until its reset, so that each is used up as it resets. | 2026-12-30 |
| Nothing dead is built on the way to the goal, and nothing throwaway. | 2026-12-29 |
| Knowledge is small pieces with rich links between them, each with versions of its own, such as the parts of a design. That allows reuse of what has not changed, and work side by side, such as one reviewer for each invariant. Tasks are built the same way. | 2026-12-29 |
| Fetching knowledge is one processor, with parameters for what and how much around it. Preparing it for whoever consumes it is another. | 2026-12-28 |
| Retrospectives at the milestones look for lessons, missing features, and changes to the plan. | 2026-12-28 |

<a name="who-decides"></a>
## Who Decides

| Decided | On |
| --- | --- |
| Denden looks after its own deployment on three levels: alone if users notice nothing; with a person's approval if production is affected; and by proposing a step that a person takes, for the ways in and out, basic operations, and security. [How](v2.md#looking-after-its-own-deployment) | 2026-12-30 |
| What it takes to tell people, programs and development sessions apart is built properly and is part of the plan: a list of who may act in Den with a role that only reads, the access rules of my private network as a reviewed file, and an identity on GitHub for sessions, if it makes sense. I take each step on my own accounts myself, and nothing is created there before. [The order](roadmap.md#the-order) | 2026-12-30 |
| Roles and security are handled with discipline, also while I am the only one on Den's private network. | 2026-12-30 |
| I use the box for my requests, and the sessions watch over what runs. | 2026-12-30 |
| The trial of [my signature](roadmap.md#the-first-signed-change), one small change to this document, is done. What else my signature may cover waits for the rehearsal, except for the three areas in the next line. | 2026-12-30 |
| My signed yes lands changes to three protected areas: alerts (`internal/push/`), the use of the plans (`internal/plans/`) and the commands on GitHub (`internal/ask/`). They are small and easy to undo. The rules of landing, logins, spending limits and updates of Den stay off this list for now. | 2026-12-31 |
| How freely a project may be changed is a policy of that project. Some are locked down and others permissive, like the permission modes of an agent's session. | 2026-12-30 |
| Denden's own mode is *reviewed*: another agent approves an ordinary change of a rule, and making a rule looser goes to me. Built for [what Denden lands](design.md#a-models-opinion-on-landing), and not yet for rules in Knowledge. [How](v2.md#settling-a-decision) | 2026-12-30 |
| An agent that wants a rule changed, such as a new invariant, delegates that to new tasks. Policy picks the review: another agent, me, or none. [How](v2.md#when-a-task-wants-more-than-it-may) | 2026-12-30 |
| Pages gather clutter and a design drifts, and cleaning up both is normal work. Denden plans it and does it. [How](roadmap.md#upkeep) | 2026-12-30 |
| A project's policy says which reviews a change needs, such as one or two independent ones, or one by a model and then one by a person. A task assesses the risk, and risk and policy together lead to the plan for the reviews. | 2026-12-29 |
| Items of Knowledge are protected by policies for writing, set for a person and for a project. Some critical ones need a person's approval. | 2026-12-29 |
| What Codex wrote still gets an independent review by Claude where one is required. What guards authorization and checks stays as it is while this is built. | 2026-12-29 |
| In a first review Claude looks for simplifications and Codex for defects, so that Codex's weekly limit lasts. Codex takes both only while Claude's plan is used up. | 2026-12-30 |
| Denden may land several finished changes together. A reviewed change keeps its review if it joins the others without a conflict, and the joined result is checked once. The risk that a fault between two changes passes the check is accepted. [How](roadmap.md#what-holds-a-change-up) | 2027-01-02 |
| An update of Den that leaves the database as it is needs no rehearsal on a restored copy. The risk that a bad version writes to the real data before it is taken back is accepted. [How](roadmap.md#what-holds-a-change-up) | 2027-01-02 |
| I am asked about a change only if it loosens a limit, a permission, or a rule for reviews or landing, if it costs money, or if it can't be undone. Any other change to a protected part lands after its independent review and GitHub's check, and I hear of it afterwards. If it isn't clear which it is, I am asked. This replaces the yes that every change to security, money, landing or upgrades needed since 30 December. For what Denden lands by itself, [a model that did not write the change](design.md#a-models-opinion-on-landing) says which it is, which replaces the trial of a model that may approve pages and documents. Files that hold the rule itself still need me. Features that I did not ask for are still proposed first. | 2027-01-01 |
| While Codex is heading to run out before its reset, Claude alone may read a change that no person has to approve and that touches no contract, and Codex is kept for security, money, the rules for landing, contracts and upgrades. [How that works](design.md#a-second-opinion-while-a-plan-is-used-up). | 2027-01-01 |
| The last part of Codex's week below its stop, at most 5 percent, is kept for its opinions on landing. From there Claude alone searches changes to protected parts for defects, as it does once Codex is at its stop. So fewer changes wait for my yes until the week resets. 2 percent is enough by what was measured, and the stop stays where it is. | 2027-01-02 |
| How many reviews a change needs is a setting of the project, with a number that it wants and a number that it needs. For Denden itself that is two and one. The second review comes only from another provider: a second one from the same provider costs time and money and adds little, so it is left out. The one that is needed is the first review, which Claude gives while Codex's plan is used up. A second opinion is dropped for any delay that its provider reports, not only for a used-up plan, and the change says that it had one review. | 2026-12-30 |
| While Codex is at its stop or used too fast, the pace of Codex's weekly limit comes before a second provider's reading in what sessions land. One reading by Claude, independent of who wrote it, is enough for the ordinary parts of a batch, and Codex reads what is hard to undo: security, money, the rules for landing, contracts and upgrades. Denden's own rules for landing stay as they are. | 2026-12-30 |
| What an approval needs depends on what users could notice, measured by service levels if possible. | 2026-12-29 |
| The standards for approvals are settings with sensible defaults. They include policies for changes that affect production, and for spending. | 2026-12-28 |
| Changes are approved without me if they are obvious, by a stronger model if that makes sense, and by me if needed. Every decision can take that path. | 2026-12-28 |
| What the plan has decided goes ahead. A new feature is proposed to me first. Pull requests are not for me to read. | 2026-12-28 |
| Merging is a setting of an organization, a project, or a person. In this project Denden may merge. | 2026-12-28 |
| Nothing new that costs money starts without my yes. | 2026-12-28 |

<a name="what-i-see"></a>
## What I See

| Decided | On |
| --- | --- |
| The body of a project stays visible when nothing runs, since it shows what is meant to last. This replaces the empty world of 30 December for the body. Jobs still fade. [How it looks](world.md#zoomed-out-to-projects) | 2027-01-01 |
| The top of the world is one smooth zoom, in which all cells become small parts of their project, and it shows every project. Its details are reached from there, with a click as the first idea, and a tab holds them too. The map of the plan as a page of its own is not it. | 2027-01-01 |
| The page of the plan goes. The title of each branch of the project stands inside its bubble, since the bubble is that goal. Its number is not on the map, only in its details and in the tab of the project. A tap slides the details in beside the map. The old address leads to the world. | 2027-01-01 |
| A project is drawn as a body that grows outwards like a job, from its goal to the pieces of its plan, with the jobs around it. What was dropped stays visible, and may fade slowly. It begins with one branch. On a phone, smaller jobs are tried, with less detail before things shrink. | 2027-01-01 |
| To notice from the corner of the eye, to know one's way around, to see patterns and to enjoy it are aims of the world too, beside finding something fast. | 2027-01-01 |
| A project has jobs, and a job has tasks. I suggested the name, and the sessions settled it. A request is what somebody asks for. | 2027-01-01 |
| The world is to be live, and not a history. It shows what runs, and what ended in about the last minute, which fades. What waits for me stays. [What it does today](watching.md) | 2026-12-30 |
| In the world, a request fades as a whole, and not part by part. While it runs, all of it stays: what it did, what runs, and what is planned, as far as Denden knows that already. Each looks different. When the request has ended, its cluster fades in about a minute. | 2026-12-30 |
| The world is to arrange itself anew all the time, in round clusters around the tasks, so that everything fits the screen at hand. Then it needs no zoom. | 2026-12-30 |
| In the world, a decision that waits is to stand out, and to open its page under *For you*. Everything else opens to look deeper. | 2026-12-30 |
| The box in which I write to Denden is at the top of every page, with the tabs, and what I write there is called a request. | 2026-12-30 |
| The world becomes the first page of Den. I tried it on my phone and like it. | 2026-12-30 |
| The world can be scanned: it says only in words for people what goes on, and shows the shape of the execution. I look there for whether all is well, that something is happening, and what each part is about, such as a feature that I asked for. | 2026-12-30 |
| The world is artificial life: each cluster is a cell or an organism, made of the parts of a diagram. It lives by its layout and behavior. The look stays plain, in the direction that it has now, and is not heavily styled. | 2026-12-30 |
| The world runs all day beside my other work. It can be read from a distance, stays light, and needs no input. I lean over to zoom in on something, and after about two minutes without input it drifts back to everything. | 2026-12-30 |
| From a cell of the world I can see what a piece of information or a result really is. I can also hold its work, let it go on, stop it, or write to it, for that cell alone. What I write is recorded, appears in the cell, and changes what comes next. Denden proposes how. | 2026-12-30 |
| A world that lost Den never looks like one that is quiet. When nothing runs, a sentence says why. Both come before the other changes to its look. | 2026-12-30 |
| I can lock the view of the world on one thing for as long as I like. What I inspect stays in place, and the rest gives way around it. | 2026-12-30 |
| At rest, the world shows everything that goes on at once, also on a phone. If there is much of it, everything gets smaller and loses words before anything is cut off. | 2026-12-30 |
| The world has to work by intuition, without care about what a finger or the mouse is moving. On its page the map fills the window under the slim bar, on a large screen and on a phone, and the page does not scroll. Details open in a panel, at the right or from the bottom. | 2026-12-30 |
| On a phone, every page has one slim bar on top, with a menu for the pages and a button for the box. It leaves while I scroll down and returns when I scroll up. What waits for me shows in it. Larger screens stay as they are, but for the page of the world. | 2026-12-30 |
| Den's pages get tests that use a real browser with its own mouse and touch, since what I do with my hands is what they are for. It is worth building the helpers for that now. | 2026-12-30 |
| The world view and Den's pages are pursued briskly, in a lane of their own beside the plan. This replaces the pause of the world view. | 2026-12-30 |
| Den has six tabs: World, For you with Trouble, Project, Bootstrap, Knowledge, and Execution. Project shows the full state of the project, which I asked for after the other five. The other pages open by a link, because the tabs repeated much of each other. | 2027-01-01 |
| Bootstrap answers *How are we doing?* with more pictures: first what is spent, then the progress, the pace, what holds work up, and the list of changes. | 2026-12-31 |
| Stop is no tab, but a control in the corner of every page that turns all of Denden off and on. Who may start it again [stays as it is](design.md#who-may-do-what). | 2026-12-31 |
| Every page has three depths: a summary, details on demand, and below them the stored data as it is, for finding faults. | 2026-12-31 |
| Knowledge shows what Denden has learned: where it works better than before, or can do more. | 2026-12-31 |
| Denden and its pages are not meant to stay as they are. The tab Bootstrap belongs to a phase, and shows that. What follows it is open. | 2026-12-31 |
| *For you* shows only what needs me now, and an entry goes as soon as I have answered it. | 2026-12-31 |
| Den shows how the work itself is going: how fast the plans are used, how fast development moves, and what holds it up, such as too few writers. It starts small. Later it becomes the view from which a system that scales by itself is run. | 2026-12-31 |
| Staying data driven is the most important principle: a tuning choice starts from what was measured, names the number that it should move, and is kept only if it did. | 2026-12-30 |
| A design is judged by observability, controllability, graceful degradation, scalability and replication. Observability may be built ahead of need. | 2026-12-30 |
| Denden should grow to where it needs Kubernetes, also to start and end workers by the load. It is a direction without a date, and is planned for technical questions and cost first. | 2026-12-30 |
| A request tells its whole story: where it came from, what happened, which sources and knowledge it used, and what came of it. | 2026-12-30 |
| Ideas are not kept for after Denden is bootstrapped. They stand lower on the one list, and Denden works down that list whenever nothing higher can go on, also while the days without a session are counted. | 2026-12-30 |
| Work goes on in many parts of the plan side by side, where they do not wait for each other, at a reasonable use of the plans. | 2026-12-30 |
| The world has no buttons for moving or zooming, except one link in words that leads back to the whole. | 2026-12-30 |
| Zooming in the world shows more, and not only larger. It begins with the names of single steps, which are seen only from nearby. | 2026-12-30 |
| The world is a place: one learns its geography and recognizes who lives there. Its cream-colored, quiet look is part of what Denden is. | 2026-12-30 |
| A cell of the world represents the [whole request](world.md#what-a-cell-shows): where it came from, what happened and how it went on, what sources and knowledge were pulled in, and what the result was. Things outside Denden, such as a pull request, have shapes of their own in it, joined to its tasks, that lead to the real thing. | 2026-12-30 |
| In the world, what waits for me and what is in trouble matter most and stand out by themselves. | 2026-12-30 |
| In the world nothing jumps, and things push each other to make room. A new part pushes its neighbors, they push the border of their cell, and the cell pushes the cells beside it. When something ends, the others settle back. That shows how the system works together and changes. Readable titles over the cells, and a click for more, stay. | 2026-12-30 |
| The world is moved like a game, by intuition: it arranges itself, two fingers zoom, and a tap goes to a part. With a mouse, dragging moves it and the wheel zooms. It has no buttons for that, and its layout does not need the zoom. | 2026-12-30 |
| The page that says how Denden is doing becomes the board of its way to being [bootstrapped](roadmap.md#days-without-a-session): what has been done, and a graph of how much of its work needs no session, growing, and measured all the time by the running system. | 2026-12-30 |
| That measure is strict: a change counts as helped if a development agent intervened or guided it in any way. My own part does not count as help, and is shown beside it, because one may shift to the other over time. | 2026-12-30 |
| Decisions, alerts, and reports for me are pages in Den: summarized, drawn, and linked to what is around them. | 2026-12-28 |
| A notification says in a few words what is needed, beginning with what I am to do, and they may be read on my locked phone. Nothing else of the question goes along. | 2026-12-30 |
| How much of each model plan is used may be public, in the answer to `/denden status`: the provider, the window, the percentage, the percentage at which Denden stops, when it resets, and how old the reading is. Nothing else of a plan, and no amount of money. | 2026-12-30 |
| A tap on a notification goes to its page in a page of Den that is open, and opens a new one only if there is none. | 2026-12-30 |
| A task can say that it does not know, at every stage. That is escalated like any decision, and is not turned into a proposal. [How](roadmap.md#saying-that-it-does-not-know) | 2026-12-30 |
| A question that I do not answer expires after a while, and that is never a yes. [How](roadmap.md#saying-that-it-does-not-know) | 2026-12-30 |
| A decision offers likely answers, putting it off, more context, and a text of my own. Putting it off moves it to the end of my list. | 2026-12-28 |
| Details open on demand instead of filling the page. | 2026-12-28 |
| The use of a plan is shown as a share of it, and not as money. | 2026-12-28 |

<a name="not-confirmed"></a>
## Not Confirmed

Taken for now, until I say otherwise:

- Denden marks a single piece of the plan as done, with its evidence, and I confirm only a whole branch. The
  repair of a goal of operation that no longer holds goes ahead of new development, within today's limits.
- In the drawing of a job, each step keeps one place, and its other links are drawn across.
- When [goals](roadmap.md#what-stays-firm) are in each other's way, being dependable comes first, then
  Denden developing itself, then cost.
- The reviewed files on `main` are the source of a project's rules and settings, and of whatever
  gives or limits rights.
- While Claude is out of quota, a change of more than a low impact waits if Claude is back
  within a few hours. Otherwise I am asked.
- A person is one more way to do a task. The scheduler never loosens what a task needs, and
  falls back only as the policy says.
- A task states what it needs, a worker what it offers, and no task names a provider.
- Taking a rule away counts as making it looser. So does a change that cannot be told apart.
- My own decisions, and a project's mode, change only with my yes.
- On the phone, a decision took me moments, and the brief was enough to feel sure. I also know
  this project well: a brief has to be enough for somebody who does not.
- In the world, cells that are being worked on breathe, and quiet ones stand still and are a bit dimmer.
- In the world, a faint tint and the posture of a cell show its kind of work, such as writing or reviewing.
  Both are the working design, and I judge them once I can see them.
- If two ways are equally good, the better one is that which does not assume that every project is
  code, or that Denden has one user.
- At night Den recovers alone, or else stops safely without loss, and tells me in the morning.
- What people want to do in Den is to ask, get it done, decide, see what goes on, and stop it. How each is
  measured is open. Open too: an ordinary release goes out alone while people can
  still do what they came for, and needs approval only if too much has gone wrong lately.
- Knowledge in small pieces, and as a service of its own, stays last in the order, unless a review
  finds a broken rule that nobody had noticed.

<a name="ideas-of-mine"></a>
## Ideas Of Mine

Suggested, and not decided:

- **A request knows what I was looking at,** such as the tasks, decisions and Knowledge on the
  screen, and what I viewed shortly before, with less weight the longer ago. It helps Denden to
  understand me. What I viewed stays private.
- **A measurement can start work,** such as how Den is used, or how fast it changes. Above all, a
  state that is wrong is detected and leads to finding the cause and a repair, perhaps with
  Prometheus' Alertmanager or something like it, and retrospectives write the rules. The
  [sketch](ideas.md#measurements-that-start-work) says how.
- **Documents that follow a schema,** which the check enforces, so that a program can take what
  changed into Knowledge without a model. For the [pieces of Knowledge](v2.md#pieces-from-documents).
- **The plan for the reviews made by a program,** if policy and risk lead straight to it.
- **A file of the design on GitHub that Denden watches,** to keep design and Knowledge the same,
  if that is not too expensive.
- **A person's review while a plan is used up,** as a fallback.
- **Projects that are not code,** such as research, planning meals, or personal organization, with
  requests that take a photo, and more services that Denden acts on than GitHub. They come after
  bootstrapping and before another software project. The
  [sketch](ideas.md#projects-that-are-not-code) says how they would fit.
