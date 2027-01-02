# Roadmap

**V2 is open.** [What comes first](standing.md#what-comes-first) says what to work on now, and
[the order](#the-order) what the whole list is. V1 is done. The [design](design.md)
says what runs. The [proposal](v2.md) explains how the planned parts fit.
Treat unmarked work as planned. Revisit the mechanisms at each retrospective.

<a name="roadmap-the-goal"></a>
## The Goal

**Denden is bootstrapped when it can sustain its own development dependably,
with me and without a development session.** I set priorities, answer questions
and approve what needs my decision. Denden must be able to take over from there, including
planning, repair, review, delivery, documentation and recovery. This remains
open. First prove a [repeatable development loop](#a-repeatable-development-loop)
under human direction. Then show [days without a session](#days-without-a-session).
The hierarchy changes how we approach that goal. It gives no new permission
to act.

**What the sessions had to do to get here defines what is required.** Everything that they
did to build Denden, up to that point, has to be something that Denden does. That is more
than writing changes. It is also what keeps a project on track: checking its invariants,
keeping its rules and what it learned, reviewing the design and whether the work
still fits the goal, holding retrospectives, and improving the plan from what they find.
Developing Denden is its pilot: what a session still has to do by hand is the next
requirement. [The table below](#what-sessions-still-do) lists what is left, and the history of this
repository is the test that nothing is missing from it.

Two things matter equally.

1. **Doing the work.** Follow every request over a declared period spanning
   multiple releases and ordinary interruptions. Include failures, abandoned
   work, retries, time waiting, cost and every intervention, including work a
   session chose, narrowed or held back. Count outcomes per original request.
   Record start and end revisions and dates. An intervention shows a gap.
2. **Knowing how to do it.** From a fresh installation with restored
   Knowledge, recover the project's policies, configuration, decisions,
   current state and open work without a developer's memory. Demonstrate
   that a change also updates its dependent documents and rules. Check
   that the next review uses the right versions. [Track the sources and
   remaining gaps](bootstrap-knowledge.md).

See the [worked alignment review](alignment.md) for a pinned baseline and a way to split the next review.

Compare the live period with the development history from a pinned revision.
Use the whole range and also a recent range. Include protected changes,
scheduler and contract changes, upgrades, testing, documentation and recovery.
For each kind, distinguish a static permission check, a rehearsal, and a
delivered live request. Report what was omitted and why. Repeat the comparison
at each retrospective. A short run of easy changes cannot establish autonomy.

<a name="what-stays-firm"></a>
### What Stays Firm

These seven goals last. Denden strives for them for as long as it runs, and none of them is ever finished. How it
reaches them is [the best answer so far](v2.md#where-this-leads), and may change with what experiments show.

- **A goal** has a purpose, and signs by which I can see whether it is getting better. Look at them at
  each [retrospective](#finishing-a-milestone).
- **A milestone** says which abilities show real progress, and goes across the goals. Denden being
  [bootstrapped](#roadmap-the-goal) is the one that we work on. What belongs to it is [the order](#the-order), with what goes on
  beside it, up to [what comes after](#what-comes-after).
- **A job** is what Denden does right now. It serves a goal through the part of the plan that it was chosen from.

**Serves** names the goal that a row, a section or a piece belongs to. If it names several, the first one gives it its
place, and it also helps the others. What says nothing has no place yet, and nobody guesses one. A row can be
done and go, and its goal stays. A new ability grows on one of the seven.

If two are in each other's way, being dependable comes first, then Denden developing itself, then cost. No goal is a
reason to go around a limit or an approval.

<a name="computational-substrate"></a>
#### Computational Substrate

Purpose: computation is durable and typed, and whoever does it can be exchanged.

Better when: a task ends with a result or an honest reason after any restart, more kinds of work can be done by more than one
provider, and a new application needs no change of the core.

Seen in: the recorded attempts, retries and endings of each task. How many kinds of work have a second provider is
not counted yet.

<a name="resource-optimization"></a>
#### Resource Optimization

Purpose: the most useful results within the limits that I set.

Better when: an accepted change uses less of the plans, and less work waits because one is used up.

Seen in: the tokens, where a provider reports them, the money of each attempt, and the
[readings of each plan](design.md#plan-readings).

<a name="knowledge-and-context"></a>
#### Knowledge And Context

Purpose: what was found out is kept, put together and used again.

Better when: a task is given what it needs and little else, nothing is worked out twice, and a decision that was written down is
not asked for again.

Seen in: what each task was given, which is recorded. How often something was looked up or asked twice is not counted yet.

<a name="persistent-intent"></a>
#### Persistent Intent

Purpose: what is wanted outlasts the jobs that work on it, and somebody who did not do the work judges whether it is fulfilled.

Better when: a session has to do less for each release, more pieces of the plan have a verdict with evidence, and a change that
Denden proposed is measured, and kept or undone.

Seen in: the [days without a session](#days-without-a-session), interventions noted on pull requests, and the daily check of
[the first pieces](#updates-without-a-gap). Nothing measures a proposed change yet. [Records of each
choice](v2.md#learning-which-offer-to-take) come first, then [improvement](#v5-improvement).

<a name="human-governance"></a>
#### Human Governance

Purpose: I keep the authority, my preferences count, and I take part where it matters.

Better when: nothing happens that I did not allow, I am asked less often for what is already decided, and a question that
needs me reaches me in time.

Seen in: the recorded approvals, and how long each question waited.

<a name="operational-reliability"></a>
#### Operational Reliability

Purpose: Denden is dependable, recovers by itself, and is always there.

Better when: no answer is lost, Den is away for less time, and more faults are repaired without anyone.

Seen in: failed attempts and retries, which are recorded, [Trouble](design.md#noticing-trouble), and the times that each update reports.

<a name="observability"></a>
#### Observability

Purpose: what Denden does can be understood and steered, and is a pleasure to watch.

Better when: I find out in Den why something waits, failed or was chosen, without a session, and I like to leave it open.

Seen in: [Den's pages](watching.md), which show the history of each task. How often I still had to ask is not counted.
Until it is, sessions are to note it like an intervention.

<a name="how-the-goals-are-watched"></a>
#### How The Goals Are Watched

**Staying data driven is the principle that matters most to me.** A choice of tuning, such as how many
writers there are, begins with what was measured, names the number that it should move, and is looked at
again afterwards. It is kept only if the number moved. [Measurements can start such work](ideas.md#measurements-that-start-work)
themselves. What was not recorded cannot be collected later, so recording comes first.

A sign is never a reason to skip a check. A change that saves tokens and lets more faults through
is not better.

<a name="the-order"></a>
### The Order

**One list, worked from the top.** [Where each row stands](standing.md#where-each-piece-stands)
is kept beside it. Nothing is kept for after a date or a test. Parts of different
rows go on side by side where they touch different files, and what was begun is finished before
something new is opened. Each row delivers something that runs on Den.

| | What to deliver on Den | How to challenge it | Serves |
| --- | --- | --- | --- |
| 1. What is in review | A task ends once its cap is used up for good. A login that fails, or a limit that is reached, pauses its own plan only. A second Codex review [stands in](v2.md#falling-back) for Claude's on ordinary changes. [My key](v2.md#settling-a-decision) covers only the files that the standards name, and I [signed a first small change](#the-first-signed-change). | Let an ordinary request finish while Claude is out. Try an unauthorized override, contradictory reviews, a stale signature, and a file outside the list. Show different reasons and no unauthorized landing. Use the [staged rollout](#milestone-5-my-approval-and-landing). | [Human governance](#human-governance), [operational reliability](#operational-reliability) |
| 2. My five requests | [These](#my-five-requests), built by Denden in the [repeatable loop](#a-repeatable-development-loop). As they need it, [the writer finds what it is missing](#claude-and-codex-are-interchangeable), first for changes, then for repairs, reviews and proposals. Record [what each attempt used](v2.md#learning-which-offer-to-take), how full each plan was over time, how long Den was away at a release, and how long ready work waited. Then Denden can [say that it does not know](#saying-that-it-does-not-know). | Count the five in order, also those that fail. Take one request from the box to the running Den without a session wording anything. Trace a real refusal through replacement, checks and settlement. | [Persistent intent](#persistent-intent), [computational substrate](#computational-substrate), [observability](#observability) |
| 3. My stop | I can stop Denden from my phone, as below. | With a worker running and another task queued, and once with both plans used up. | [Human governance](#human-governance), [operational reliability](#operational-reliability) |
| 4. States that are wrong | Detect them by [rules](ideas.md#measurements-that-start-work), and tell me: work that is stuck, a program that hangs, a release that does not do what it should. Start a hung program again a limited number of times. Have something outside the machine, at no new cost, notice when Den is silent. | Stop a worker, hang one, and break a release on purpose. Each is noticed and told. | [Operational reliability](#operational-reliability), [observability](#observability) |
| 5. [Updates without a gap](#updates-without-a-gap) | First Den holds new work back by itself while a release that changes contracts waits, and still accepts it. Then [release only what changed](#den-stays-reachable), then upgrade the server without a stop. From then on each change that lands is released by itself, and none waits for a batch. Each kind of worker gets a secret of its own. Keep a [backup away from the machine](v2.md#backup-away-from-the-machine). | Replace one worker while another works. Send answers all through an upgrade. Restore the backup. | [Operational reliability](#operational-reliability), [computational substrate](#computational-substrate) |
| 6. Planning | Denden chooses a small request from this list, checks that it is not done or under way, and follows it to its end. [Retrospectives](#finishing-a-milestone) write rules for alerts. An alert leads to its cause and a repair. [Upkeep](#upkeep) runs, and [measurements](ideas.md#measurements-that-start-work) start work. | Crash after submitting a child. Resume once. Repair or explain a failed request without a session rewriting it. Detect a finished request and one already under way without starting either again. | [Persistent intent](#persistent-intent), [operational reliability](#operational-reliability) |
| 7. One owner for each kind of state | A test that each table has one owner. Then [Knowledge](bootstrap-knowledge.md) in linked pieces, with reviews of invariants, design and goal, and with invariants and settings kept apart as [state of the project](v2.md#who-owns-what). Then Knowledge as a [service of its own](v2.md#where-this-leads). | Switch Knowledge off: other work goes on, reviews too, and what needs Knowledge waits instead of failing. Restore on a fresh installation. Let a task [ask for a new invariant](v2.md#when-a-task-wants-more-than-it-may), and see it reviewed and in force, or refused. | [Knowledge and context](#knowledge-and-context), [human governance](#human-governance) |

**[Days without a session](#days-without-a-session) are counted all the time,** and hold nothing up.

The list is also the way to [the system that this is to become](v2.md#where-this-leads). What it
builds stays in it. The numbered milestones below hold the detailed proofs. A row can use part of
a later milestone without declaring that milestone complete. Sessions record each
[intervention](#what-sessions-still-do) on its pull request, or on the one where the request was
written if it has none.

**What holds throughout.** Authorization and checks stay in force. A safe way back is required,
and an answer of mine is never lost. The exception for reviews by hand stays until the policy can
enforce them. My signature needs the approval backup from
[milestone 5](#milestone-5-my-approval-and-landing) and follows its rollout.

**Phone alerts** are built, and one alert arrived. Their [trial](watching.md#acceptance-on-a-phone)
is still open and goes on with real decisions. It also has to show that alerts
come again after the connection was interrupted, that a second tap opens the same question or says
that it has ended, and that a missed alert can be found under *For you*.

**Stopping from my phone.** Prevent new claims, spending and landings, reconcile effects in
flight, retain commitments and allow cancellation and settlement. Require an authorized restart.
Disabling notifications must leave execution unchanged.

[Stop and Start](design.md#stopping-den) are built, and Start needs my passkey. On 2026-12-30 at
16:20 UTC I stopped Den from my phone and started it again with the passkey, in the same minute.
Still open: the same with both plans used up.

**Roles.** I asked on 2026-12-30 for discipline about roles and security, so being on Den's
network is not to be enough to act.
[Who may do what](design.md#who-may-do-what) names the roles, and each step brings Den closer
to them. On the same day I asked to build what these roles need properly, in this order:

1. Roles in Den. The [list of who may act](design.md#who-may-do-what) is built, and everybody
   else only reads, without Stop and without what I wrote. So a program can look at the
   pages one day.
2. The access rules of my network, as [a reviewed file](hosting.md#set-it-up) that I paste myself, so
   that Den's server gets no power over the network. In force since 2026-12-30, and Den's
   machine carries its tag.
3. An identity on GitHub for development sessions, apart from mine.

The last one is not needed yet, and nothing is created before I take the step.

<a name="my-five-requests"></a>
### My Five Requests

I made these on 30 December. Denden builds them, and a
[list](requests-until-december-30.txt) says where a session had to help at first:

1. The [world](decisions.md#what-i-see) shows what runs now, arranges itself to fit the screen,
   and opens what it shows. Next it names everything in plain words, then it becomes the first
   page, and then come the steps of its [direction](world.md#order-of-work). The first four go on
   beside the board of the second request, and the others wait, as
   [what comes first](standing.md#what-comes-first) says.
2. A page that says how the development of Denden is doing: where it stands against its
   [goals](#what-stays-firm), what improved lately, and the pace.
   Next it becomes the board of the way to being [bootstrapped](#days-without-a-session). Its graph
   is the share of the changes on `main` that no development agent touched or guided, not even by
   wording the request. A second line shows my own part, which does not count against Denden: what
   I was asked for, such as requests and approvals, apart from where I had to step in because
   something went wrong. Beside them stand the present stretch in days and releases, what has been
   done, and why the other changes needed help. All of it is computed from records. So the first
   piece is that Den records for each change who helped, an agent or a person, and how: a request,
   an answer, an approval, or a repair. That includes commits on `main` that Denden did not make.
   What is not known counts as an agent's help, and is shown as unknown.
3. The box for a request is at the top of every page, and is called that.
4. A request carries what I was looking at. That gives it context, and no rights. I approved the
   proposal, and its first step failed: it wanted to use what the box does not send yet, and a file
   that it did not name. So the box came first, and it is built.
5. The title of a page stays the same when I leave its browser tab.

<a name="saying-that-it-does-not-know"></a>
### Saying That It Does Not Know

Serves: [human governance](#human-governance), [knowledge and context](#knowledge-and-context).

*I do not know* is a valid result of a task at every stage, first of taking in a request and of
planning. A task that cannot tell what is meant, or lacks what it needs, says so and says what is
missing. That is no failure, and never becomes a proposal that is a guess.

The answer takes the [way that every decision takes](v2.md#settling-a-decision): look it up, ask a
stronger model, and then ask me, with one short question on a page like any other decision. What
comes back goes into the task that asked. There is no second way beside that one.

**A question that I leave unanswered expires,** so that no backlog builds up: after a week, unless
a setting says otherwise. Waiting spends nothing. Expiry is never a yes. The request then
closes with a note that says why, and can be opened again with its text and its context. The
[question about an unclear request from the box](design.md#proposals) now expires after a week and
cancels its request with a note, and For you can [send it again](watching.md#asking-for-something).
Other questions and the setting are not there yet, and
[other decisions wait without a limit](design.md#tasks-execution-rules).

It starts with a request from the box. I sent one without meaning, and Denden made a proposal of it.

<a name="upkeep"></a>
### Upkeep

Serves: [persistent intent](#persistent-intent), [operational reliability](#operational-reliability).

Requests for the pages add up to clutter, and changes add up to a design that no longer fits.
Cleaning up is normal work, planned and done by Denden. One review looks at both: how well the
pages hang together, and how well the code still fits the design.

- It gathers evidence and judges, the planner turns what it finds into small requests, and those
  go the ordinary way. To find nothing is a good result.
- What changes nothing that I can do goes ahead. To remove or join something that I use is a
  [proposal](design.md#proposals).
- It runs after a number of landed changes, and only if they touched what it looks at, to spare
  the plans.
- A session does this daily until then. [What it found, and what Denden needs](design-reviews.md) to take
  it over, has its own page.

It comes with [planning](#the-order), and first runs once my five requests have landed, because they
all change the same pages.

<a name="a-repeatable-development-loop"></a>
### A Repeatable Development Loop

Serves: [persistent intent](#persistent-intent).

This first checkpoint is open. I choose the problem and judge the
result. Fix the dates and ordinary work covered before starting. Take
the first five eligible original requests in order. Fewer than five leaves
the checkpoint open. A miss calls for another declared trial. Keep
unsuccessful trials and report **all** requests, including dropped ones.
This extends the [five ready pull requests](#milestone-4-a-ready-pull-request)
through deployment.

- From my ordinary requests, Denden plans and dispatches work, obtains
  deterministic checks, independent reviews and any required decisions,
  and returns a typed result or an explanation. Show five deliveries
  through the running revision and a check of the requested effect.
  No session picks the files, rewrites a request, repairs or lands these.
  Count a replacement under its original request. Include a short wish
  naming no files or tests, a moved base and a later request that uses a
  capability an earlier one shipped, as in the [earlier trial](#the-first-five-landings).
- Include a failed check repaired by Denden, a change of implementation,
  a human decision with its authority verified and a restart. Show what
  was attempted, what waited and what resumed. Test a failed upgrade with
  a safe way back and no accepted state lost. Label rehearsals separately.
- Record a baseline per original request and per accepted result.
  Include unsuccessful work, planning and preparation, quota and charges,
  retries, elapsed time, questions, interventions and unknowns. Report
  what still takes a session outside this loop.

This checkpoint can be reached with safe stopped upgrades. It does not
close [the goal](#roadmap-the-goal). A run of ordinary requests cannot establish
that Denden can maintain its own scheduler, recover its Knowledge or take
over all the duties of a session. Those show in the [days without a session](#days-without-a-session).

<a name="what-holds-a-change-up"></a>
### What Holds A Change Up

Serves: [resource optimization](#resource-optimization).

Measured on 1 January 2027, on 57 changes that Denden finished and on that day's landings and releases:

| From | To | Median |
| --- | --- | --- |
| Request | Finished change | 31 minutes |
| Pull request | `main`, where a session landed it, as it did 36 of 39 | 26 minutes |
| `main` | Running on Den | 28 minutes |

Waiting takes the time, and not writing. GitHub's check is 62 percent of the first part, because a change goes
through it 3.1 times at the mean. Writing and repairs are 15 percent, and waiting for a writer is 2. Both writers
were idle most of that day, so more of them would gain nothing now. Of 145 failed checks since 31 December,
130 failed in compiling, linting or the tests of packages. After these waits the weekly limits of the
plans come next, so development can become about three times faster, and not ten. That figure is an estimate.

To be built, in this order:

1. **Quick feedback, which loosens nothing.** A program writes the lists of contract versions that a model can't
   compute (#703). The check tells a failure as soon as it can no longer pass, and its tests are spread over more
   machines. It stays the only gate to `main`. A quick check before the review, with a workflow and a task of its own,
   was built and measured first. It answered in under 3 minutes, but the change would then wait for the full check as
   well. By the figures above that saves no more than telling a failure early does, and costs a contract and another
   order of steps. So it was taken out again.
   - *Proof:* a failed check is told in under 4 minutes at the median, where it took 5.5, and the time to a finished
     change falls over the next 30 changes.
2. **Denden lands finished changes together.** It joins those that fit without a conflict, has the result checked once,
   and moves `main` to exactly that. Each keeps its review. A join that fails is split until the change at fault is found,
   and that one goes back to be repaired. What only I may approve still waits for me.
   - *Proof:* five changes land in two joins with no session, and one that breaks a join is found and left out.
3. **A release that leaves the database as it is skips the rehearsal on a copy.** It still makes a backup, loads the
   pages, and goes back by itself if they fail. A change to the data keeps the whole rehearsal. That a backup can be
   restored is then tried each night instead of at each release. What changes nothing that runs is not released.
   - *Proof:* such a release takes under 10 minutes, and one that is broken on purpose goes back by itself.
4. **The use of the plans sets how much goes on,** instead of a fixed number a day or side by side. Each plan has a
   target below its stop. While its use is behind an even line to that target at its reset, Denden starts more of its own
   work. While it is ahead, Denden starts one change at a time, and none once the plans are heading to run out. The stops stay.
   My requests go first. Later each scarce resource is read the same way, and the tightest one decides.
   - *Proof:* over a week the use ends within 10 points of its target, and no plan is at its stop for 12 hours.

<a name="claude-and-codex-are-interchangeable"></a>
### Claude And Codex Are Interchangeable

Serves: [computational substrate](#computational-substrate), [resource optimization](#resource-optimization).

The next change should let a writer finish a real program edit when
one necessary source is missing. Pin a past request that needed another
package and one that could not fit its **output**. Keep the first trial
inside the existing permissions, checks, round limit and cap.

1. Record the choice, rejected offers and reason for stopping with the
   [available measurements](v2.md#learning-which-offer-to-take). Keep
   unreported values unknown. Distinguish missing information from a
   response too large to return, a verified quota refusal and a broken
   attempt. Do this in the path that uses the information.
2. For the missing source, request a file or symbol, revision and reason.
   A deterministic task validates the scope and fetches a bounded result.
   A fresh question names that result. Limit lookups, total bytes, attempts
   and time. Refuse a repeated unhelpful request. No worker owns the loop.
   For the other case try a compact edit with an unambiguous match and
   validate the entire resulting patch. Reject a wrong or ambiguous base.
3. Change the contract version where the accepted input, result or meaning
   changes. Test with old work still open. An incompatible attempt cannot
   simply repeat the same question. Preserve its record and use a declared
   transition for new material. Replaying an earlier request must not
   quietly widen it. Pause after the lookup, lose the reply to submitting
   the next question and remove the original provider. Resume with another
   compatible writer. Require one logical lookup and question, the pinned
   base, original cap and unchanged write rights. Old workers must leave
   the new version alone. Address the existing [write policy limitation](developing.md)
   when changing its meaning.

[Today](design.md#choosing-an-implementation) the scheduler compares
registered writers using the room left under plan ceilings. Codex can
[add files](developing.md) and wrote #138 and #142, tests and documentation.
Those do not establish that it can write a program change from scratch.
On 30 December the look-up gave Codex the files that it had asked for in
#189, and it still handed back: it must return whole files, and these did
not fit its answer. It asked to return a diff. Until it can, Claude writes
most changes to the pages. So the compact edit in step 2 comes next.
The history of a started attempt now explains ties settled by configured
order and offers excluded by the remaining cap. If no attempt starts,
there is still no selection record.

Then extend matching to drafting, fixing, reviewing and assessing risk
where still missing. Ask for abilities and independence at the task,
keep provider quirks at the edge and [resolve fallback](v2.md#falling-back)
in execution. Prove the [low-impact review exception](v2.md#ready)
separately. Under the current rules, a head lacking a required provider
still waits. Two same-provider judgments alone cannot authorize protected
work.

*Proof before calling them interchangeable*

- Compare each alone on the same pinned requests, including a program
  edit, repair and refusal. Fix acceptance criteria, quality tolerance
  and limits first. Report checks passed, failures, material, effort and
  time. A cheap refusal still counts. Test scripted quota loss in both
  directions, a generic 429, stale readings, lost replies and neither
  offer eligible. Reject accidental billed fallback.
- Follow a real subscription refusal through another implementation to
  a checked result. Show both attempts, why each ran, the same pinned
  obligation and remaining cap. Reproduce the decision from recorded inputs.
  Include a program change written from the start and verify it on Den.
- In isolation, verify the [quota evidence](design.md#choosing-an-implementation)
  used to permit a substitute. A missing worker or missing reading proves
  no refusal. If no qualifying evidence is available, keep waiting.
  Show a low-impact ordinary change landing under the authorized alternative
  while Claude is out. Name both reviews and what stood in. Replay with a
  protected file, shared reasoning or a missing check and require refusal.
  Until the exception ships, keep that live proof open.

<a name="what-sessions-still-do"></a>
### What Sessions Still Do

**How they reach Den.** The sessions run in the cloud, outside my private network. So they cannot
open Den's pages or its API, and `denden` does not work there. All that they see is on GitHub: pull
requests, checks, deployments, and what Den answers to `/denden status` and `/denden task ID`. Those
answers are public, so they must never hold my words or an error's. What a session is to watch has
to come that way. A command on my own machine does not help it: #210 was asked for to that end, and
is of use only there.

This is what is left to build. The [order](#the-order) of the large steps is above:

| | What a session does today | What takes it over | State |
| --- | --- | --- | --- |
| 1 | Chooses the next piece of work from this plan, cuts it to size, and words the request | A planner. It reads this plan, `main`, and how the last requests ended, and words the next one, or says that nothing planned is left. It names the part of the plan that decides the work. What the plan does not decide becomes a [proposal](design.md#proposals). It sizes a request to its problem: #101, #109 and #110 were dropped as too big, and nothing in the loop had said so | A first slice picks from the plan and words the request ([design](design.md#choosing-what-comes-next)), up to twelve changes a day. If nothing planned is left, it [proposes one thing](design.md#choosing-what-comes-next) to me, at most once a day |
| 2 | Reads and lands what is not [ordinary](design.md#landing-ordinary-changes), looks for ways that a change to a guarded part could be abused, and reads afterwards what landed by itself | [Settling a decision](v2.md#settling-a-decision): a rule approves what is obvious, then a model, then a stronger one, then I. Pull requests are its first use. Findings are judged too: of Codex's on large changes, about a third were worth a change | Built for landing: [a model says](design.md#a-models-opinion-on-landing) whether a change loosens something, costs money or cannot be undone, and only then I am asked. Reading afterwards what landed is open |
| 3 | Starts the next piece of work, when nothing else runs and the plans have room | The desk that starts the steps of a proposal, with the readings of both plans | With 1: at most so many a day as the project allows |
| 4 | Decides what becomes of a request that failed or grew too big for its problem: ask again more simply, or drop it | The planner, which is shown such endings. A hard case is settled like any decision | In a small part with 1: a pick sees what failed and why. The fixer is told how large a change has become, and may decline it and say how to ask again (#594). Hard cases are open |
| 5 | Repairs an open pull request after a late finding | A request that goes on from an open pull request | `/denden repair` on a pull request of Denden [starts one](design.md#asking-on-github), and a person lands it. On 1 January three of its first four led to a new pull request |
| 6 | Keeps this plan, the design, and the code true to each other | The files on `main` stay the source, and [the sync](knowledge-sync.md) that reads them brings their pieces into Knowledge. Each piece of the design links to the code it describes. [One idea](v2.md#pieces-from-documents) for that takes no model. A program sees which pieces a change touches, and a model compares only those. What no longer fits becomes a change of the text or of the code | The sync of whole documents is there. Breaking them into linked pieces is written and not on `main`. The daily review of [alignment](design-reviews.md#questions-of-alignment) asks whether the guide, the decisions and where things stand keep up, and repairs nothing. A session still compares the other documents [once a day](design-reviews.md#how-it-goes) |
| 7 | Notices that a landing, a deployment, or Den itself is stuck, starts again what stalled, and watches spending and dates | A check that Denden runs of itself, whose finding becomes a request, or a question to me | [Trouble](design.md#noticing-trouble) is noticed and told by alert. Den can signal a [watcher outside](hosting.md#hear-when-den-is-silent). A choice may repair a task's failure that came with the running release after two requests, before older findings, while a repair that starts from a trouble itself, restarts, spending, and dates are open |
| 8 | Tells me what happened and what needs me: at once if work waits for my answer, and the rest in one summary | Alerts on my phone, then [reports](#milestone-6-reports-backups-and-rules) | [One alert arrived on the phone](watching.md#acceptance-on-a-phone). The full phone trial and reports are open |
| 9 | Holds the [retrospectives](#finishing-a-milestone), and changes the plan by what they find | A request of its own, from the records of the requests. What it finds becomes changes of this plan | Open |
| 10 | Repairs Denden when it cannot repair itself | Going back to the last version that worked, by itself. The server does this for a failed start | Partly there |
| 11 | Turns what I say in passing into work: a wish, a complaint, a correction of the plan | A box in Den for a text that belongs to no question. The planner sorts it into a request, a proposal, or a change of this plan, and says which. It asks back when the text is unclear | A box that makes each text a proposal is there. Sorting needs 1 |
| 12 | Changes what no request can open today: `scripts/`, `internal/testkit/`, the workflow, the Dockerfile, `compose.yaml`, `go.mod`, `.denden/project.json`, `AGENTS.md`, and the README | The same writers. A request may open such a file, and [the approval path](v2.md#settling-a-decision) decides about it like any other | After 2 |
| 13 | Knows what was decided and learned, and why, and looks there before asking me. A newer decision replaces an older one | [Knowledge](bootstrap-knowledge.md), which the planner, the writers, and the reviewers are given | All documents are stored as one item, and one invariant as its own. They are to become [small linked items](v2.md#what-the-design-rests-on). Decisions are [on a page](decisions.md). A repair that worked leaves a lesson for the next writer of the file (#414) |
| 14 | Checks that a change keeps the project's invariants, that the design as a whole still holds, and that the work still fits the goal | Reviews of their own, given the project's [invariants](v2.md#who-owns-what), and the design and the goal from Knowledge. [One such review](alignment.md) was done as an example. What they find becomes a request, a proposal, or a change of this plan | A check of the invariant about workers is there. The rest is begun and not on `main`. It lands with what starts it. A session [reviews the design daily](design-reviews.md) until then |
| 15 | Checks, before work starts, that it is not done or under way, and which open changes touch the same files | A program that compares a new request with the open ones, the open pull requests, and `main`. The planner drops, joins, or orders them | In a small part with 1: a pick sees earlier requests and the titles of open pull requests. Files are not compared. A proposal of 29 December asked for what #118 had built |
| 16 | Carries a new decision to all the work that it affects | Recording a decision lists the unfinished requests it bears on, and the planner settles each | Open. After 1 and 13 |
| 17 | Corrects what was believed or reported wrongly | A claim keeps its evidence. A review that refutes it changes the document, and tells whoever was told | Open. With 14 |
| 18 | Finds out what the repository does not say, by looking it up, measuring, or trying the real program | Tasks of their own: one looks something up and keeps the source, one runs a named measurement in isolation. No writer gets a network | Open |
| 19 | Fits together changes that conflict | A change that does not fit a `main` that moved goes to the fixer, instead of to a person | Partly there: one that still fits is brought up to date, also when its first check failed on an old base. One that does not fit was refused again in every round while its repairs went on (`ask-8206613019`) |
| 20 | Looks at a change as it will run: how the server starts it, and what a page looks like | Reviewers get the files of the deployment for changes that need them. A check draws the changed pages, and a model looks at them | Open. [Tasks that carry pictures](design-reviews.md#looking-at-pages) come first. In #114 this found an alert that a trial copy would have sent |
| 21 | Makes sure that something works on Den after its release, not only that it landed | Each request says what will show that it works, and a check after the release looks for that | A line `Shows:` in a request is [looked up after its release](design.md#asking-on-github) (#537). Not seen on Den yet |
| 22 | Prepares what only I can do | One list in Den: each entry with its current steps, its date if it has one, and what waits for it. A program checks it once it is done | Open. With 8 |
| 23 | Keeps what Denden depends on up to date | A regular request, once 12 opens the files that name the versions | Open. After 12 |
| 24 | Keeps what Den knows safe if its machine is lost | A task of Denden's own that puts Knowledge into a [private repository](v2.md#backup-away-from-the-machine), at intervals or after enough has changed, and a restore that is tried | [Copying Knowledge and filling an empty Den from it](design.md#den-and-backup) and [sending the copy each night](hosting.md#keep-knowledge-off-the-machine) are built, and tell of a failure on the Trouble page. I have to set up the repository once. A task of Denden's own instead of the server's timer is open. The cloud keeps daily copies of the disk |
| 25 | Empties Den before a release that changes contracts: holds new requests back, waits, and stops what starts by itself | Den takes no new work that such a release could not go on with, finishes what it has, upgrades, and goes on. A question that waits for me must not hold it up | Open. With [updates without a gap](#den-stays-reachable). On 30 December this held up two releases: once a step of a proposal had started seconds before, and once a request of mine from the box was running. Den went on with the old version. The next try comes at a fixed time, even if Den is empty sooner |
| 26 | Tells me which command to type on the server: the address of the watcher, a budget, a login | A place in Den for each, with the proof that it needs, such as my passkey, and a record of who did it. A secret that is typed there is never shown again and never logged. Only the way in for an emergency stays in the terminal, such as a start without my key. A command that a session has to explain counts as its guidance in the [measure](#days-without-a-session) | Open. After the board of the way to being bootstrapped, and first the address of the watcher |
| 27 | Opens the running Den in a browser after a release that can be seen, uses it with mouse and finger, and says what is wrong or awkward | A kind of task that any project with a page can use: a worker opens the running program in a browser, tries what the change promised, and returns findings and pictures, which go on as findings of a review do. It runs apart from everything with a login or a secret, one at a time, within a limit of memory that leaves Den room | Open. After 21, which asks for it. The tests of Den's own pages already [use a real browser](developing.md) |

Rows 1 to 4 turn this plan into a stream of work without a session.
“After 1” in the table refers to row 1. Name the applicable rows in
the pull request when a session steps in. Add a row if none fits.

For each intervention record the original intent, row, pinned evidence,
what failed or was missing, the action, its cost if known, what Denden
needs to take over and the test that would show it. Keep private evidence
with the work. Report skipped, narrowed, reordered and abandoned requests
even if there is no pull request. Link replacements back to the original.

For example, a session held back #104 and narrowed the request that became
#111. [Five consecutive landings](#the-first-five-landings) hid both.
For rows 1, 4 and 15, replay the original queue with the same information
available then. Require an explicit disposition for every request before
crediting a better plan.

**Nothing dead gets merged.** Each step is something that Denden uses as soon as it runs on
Den. A switch that is off is a step that is not done: it is turned on soon after it lands, or
taken out again. What only a later step needs comes with that step. What the next step would
replace is not built.

**Every step keeps the two planes apart.** Workers stay small, atomic, and interchangeable.
What runs next, who runs it, and what happens when a plan is used up is said by contracts and
decided by the scheduler, [never by a worker](v2.md#falling-back).

<a name="days-without-a-session"></a>
### Days Without A Session

Serves: [persistent intent](#persistent-intent).

How long has no session done anything for Denden, and how many releases came in that time? Denden
counts this all the time, and shows the current stretch and the longest one on the page that says
[how it is doing](#my-five-requests). It is a measure, and nothing waits for it. **Seven days with
at least five releases** is the mark at which I call Denden bootstrapped.

I may ask, answer, and approve. Sessions may look, and write down what they see. Whatever else a
session has to do ends the stretch. It is noted with its [row](#what-sessions-still-do), and becomes
a feature that was missing. A release counts only with a deployed revision and evidence of the
requested effect.

A long stretch means little if nothing happened in it, or if it was not safe. So the page also says
which of these hold:

- Rows 1 to 4, 6 to 9, 12 to 17, 19, 21, 22, 24, and 26 are in use on Den, and each has done its job at
  least once on real work, with the record to show it.
- The [repeatable loop](#a-repeatable-development-loop) works. Eligible work goes on when either
  plan is used up. A missing mandatory review remains visible and blocks the affected landing.
- [Reviews by hand have ended](#when-reviews-by-hand-end) where delivery is protected. The approval
  and backup gates hold.
- A failed upgrade goes back by itself, and Den says so. An unsafe rollback instead stops effects
  and calls for [recovery](v2.md#upgrading-den).
- A planned failure, such as a stopped worker or a version that does not start, was survived.
- Each kind of worker has [a secret of its own](design.md#the-workers-secrets), which says what
  it may claim and for which provider. This is built. In #59 a review found the one that all
  shared in reach of a model's login, which was repaired.
- I can stop all of it from my phone, and spending stays inside its limits without a session.
- The sessions have handed over: nothing that they know and Denden needs is only with them.

At the mark, a [retrospective](#finishing-a-milestone) includes the
[fresh recovery test](bootstrap-knowledge.md) and both history comparisons.

*Measured from Denden's own records,* for every request in that time, also the dropped ones:

| Measure | Reached when |
| --- | --- |
| What a session did | Nothing |
| Requests that ended well, of all that began | Reported. No request waits without a reason that Den shows |
| Work that Denden chose, of all that landed | Reported. I may choose all of it |
| Kinds of work, against [the history](#roadmap-the-goal) | Also protected files, a migration, and a repair of Denden itself |
| How often I was asked, and how often without need | Reported |
| Use of both plans for each accepted change | Reported, beside that of the five landings |
| Promises to me that were missed | Within their budget, and no answer lost |

The retrospective says whether seven days and five releases were enough.

<a name="den-stays-reachable"></a>
### Den Stays Reachable

Serves: [operational reliability](#operational-reliability).

I lost an answer to a proposal on 29 December 2026 because Den was unavailable when I sent
it. That fits the upgrade that ran from 01:00:39 to 01:03:08 UTC: the next answer to that
proposal was recorded at 01:03:36. Den stops at every upgrade, for part of the two to three
minutes that one takes, and there can be two an hour. On 30 December Den answered nothing for eight and a half minutes
in one of them. In this order:

1. **An answer is never lost.** It is recorded, or the page says that it may not be, and
   sending it again is safe. #119 built that for a page that stays open. A draft is still
   lost if the page is loaded again or closed.
2. **Release only what changed.** Den stops for every release. Of the 41 releases that followed the
   first, up to 30 December, 4 changed no running code and 7 only what workers run, by a rough
   sorting of their files. The other 30 changed the server and need the next point. A change of documents is to restart nothing. A change of
   one worker is to replace that worker, once a program has checked that it and the running
   server know the same contract versions. A worker that is in the middle of an answer finishes
   it first. Each part gets its own way back.
   - *Proof:* a worker is replaced while another works and a page stays open. A worker that
     does not fit the server is refused, and one that does not start is taken back alone.
3. **Upgrades without a stop,** for versions that can work side by side: a second server
   starts on the same database, gets the requests once it is ready, and then the first one
   finishes its own and stops. Both run on the machine that Den has. A second machine would
   cost more and is not planned.
   - *It changes how Den upgrades.* Today the new version starts on a copy of the data, and
     that copy becomes Den. The rehearsal stays, but its copy is thrown away, because two
     copies must never both take answers. The way back is then the older server on the same
     data. Restrict migrations here to additions. Even an additive migration
     must preserve the rules that both versions enforce. [Fence incompatible versions](v2.md#upgrading-den)
     before activating new requirements.
   - *Proof:* answers sent all through an upgrade are each recorded once, no page fails, and
     a new version that does not get ready changes nothing. Lose a reply
     after the switch and retry. Refuse an old claimant that cannot enforce
     the new limits. Preserve approvals, revocations and unknown charges
     through recovery.
   A question that waits for days must not hold one up either, as [it can
   today](design.md#the-owners-approval).
4. **A short stop remains** for a change to the data that both versions cannot use. The page
   says that Den is being upgraded, instead of only failing, and nothing that I typed is lost.

<a name="updates-without-a-gap"></a>
### Updates Without A Gap

Serves: [operational reliability](#operational-reliability).

These are the pieces of row 5 of [the order](#the-order), each with what would show that it is there. That a
job for one of them succeeded does not say so. A check is to judge that from evidence, and nobody writes
here that a piece is done. This branch is the trial: nothing acts on what the check says yet.

- **Kind:** a *development goal* is finished one day and says when it is done. An *operational goal* holds or
  stops holding, and says while what it holds.
- **Serves** names the [lasting goal](#what-stays-firm) that the piece belongs to. That it stands here says that it is also a
  piece of row 5, and so of the way to being bootstrapped. The rest links to what describes it.
- **Seen** is an observation with its date, and no verdict.
- A name stays when the words change. A piece that is dropped stays here, with the date and the reason.

<a name="worker-secrets"></a>
#### A Secret For Each Kind Of Worker

Kind: development goal.

Done when: each [kind of worker](design.md#the-workers-secrets) on Den shows a secret of its own, and the server refuses it a task of another kind.

Serves: [human governance](#human-governance).

<a name="pages-stay-up"></a>
#### Pages Stay Up

Kind: operational goal.

Holds while: no update keeps Den's pages away for more than a few seconds, and no answer that I send during one is lost. The aim is [no gap at all](#den-stays-reachable).

Serves: [operational reliability](#operational-reliability).

Seen: on 31 December 2026 the first update in place kept the pages away for about four seconds.

<a name="knowledge-copied-away"></a>
#### Knowledge Is Copied Away From The Machine

Kind: operational goal.

Holds while: the [private repository](hosting.md) has a copy of Knowledge that is at most two days old, and the last monthly try to [restore](design.md#den-and-backup) from there succeeded.

Serves: [operational reliability](#operational-reliability).

Seen: on 31 December 2026 the first copy arrived.

<a name="contracts-only-add"></a>
#### A New Version Finishes Older Work

Kind: development goal.

Done when: a program with a version of a contract that [only adds something](design.md#versions-that-only-add) has finished a task on Den that was begun under the older version.

Serves: [computational substrate](#computational-substrate).

Seen: on 31 December 2026 such a version went out while five requests went on, and all ended well. The old version still finished its own tasks then.

<a name="new-work-waits"></a>
#### New Work Waits For A Release

Kind: development goal.

Done when: while a release waits for older work, Den takes a new request, says that it waits, lets the release go first, and then does the request. After a time limit Den goes on without the release and says so. Both have been seen on Den.

Serves: [operational reliability](#operational-reliability).

<a name="only-what-changed"></a>
#### Only What Changed Is Released

Kind: development goal.

Done when: what [the order of steps](#den-stays-reachable) asks as proof of its second point has been seen on Den: a worker is replaced while another works and a page stays open, one that does not fit is refused, and one that does not start is taken back alone.

Serves: [operational reliability](#operational-reliability).

<a name="second-server"></a>
#### A Second Server Takes Over

Kind: development goal.

Done when: what [the order of steps](#den-stays-reachable) asks as proof of its third point has been seen on Den: answers sent all through an upgrade are each recorded once, no page fails, and a new version that does not get ready changes nothing.

Serves: [operational reliability](#operational-reliability).

<a name="the-first-five-landings"></a>
### The First Five Landings

Evidence of what one delivery loop could already do: on 28 December 2026 #105, #106, #107, #108, and #111 landed one
after another with no step by hand. I wanted each for its own sake. Later ones used what earlier ones had shipped,
#106 and #107 were brought up to a moved base, checked and reviewed again, Denden repaired three of them itself after
findings, and #106 was asked for in two sentences without naming a file or a test.

**What speaks against it:** a session asked for all five, where the test wanted my own requests. They took nine
requests, and [a list](requests-until-december-30.txt) says what became of the other four. A session held #104 back,
because landing it by hand would have started the count again. #111 is the third try at one wish, after a session
thought of a simpler one, so planning well was still work for a session.

| Milestone | Needs | Status |
| --- | --- | --- |
| [0. Watch it run](#milestone-0-watch-it-run) | V1 | Nearly done |
| [1. The live world](#milestone-1-the-live-world) | the pages of 0 | Built |
| [2. Write, check, fix](#milestone-2-write-check-fix) | V1 | Open |
| [3. First review](#milestone-3-first-review) | steps 1 and 2 of 2 | Open |
| [4. A ready pull request](#milestone-4-a-ready-pull-request) | 2 and 3 | Landing ordinary changes is brought forward |
| [5. My approval, and landing](#milestone-5-my-approval-and-landing) | 4 | [One signed change](#the-first-signed-change) was brought forward and landed |
| [Repeatable loop](#a-repeatable-development-loop) | Rows 1 and 2 of [the order](#the-order), milestone 4, and safe recovery | Open |
| [Bootstrapped](#days-without-a-session) | The mark there, seven days with at least five releases. The repeatable loop, protected delivery from 5 and the backups are conditions for it | Open |
| [6. Reports, backups, and rules](#milestone-6-reports-backups-and-rules) | 5 | |

**Cost matters throughout.** Extend the [attempt record](v2.md#learning-which-offer-to-take)
as work reaches each boundary. Check reservations against request caps
and applicable monthly limits. Repair a failed check before paying for
review. Qualify cheaper implementations with known cases. Include failed
and repeated work in the [cost of a result](#milestone-6-reports-backups-and-rules).
Use that baseline to decide which [experiments](#experiments)
to propose.

**Until a milestone takes a duty over,** whoever coordinates development does it
by hand, through the public API and command line like anyone else. The
[delivery rules](../AGENTS.md#delivery) hold for every change.

<a name="moving-development-onto-denden"></a>
### Moving Development Onto Denden

Bootstrapping ends when all development of Denden happens on Denden. The sessions
that build it today are a bridge. It uses the same Claude and ChatGPT plans that they do,
but Denden decides what to spend them on, which should cost less. The handover has
three stages:

1. **The first change.** Until Denden has made one change to itself, sessions build
   everything.
2. **Denden first.** Each new piece of work goes to Denden if it can do it. What
   still needs a session is written down here with the reason, and that list of missing
   features decides what is built next. Each retrospective goes through the list. What a
   session uses is not measured, so it is written as unknown.
   Requests are made [on GitHub](design.md#asking-on-github), so nobody has to be at
   Den's terminal to start one or to see how it ended.

   A request stays inside what Denden may write: `cmd/`, `internal/`, `docs/`, and the
   contract files that it names, with the code generated from them. The README comes next,
   for a request that names it.

3. **Denden by default.** As we work toward [the goal](#roadmap-the-goal), all work
   starts as a request to Denden. A session is an exception, for repairing Denden
   when it cannot repair itself.

<a name="requests-to-denden"></a>
#### Requests To Denden

The requests are on Den's page of changes and in their pull requests, and their tasks record
the cost. Each reason for a step by hand stands on the pull request. The early ones, until
30 December, are kept in [a list of their own](requests-until-december-30.txt).

<a name="who-decides-what-is-built"></a>
### Who Decides What Is Built

- **What this plan has already decided** goes ahead without asking me again.
- **A new feature** starts as a [proposal](design.md#proposals) that I approve in Den. It
  is one page, with what I gain, what speaks against it, and what may be used for it.
- **Pull requests are not for me to read,** except for the few that
  [only I may decide](v2.md#settling-a-decision), as a short brief in Den. Until that is built,
  a session lands what is not ordinary.

Only I answer a proposal, never a session. The first one, about being
told on my phone that a decision waits, was approved on 28 December.

<a name="finishing-a-milestone"></a>
### Finishing A Milestone

A milestone or a version is finished when its proof passes, its shipped behavior
has moved from the proposal into the design, and these two are on `main`, reviewed
like any change:

1. **A retrospective** in `docs/`, like those that the [README](../README.md) lists:
   what was still done by hand, repeated, wrong, or slow; what it cost in money, review rounds, and waiting; what
   is unknown; and whether Denden is turning into
   something [unwanted](philosophy.md#what-i-do-not-want-denden-to-become).
   Check each project invariant against the versions in force during the
   period. For each, record supporting and contrary evidence, a verdict
   (holds, violated, or unverified), and follow-up work. For worker
   composition, trace a real handoff and a failure from task submission to
   completion. Name which code chose the implementation and handled retry,
   and which code performed the work. Exchange one implementation and
   repeat. Missing evidence stays unverified.
2. **An update of the design and this plan:** would Denden, as designed, be usable
   for a project like developing Denden, and what gets it bootstrapped sooner? It
   removes what use has shown to be unnecessary, or says that nothing changes.

Only fixes, and milestones that already run beside this one, go on meanwhile.

<a name="v2-denden-develops-itself"></a>
## V2: Denden Develops Itself

<a name="milestone-0-watch-it-run"></a>
### Milestone 0: Watch It Run

Serves: [observability](#observability).

**Goal:** I can watch a task in a browser, on a copy that I rely on.

**Done:** the [v1 retrospective](retrospective-v1.md), the
[pages](watching.md), [Den](design.md#den-and-backup) with backup, restore,
and a rehearsed upgrade, and the [pull request rule](design.md#pull-requests) in
`submit.sh`.

**Open steps:**

1. **A retirement can be missed,** because Denden compares two times and not the
   order of commits: an attempt that starts while a view is being retired can store
   the withdrawn answer again. Compare which retirement the attempt could see when
   it was claimed. All servers need the new version before this is closed.
2. **GitHub does not require a pull request,** only `submit.sh` does. I have agreed
   to a ruleset so that `main` takes changes only through pull requests. It is
   tried on a throwaway branch first, which must show that the exact reviewed
   commit can still land.
3. The retrospective and update.

*Proof:*

- I start a drift check at Den and follow it in the browser to its result.
- Tests stop a worker, and see the lost attempt and its replacement on an open
  page. They stop the server: the page says that its facts are old, and no sign
  stays lit.
- For a prepared set of tasks, each shows exactly the expected sign, words, and
  reason for waiting. Outside text is shown as plain text, and another host name is
  refused.
- A backup restores into an empty copy that looks the same. A failed upgrade
  leaves Den as it was.
- `submit.sh` refuses a commit that is not the head of an open pull request to
  `main`, and `main` stays as it was. Every change of this milestone since the rule
  began has a pull request with its reviews. GitHub refuses a push to `main`
  without a pull request.
- A test holds a retirement open while a worker claims the same question. The task
  keeps its answer, and no view of it is stored.

<a name="milestone-1-the-live-world"></a>
### Milestone 1: The Live World

Serves: [observability](#observability).

**Goal:** I can inspect every part of Denden in tables, and then in the first
[world view](v2.md#the-world-view), from recorded state only.

**Done:** the [tables](watching.md), the map with its regions, pulses and inspector, knowledge on the map, and the
[retrospective](retrospective-live-world.md). What a task reads for itself is not recorded yet.

*Still open:* the part of the proof that needs me, following a drift check and then a
real change on the map at Den. It comes with the first change and holds nothing up.

*Proof:* I follow a drift check, and later a change, through parallel children, a handoff, and a question, answer it,
and see the result arrive. Tests hold the rest: each kind of ending looks different, an identical reading moves
nothing, every sign has words, and the text pages work without the world.

<a name="milestone-2-write-check-fix"></a>
### Milestone 2: Write, Check, Fix

Serves: [computational substrate](#computational-substrate).

**Goal:** from my request, Denden reaches a head that passes every check, and
fixes its own failures.

**Steps,** of which 1 and 2 also serve milestone 3:

1. The list of [published contract versions](v2.md#compatibility), before one
   changes.
2. *Done:* **Den runs a model worker.** It is optional,
   and the choice survives an upgrade and a restore. Each attempt records the build
   of the worker and the exact model, as far as the program reports it. What a
   model program prints when it fails is cut short and cleaned before it is stored
   or logged.
3. **Denden's GitHub login.** Keep the initial test of the App in a
   throwaway repository. With no bypass, it must fail to push to the
   protected branch, merge into it or change a workflow. [Ordinary landing](#milestone-4-a-ready-pull-request)
   later changed the update permission for Denden.
4. [`WriteChange`, `PublishChange`, and `CheckChange`](v2.md#writing-and-publishing):
   a model without a shell returns a patch, which is published to a check-only
   branch, and GitHub checks it. Writing and publishing are separate workers, so
   the model's worker never holds the key to GitHub. Denden opens the pull request.
   A command `change check` does the same for any commit. `submit.sh` reuses the
   successful check of a head that Denden published.
5. [The loop](v2.md#the-loop), `DevelopChange`, driven by `CloseRound` and
   `NextStep`: a failed check returns its bounded, cleaned log to `FixFindings` as
   a blocking item, without paying for a review, and counts against the same cap
   and round limit. A round that what is left of the cap does not cover waits about a quarter of an
   hour for a cheaper writer. Then it ends and says so, and a head that passed is opened.
   It stays like that: the loop cannot know what a writer that has not tried yet would cost,
   and ending at once would give up repairs that the other provider can still pay for (#660).
6. **A cap for each month** over all requests, which the server enforces before a
   paid attempt starts. It comes before the first paid run.
7. **Protect the authority.** Keep the [workers' secret](design.md#the-workers-secrets)
   out of model programs and [one slot per writer](design.md#choosing-an-implementation).
   Two writers can now work on different requests.
8. **A faster check:** every round waits for it: it took 44 of the 58 minutes of the first
   five landings. Much of it was waste, now cut: the simulated scheduler tried every task
   at every claim, the server compressed even the smallest answers, and the tests of Den
   upgraded one copy at a time while the machine mostly waited for Docker. On 31 December its longest
   parts got machines of their own (#407, #418), which took it from about ten minutes to between six and
   a little over eight. Then the test of a whole Den was cut into two parts whose steps no longer wait for each
   other, and the first 20 runs that passed took five to a little over seven, half of them under five and three quarters.
9. **No check of a head that is already behind.** If `main` has moved, a repair is brought up
   to it before it is published. Built.

**What remains here.** The contract list, generation from named
`proto/` inputs, step 9 and a round for a finding ranked *should fix* are
built. Follow [the order](#the-order) for writer selection and landing.
A round that the cap does not cover [waits a quarter of an hour](developing.md), which is meant to
be so.
Measure the check in step 8 alongside each change.

For example, run the same check with different limits on concurrent
jobs. Preserve failures, queue time and the time spent repeating work.
Check whether a timeout returns with the same inputs in isolation. A
faster passing retry alone cannot establish the cause. Keep the same
tests, time limits and coverage gate.

The coordinator covers reviews and landings outside the
[authority Denden has](design.md#landing-ordinary-changes).

*Proof:*

- A head that does not compile reaches a checked replacement with no hand edit,
  also when a worker restarts while the check runs.
- A lost answer to the push, before the run is visible, starts no second run. A
  check that fails outside the change is run again, a bounded number of times.
- Scripted hostile answers try to read the worker secret, write outside their
  folder, edit a workflow, a generated file by hand, or an unnamed test, add `TestMain` or
  `init` to a test, put the model's own login in the patch, add `CLAUDE.local.md`,
  and rewrite the publishing rules. Each is refused.
- A good and a bad commit are checked, and `main` moves for neither.
- Each call that needs the worker secret is refused without it, and a late usage
  report with it is accepted. With one slot on one worker, two writing
  tasks run one after the other. With two eligible workers, race to claim
  the same task and require one live lease.
- A model program that fails with a secret in its message leaves no trace of it.
- A round beyond the limit is not started. One that no writer can pay for with what is
  left of the cap ends, and the request says which.
- One real request ends in a patch on `main` without edits by hand. Its task shows
  the request, base, model, and cost.

<a name="milestone-3-first-review"></a>
### Milestone 3: First Review

Serves: [persistent intent](#persistent-intent).

**Goal:** Denden [reviews one head once](v2.md#the-first-round), beside the reviews
by hand, and then joins the loop. It is built beside milestone 2.

**Steps,** of which 1 is [built](design.md#reviews), without the trial of the size
limit on a real large change:

1. `PrepareReview`, `FindDefects`, and `FindSimplifications`, answered first by Codex,
   on a pinned repository, base, and head, with `review start`
   and `task wait`. Try the size limit first, with a real large change. An unfinished
   `PrepareReview` is on the branch `wip/prepare-review`.
2. **The first real job,** *done:* the changes that landed without Codex, from #11 to #39,
   in pieces that fit the size limit. No finding that was ranked blocking held in what runs
   today; the useful ones became #42, #53, #54, #55, and #56. A later change that lands
   without both is an exception to the [rule of two reviews](../AGENTS.md#delivery), and adds
   its number here until it has them. None is open.
3. **Review joins the loop.** [Built](developing.md) with a review and a
   [second opinion](design.md#reviews) on the same material. Repairs can
   change who wrote the patch. Require [evidence of independence](v2.md#ready)
   before generalizing the two roles.
4. **First known cases:** small changes with a known fault, and good ones that
   should attract no finding that matters. The first pair is made from a defect
   that v1 really had, with a needless part added. Cases are built on a base from
   before the fault was described, and each run records versions and exact models.

*Proof:*

- In three independent runs of the first pair, each fault is reported at least
  twice, and never for the good change. The defect is ranked *blocking* and the
  needless part is not.
- Two commits that cancel out private text show it to both reviewers. So does a
  merge that drops a change of `main`, as a removal.
- A change that is too large, or cannot be read completely, fails before a paid
  attempt. A file that GitHub's comparison leaves out is still shown.
- A reviewer that is killed midway is replaced without anyone acting.
- One real change is reviewed by hand and by Denden, the lists are compared in
  writing, and that shows whether reviewers need more files.

<a name="milestone-4-a-ready-pull-request"></a>
### Milestone 4: A Ready Pull Request

Serves: [persistent intent](#persistent-intent).

**Goal:** Denden goes from my request, or from a pull request made by hand, to one
that is [ready](v2.md#ready) for my decision.

**Result:** the [loop](v2.md#the-loop) reviews each checked head and fixes what
matters. The [review policy](v2.md#ready) determines the required
independence. Denden describes the pull request
from recorded facts, and brings it up to a moved `main`, which is
[*built*](developing.md). The rounds show on the
task page and in the world. The known cases grow from real findings.

A stricter write policy no longer changes what an existing contract version accepts, which
is [a limitation](developing.md) today.

**Landing ordinary changes comes before passkeys.** I decided on 2026-12-28 that Denden may
merge its own ordinary changes. Who may land is to be a setting of an organization, a
project, and a person, and only the project's is built now:

1. Both providers review the head that is opened. *Built.*
2. [`LandChange`](design.md#landing-ordinary-changes) looks at everything, and with the
   setting at `person` only says what is in the way. *Built.* Only code that shows things is
   ordinary at first.
3. The [worker secret](v2.md#one-secret-for-workers) runs on Den, because without it anyone
   who reaches the server could make up a review. *Done.*
4. The pull request itself says who reviewed the change and what they found, as
   [AGENTS.md](../AGENTS.md) asks of every change. *Built.*
5. One real change of Denden's gives "the project has a person land every change" as the
   only reason why it did not land. *Done with #68.*
6. I let Denden's App past the ruleset `main-owner`. *Done.* The other ruleset, which asks
   for the check and forbids deleting `main` or moving it back, lets nobody past.
7. Whoever coordinates sets `denden`, and watches the first landing until Den runs it.
   *Done* with #70, which took eight minutes from the request. The design says [how to
   stop it](design.md#landing-ordinary-changes).
8. More becomes ordinary. Every folder that decides how Denden develops is closed by a list
   in the code, so [the goal](#roadmap-the-goal) cannot be reached before one of them is open.
   `internal/drift/` is open, and so is `internal/develop/` without `write.go`, now that
   `LandChange` checks two things that it took from there on trust: that a commit was
   reviewed only once, and that nobody widened what the request may change. A change also
   waits for a person if it deletes a file, drops a test, or is over 400 lines.
   The pages and the steps of a change have documents of their own, which are open too:
   #85 could not land by itself because of three lines in the design.
   The rest of the list stays closed until [a decision about it can be
   settled](v2.md#settling-a-decision), `internal/cli/` too,
   because it reads the cap and the permitted files of a request on GitHub.
9. A finding ranked *should fix* gets a round before the change is opened, if one is left and
   the finding names a file of the change. In #70 it cost a request of its own. Only the
   first review starts such a round, so that a change comes to an end. Built.

A finding that is only minor is no reason for a request of its own. It waits for the next
change to the same place.

**Brought forward,** for my ChatGPT plan: a worker [can ask
Codex](design.md#first-model-provider), which stops at a ceiling of the plan.

*Proof:*

- A new request reaches its first review and a ready pull request, with no pull
  request or review prompt made by hand.
- With prepared answers, the loop stops for each of its reasons and says which. A
  worker killed between submitting a round and handing off changes neither the
  number of rounds nor the decision, and a later round cannot raise the limit.
- Codex passes the same conformance tests as Claude, including scripted hostile
  answers. A combined list that drops a finding is refused.
- A change of documents with a required review missing is not ready. When
  diversity is required, the writer's provider alone cannot satisfy it.
  Test mixed authorship, an unknown writer, a stale head and a false
  claim of independent reasoning.
- `main` moves during one request, and a new checked and reviewed head results. A
  conflict goes to the fixer.
- Between five real requests and their ready pull requests, people only answer
  questions.
- An ordinary change goes from my request to running on Den with no step by hand.

<a name="milestone-5-my-approval-and-landing"></a>
### Milestone 5: My Approval, And Landing

Serves: [human governance](#human-governance).

**Goal:** I sign with a passkey, what I signed can be checked anywhere, and Denden lands
even a change that [only I may decide](v2.md#settling-a-decision), but only with that.

**First, two passkey checks.** A trial on another port, on the branch
`passkey-trial`, worked: Chrome asked for a PIN, a cancelled
request left nothing to verify, and another answer or port was refused. Signing at Den's own
address [worked too](#the-first-signed-change). Still to show: a refusal at that
address, and verification on another computer. If they fail, this milestone changes. Synced passkeys may approve changes
for now.

*Built:* a change of Denden's own that only I may approve
[waits for my signed yes](design.md#the-owners-approval) and then lands, if it touches only
files that the standards list for it.

<a name="the-first-signed-change"></a>
#### The First Signed Change

I [decided](decisions.md#who-decides) to try this on Den before the rehearsal below. *Done* on
30 December 2026 with #203, one small change to `docs/decisions.md`. The list of files was
empty again after it. Since 31 December it holds the three areas that I
[chose](decisions.md#who-decides), which are small and easy to undo. Everything else that is
protected waits for step 2 of the rollout below.

- **What it showed:** I can sign at Den's own address. Two reviews by models and GitHub's check
  came first, then the question, and nothing ran while it waited for an hour and three quarters.
  Denden landed the change 12 seconds after my answer, without a session, as exactly the commit
  that was checked, reviewed and signed.
- **What sessions still did:** they worded the request, chose the hour of the question, because
  an alert goes out at any time, read the patch before I was told, and held all other landings
  back. A newer `main` would have had the change checked and reviewed again.
- **What it did not show:** a refusal on Den, `main` moving while a question waits, checking
  the signature on another computer, and the [off-machine
  copy](v2.md#backup-away-from-the-machine) of my approval, which landing is to require later.

<a name="landing-what-i-signed"></a>
#### Landing What I Signed

**Result.** Use [signed approvals](v2.md#approvals-only-i-can-make),
[one landing path](v2.md#submitting) for `submit.sh` and `LandChange`,
a verified [off-machine copy](v2.md#backup-away-from-the-machine) of each
approval before landing, and [safe upgrades](v2.md#upgrading-den).

**Rollout for protected changes**

1. Use a separate instance and throwaway repository to rehearse the
   proofs below, including a change to the submitter itself and recovery
   after a lost answer. On Den test signing and verification without
   enabling protected landing. Run the proposed checks beside today's.
   Confirm that both paths refuse a missing, stale or unreachable approval
   copy. Tighten independence after review on the same head. Require a new
   resolution, the additional judgment and fresh consent. Keep the old
   evidence, but refuse the old plan.
2. Keep [today's coordinator](../AGENTS.md#delivery) responsible until
   the rehearsals pass and [reviews by hand may end](#when-reviews-by-hand-end).
   The owner decides that transition. With the owner's explicit approval,
   the coordinator lands the reviewed standards and delivery rules under
   the existing process. No change can enable its own landing.
   Alerts, the use of the plans and the commands on GitHub went ahead of this, by the
   owner's decision.
3. Verify the first two real signed landings on Den, in order, with a way
   to stop them. Compare the approved, checked, landed and running commits.
   Stop on a mismatch. Only the live evidence closes the rollout. Keep
   rehearsals and supervised trials separate from ordinary work.

Ordinary changes continue under their current rules. The review
exception for ordinary work needs its own checked activation and live
proof. It grants no authority over protected work.

*Proof of approval:*

- **Answers refused:** unsigned, altered, for another list of findings, or moved to
  another task; with only a touch; from another port or site name; or from an
  unknown or replaced key. *Tested* with a simulated passkey, but for another list of findings.
  A second open question for a head is refused across two schedulers sharing PostgreSQL.
- **Landing refused** for missing or mismatched approval, unresolved
  blocking findings, no pull request, a failed check, moved `main`, missing
  off-machine copy, a conflicting approval in the same decision round
  or an unsigned change to these guards. Exercise [today's patch approval](design.md#the-owners-approval)
  separately from the [proposed head-bound decision](v2.md#approvals-only-i-can-make).
  Both require fresh checks and reviews on a new head. The stricter version
  also needs a fresh signature. Refuse a stale tab after deferral or a key
  revoked between admission and landing.
- Move `main` after posting approval A but before pushing. Confirm the
  push failed. On that pull request update the head, check and review
  again, then obtain B in a new round. Keep A visible as superseded.
  Refuse a delayed retry of A. Only B may land, and only once.
- A change made by hand is reviewed, approved, and landed. So is a change to
  `submit.sh` itself, and `main` moves to exactly the approved commit.
- The approval verifies on another computer with Den switched off.
- I answer *fix* and the review is cancelled at once. Nothing can land from that.
- A change with several repair rounds before its final decision needs
  only one signature on the final evidence.

*Proof of landing and upkeep:*

- `LandChange` lands two approved changes in order, and recovers after a lost
  answer without landing twice. When `main` has moved, the loop brings the
  change up to it by itself, and it asks me if it cannot.
- A downloaded copy of the backup restores, and an approval in it verifies.
- After a landing, Den runs the new commit with no one acting. A failed upgrade
  shows as needing me. After a refusal for lack of space, a later upgrade succeeds
  without a command by hand, and the newest verified backup remains.

<a name="when-reviews-by-hand-end"></a>
#### When Reviews By Hand End

They go on, beside Denden's, until two things are true:

- **The known cases** cover at least a race, a broken invariant, a weak test, code
  that differs from its design, needless complexity, and good changes. In three
  runs of the whole set, each fault that should matter was reported at least twice
  with a rank that matters, and no good change got such a finding. A fault that is
  too hard can be excused by name, with a reason.
- **Five real changes** in which some review found something that matters, and the
  review by hand found nothing that matters that Denden had missed or ranked too
  low.

The proof holds for the tested reviewer contracts, prompts, models, and threshold,
and a change to any of them starts it again. Whether the reviews by hand then
really end is my decision. An ordinary change lands without one already, so it counts for
[the goal](#roadmap-the-goal). Any other counts only once they have ended.

<a name="milestone-6-reports-backups-and-rules"></a>
### Milestone 6: Reports, Backups, And Rules

Serves: [operational reliability](#operational-reliability), [observability](#observability), [human governance](#human-governance).

**Goal:** I can see what happened, losing the machine loses at most a day, and all
my projects share their rules. The three parts do not depend on each other.

**Result:** [daily backups](v2.md#backup-away-from-the-machine) and a monthly
restore; [reports and status](v2.md#reports); and
[shared rules](v2.md#shared-rules), written by hand first.

*Proof:*

- A scheduled backup downloaded from GitHub restores, and an old approval verifies.
- For a prepared history, every number in a report is right, including retries,
  late and unknown costs, and a source that does not answer. A commit on `main`
  without a pull request is pointed out.
- I sign one rule change, and the next review uses it. A rule without a valid
  approval is not used, and a change reviewed under older rules cannot land.

**V2 ends here.**

<a name="what-comes-after"></a>
## What Comes After

These are directions. The retrospective before each decides its contents and order,
and I can start one early by writing down the evidence. Each should hand a real
duty over to Denden. Everything further away is in [ideas](ideas.md).

<a name="experiments"></a>
### Experiments

**Candidates only.** Each waits for its trigger, a cost or failure that Den has recorded, and
then goes through the usual [planning decision](#who-decides-what-is-built). Try one at a time,
beside the ordinary path, which stays as the comparison and the way back.

| Trigger | Smallest comparison, and reason to stop |
| --- | --- |
| Writers often fail or cost much because of what they were given | Replay [#77](retrospective-first-landings.md#what-went-well) at its pinned bases and heads: one writer with a diagnosis against a fresh writer, then with the bounded lookup. Stop if a saving drops required evidence. |
| Review questions about one change are sent whole each time, and the provider reports little from its cache | Send the [shared material](v2.md#what-two-tasks-can-share) as a block of its own, and compare the reported cached tokens and the findings on known cases. Order alone is not enough, as said there. Reviews stay in separate sessions. Stop if a review gets weaker, or if the only way makes the words of a change pass for instructions. |
| The records show choices of a writer that turned out wrong | Replay them with [another rule](v2.md#learning-which-offer-to-take), then try it on new work beside the old one. Stop unless it gains at the same quality. |
| A part besides Knowledge, which is on [the list](#the-order), has to change, fail or scale alone | Make it a [service of its own](v2.md#where-this-leads). Change it, stop it and bring it back while other work goes on. Go back if the whole is no steadier. |

Batches and a search among them are [ideas](ideas.md#scheduling) until something is measured.
A general planner and a policy language wait as well. No experiment is a condition for the
development loop.

**Weighed on 2 January 2027: larger steps of the architecture,** against the histories of 249 requests. GitHub's
check took 51 percent of their time, writing and repairs 30, waiting for a worker 7, and reviews 3.

| Step | Result | What would change it |
| --- | --- | --- |
| Split the server into more services | Not now. No measured wait comes from its being one program. What takes longest in a release is copying and comparing the database, and waiting for a busy writer mostly takes seconds | [A part has to change, fail or scale alone](v2.md#where-this-leads) |
| More workers or machines | Not now. Both writers were idle most of 1 January | Work waits because the machine is full |
| A better order for handing out ready tasks | Not now. It could remove only part of those 7 percent | More requests are open than workers most of the time, and the wait passes 10 percent |
| Deciding how much starts | Yes: the use of the plans is to set it, in place of fixed numbers | Plans still run dry early or end far below their target |
| More changes side by side | Up to three, and four once changes land together. In a simulation with the files of 359 landed changes, 3 percent hit the same lines as another with two side by side, 8 with four, 16 with eight and 29 with sixteen | A change uses about half as much of the plans, or there are several projects |

***Not now* is not *never*.** These results are about the work of one project in its first days, and about the next step
only. What they leave open:

- **Scheduling is more than handing out ready tasks.** Which work is worth starting, what is grouped, what is used again and
  what is checked first can also save some of the other 93 percent. Telling a failed check early and landing together are
  already steps of that kind. [More of them](ideas.md#scheduling) come one at a time, each with its measurement.
- **Counting changes is the first form of a controller of resources.** Changes differ widely in cost: of 245 past
  requests, the dearest tenth used at least nine times as much of Claude as the cheapest tenth did at most, by list
  prices. A later form counts what a piece is expected to use, from records of similar ones, and not one place for each.
  It keeps apart the plans, money, the machine, GitHub, my attention and time. What is built now must not stand in the
  way: how full a resource is stays apart from how a change is chosen, and knows nothing of pull requests.
- **Context is shared on several levels,** and a trial of one says nothing about the others: knowledge in versions,
  large values stored once, only the needed part given to a worker, the same text sent once, a provider's cache, and
  results used again. Stored values and exact results are shared today. No level may turn the words of a change
  into instructions.
- **How many changes fit side by side depends on which.** The figures above are for changes picked without
  looking at each other. Denden could pick those that name other files and contracts than what is under way, and then
  more than four may fit. The plans stay the limit before that.

<a name="v3-several-changes-at-once"></a>
### V3: Several Changes At Once

Serves: [computational substrate](#computational-substrate), [resource optimization](#resource-optimization).

- **Needs:** V2. Named callers with separate permissions, timers and notifications,
  budgets across requests, caps on children, limits per contract, and priorities. A
  landing queue, which checks several approved changes together and says which one broke
  the check.
- **Ends when** two requests for Denden go to `main` side by side, the second
  survives that the first moved `main`, both stay inside one budget, and a caller
  without the right to land is refused.

<a name="v4-attention"></a>
### V4: Attention

Serves: [human governance](#human-governance), [observability](#observability).

One place that shows every project, where I can act and not only look: overview,
tasks, questions, world, and Knowledge under one banner, with a general input box
that knows what I am looking at. It shows those references before it sends them,
and gives no right to act.

- **Needs:** pages across projects, answering and requesting in the browser,
  project priorities and budgets, putting a question off, and status and reports
  for each project.
- **Starts when** finding out what needs me holds work up: three active projects, or
  five questions in a month that waited over a day and that I had not put off.
- **Ends when,** in a normal week on three projects, I overlooked no question that
  held work up, and used no other tool to find them.

<a name="v5-improvement"></a>
### V5: Improvement

Serves: [persistent intent](#persistent-intent), [resource optimization](#resource-optimization).

Denden reviews its own work in the background, with a small budget, and proposes
changes as experiments that can be undone. Rules, limits, and approvals stay mine.

- **Needs:** comparisons before and after a change, on the known cases, and work
  that gives way to anything more urgent. It does not need V4.
- **Starts when** Den holds enough history to judge one proposed improvement.
  Use the [comparison and rollback rules](v2.md#learning-which-offer-to-take).
- **Ends when** one change that Denden proposed is measured, and kept or undone.

<a name="v6-reach"></a>
### V6: Reach

Separate ideas, none planned. One is promoted when its evidence appears.

| Direction | Evidence |
| --- | --- |
| Kubernetes and more machines | Work waits because one machine is full or off, seen in what was [recorded over time](#what-stays-firm). |
| Self-hosted models | One passes a contract's conformance test and the known cases. |
| Choosing implementations automatically | Results show where a cheaper one is good enough. |
| [Approximate reuse of views](ideas.md#views), above all for answers of models | The same work is repeated for differences that do not matter. |
| Private text | A project needs it. Encrypted backups come first. |
| [Projects that are not code](ideas.md#projects-that-are-not-code) | Denden is bootstrapped, and private data and roles are ready. This is the second application, before another software project. |
| Several people | Someone else needs to decide something. |
| [Practice incidents](ideas.md#replay-and-practice) | Three failures of Denden have a known cause and recorded evidence. |
| [Real incidents](ideas.md#incidents-and-reliability) | There is a real service to look after. |

**Growing to where Kubernetes is needed is a direction of mine,** low on the list and with no date. In this order,
each step only if the one before it is measured to be too small: find out what limits the machine, take a
bigger one, put workers on a second one, and then a cluster that starts and ends workers by the load. Technical
questions and cost are planned first. Today it only means that a design counts as worse if it blocks this:
state that is kept only on the disk of one machine, workers that have to sit beside the scheduler, or code
that assumes one copy of the server.

<a name="v1-tasks"></a>
## V1: Tasks

**Done.** Can a program, a model, a person, or a group of tasks stand in for each
other? The [design](design.md) explains each layer.

| Layer | Proof that passed |
| --- | --- |
| Platform | A service keeps its data when killed, and works with two copies running. |
| Knowledge | Two racing writers cannot silently overwrite each other. |
| Views | A derived value is computed once, reused, and explains each reuse or rebuild. |
| Task rules | Children and handoffs survive randomized crash and ordering tests. |
| Distributed tasks | Killing workers and schedulers loses and duplicates nothing. |
| Models and humans | One contract is fulfilled by a program, a model, a person, and a composition. |
| End-to-end demo | A question is answered later, with no worker running, and the report arrives. |
