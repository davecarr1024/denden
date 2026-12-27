# Denden: Long-Term Applications and Future Directions

> Written by the owner on 2026-12-27 and kept as written. It is a vision and not a
> plan. [Ideas](ideas.md) lists each idea and where it
> stands, the [roadmap](roadmap.md) says what is planned, and the
> [design](design.md) says what exists.

## Purpose

The current roadmap for Denden is deliberately focused on bootstrapping the system into something I can use to develop software, and eventually into something I can use to develop Denden itself.

However, I think the underlying architecture has much broader applications. The task system, Knowledge, Views, scheduling, budgeting, and human interaction model are not fundamentally specific to software development.

I want to preserve some of these longer-term ideas without prematurely making them implementation requirements.

The interesting question is what becomes possible when I have a mature, extensible, distributed computation system in which deterministic software, AI models, and humans can participate in the same execution graph.

## 1. SRE Incident Management

One of the applications I find particularly compelling is SRE incident management and debugging.

Incident investigation is already a distributed computation problem. It involves gathering information from many sources, understanding system behavior, generating hypotheses, testing them, making decisions under uncertainty, coordinating people, and eventually producing a durable record of what happened.

Today, a considerable amount of that work happens in people's heads, in loosely structured conversations, and through manually repeated diagnostic procedures.

I think Denden could provide a much more structured environment for doing that work.

### Incident Intake

An incident could begin with any number of inputs:

- An alert from a monitoring system.
- A message from a human.
- A customer report.
- An automated anomaly detection system.
- A failed deployment.
- A change in an SLO.
- Another investigation discovering a related problem.

Each becomes an intake task.

The intake task interprets the event using available Knowledge about the affected systems and produces an initial investigation plan.

The incident itself becomes a high-priority project or root task with its own execution graph, resource allocation, authority, and operational history.

Lower-priority background work can be preempted immediately.

### Parallel Investigation

Much of the early investigation of an incident is embarrassingly parallel.

Denden could simultaneously dispatch tasks to:

- Examine relevant metrics.
- Inspect recent deployments.
- Retrieve application logs.
- Analyze distributed traces.
- Examine dependency health.
- Inspect infrastructure state.
- Retrieve applicable runbooks.
- Search for similar historical incidents.
- Determine the affected population.
- Establish what changed recently.
- Determine whether an apparent failure is actually a monitoring problem.

Some of these tasks are deterministic queries. Others require interpretation by a model. Others might require a question to a human domain expert.

The outputs are typed diagnostic observations with explicit evidence and provenance.

I do not want a model to receive an enormous pile of logs and speculate about what happened. I want the system to perform structured computations that produce evidence, which subsequent computations can interpret.

### Hypothesis-Driven Debugging

I think there is an interesting opportunity to make debugging itself more formal.

An investigation could maintain explicit representations of:

- Observations.
- Hypotheses.
- Supporting evidence.
- Contradictory evidence.
- Unanswered questions.
- Diagnostic procedures.
- Confidence and uncertainty.
- Proposed interventions.

A hypothesis can generate tasks to gather the evidence needed to evaluate it.

For example:

```text
Observation:
    Request latency increased following a deployment.

Hypothesis A:
    A downstream dependency is responding more slowly.

Hypothesis B:
    A change increased the number of downstream calls.

Hypothesis C:
    Resource saturation is causing requests to queue.

Investigation:
    Analyze dependency latency.
    Compare request traces before and after the deployment.
    Examine resource utilization and queue depth.

Synthesis:
    Evaluate which hypotheses are supported.
    Identify missing evidence.
    Propose the next investigation.
```

The scheduler can execute independent investigations concurrently and prioritize the ones most likely to unblock the incident.

The system retains disproven hypotheses as useful information. It should not repeatedly investigate the same possibility merely because a different model or human enters the conversation.

### Incident Command

I imagine the human incident commander operating through an incident-specific view of the system.

Rather than personally coordinating every diagnostic action, the incident commander could see:

