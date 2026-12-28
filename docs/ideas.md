# Denden Ideas

Every distant idea for Denden, in one place, so that none is lost and none is
built too early. This is not a plan. The [roadmap](roadmap.md) says what is
planned, and the [design](design.md) says what exists.

- An idea marked with a version is expected there, as far as that version turns
  out to need it. One marked *open* has no place yet.
- An idea moves to the roadmap when real use shows the need. It gets a proof then.
- New ideas are added here. One that is rejected stays, with the reason.

The sources are the [original
concept](https://github.com/davecarr1024/davecarr1024/blob/main/future-project-designs/denden-origin.md),
whose sections are given as §, the [post-V1 concept](post-v1-concept.md), given
as *post-V1*, and the [long-term directions](long-term-directions.md), whose
sections are given as LT. They explain the ideas at length, partly under [older
names](design.md#names). The [philosophy](philosophy.md), given as
*Philosophy*, says what all of them are for. The
[visual identity](visual-identity.md), given as *Visual identity*, says how Denden
should look and feel.

## The Vision

A personal computation environment that keeps working, on purpose, on things I
care about. I open it and see my projects: some move, some wait for me, some do
cheap work in the background, some gave way to something more important. I can look
into anything, change what matters most, spend more or less, decide, and walk
away. Nothing needs an agent's session to stay alive, and I come back without
rebuilding what was known. I remain the one who decides what is worth doing. (§26)

## Tasks And Composition

- **Plans as data.** A task submits a whole typed plan, with chains, branches,
  conditions, repetition, and alternatives. A plan whose types do not fit is
  refused before anything runs. (§5.2, §6.4) *Open*
- **Forecasts.** Work that is expected but not yet known in detail is recorded as
  *forecast* or *planned*, so that the scheduler can prepare for it. (§6.4) *Open*
- **Several attempts on purpose.** Speculative attempts, where the first good one
  wins; several candidates and a task that chooses; agreement between several; and
  work split into parts. (§7.4) *Open*
- **Sharing unfinished work.** Two tasks that ask the same question at the same time
  wait for one answer, with a fair way to share its cost and to cancel. (§13.1)
  *Open*
- **Using results across branches.** Two unrelated requests use the same piece of
  work, although neither asked for it by the same question. Today a task may depend
  only on its siblings. (§6.2) *Open*
- **A processor written in another language.** The API allows it. Only Go has an
  SDK. (§5.2) *Open*
- **Short-lived workers.** Workers that start for one task, also as serverless jobs.
  (§7.1) *V6*
- **Large values.** Blobs in object storage: images, logs, snapshots. (§7.5) *Open*
- **Contracts that change.** Conversions between contract versions as ordinary work.
  (§25) *Open*

- **Independence as part of a contract.** A task asks that the work behind its value
  was done by separate minds, and the scheduler can show that it was. This has to
  fit the contract rule, which hides who did the work. It would serve reviews,
  research, choosing among candidates, and checking. *Open*

## Failure And Escalation

- **Resolving a failure by its reason.** Each reason has a policy: get more
  knowledge, use a better model, repair, ask for a clearer request, ask for more
  budget, or ask a person. The policy is itself a visible graph of tasks.
  (§8, §8.1) *Open*
- **Escalation between implementations.** A cheap one tries first, and a better one
  takes over when it reports that it cannot. (§8.1, §10.3) *V6*
- **Bounded recovery.** Limits on depth, added knowledge, added cost, and time.
  (§8.2) *V2 for rounds, then open*
- **Continuing any loop,** not only reviews: drafts, searches, and repairs that run
  again until they are good enough. *The mechanism comes in V2*

## Scheduling

- **Priorities** for projects, requests, and tasks. Changing a project's priority
  changes the order of all of its waiting work. (§9.1) *V4*
- **Giving way.** Stop starting work, let it finish, cancel it, or save its progress
  and go on later. (§9.1) *V5 for background work, then open*
- **Policies that can be chosen and read:** cheap, balanced, or fast, against goals
  such as deadlines, quality, few interruptions, and fairness. (§9.2) *Open*
- **Using the graph.** Longest remaining path, bottlenecks, what can wait, when it
  will be done, and what resources will be needed. (§9.3) *Open*
- **A chart of time** that shows what ran, what runs, and what is expected, for
  every project. (LT 5) *Open*
- **The price of speed.** I ask for the same work cheaply over days, or fast for
  more, and see what each would cost. (LT 5) *Open*
- **Rounds.** Weighing another round of an improving loop against other work. *V3*
- **Optimization as a task.** A task proposes a schedule, and the scheduler checks
  and applies it. A simple policy always works without it. (§9.4) *Open*
- **Explaining the schedule:** why this ran now, and that did not. (§9.3, §18)
  *Partly V2*

## Money And Quality

- **Budgets in levels,** for a month, a project, a request, a kind of resource, or a
  provider, with soft limits that ask me. (§10.1, §10.2) *V3 across tasks, V4 for
  projects*
- **Cost of an accepted result,** with failed attempts, escalation, and repeated
  work counted. (§10.3) *V5*
- **A monthly budget for machines,** shared out among projects, which one large
  project may use for a while as the others go on in the background. (LT 7) *V6*
- **Other resources than money:** processor time, storage, network, and my
  attention. (§10) *Open*

## Models And Machines

- **Choosing an implementation by what it can do,** its price, its quality so far,
  and what it may see. (§5.3, §11) *V6*
- **More kinds of model:** small open ones for sorting and extracting, and special
  ones for images, sound, and embeddings. (§11) *V6*
- **Self-hosted models** shared by projects, with batching, warm capacity, and
  scaling to zero. (§11.1) *V6*
- **Scaling** workers and models separately, and starting costly machines before the
  work that needs them is ready. (§6.4, §11.2) *V6*
- **Kubernetes,** or another way to run on several machines. (§21.3) *V6*

## Knowledge

- **Knowledge of every kind:** projects, designs, decisions, preferences,
  documents, issues, constraints, research, people, and results, with links
  between them. (§12.1) *A little in V2, then as needed*
- **Settings in levels:** organization, person, project, path, and task.
  Defaults can be replaced. Requirements cannot be weakened. (*post-V1*) *V4*
- **Expressions that select knowledge:** join, filter, follow links, leave out,
  override, pin a version, weigh by relevance, and require freshness or access.
  (§12.3) *Open*
- **Preparing knowledge as a task.** The same knowledge becomes a prompt, a file
  tree, or a page for a person, and keeps its sources. (§12.4) *Open*
- **Getting more when it is not enough,** by following links outward, within limits.
  (§12.5) *Open*
- **Knowing itself.** Contracts, implementations, results, and costs as
  knowledge that other tasks can read, to plan or to look for trouble. The
  scheduler stays the authority. (§13.5) *V5*
- **Private knowledge,** with encrypted backups. *V6*
- **Kinds of sensitivity.** Each item says who may read it and where a copy may
  go, so that a backup or an export can choose. *V6*

## Views

- **Approximate reuse.** Each contract says what is close enough: age, a number of
  revisions, the same interfaces, a small difference, or a judgment that two inputs
  mean the same. (§13.2, §13.3) *V6*
- **No slow drift.** A chain of near matches must not carry a value far from the
  inputs it was made for. (§13.3) *V6*
- **Learning what is close enough** from use, with exact matches kept where they
  matter, and thinking again when a contract changes. (§13.2, §25) *Open*
- **Small pieces.** Tasks small enough that most of a repeated job is reused.
  *Starts in V2, with reviews of single files*
- **Retiring in groups:** all that came from one item or contract, with a preview of
  what depends on it. (§13.4) *Open*
- **Asking for a fresh result** although a matching view exists. (§13.4, LT 9)
  *V2 for the known cases, then open*
- **Checking again** whether an old view still holds, instead of making it anew.
  (§13.4) *Open*
- **What reuse saved,** in cost. (§18) *Open*

## People

- **Requests in plain words.** A task interprets what I ask and proposes work.
  (§14.1) *V3 for changes to Denden, V4 in the browser for every project*
- **What I am looking at is part of the request.** "Make this simpler" works,
  because the page says what *this* is. (§14.2) *V4*
- **One question in several places:** web, phone, command line, Discord. It is
  answered once. (§14.4) *V3 for notifications, V4 for the browser, then open*
- **Questions that went stale.** If what a question rests on has changed, it is
  asked again or withdrawn. (§14.4) *Open*
- **Reports of any request:** what was asked, done, checked, and decided, and
  what is left. (§14.5) *Starts in V2, for Denden itself*
- **Scheduling my attention.** Questions come in an order that keeps me on one
  subject, weighed against what they hold up. Related ones come as a batch.
  (§15.1, §15.2) *Open*
- **Respect for my time:** quiet hours, working sessions, and a limit on what may
  interrupt. (§15.3) *Open*
- **Finding the right person** by duty, knowledge, authority, and availability, and
  also by independence from those who did the work. (LT 12) *V6*
- **Several people** with different authority, who ask and answer in one graph.
  Needs identity, permissions, and audit. (§16) *V6*

## The World Outside

- **Events.** GitHub, timers, feeds, mail, messages, calendars, builds,
  monitoring, and other installations of Denden start small tasks that decide
  whether anything needs doing. (§17, LT 4) *V3 for timers, then open*
- **Chains that keep projects alive.** A change in a repository updates what is
  known, which shows that a document is out of date, which ends in a proposed
  change. Each step can be seen and has a limit. (LT 4) *Open*
- **Handling events safely:** who sent it, whether it came twice, how many are
  allowed, and how far each source is trusted. (§17) *With each kind of event*
- **Text from outside is data,** never an instruction, and gives no right to
  spend or to act. (§17, §19) *Holds from V1*
- **Effects outside** that survive a lost answer without happening twice. (§7.3,
  *post-V1*) *V3*

## Seeing It

- **Den.** A bear’s cave, or a little basement bar in Osaka. A place I can
  drop into at any time. The pages use light mode. *V2*
- **Several ways to see the same work.** An overview, active tasks, questions
  waiting for me, the graphical world and a knowledge explorer. All have the
  same text box in a banner at the top. I can move between them while writing.
  *Overview and task pages in V2, the other views and input later*
- **What I was looking at.** I read a failed attempt, follow a link to a piece
  of knowledge, and type “Did this cause that failure?” Denden should know which
  two things I mean. Keep a short list of recent views in this tab, recording
  the item and version I actually saw. Refreshing the page adds nothing. When
  I send the question, let me see and remove the references that go with it.
  If two failures fit, ask me which one. *Open*
- **Project, graph, knowledge, view, and resource pages.** The graph with its
  longest path; knowledge with its versions and sources; views with their use;
  machines with their load. (§18) *Overview and tasks in V2, projects in V4,
  then open*
- **A living map.** Tasks appear, branch, and resolve, values travel between them, and
  a project is a region of activity. Its shape follows from ownership, dependencies,
  shared knowledge, and time, and not from a layout made by hand. Knowledge that is
  much used stands out, and so does a decision that holds back a large structure.
  It is as interesting to explore as a railway's dispatching office. (§18, Visual
  identity) *A first [world view](v2.md#watching) in V2: a region for each request,
  in rows and columns. The rest is open*
- **A visual language.** Each kind of event has its own sign: running, waiting for me,
  held up, reused, retried, and finished, and later escalation, priority, capacity,
  values that travel, and what kind of worker does the work. (Visual identity) *A few
  signs in V2, then open*
- **Several scales:** all projects, one project, one request, one attempt, and moving
  between them without losing the place. (Visual identity) *The last two in V2,
  projects in V4*
- **Pleasant to leave open** on a second screen, like a model railway that does
  useful work. (Visual identity) *Open*
- **Telemetry** in stores made for it, with summaries kept as knowledge.
  Sensitive parts are removed, and raw data is kept for a limited time. (*post-V1*)
  *V5*

## Safety

- **Permissions for each task:** its own credentials, repositories, network, and
  effects, which can be withdrawn. Making a change and merging it are different
  rights. (§19) *V3*
- **Stopping and recovering without the scheduler.** A way to halt Denden,
  inspect it, and restore it that works when Denden does not. (*post-V1*)
  *`den.sh restore` in V2, then open*
- **Backup as ordinary work:** scheduled and budgeted, with a list of what it
  holds, the last one that was tested, and a stated limit on what may be lost
  and for how long. It covers large values too, once they exist. (*post-V1*) *A
  timer in V2, then open*
- **Knowledge as readable files in Git,** beyond the shared rules. (*post-V1*)
  *Open*
- **Less trusted models for narrow work,** without the authority of the whole
  system. (§19) *V6*

## Developing With Denden

- **Its own development from request to `main`:** interpret, plan, change in an
  isolated workspace, check, review, and merge. (§20, *post-V1*) *Reviews in V2, the
  rest in V3*
- **Other projects of mine** developed the same way, each with its own process.
  (*post-V1*) *V4*
- **Review rules as settings.** None, a model, a person, the owner, or several, with
  the evidence and the way of merging, chosen by the files that changed. (*post-V1*)
  *V4*
- **The outside coordinator shrinks.** An agent's session works through the same
  public commands as I do, and gives up one duty after another as tasks take over.
  What is still done outside is measured. (*post-V1*) *From V2 on*
- **Helping me not to be stuck.** When a project stops moving, a task finds what
  blocks it, looks for earlier work, tries several ways, suggests a smaller step, or
  asks me, while other work goes on. It aims at satisfying progress, not at the most
  activity. (Philosophy) *Open*
- **Finding work that already exists.** Before planning something new, a task
  looks up whether a contract for it is there. (LT 10) *V5*
- **A retrospective after each milestone,** whose findings change the next plan.
  (*post-V1*) *After V1 and at the end of V2, then open*
- **Improving itself** by small experiments that can be undone, in the background,
  with a budget of its own. Repeated findings are merged, experiments about
  experiments are limited, and it never widens its own authority. (*post-V1*) *V5*
- **Judging models** by known cases and accepted results. (§22) *Starts in V2, with
  the set of cases for reviewers*
- **The known cases as knowledge,** with every result and the versions that made it,
  so that a change to a prompt or a model can be measured. *V5*

## Sharing It

- **Free and open-source software that professionals can use.** This is a goal
  and not only a possibility. Reliability engineering is where it starts, with
  [incidents](#incidents-and-reliability) as the first use. People install it
  themselves and choose their own models, budgets, rules, machines, and
  connections. It stays independent of anyone's proprietary systems. (§24, LT
  15) *Open: my own use proves it first*
- **What that needs:** a license, extension points, API keys instead of
  subscriptions, an easy installation on one machine, and permissions for
  several people. (§24) *Open*

## Incidents And Reliability

The first large use beyond development. It waits until there is a real service to
look after, and is no description of any employer's systems. (LT 1 to 3, *post-V1*)
*V6 for all of it*

- **An incident is a project** with its own graph, budget, rights, and history. It
  starts from an alert, a person, a report, or a failed release, and everything less
  urgent gives way at once.
- **Many looks at the same time:** metrics, logs, traces, releases, dependencies,
  runbooks, earlier incidents, who is affected, and whether the alarm itself is
  wrong. Each returns observations with evidence, not opinions about a pile of logs.
- **Debugging with hypotheses.** Observations, hypotheses, evidence for and against,
  open questions, and how sure we are become typed things. A hypothesis starts the
  tasks that would test it. One that was disproved is kept, so that nobody tests it
  again.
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
  restored.
- **From reasoning to programs.** What a model works out again and again becomes a
  fixed procedure and then a program. The costly model is left for what is new. This
  holds for every kind of work, not only incidents.
- **Looking after systems in quiet times:** slow regressions, drift in settings,
  upgrades, old alerts, documents, costs, and gaps in tests. It runs in the
  background and gives way to incidents without knowing about them.

## Other Uses

Each new use is a test of the ideas underneath. Denden becomes more general by
solving different real problems, not by imagining them. (LT 14) *Open*

- **Research:** many searches at once, judging sources, and knowledge that stays
  up to date.
- **Creative work:** candidates, variations, choosing, and keeping one
  direction. (§1)
- **Simulation:** running experiments and comparing results over many settings.
- **Distributed systems** as a subject: trying out scheduling, consistency, and
  scaling on a real one.
- **My projects as a whole:** what is active, and which decisions wait for me.
- **Knowledge itself:** finding relationships, gaps, and what is out of date.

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
