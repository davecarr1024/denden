# Ideas Beyond The Plan

One use for How much does a trusted result cost? If I change how a task
is divided, supplied with knowledge or staffed, what happens to the time and
money it takes to get a result I trust? An idea here needs evidence from
use and a proof in the [roadmap](roadmap.md) before it becomes work. Keep
rejected ideas and the reason. The [design](design.md) names what already runs.

## Sources

These are condensed from the owner's concept notes. The section references
below point to the [original concept](https://github.com/davecarr1024/davecarr1024/blob/main/future-project-designs/denden-origin.md)
(§), *Long-term Directions* (LT) and *Emergent Computation* (EC).
Look in the history of this directory for
`long-term-directions.md`, `emergent-computation.md`, `post-v1-concept.md`,
`philosophy.md` and `visual-identity.md` as of 2026-12-27. The [philosophy](philosophy.md) explains the name.
 Choices made for now are provisional engineering judgments.

## Tasks And Composition

- **Plans as data.** A task submits a whole typed plan, with chains, branches,
  conditions, repetition, and alternatives, and says what would cancel a branch and what
  it may cost. A plan whose types do not fit is refused before anything runs. The
  scheduler sees the shape of the work and need not understand its subject. What a
  result means for a branch stays in the code of the task that made the plan, or the
  scheduler becomes a rule engine. (§5.2, §6.4, EC 2) *Not now: tasks that
  submit others, and drop them by handing off or ending, are enough*
- **Forecasts.** Work that is expected but not yet known in detail is recorded as
  *forecast* or *planned*, so that the scheduler can prepare for it. Its estimates are
  revised as work runs. They name who made them, because that is often whoever wants
  the work to run. Before they are trusted, they are compared with what really
  happened. They may influence order, but never a cap or an effect. (§6.4, EC 2)
- **Several attempts on purpose.** Speculative attempts, where the first good one
  wins; several candidates and a task that chooses; agreement between several; and
  work split into parts. (§7.4, EC 5)
- **Working on an assumption.** While one branch tests whether something is true,
  another already prepares for the case that it is. The assumption is named in the
  input, and the result has a type of its own that repeats it, so that it is never taken
  for a fact. It gives no right to act. A model can still copy conditional text into an
  ordinary value, and no type prevents that. Work that is useful only under the
  assumption can be cancelled if that falls. (EC 1) *Open: a first use could be
  [testing a finding while it is fixed](#developing-with-denden)*
- **Sharing unfinished work.** Two tasks that ask the same question at the same time
  wait for one answer, with a fair way to share its cost and to cancel. (§13.1)

- **Using results across branches.** Two unrelated requests use the same piece of
  work, although their requests were worded differently. Today a task may depend
  only on its siblings. (§6.2, EC 1, EC 3)
- **A processor written in another language.** The API allows it. Only Go has an
  SDK. (§5.2)
- **Short-lived workers.** Workers that start for one task, also as serverless jobs.
  (§7.1)
- **Large values.** Blobs in object storage: images, logs, snapshots. (§7.5)
- **Contracts that change.** Conversions between contract versions as ordinary work.
  (§25)

- **Independence as part of a contract.** A task asks that the work behind its value
  was done by separate minds, and the scheduler can show that it was. This has to
  fit the contract rule, which hides who did the work. It would serve reviews,
  research, choosing among candidates, and checking.
- **Values that carry their evidence.** What a program checked, what was observed, what
  an implementation only says, and what a person decided are told apart, so that the
  next task relies on the evidence and not on who did the work. (EC 18) *Not
  now: rules of contracts, refs, and the planned signed approvals will cover what is
  needed*

## Failure And Escalation

- **Resolving a failure by its reason.** Each reason has a policy: get more
  knowledge, use a better model, repair, ask for a clearer request, ask for more
  budget, or ask a person. The policy is itself a visible graph of tasks.
  (§8, §8.1)
- **Escalation between implementations.** A cheap one tries first, and a better one
  takes over when it reports that it cannot. (§8.1, §10.3)
- **Bounded recovery.** Limits on depth, added knowledge, added cost, and time.
  (§8.2)
- **Continuing any loop,** not only reviews: drafts, searches, and repairs that run
  again until they are good enough.

## Scheduling

- **Priorities** for projects, requests, and tasks. Changing a project's priority
  changes the order of all of its waiting work. (§9.1)
- **Giving way.** Stop starting work, let it finish, cancel it, or save its progress
  and go on later. (§9.1)
- **Policies that can be chosen and read:** cheap, balanced, or fast, against goals
  such as deadlines, quality, few interruptions, and fairness. (§9.2)
- **Using the graph.** Longest remaining path, also where it depends on a condition,
  bottlenecks, what can wait, when it will be done, and what resources will be
  needed. The aim is a verified result soon, not the end of every task. (§9.3, EC 3)

- **What an answer is worth.** A cheap look that rules out much costly work can go
  first, and so can a question to me that settles something for several projects. The
  estimate is kept apart from what the answer turned out to be worth. (EC 6)
- **Preparing ahead.** Idle capacity gets inputs ready that later tasks will probably
  need, and work goes where its inputs or its model are already loaded. Work
  that needs the same inputs can be grouped. What is prepared may never be used, so
  its cost is weighed too. (EC 3, EC 4) *Not now: one machine gains little,
  and it can use up a subscription's limit that real work needs*
- **A chart of time** that shows what ran, what runs, and what is expected, for
  every project. (LT 5)
- **The price of speed.** I ask for the same work cheaply over days, or fast for
  more, and see what each would cost. (LT 5)
- **Rounds.** Weighing another round of an improving loop against other work.
- **Optimization as a task.** A task proposes a schedule, or a better plan with the
  same meaning, guarantees, and rights, and the scheduler checks and applies it. The
  plan that was asked for stays readable beside the one that ran. It may change order,
  delay, sharing, and the choice of implementation, and nothing else. A simple policy
  always works without it. (§9.4, EC 3)
- **Explaining the schedule:** why this ran now, and that did not. Once the scheduler
  chooses by anything else than age and the order of offers, the transition that starts
  an attempt should record the rule and its numbers. (§9.3, §18, EC 3)

## Money And Quality

A worker could use the least expensive model that satisfies a narrow contract,
escalating only on evidence. The [model rule](v2.md#reviews), conformance tests,
provenance, caps and permissions still apply. Count the person's time too.

- **Budgets in levels,** for a month, a project, a request, a kind of resource, or a
  provider, with soft limits that ask me. (§10.1, §10.2)
- **Cost of an accepted result,** with failed attempts, escalation, and repeated
  work counted. (§10.3)
- **A monthly budget for machines,** shared out among projects, which one large
  project may use for a while as the others go on in the background. (LT 7)
- **Other resources than money:** processor time, storage, network, and my
  attention. Scarce attention can justify a costlier model, and a small budget more
  work for me. (§10, EC 5)

## Models And Machines

- **Choosing an implementation by what it can do,** its price, its quality so far, and
  what it may see. Its record also shows how long it takes, how often it fails, how well
  it knows its own doubts, and how much of my time it costs. Prefer fixed
  comparisons for now. One person's history gives too little data for a market. (§5.3, §11, EC 5)
- **More kinds of model:** small open ones for sorting and extracting, and special
  ones for images, sound, and embeddings. (§11)
- **Self-hosted models** shared by projects, with batching, warm capacity, and
  scaling to zero. (§11.1)
- **Scaling** workers and models separately, and starting costly machines before the
  work that needs them is ready. (§6.4, §11.2)
- **Kubernetes,** or another way to run on several machines. (§21.3)

## Knowledge

- **A directory of useful work.** Index contracts, compatible versions, workers,
  recorded results, budgets and examples as knowledge. Before splitting a request,
  check whether a task already does it. Keep the scheduler responsible for
  admission. (LT 10)

- **Knowledge of every kind:** projects, designs, decisions, preferences,
  documents, issues, constraints, research, people, and results, with links
  between them. (§12.1)
- **Settings in levels:** organization, person, project, path, and task.
  Defaults can be replaced. Requirements cannot be weakened. (*post-V1*)
- **Expressions that select knowledge:** join, filter, follow links, leave out,
  override, pin a version, weigh by relevance, and require freshness or access.
  (§12.3)
- **Preparing knowledge as a task.** The same knowledge becomes a prompt, a file
  tree, or a page for a person, and keeps its sources. (§12.4)
- **Getting more when it is not enough,** by following links outward, within limits.
  (§12.5)
- **Knowing itself.** Contracts, implementations, results, and costs as
  knowledge that other tasks can read, to plan or to look for trouble. The
  scheduler stays the authority. (§13.5)
- **What rested on this.** A rule for new contracts: a value names the refs it rests on,
  and what its task read beyond the input, by ref or commit, or by the time of reading
  if the source has no fixed state. When one of these changes or is contradicted,
  whatever used it is offered for another look, by importance: conclusions, stored
  views, which can be retired together after a preview, and open questions, which are
  asked again or withdrawn. Nothing is reversed by itself, and old conclusions stay in
  the history. Whether other evidence still holds one up is for whoever looks: Denden
  should not compute belief. (§13.4, §14.4, EC 7)
- **Possible worlds.** To try another design or scenario, a backup is restored into a
  separate copy that starts without workers and credentials. A first use must prove that
  the copy stays apart, and that its unfinished tasks go on only when I want it. A
  finding returns to Den as an ordinary request that names its origin and its
  assumptions. A small world is only an assumption named in the input. The source of an
  observation is named there too, so that a hypothetical value is never taken for a real
  one. (EC 8) *Decided for now: a separate copy and not worlds that share one
  database, because restoring a backup is planned anyway*
- **Private knowledge,** with encrypted backups.
- **Kinds of sensitivity.** Each item says who may read it and where a copy may
  go, so that a backup or an export can choose.

## Views

- **Approximate reuse.** Each contract says what is close enough: age, a number of
  revisions, the same interfaces, a small difference, or a judgment that two inputs
  mean the same. (§13.2, §13.3)
- **No slow drift.** A chain of near matches must not carry a value far from the
  inputs it was made for. (§13.3)
- **Learning what is close enough** from use, with exact matches kept where they
  matter, and thinking again when a contract changes. (§13.2, §25)
- **Small pieces.** Tasks small enough that most of a repeated job is reused.

- **Retiring in groups.** all that came from one contract, with a preview of what depends
  on it. What came from one item is part of [what rested on this](#knowledge). (§13.4)

- **Asking for a fresh result** although a matching view exists. (§13.4, LT 9)

- **Checking again** whether an old view still holds, instead of making it anew.
  (§13.4, EC 7)
- **What reuse saved,** in cost. (§18)

## People

- **Requests in plain words.** A task interprets what I ask and proposes work.
  (§14.1)
- **What I am looking at is part of the request.** "Make this simpler" works,
  using [the recorded references](roadmap.md#v4-attention). (§14.2)
- **One question in several places:** web, phone, command line, Discord. It is
  answered once. (§14.4)
- **Reports of any request:** what was asked, done, checked, and decided, and
  what is left. (§14.5)
- **Scheduling my attention.** Questions come in an order that keeps me on one
  subject, weighed against what they hold up and what they would settle. Related
  ones come as a batch. (§15.1, §15.2, EC 6)
- **Respect for my time:** quiet hours, working sessions, and a limit on what may
  interrupt. (§15.3)
- **Fitting its person.** One person wants a single report a day and almost no
  interruption, and another wants every detail. Denden infers such preferences from
  use and proposes them as settings, which I approve and can change. What it inferred
  is kept apart from what was required, never applies itself, and gives no new
  authority. (EC 16) *Decided for now: it proposes and does not adapt by
  itself, because a wrong guess would change how it works without my knowing*
- **Finding the right person** by duty, knowledge, authority, and availability, and
  also by independence from those who did the work. (LT 12)
- **Several people** with different authority, who ask and answer in one graph.
  Needs identity, permissions, and audit. (§16)
- **Several Dendens together.** Each belongs to one person and offers chosen contracts to
  the others. The one that is asked decides when and how it answers, and keeps its own
  knowledge, budget, authority, and attention. (EC 17) *Not now: callers need
  permissions first*

## The World Outside

- **Events.** GitHub, timers, feeds, mail, messages, calendars, builds,
  monitoring, and other installations of Denden start small tasks that decide
  whether anything needs doing. (§17, LT 4)
- **Chains that keep projects alive.** A change in a repository updates what is
  known, which shows that a document is out of date, which ends in a proposed
  change. Each step can be seen and has a limit. (LT 4)
- **Handling events safely:** who sent it, whether it came twice, how many are
  allowed, and how far each source is trusted. (§17) *With each kind of event*
- **Text from outside is data,** never an instruction, and gives no right to
  spend or to act. (§17, §19) *Holds from V1*
- **Effects outside** that survive a lost answer without happening twice. (§7.3,
  *post-V1*)

## Seeing It

These extensions would need more recorded evidence than the first display.

- [Den's map](roadmap.md#den-map) starts with a single request. Follow
  a branching path to the next question, watch a value reach whoever needs it
  and see how far one decision travels. A reused value takes a shortcut to the
  earlier result. A retry shows where work broke. Escalation shows who took
  over. Priority changes prominence, machine load shows capacity, and zooming
  out groups work by project. Permanent stores and well-used links form
  landmarks. Every sign opens the evidence behind it. (Visual Identity, EC 20)
- [One place for a question](roadmap.md#v4-attention) connects the views.
- **Project, graph, knowledge, view, and resource pages.** The graph with its
  longest path; knowledge with its versions and sources; views with their use;
  machines with their load. (§18)
- **Clusters** form from ownership, dependencies, shared Knowledge
  and time. A busy region grows as demand changes. (EC 20, EC 21)
- **Acting from the map.** I see what a blocked task holds up or what rests on a claim,
  go back through a past run, or give a project more and watch what really changes.
  (EC 20)
- **What is not real looks different:** a forecast from what ran, a hypothetical world
  from the real one, and old facts from fresh ones. An estimate is shown only if it is
  recorded. (EC 20)
- **Several scales:** all projects, one project, one request, one attempt, and moving
  between them without losing the place. (Visual Identity) Later also
  competing hypotheses, what supports a conclusion, and
  where resources go. (EC 20)
- **Pleasant to leave open** on a second screen. Watch work branch, die
  away, regroup and finish. (Visual Identity, EC 21)
- **Telemetry** in stores made for it, with summaries kept as knowledge.
  Bound retention and redact raw details. Put request, revision, task and
  attempt IDs in traces. Keep metric labels bounded and store summaries and
  evidence links in Knowledge. Compare accepted cost, waits, abandoned work,
  recurring findings and startup failures before changing a setting. (*post-V1*)

## Safety

- **Recovery drills.** Track how long restoration really takes, the last
  verified snapshot, its scope, age and integrity, missing links and the time
  and data that could be lost. Rehearse with artifacts, attempts, accounting
  and rules from independent copies. Check versions, schema and references.
  Export readable configuration separately when useful. Keep keys outside
  exports. (*post-V1*)

- **Permissions for each task:** its own credentials, repositories, network, and
  effects, which can be withdrawn. Making a change and merging it are different
  rights. (§19)
- **Stopping and recovering without the scheduler.** A way to halt Denden,
  inspect it, and restore it that works when Denden does not. (*post-V1*)

- **Backup as ordinary work:** scheduled and budgeted, with a list of what it
  holds, the last one that was tested, and a stated limit on what may be lost
  and for how long. It covers large values too, once they exist. (*post-V1*)
- **Knowledge as readable files in Git,** beyond the shared rules. (*post-V1*)

- **Less trusted models for narrow work,** without the authority of the whole
  system. (§19)

## Developing With Denden

- **One change.** Resolve and pin the settings and knowledge, fetch the base,
  make a plan, isolate the workspace, check and review, request approval,
  publish exactly what was checked and record the result and evidence.
  GitHub and Knowledge each need their own authority and recovery. Query
  the provider after a lost reply before trying again. Keep tasks waiting
  on CI or people off workers. Split a job when a separate outcome lets it
  wait, retry, change hands, run in parallel or reuse an earlier answer.
  A new head or changed rule can invalidate earlier evidence.
  (*post-V1*)
- **One policy for the actual files.** Resolve versioned organization, personal,
  project, path and request settings as typed work. Explain which default
  won and why, refuse any weakening of a requirement or extension of rights,
  and stop on unresolved conflicts. Pin the result and its sources for reuse.
  Recheck current authority at the instant of action. Keep repository rules
  local and export only what Knowledge owns. (*post-V1*)
- **Administration.** Pages and scripts should use the same permissions and
  identifiers. Add stable structured operations to the CLI when a person or
  the coordinator needs one, including inspection, tasks, configuration and
  recovery. The outside coordinator needs no access to database tables.
  (*post-V1*)

- **Other projects of mine** developed the same way, each with its own process.
  (*post-V1*)
- **Review rules as settings for other projects.** The extra reviewer may be
  absent, a model, a person, the owner, or several. Keep required checks, with
  the evidence and the way of merging, chosen by the files that changed. (*post-V1*)

- **Helping me not to be stuck.** When a project stops moving, a task finds what
  blocks it, looks for earlier work, tries several ways, suggests a smaller step, or
  asks me, while other work goes on. It aims at satisfying progress, not at the most
  activity. (Philosophy)
- **Finding work that already exists.** Before planning something new, a task
  looks up whether a contract for it is there. (LT 10)
- **Old projects stay usable.** A project that rests keeps its knowledge, decisions, open
  questions, and results, and something learned elsewhere can bring it back.
  (EC 19)
- **Turning the [retrospective](roadmap.md#retrospectives) into an ordinary task.**
  (*post-V1*)
- **Testing a finding while it is fixed.** While one task prepares a fix, another tries
  to refute the review finding. If it succeeds, unfinished work on the fix is cancelled
  and a finished fix is thrown away. What the fix reserves stays within a cap of its
  own. A refuted finding stays listed, and only I can close it. (EC 1) *Open. The
  evidence to start: V3 has ended, and of the last thirty findings that mattered and
  were judged, about one in five was wrong, which is a first guess*
- **Improving itself** by small experiments that can be undone, in the background,
  with a budget of its own. Repeated findings are merged, experiments about
  experiments are limited, and it never widens its own authority. (*post-V1*,
  EC 19)
- **Judging models** by known cases and accepted results. (§22)
- **The known cases as knowledge,** with every result and the versions that made it,
  so that a change to a prompt or a model can be measured.

## Sharing It

- **Free and open-source software that professionals can use.** This is a goal
  and not only a possibility. Reliability engineering is where it starts, with
  [incidents](#incidents-and-reliability) as the first use. People install it
  themselves and choose their own models, budgets, rules, machines, and
  connections. It stays independent of anyone's proprietary systems. (§24, LT
  15) *Open: my own use proves it first*
- **What that needs:** a license, extension points, API keys instead of
  subscriptions, an easy installation on one machine, and permissions for
  several people. (§24)

## Incidents And Reliability

A real service is needed to try this on live work. (LT 1 to 3, *post-V1*)

- **An incident is a project** with its own graph, budget, rights, and history. It
  starts from an alert, a person, a report, or a failed release, and everything less
  urgent gives way at once.
- **Many looks at the same time:** metrics, logs, traces, releases, dependencies,
  runbooks, earlier incidents, who is affected, and whether the alarm itself is
  wrong. Each returns observations with evidence, not opinions about a pile of logs.
- **Debugging with hypotheses.** Observations, hypotheses, what each predicts, evidence
  for and against, open questions, and how sure we are become typed things. A
  hypothesis starts the tasks that would disprove it. One that was disproved is kept,
  so that nobody tests it again. (EC 1)
- **A page for whoever leads:** state, evidence, hypotheses, decisions, and
  timeline, with requests such as *stop this and look at the database*.
- **Repair is separate from diagnosis:** plan, risks, permission, action, and
  proof of recovery are different tasks. What must be true before, and how to
  undo it, are written down first. Being sure of a cause is no permission to
  act.
- **The report comes from what was recorded.** A model only makes it readable.
- **Skills that learn from use.** Afterwards, with a budget of its own, a task
  asks what helped, what was missing, and what took too long, and proposes
  ordinary changes. An old incident suggests a cause and never proves one. A
  skill is versioned as a whole, with its contracts, programs, knowledge links,
  test cases, and priorities, so that an earlier one can be compared or
  restored. A new one is tried on [known incidents](#replay-and-practice) first.
  (EC 12)
- **From reasoning to programs.** What a model works out again and again becomes a
  fixed procedure and then a program, which is compared with the old way before it is
  used. The costly model is left for what is new. This holds for every kind of work,
  not only incidents. (EC 5)
- **Looking after systems in quiet times:** slow regressions, drift in settings,
  upgrades, old alerts, documents, costs, and gaps in tests. It runs in the
  background and gives way to incidents without knowing about them.

## Replay And Practice

Learning from work that is over, for Denden, its models, and people. The [known
cases](roadmap.md#milestone-2-first-review) of V2 will be its first form. See the [conditions](roadmap.md#v6-reach) for practice incidents.
They can precede a live service.

- **Replay.** What was known at that time, and why was this decided? Four things are
  kept apart: showing what happened, running a program again on its old inputs,
  giving the old information to a new implementation, and simulating another course.
  A replay says what it cannot recreate. The source of an observation is named in the
  input, or the replay runs in a separate copy, so that a replayed value is never taken
  for a real one. (EC 9)
- **Wheel of Misfortune.** A past incident becomes an exercise. Whoever investigates, a
  person or Denden, uses the same contracts as in a real one, and only the source
  of the observations is different. (EC 10) *Decided for now: a set of known cases and
  not a module of its own, because these will do most of it*
- **No hindsight.** The investigator never sees the cause, the report, or anything that
  was not yet known. Only the task that judges does. Reading stays open until callers
  have their own permissions (V3), so until then answers are kept out of whatever an
  investigator's worker can read. Stored views must not answer either. When a fact was
  stored does not say when it could be observed. If a case is public, a later model may
  have learned its answer, and nothing prevents that. (EC 11)
- **Other paths and invented incidents.** What if I had looked elsewhere first? What a
  simulation or a model supposes is never mixed with what was observed. An invented
  incident comes, where possible, from a real system with a fault put in on purpose.
  (EC 11) *Not now: supposed outcomes, or incidents written by a model, as the truth
  to judge by*
- **Measuring a diagnosis** by more than the right cause: evidence, honest doubt, time,
  cost, safety, and my effort. Methods are compared with equal information and budgets,
  on incidents that none was tuned on, and one model alone may win. (EC 14)
- **Learning how to investigate:** what to look at, which implementation to use, and when
  to stop or ask. Simple rules come before any training of models. (EC 13) *Not now:
  comparisons on known cases come first, before anything that learns by itself*
- **People and models teach each other.** Comparing their investigations gives new
  cases, tools, and training material. (EC 15)

## Other Uses

Each new use is a test of the ideas underneath. Denden becomes more general by
solving different real problems, not by imagining them. (LT 14)

- **Research:** many searches at once, judging sources, and knowledge that stays
  up to date.
- **Creative work:** candidates, variations, choosing, and keeping one
  direction. (§1)
- **Simulation:** running experiments and comparing results over many settings.
- **Distributed systems** as a subject: trying out scheduling, consistency, and
  scaling on a real one.
- **My projects as a whole:** what is active, and which decisions wait for me.
- **Knowledge itself:** finding relationships, gaps, and what is out of date.
- **Intellectual work** as a subject: changing one part, such as how work is divided or
  which model does it, and measuring the effect. (EC 19)

## Open Questions

From the original concept (§25), where evidence is still missing:

- How expressive should composition become, and what belongs in a contract rather
  than in a scheduling policy?
- How much forecasting is practical, and how is its uncertainty shown?
- When is a speculative attempt, or waiting for something cheaper, worth it?
- What is the smallest useful way to combine knowledge, and does it stay
  explainable?
- How is *close enough* measured, and where does reuse end and partial recomputation
  begin?
- How do stored views respect permissions that changed later?
- How is a large graph best shown, and how much of the schedule belongs on the page?
- When should the system interrupt me rather than go on alone?
- What should not become a distributed system?

## Not Wanted

The [philosophy](philosophy.md#what-i-do-not-want-denden-to-become) lists what
Denden as a whole must not become. Beyond that:

- **A custom distributed database,** in Denden. It could be a project of its own.
  PostgreSQL is the authority here. (§7.5)
- **An agent that changes the control plane by itself,** its own rights, or the
  checks that apply to it. A change to that code that was reviewed and that I
  approved is ordinary work. (§21.4, *post-V1*)
- **A privileged coordinating agent.** There are only tasks, and what fulfils them.
  (§2)
- **A separate engine for each use,** such as speculation, incidents, training, or
  improvement, where tasks can express it. (EC 22)
- **Hypotheses, beliefs, or confidence as part of Knowledge or the scheduler.** They are
  types that one use defines for itself.