- The current state of the incident.
- Active investigations.
- The evidence collected so far.
- Outstanding hypotheses.
- Decisions requiring human judgment.
- Proposed interventions.
- Relevant operational constraints.
- The timeline of actions and observations.

The human can submit new requests at any point:

> Investigate whether this is isolated to one region.

> Compare the current behavior with the previous deployment.

> Stop exploring that hypothesis and focus on database saturation.

These requests enter the same task system as any other input.

The incident commander remains responsible for judgment and authorization, but is relieved of much of the mechanical coordination.

### Remediation and Verification

Remediation should be distinct from diagnosis.

A processor that can identify a likely cause should not automatically have authority to modify a production system.

I would represent remediation plans, approval, execution, and verification as separate tasks.

For example:

```text
Diagnose failure
    -> Generate remediation plan
    -> Evaluate risks and prerequisites
    -> Obtain appropriate authorization
    -> Execute remediation
    -> Verify recovery
    -> Continue investigation or resolve incident
```

The relevant contracts would express the effects they are permitted to have.

The system should preserve explicit preconditions, current authorization, rollback information, and verification evidence for consequential operations.

A model's confidence in its diagnosis is not itself authorization to act.

### Incident Reporting

The incident report should be derived from the actual execution history.

Because the system already knows what happened, when it happened, which investigations were performed, what evidence was discovered, and which decisions were made, much of the report can be produced deterministically.

A model can then synthesize that information into a readable narrative.

This should make incident reports substantially less dependent on people's ability to reconstruct events retrospectively from scattered conversations.

## 2. Self-Improving Incident Management

The more interesting long-term idea is that the incident management capability itself becomes better through use.

Every incident provides information about both the affected system and the process used to investigate it.

I want to capture questions such as:

- Which diagnostic tasks produced useful evidence?
- Which investigations were redundant?
- Which hypotheses were pursued for too long?
- Which information was missing from Knowledge?
- Which runbooks were stale or incomplete?
- Which model implementations were effective?
- Which questions required human expertise?
- Which observability gaps made the incident harder to understand?
- Which steps could be replaced with deterministic software?

The incident retrospective becomes an explicit computation over the execution history.

It might produce proposals to:

- Improve a runbook.
- Add a missing relationship to Knowledge.
- Develop a new diagnostic processor.
- Add an observability feature.
- Refine an existing investigation composition.
- Improve the prioritization of diagnostic work.
- Introduce a new evaluation case.
- Reduce dependence on an expensive model.

Those proposals become ordinary development tasks, subject to budgeting, scheduling, verification, and review.

### From Reasoning to Deterministic Computation

I particularly like the possibility that repeatedly performed model-driven investigations could evolve into deterministic diagnostic capabilities.

A novel failure may initially require extensive frontier-model reasoning.

After several similar investigations, I may discover that much of the process follows a predictable structure.

I could then implement those predictable operations as deterministic processors, leaving the model responsible only for interpretation and genuinely novel reasoning.

The evolution might look like:

```text
Novel problem
    -> Expensive model-led investigation
    -> Recorded evidence and diagnostic history
    -> Identification of recurring patterns
    -> Reusable investigation composition
    -> Deterministic diagnostic processors
    -> Cheaper models interpreting structured evidence
    -> Frontier reasoning reserved for novel problems
```

This is a form of continuous skill development that is more substantial than simply accumulating additional instructions in a prompt.

The skill becomes a versioned collection of contracts, implementations, Knowledge associations, evaluation fixtures, and scheduling policies.

I think this could have enormous practical value in SRE, where much of expertise consists of recognizing recurring patterns and knowing which questions to ask next.

## 3. Continuous System Maintenance

Beyond incidents, I can imagine Denden performing ongoing background work to maintain the health of a collection of software systems.

Examples include:

- Reviewing SLO performance.
- Investigating slowly developing regressions.
- Detecting configuration drift.
- Keeping architectural descriptions current.
- Evaluating dependencies and upgrades.
- Identifying obsolete alerts.
- Reviewing operational documentation.
- Examining recurring incident patterns.
- Identifying opportunities to reduce infrastructure expenditure.
- Detecting gaps in test coverage or observability.

