# Ideas Beyond The Plan

Everything that might come one day, and what was decided about it. Nothing here is
planned: an idea needs evidence from use, and a proof in the [roadmap](roadmap.md),
before it becomes work. A rejected idea stays, with the reason.

What does a result I trust cost? The [proposed hierarchy](v2.md#from-knowledge-to-work)
and [experiments](roadmap.md#experiments)
now give that question a first workload. This page keeps the wider possibilities.

These are condensed from the
[original concept](https://github.com/davecarr1024/davecarr1024/blob/main/future-project-designs/denden-origin.md)
and two later concept texts, which the history of this directory keeps.

## Tasks And Composition

- **Plans as data:** a task submits a typed plan with branches, repetition, and
  cost, checked before it runs. The meaning of a result stays in code, or the
  scheduler becomes a rule engine. *Not now: tasks that submit, hand off, and end are
  enough.*
- **Forecasts** of work not yet known in detail. They name who estimated, are
  compared with what happened, and never change a cap or an effect.
- **Several attempts on purpose:** speculation, candidates with a chooser,
  agreement, and splitting into parts.
- **Working on an assumption** that another branch is testing. The assumption is
  named in input and result, so it is not taken for fact, and gives no right to act.
  *Open: a first use could be [testing a finding while it is fixed](#developing-with-denden).*
- **Sharing work** that is unfinished, or used across unrelated requests, with fair
  cost and cancellation.
- **More processors:** SDKs in other languages, short-lived and serverless workers,
  and large values in object storage.
- **Contract conversions** as ordinary work.
- Extend the [review independence tests](v2.md#ready) to research. Two
  reviewers may have reasoned separately from the very same bad source.
- **Values that carry their evidence:** checked, observed, claimed, or decided.
  *Not now: contract rules, refs, and approvals cover it.*

## Failure And Escalation

- **A policy for each failure reason:** more knowledge, a better model, repair, a
  clearer request, more budget, or a person. The policy is a visible graph of tasks.
- **Escalation** from a cheap implementation to a better one, with limits on depth,
  cost, and time.
- **Continuing any loop** in the scheduler, which would count rounds itself. *Not now:
  the [review loop](v2.md#the-loop) counts its own with ordinary handoffs.*

## Scheduling

- **Priorities** for projects, requests, and tasks, and ways of giving way: stop
  starting, finish, cancel, or save and resume.
- **Several projects at once** come after Denden is bootstrapped. Each has a priority that I can change, and one
  with a low priority still gets on, unless resources are tight. How the plans and my attention are shared
  exactly is open. Until then, new work does not assume a single project where that costs nothing.
- **Readable policies:** cheap, balanced, or fast, against deadlines, quality,
  interruptions, and fairness.
- **Using the graph:** longest remaining path, bottlenecks, finish dates, and needed
  resources. The aim is a verified result soon.
- **What an answer is worth:** a cheap look, or a question to me, that settles much
  goes first.
- **Preparing ahead** with idle capacity. *Not now: one machine gains little, and it
  can use up a limit that real work needs.*
- **A chart of time** and the price of speed: what the same work costs slow or fast.
- **One offer for several tasks,** such as one call that analyzes a source for three siblings.
  Only for siblings under one owner that change nothing outside, each with its own lease,
  result and right to be cancelled, with shares of the cost agreed before it starts, and never for [reviews](v2.md#what-two-tasks-can-share).
  *Not now: first measure that siblings share a large input that no cache already saves.*
- **Searching among such offers,** with a limit on how long and at what cost. *Not now: first,
  two batches written by hand have to compete for the same work.*

## Money And Quality

- **What my attention is worth** when [comparing implementations](v2.md#learning-which-offer-to-take).
  Can a measured delay tell us when to ask and when to spend another attempt?
- **Budgets in levels:** month, project, request, resource, or provider, with soft
  limits that ask me.
- **A monthly budget for machines,** shared among projects.
- **Other resources:** processor time, storage, network, and my attention.

## Models And Machines

- **Choosing implementations** by ability, price, quality, speed, what they may see,
  and my time. Fixed comparisons for now: one person's history is too little for a
  market.
- **More kinds of model,** small open ones and ones for images, sound, and
  embeddings; self-hosted and shared, with batching and scaling to zero.
- **Scaling** workers and models separately, as the load asks for it: more writers while much work waits and
  a plan has room, and fewer when not. The [direction](roadmap.md#v6-reach) says what comes before Kubernetes.
- **A deployment described in files:** first Terraform for the machine and what is around it, and
  Kubernetes once there is more than one machine. Then administration is indirect: a change of a file is
  proposed, reviewed, and applied like any other, and one can go back.

## Knowledge

- **A directory of useful work:** contracts, workers, results, budgets, and
  examples, searched before a request is split.
- **Knowledge of every kind:** projects, designs, decisions, preferences, documents,
  research, people, and results, linked.
- **Vague notifications** as a setting of a project whose content is private: they then say only that something
  waits.
- **Settings in levels,** from organization to task. Defaults can be replaced, and
  requirements cannot be weakened.
- **Selecting knowledge** by expressions over links, versions, relevance, freshness,
  and access, and preparing it for a model or a person with its sources.
- **Knowing itself.** Let tasks query historical capabilities, choices and
  costs across projects within their rights. Keep [operational authority](v2.md#who-owns-what)
  with the component responsible for each fact.
- **What rested on this:** a value names what it rests on, and a change offers its
  users for another look. Nothing is reversed by itself, and Denden does not compute
  belief.
- **Possible worlds:** a backup restored into a separate copy without workers or
  credentials, proved to stay apart. *Decided: not worlds in one database, because
  restoring is planned anyway.*
- **Private knowledge,** with encrypted backups and kinds of sensitivity that say
  where a copy may go.

## Views

- **Answers of models belong in views** in the long run, and are found there again. Two
  questions to a model are rarely the same word for word, so this needs approximate reuse.
- **Approximate reuse,** or fuzzy matching, without slow drift along a chain of near matches.
  A view only says how close a match is, and what differs. Each contract says whether near
  matches are allowed. What is close enough may belong to the policy, for a review to the
  [review policy](v2.md#ready). A first case was measured: a review that
  still counts after `main` moved, if the change itself is identical. Of about 91 versions reviewed
  on 30 and 31 December, counted from the records of the requests that opened a pull request, 4 were reviewed again for that reason, and one of these
  repeats found a real point that the first had missed. So it is not worth building now, unless I
  decide otherwise. It is counted again when signed changes are common, since they wait while
  `main` moves. The smallest rule would be: the text of the change is identical, and `main`
  touched neither the rules of reviews nor a folder that holds a changed code file.
  *Proposed, not decided: a near match is first a hint. It goes into the new task as an input,
  with a link to its view. It becomes the answer itself only where the contract allows near
  matches, the policy calls this one close enough, and that was measured to be safe for
  this kind of task.*
- **Small pieces,** so that most of a repeated job is reused.
- **Retiring in groups,** by contract, with a preview of what depends on it.
- **Asking for a fresh result,** or checking whether an old one still holds.
- **Prefetching.** When would the [measured savings](v2.md#what-two-tasks-can-share)
  justify reserving resources for material that might go unused?

## People

- **Requests in plain words,** which a task turns into proposed work, using what I
  am [looking at](roadmap.md#v4-attention).
- **One question in several places,** answered once.
- **Reports of any request:** asked, done, checked, decided, and left.
- **Scheduling my attention:** batches by subject, quiet hours, working sessions.
- **Fitting its person:** inferred preferences are proposed as settings. *Decided: it
  never adapts by itself, because a wrong guess would change how it works unseen.*
- **Finding the right person** by duty, knowledge, authority, availability, and
  independence.
- **Several people** with identity, permissions, and audit.
- **Several Dendens,** each with its own owner, offering contracts to the others.
  *Not now: callers need permissions first.*

## Measurements That Start Work

A measurement can start a request, much as a rule for an alert calls a person. It is one more kind
of event for the desk that starts work, and needs no desk of its own.

**One part starts work without being asked, and three things use it:** an alert, a measurement, and a
[review that is due](design-reviews.md#what-denden-needs-to-do-this-itself) after so many landed changes. Each is a
rule with a condition over what is recorded. The part looks at the rules at intervals, and for one that is
met it submits the request of that rule, with a key made of the rule and of what met it. So a restart, or a
second look, starts nothing twice. It decides nothing else: what to do is in the request, and
whether there is room is for the scheduler. The first rule to use it brings it along. It is
built once, and not for each of the three.

- **A rule** names a measurement, a threshold, how long it has to hold, and the request that it
  opens. Rules are state of the project, so they change as its
  [other rules](v2.md#who-owns-what) do.
- **Limits:** one open request for each rule, a pause after it ends, a cap from a budget that was
  approved before, and the usual approvals for whatever the request wants to do.
- **States that are wrong come first,** before thresholds that need tuning. An alert starts a task
  that finds the cause with evidence. Its finding becomes a request for a repair, with the usual
  approvals, and then a check that the alert has cleared. If that fails, or is out of reach, I
  hear of it once.
- **Retrospectives write the rules.** Each proposes one for a problem that could have been seen
  earlier. The rule is first tried on past records, to see that it would have fired, and how
  often wrongly.
- **One loop for every signal:** notice it, act if a safe answer is known, check whether that helped, and
  tell a person if it did not, with what was tried, and always where I asked for a warning, such as for the plans. Quick signals go to the scheduler: a plan that
  runs low changes the choice for the next task. Patterns go to the planner, which may start work. There
  is one attempt at a time for each kind of signal, with a small budget, and it never loosens its own
  limits. The same signal coming back goes to a person.
- **It has to help.** The request names the number that it should move, and that is measured after
  the release. A rule whose requests do not help is reported, and not repeated.
- **What Denden records already comes first.** A server for metrics needs a reason of its own.

[Upkeep](roadmap.md#upkeep), started by the number of landed changes, would be the first to use it.

## The World Outside

- **Events** from GitHub, timers, feeds, mail, calendars, builds, and monitoring,
  checked for sender, duplicates, rate, and trust.
- **Chains that keep projects alive:** a repository change updates knowledge, finds
  an outdated document, and proposes a change, each step visible and limited.
- **Text from outside is data,** never an instruction. *Holds from V1.*
- **Effects outside** that survive a lost answer without happening twice, on
  [more services](#projects-that-are-not-code) than GitHub.

## Seeing It

Beyond the [world view](v2.md#the-world-view) and [V4](roadmap.md#v4-attention):

- **Pages** for projects, graphs, knowledge, views, and machine load.
- **Clusters** from shared knowledge and time.
- **Pictures** of what supports a conclusion and where resources go, with estimates
  only if recorded, and of what one more unit of them really changes.
- **Telemetry** with bounded retention, redacted details, and task IDs in traces.
  Summaries and evidence links are knowledge.

### The World As A Place

Suggestions of 30 December for the world view, as input and not decided. They go beyond its
[direction](world.md).

*Soon, once what is [decided](decisions.md#what-i-see) is built:*

- **More that moves with a meaning:** an impulse along a line when work is handed out, a ripple when it
  succeeds, a small one back for another try, and a cell that settles and shrinks when it is done.
- **What work waits for is an object of its own,** fixed in place and unlike a cell: GitHub, each model's
  plan, a person. Waiting work is connected to it, so that a bottleneck can be seen.
- **Pointing at something says what it is,** and *Why?* leads from cause to cause, each a link to its
  evidence: it waits for a review, the review for a plan, and the plan until a time. The inspector
  answers in plain words what this is, why it exists, what it waits for, what depends on it, what comes
  next, and what I can do.
- **Selecting something dims the rest** and lights up what it depends on, or what would start to move if
  it were resolved.
- **Easier reading:** no line runs through a name, less important names go first when space is short, and
  sleeping, blocked, and waiting for something outside look different, never by color alone.

*The next large step:* **zoom shows more, and not only larger.** It begins with the
[names of single steps](world.md#order-of-work). Then from projects and their health, to
requests as cells, to the tasks inside, to attempts with their inputs, outputs, and costs, to single
pieces of knowledge and evidence. Zoomed out, each closes into one sign.

- **The step from requests to projects is decided** and comes next, as [one smooth zoom](world.md#zoomed-out-to-projects).
- **One map for all layers.** Projects, the parts of a project's plan with how far each is, the requests of
  a part as cells, the steps in a cell, and perhaps what a step made. Zooming moves between them, and each
  layer is alive and can be acted on. So the progress of a plan is seen on the same kind of map as the
  work, and this may become the main way to use Den.
- **What it needs first:** the plan as data, which the [planner](standing.md#sketch-of-the-planner) begins, and
  a map in which the layer decides what is shown, and not the scale in many places.

*Later:*

- **Replay:** the night in a minute, with pause, steps, and a jump to what mattered, and a look at a
  failure as it was then. It may lead to [practice and what-if](#replay-and-practice). The world itself
  stays live, and no history.
- **Modes of the map** on the same places: activity, health, cost, time, attention, knowledge, resources,
  and permissions.
- **Planned work as outlines,** dotted if it depends on a condition, and paler for alternatives.
- **Places that last:** related work grows near one another, projects get quarters that one comes to know,
  and a place can be pinned.

*Left out until it is missed:* many shortcuts for mouse and keys, a full bar of resources, and a feed of
events.

## Safety

- **Recovery drills:** how long restoring takes, what a snapshot holds, and what
  could be lost, with keys kept outside exports.
- **Permissions for each task,** which can be withdrawn. Changing and merging are
  different rights.
- **Halting and recovering** without the scheduler.
- **Backup as ordinary work,** budgeted, with a stated limit on loss.
- **Knowledge as readable files in Git,** beyond the shared rules.
- **Less trusted models** for narrow work, without the system's authority.
- **Modes for how freely a project's rules may change,** like those for what an agent may do:
  *locked*, *ask*, *reviewed* and *open*. Each is a named set of defaults for the [standards of
  approval](design.md#standards-of-approval) and brings no checks of its own. *Not now: with one
  project, its standards say it already.*

## Developing With Denden

- **Previewing policy changes** across all projects. Extend [resolution for
  one change](v2.md#resolving-policy) to show which queued work would wait,
  what it would cost and which decisions would need to be made again.
- **Administration** through pages and the command line with the same permissions.
- **Other projects of mine,** each with its own process, and review rules as their
  settings.
- **Helping me not to be stuck:** find what blocks, bring back earlier work, try
  other ways, suggest a smaller step, or ask.
- **Old projects stay usable,** and something learned elsewhere can bring one back.
- **The [retrospective](roadmap.md#finishing-a-milestone) as an ordinary task.**
- **Testing a finding while it is fixed,** cancelling the fix if the finding is
  refuted. Only I can close it. *Open: start after V2, if about one in five of the
  last thirty judged findings was wrong.*
- **Improving itself** by small reversible experiments with their own budget, never
  widening its authority.
- **Reviewing one file at a time,** so unchanged files are not read again. *Not now:
  no evidence that reading everything costs or misses too much.*
- **Judging models** by known cases, kept as knowledge with results and versions.

## Sharing It

- **Free and open-source software that professionals can use,** starting with
  reliability work, independent of anyone's proprietary systems. *Open: my own use
  proves it first.*
- **What that needs:** a license, extension points, API keys, easy installation, and
  permissions.

## Incidents And Reliability

A real service is needed to try this.

- **An incident is a project** with its own graph, budget, rights, and history, and
  everything less urgent gives way.
- **Many looks at once,** each returning observations with evidence.
- **Debugging with hypotheses:** predictions, evidence, and open questions are typed,
  and disproved ones are kept.
- **A page for whoever leads,** with state, decisions, timeline, and requests.
- **Repair is apart from diagnosis,** with its own permission, preconditions, undo,
  and proof. Being sure of a cause is no permission to act.
- **The report comes from the record;** a model only makes it readable.
- **Skills that learn from use,** versioned with their tests and tried on known
  incidents first.
- **From reasoning to programs:** what a model works out repeatedly becomes a
  procedure, then a program, compared before use.
- **Upkeep in quiet times:** regressions, drift, upgrades, old alerts, and test gaps.

## Replay And Practice

The [known cases](roadmap.md#milestone-3-first-review) are its first form, and
practice incidents have their [evidence](roadmap.md#v6-reach).

- **Replay** tells apart showing what happened, rerunning old inputs, asking a new
  implementation, and simulating. It says what it cannot recreate.
- **Wheel of Misfortune:** a past incident as an exercise, with the same contracts
  and other sources. *Decided: known cases will do most of it, so no module.*
- **No hindsight:** only the judge sees the cause, and neither workers nor views may
  leak it. A later model may have learned a public case.
- **Invented incidents,** best made by faults put into a real system. *Not now:
  supposed outcomes as the truth to judge by.*
- **Measuring a diagnosis** by evidence, honest doubt, time, cost, safety, and my
  effort, on cases nobody tuned on.
- **Learning how to investigate,** by simple rules before any training. *Not now:
  known cases come first.*
- **People and models teach each other** by comparing investigations.

## Other Uses

Denden becomes more general by solving real problems, not imagined ones:
**research** that stays up to date; **creative work** with candidates and choices;
**simulation** over many settings; **distributed systems** as a subject; **my
projects as a whole**; **knowledge** gaps and staleness; and **intellectual work**,
by changing one part and measuring.

## Projects That Are Not Code

Ideas that stand [lower on the list](standing.md#what-comes-first). One of them comes
before another software project, because it is a better test of whether Denden is general. Nothing is built for them now. The kinds of project that come to mind are research and writing, with a manager of
references as a source; planning meals; personal organization; the configuration of a machine; and making images, which is more
a step that other projects use than a project of its own.

Planning meals shows that the parts would be the same as for code:

| In the project | In Denden |
| --- | --- |
| What is there now | State of the project, with [one owner](v2.md#who-owns-what) |
| This week's wishes, occasions, and goals | A [request](design.md#proposals) |
| The pattern that each week follows | A standing [policy](v2.md#resolving-policy) of the project |
| From the pattern to a finished plan | Small [tasks](design.md#tasks-children) in order |
| What was tried, and how it went | [Knowledge](design.md#knowledge) |

- **Ask only for what is new.** Denden knows the state and the pattern, and asks what is different
  this time.
- **I talk, and Denden keeps order.** A person uses plain words and looks at the state on a page,
  without files, a console, or GitHub.
- **Requests take a photo,** such as one of a page of notes. A task reads it, and the person sees
  what was understood before it counts. What the photo says is
  [data, and never an instruction](#the-world-outside).
- **Bring in what exists.** Rules, items, history, and the usual steps come out of a chat that
  works already, as one import. The person confirms rules before they become policy, in line with
  [keeping what works](philosophy.md#keeping-what-works).
- **Act on more services.** Each kind of action is a small worker with a declared contract that
  says what it changes and whether that can be undone, and the
  [policy](v2.md#resolving-policy) says who approves it. GitHub is the first such service and no
  special case, so new code does not tie the planner or the scheduler to it.

**Before a private project starts,** its data has to stay away from every public repository, in
requests, results, logs, and backups. There have to be roles that say who and what may read and
change it. A worker then reads only what belongs to the projects that it serves, copies of private
Knowledge are encrypted, and what a request was given can be deleted.

What else such a project needs:

- **A place for its rules** where there is no repository, and a box that knows which project I mean.
- **State that changes,** with one owner, a history and a way to undo, apart from Knowledge.
- **Quick answers beside long work.** A short question must not wait behind an edit of half an hour. A worker
  for each project may do before there are priorities.
- **A start at a set time.** The planner's choice, which is named after its hour, is a pattern for that.
- **A regular report is a page** that the next one replaces, and not a decision that piles up.

## Open Questions

- What belongs in a contract, and what in a scheduling policy?
- How much forecasting is practical, and how is doubt shown?
- When is speculation, or waiting for something cheaper, worth it?
- How is knowledge combined so that it stays explainable?
- How is *close enough* measured, and where does recomputation begin?
- How do stored views respect permissions that changed later?
- How much of a large graph and its schedule belongs on a page?
- When should the system interrupt me rather than go on alone?
- What should not become a distributed system?

## Not Wanted

Besides what the [philosophy](philosophy.md#what-i-do-not-want-denden-to-become)
lists:

- **A custom distributed database** in Denden. PostgreSQL is the authority.
- **An agent that changes its own control plane,** rights, or checks. A reviewed and
  approved change to that code is ordinary work.
- **A privileged coordinating agent.** There are only tasks.
- **A separate engine for each use,** where tasks can express it.
- **Hypotheses, beliefs, or confidence in Knowledge or the scheduler.** They are
  types of one use.