These computations do not need the urgency of incident response.

They can be low-priority, budgeted background projects that opportunistically consume available capacity.

When an incident occurs, the scheduler can defer this work without the implementations needing to know anything about the incident.

This is a particularly attractive application of the separation between control and execution planes.

## 4. External Events and Ambient Computation

I do not want all work in Denden to originate from direct human requests.

Eventually the system should be able to consume incoming information from:

- GitHub.
- Email.
- Discord.
- Monitoring systems.
- Calendars.
- RSS feeds.
- Build and deployment systems.
- Timers.
- Other Denden installations.

An external event becomes an ordinary intake task.

The processor interpreting that event can determine whether it represents:

- New Knowledge.
- A request for work.
- A reason to invalidate an existing View.
- A reason to refresh an analysis.
- A reason to notify a human.
- No meaningful change at all.

This creates the possibility of ambient computation: projects that remain alive and accumulate useful information without requiring me to manually revisit them.

For example, a repository change might lead to a targeted architecture update, which might identify that part of a design document has become stale, which might eventually produce a proposed documentation change.

I want these chains of activity to remain visible and economically bounded. An external event should not implicitly grant authority to execute arbitrary work.

## 5. Intelligent Scheduling and Future Work

The current scheduler is principally concerned with the execution of known tasks.

I think there is tremendous potential in allowing it to understand the anticipated shape of future computation.

A planning task could submit more than individual runnable tasks. It could submit a representation of anticipated chains, branches, conditional computations, and estimates of future work.

This would allow the scheduler to reason about:

- Critical paths.
- Expected project completion times.
- Resource requirements.
- Opportunities for parallel execution.
- Future human decisions.
- Infrastructure provisioning.
- Alternative execution strategies.
- The cost of accelerating a project.

I could ask Denden to complete something economically over the course of several days, or to maximize execution speed within a larger budget.

The implementations would not need to change.

The scheduler could also run optimization computations against snapshots of its own state, while retaining deterministic authority over the actual scheduling decisions.

I find the idea of a distributed computation system with a meaningful, inspectable Gantt chart particularly interesting.

## 6. Heterogeneous Model Selection

I eventually want a broad spectrum of available model implementations:

- Small, inexpensive open models.
- Larger self-hosted open models.
- Specialized models.
- Hosted commercial models.
- Frontier reasoning models.
- Deterministic software.
- Humans.

Because the interfaces are contracts, model selection becomes a system-level policy concern.

The scheduler could learn from historical execution evidence that certain implementations are particularly effective for certain classes of computation.

It could evaluate the expected cost of obtaining an acceptable outcome, not merely the cost of a model invocation.

A cheaper model may be a poor choice if it frequently requires retries or escalation. A deterministic implementation may be preferable whenever the necessary computation becomes sufficiently well understood.

I would also like escalation to become composable.

For example:

```text
Small model
    -> Insufficient information
    -> Expand Knowledge selection
    -> Retry
    -> Insufficient reasoning capability
    -> Frontier model
    -> Human clarification
```

Each step remains an explicit computation, with its own evidence, cost, and outcome.

Eventually the system could support speculative execution, independent candidates, competing interpretations, and synthesis across multiple implementations.

## 7. Cloud Compute and Autoscaling

I eventually envision running Denden on personal cloud infrastructure, with configurable computing resources.

The computational workloads could include:

- Lightweight deterministic workers.
- Development workers.
- CPU-intensive simulations.
- GPU-backed inference.
- Image and other media generation.
- Large-scale research computations.

Worker capacity and model-serving capacity should scale independently.

The scheduler's knowledge of anticipated computation could allow it to make intelligent decisions about when to provision resources, when to keep a model warm, and when to release idle infrastructure.

I could maintain a monthly personal cloud budget and allocate portions of that budget to different projects.

A large creative or research project could temporarily receive substantial compute capacity, while other projects continue opportunistically in the background.

I would like to be able to see the economic and operational consequences of those decisions directly in Denden.

## 8. Knowledge Composition and Materialization

Knowledge is potentially a very interesting distributed system in its own right.

I want to develop a compositional model of the information associated with a computation.

A task might inherit Knowledge associated with:

- The organization.
- The person making a request.
- The project.
- A repository.
- A directory.
- A particular architectural component.
- Previous computations.
- The current user interface selection.

The effective information supplied to a processor could be assembled through explicit composition rules.

Different processors may require different materializations of that same underlying Knowledge.

A human may need a concise visual explanation. A model may need selected text, relationships, and instructions. A deterministic processor may require exact structured data.

Materialization itself can be a task.

That allows it to be cached, evaluated, optimized, and improved through experience.

I am especially interested in making Knowledge selection and expansion more formal, rather than relying exclusively on embedding similarity or whatever a model happens to retrieve.

## 9. Approximate View Reuse

The current View model is based on exact computation inputs.

Eventually I want to explore whether the system can determine that a previous computation remains useful despite changes to its inputs or associated Knowledge.

For example, a repository architecture description might remain accurate after small implementation changes.

A task contract could express its reuse semantics in terms of:

- Exact identity.
- Maximum age.
- Version distance.
- Structural differences.
- Changes to specific interfaces.
- Semantic equivalence.
- Weighted differences between associated Knowledge objects.

The system could determine whether a previous result is sufficiently applicable to the new request.

I think this has enormous potential for cost management.

Rather than repeatedly rebuilding an entire understanding of a project, Denden could maintain and selectively recompute the pieces that have actually changed.

The challenge is preserving provenance and correctness. Approximate reuse should remain explicit and explainable, and the user should be able to inspect, retire, or force recomputation of any View.

This might eventually resemble an incremental build system for knowledge and reasoning.

## 10. Computation Registry as Knowledge

I remain interested in the architectural idea that the system's own computation registry could be represented in Knowledge.

Denden could know about:

- Its available contracts.
- Their permitted effects.
- Their implementations.
- Historical execution outcomes.
- Observed costs.
- Known failure patterns.
- Successful compositions.
- Evaluation results.
- Scheduling strategies.

This information would be available to planning and optimization tasks.

A planning processor could discover that a particular computation already exists rather than inventing a new way to perform it.

An improvement processor could identify contracts that are expensive, unreliable, or poorly implemented.

The system's operational state would remain authoritative in its appropriate storage layer. Knowledge would represent an introspectable, versioned understanding of the system rather than becoming an alternative authority over execution.

I think this could make the system unusually capable of reasoning about its own capabilities.

## 11. Human Attention as a Schedulable Resource

One of my favorite ideas from the original design is optimizing the presentation of human tasks.

Humans are significantly less efficient when constantly switching between unrelated contexts.

If Denden knows the Knowledge associated with every pending human decision, it could estimate the transition cost between those decisions.

For example, I might have:

- Five questions about Denden's scheduler.
- Three questions about an unrelated development project.
- Two questions about an SRE investigation.
- Several creative decisions.

Rather than presenting these strictly in arrival order, the system could construct a sequence that minimizes cognitive context switching.

Other scheduling policies might prioritize:

- Questions blocking the most downstream computation.
- Urgent decisions.
- Decisions that unlock expensive idle resources.
- Decisions suitable for a short available working session.
- Decisions that share substantial Knowledge.

This becomes a scheduling optimization problem involving human attention, not just machine capacity.

I imagine being able to periodically sit down with Denden and work through a carefully assembled set of decisions, rather than being continuously interrupted by disconnected agent requests.

## 12. Multi-Human Collaboration

The same architecture naturally extends beyond personal computing.

A human task could be assigned according to:

- Identity.
- Project responsibility.
- Domain expertise.
- Authority.
- Availability.
- Independence requirements.

One person's request might produce a report for another person, a question for a domain expert, or an approval request for a project maintainer.

The execution graph becomes a persistent representation of collaborative work.

This is particularly interesting in an SRE organization, where incident response, architectural review, operational maintenance, and software development already require coordination across multiple people and systems.

I think the architecture could support a form of collaborative work that is much more structured than a set of people each independently interacting with conversational agents.

Knowledge is shared. Computations are shared. Human decisions become explicit artifacts. The provenance of the resulting work remains visible.

## 13. Continuous Self-Improvement

The ultimate application of these ideas is Denden's continuous improvement of itself.

I would like a standing background project responsible for examining how well the system is performing.

It might periodically analyze:

- Task success rates.
- Model escalation patterns.
- Spending.
- Human waiting time.
- Scheduling effectiveness.
- Repeated failures.
- Knowledge retrieval quality.
- View reuse.
- Recurring review findings.
- Operational reliability.
- Manual interventions.

Based on its findings, it could propose experiments and submit ordinary development tasks.

For example:

- Introduce a new deterministic processor.
- Evaluate another model against an existing contract.
- Improve a frequently used Knowledge materialization.
- Adjust a scheduling policy.
- Improve an existing skill composition.
- Add instrumentation to clarify an operational problem.

The results of those changes become new evidence.

The improvement loop is therefore:

```text
Observe
    -> Identify a limitation
    -> Form a hypothesis
    -> Propose an experiment
    -> Implement and verify
    -> Measure the result
    -> Retain or revert the change
    -> Record what was learned
```

This should remain a low-priority, explicitly budgeted project. The system should not acquire additional authority merely because it has proposed an improvement.

I do not want uncontrolled recursive self-modification. I want something much closer to a continuous, automated engineering organization operating under explicit constraints.

## 14. Other Potential Applications

I can imagine the same system being useful across much of my personal project portfolio.

| Application | Potential use |
|---|---|
| Software development | Planning, implementation, verification, review, and maintenance. |
| SRE | Incident management, diagnostics, reliability analysis, and operational improvement. |
| Research | Parallel investigations, source analysis, synthesis, and maintaining evolving Knowledge. |
| Creative generation | Producing candidates, exploring variations, selecting outputs, and maintaining creative direction. |
| Simulation | Dispatching experiments, comparing results, and exploring parameter spaces. |
| Distributed systems research | Experimenting with real scheduling, consistency, scaling, and optimization problems. |
| Personal project management | Maintaining multiple active projects and presenting the decisions that need my attention. |
| Knowledge management | Discovering relationships, updating derived information, and identifying knowledge gaps. |

Each of these applications would provide new real-world pressures on the underlying abstractions.

Rather than making Denden more general by imagining increasingly elaborate requirements, I want to make it more general by progressively using it to solve different kinds of real problems.

## 15. Open-Source Potential

I think there may eventually be value in releasing Denden as a free and open-source platform.

The architectural ideas are broadly applicable, particularly the combination of:

- Interchangeable implementations behind typed contracts.
- Persistent and inspectable computation.
- Human participation in execution graphs.
- Explicit budgeting.
- Versioned Knowledge.
- Reusable computed Views.
- Evidence-driven continuous improvement.

I can imagine independently developed Denden eventually being deployed in a professional SRE environment, subject to the appropriate intellectual-property, security, and organizational approvals.

I would want to preserve its independence from proprietary implementations and give users the ability to choose their own infrastructure, models, integrations, and policies.

I do not think I need to pursue adoption or commercialization explicitly for now. Making the system genuinely useful to myself is a sufficiently compelling reason to build it.

## 16. The Larger Idea

Looking back at many of my previous projects, I have repeatedly been interested in abstract computation systems, typed interfaces, composability, distributed state, deterministic execution, scheduling, and making hidden processes visible.

Denden feels like a culmination of those interests.

The difference is that it has a clear practical purpose and a credible bootstrapping path.

If it works, it becomes the environment in which I perform much of my engineering work. That work generates the evidence needed to improve the environment itself.

I am particularly excited about the idea that increasingly sophisticated capabilities do not necessarily require increasingly sophisticated AI models.

They can emerge from better computation structures, better Knowledge, better deterministic software, better scheduling, and more effective use of human judgment.

The long-term vision is therefore not merely a more capable agent.

It is a persistent, distributed, economically managed computation environment that accumulates knowledge, supports many kinds of work, and improves through its own operation, while remaining understandable and directed by me.
