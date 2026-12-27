# Denden — Origins, Philosophy, and Direction

**Denden: an operating system for getting things done with intelligence.**

Denden is a knowledge-work operating system.

It provides a persistent, distributed environment in which humans, deterministic programs, and AI models participate in typed, composable computations. It manages the knowledge, resources, scheduling, authority, and execution history necessary to perform intellectual work, independently of the particular implementations performing that work.

> The rest is the owner's own text of 2026-12-27. It says why Denden exists and what
> it should stay. It prescribes no implementation: the [design](design.md) says what
> exists, and the [roadmap](roadmap.md) what comes next.

## Why I Am Building Denden

Denden feels like a culmination of a surprisingly large portion of my intellectual interests and personal development history.

For years, I have been interested in systems that make computation explicit. I have explored this through virtual computers, programming languages, parser frameworks, typed rule systems, distributed databases, constraint solvers, game engines, and operational simulations.

These projects have often been about understanding a system by constructing a small, executable representation of it. I like discovering the fundamental objects of a system, expressing their relationships, identifying the rules that govern their behavior, and then watching interesting behavior emerge.

Denden takes that same approach and applies it to the process of doing useful work.

The difference this time is that the resulting system has the potential to become something I use every day. It could become the environment in which I pursue my other projects, accumulate knowledge, develop software, and explore new ideas.

It is both an interesting computational world and a potentially useful tool.

That combination is unusually compelling to me.

## The Origin of the Idea

Denden emerged from thinking about the practical problems of coordinating AI-assisted development at scale.

I have found agent-driven development to be enormously productive and personally enjoyable. It allows me to spend more of my time on the parts of software engineering that I find most interesting:

- Exploring ideas.
- Discussing designs.
- Identifying fundamental abstractions.
- Establishing requirements and invariants.
- Breaking problems into tractable pieces.
- Supervising implementation.
- Examining the resulting system.
- Deciding what to do next.

But the mechanisms through which this work currently happens are relatively primitive.

Most AI-assisted work is organized around conversational sessions. Each session accumulates its own working knowledge, plans, tool calls, intermediate results, and history.

The session becomes an implicit execution environment.

This puts a remarkably large amount of responsibility inside an intelligent but nondeterministic process. The agent must understand the work, organize it, remember relevant information, make scheduling decisions, invoke tools, coordinate subagents, recover from failures, communicate with me, and preserve whatever knowledge will be useful later.

I began to realize that many of these responsibilities should not belong to the agent at all.

They are distributed systems problems.

They are scheduling problems.

They are database problems.

They are typed computation and composition problems.

They are resource allocation problems.

These are problems for which computer science already has interesting models, and many of them are problems I have independently enjoyed exploring throughout my life as a developer.

My experience with predecessor projects helped inspire this direction. Denden is a separate personal project with its own identity, independently developed implementation, and much broader experimental ambitions.

## The Name

I like short, evocative project names.

IRATA, Henka, Doki, Banana, and many of my other projects have names that give them a personality independent of their technical descriptions.

Denden felt immediately appropriate.

It sounds electric. It suggests energy coursing through a system, many little pieces of activity taking place concurrently, and something that is always alive.

It is also cute.

I like that contrast: underneath a playful, personal name is a serious distributed systems architecture involving typed computation, persistent knowledge, transactional state, scheduling algorithms, and economic optimization.

I do not want Denden to feel like an enterprise workflow management product.

I want it to feel like a machine that belongs to me, that I enjoy operating, understanding, developing, and gradually making more capable.

## The Fundamental Question

Can I build a computational environment in which deterministic software, AI models, and humans participate in the same system of durable, composable work?

I am interested in what happens when the fundamental unit of AI-assisted work is no longer an agent session.

Instead, it is a task.

The task is a description of a desired computation, with an explicit interface and associated input information. The system determines how, when, and by whom that computation is performed.

This is the conceptual center of Denden.

## Everything Is a Task

One of the most exciting realizations in the original design discussion was the power of treating otherwise seemingly different activities as the same fundamental object.

Interpreting a human request is a task.

Generating an implementation plan is a task.

Running a test suite is a task.

Retrieving relevant Knowledge is a task.

Asking a human a question is a task.

Performing a review is a task.

Generating a report is a task.

Optimizing a schedule is a task.

Even examining how the system itself works and proposing improvements can be a task.

This is not simply an effort to provide a uniform interface.

It is an attempt to discover a small representation that generates a large amount of interesting behavior.

If these computations all share a common model, then many other capabilities become universally applicable:

- Scheduling.
- Budgeting.
- Parallelization.
- Persistence.
- Failure handling.
- Escalation.
- Composition.
- Observability.
- Caching.
- Human interaction.
- Historical analysis.

I do not need to implement separate orchestration systems for software development, research, incident investigation, creative generation, or collaboration.

I need a sufficiently expressive model of computation, and then concrete implementations of useful work.

## Compress, Do Not Generalize

There is a distinction in my development philosophy between compression and generalization.

Generalization often means adding more interfaces, more configuration, more extension points, and more machinery in anticipation of future requirements.

Compression means discovering a smaller set of objects and rules that naturally explains a larger set of behaviors.

I prefer compression.

This is part of what makes the task model exciting to me.

A human interrupt, for example, could easily become an entirely independent subsystem with its own persistence, lifecycle, messaging protocol, and coordination semantics.

But a human interrupt is fundamentally a request for an outcome that a person is able or authorized to provide.

It can be modeled as a task.

Similarly, an executive agent need not become a special, permanently running intelligence. Receiving a chat message is an event. Interpreting that message and producing a plan is a computation.

The executive behavior can therefore be an ordinary task.

Whenever Denden appears to need a new execution mechanism, I want to first ask whether the existing fundamental objects can already represent the behavior.

The purpose is not to force everything into one abstraction. It is to discover when apparently different phenomena are actually instances of the same idea.

## The Contract Rule

The defining architectural rule of Denden is that a caller depends on a computation's contract, not on its implementation.

The implementation could be:

- A deterministic program.
- A small model.
- A powerful reasoning model.
- A person.
- A composition of other computations.

If it fulfills the same contract, it occupies the same conceptual position in the system.

This has particularly interesting consequences for AI.

I can substitute a more capable implementation without redesigning the surrounding workflow.

I can replace an expensive model-driven operation with deterministic software once I understand the operation sufficiently well.

I can replace one computation with several independent computations followed by synthesis.

I can improve the quality or economics of a workflow by changing how its constituent computations are implemented.

The caller does not need to know.

There is something deeply satisfying about the idea that the internal structure of a computation can change dramatically while its external meaning remains stable.

Of course, interchangeability requires more than matching types. The contract must also preserve meaning, authority, validation, and the guarantees on which callers actually depend.

## Intelligence About Work Versus Intelligence Performing Work

The distinction between the control plane and execution plane is one of the most important ideas in the architecture.

The intelligence belongs in the execution plane.

The intelligence about execution belongs in the control plane.

For example, an AI model may be very good at determining how a programming problem should be decomposed.

But it should not need to decide how much of my monthly cloud budget remains, which unrelated projects are more important, whether an expensive worker should be provisioned, or how to maintain consistency if a process crashes halfway through the computation.

The system has much better representations of those things.

This allows AI to be used where it is valuable without unnecessarily delegating deterministic responsibilities to it.

I particularly like the possibility that the scheduler can make intelligent global decisions while each implementation remains concerned only with fulfilling its own contract.

Individual computations do not need to know whether the system is running economically, at maximum speed, or opportunistically in the background.

They do not need to know whether another project has become urgent.

They simply participate in the system.

## Making a Hidden World Visible

The central thesis of my developer record is:

> I build small, deterministic worlds where hidden systems become visible.

Denden fits that thesis surprisingly well.

The world it represents is the world of computation and collaborative work.

Work that would normally exist implicitly inside agents becomes an inspectable structure:

- A tree of ownership.
- A graph of execution dependencies.
- A collection of typed contracts.
- Individual attempts.
- State transitions.
- Human decisions.
- Resource reservations.
- Knowledge relationships.
- Previously computed Views.

I want to be able to look inside this world and understand it.

Why did this task run?

Why did it wait?

What did it know when it executed?

Why did it choose this implementation?

What happened when the worker disappeared?

Why was this result considered reusable?

What is preventing the project from making progress?

These are not questions that should require an AI model to reconstruct a plausible explanation.

They should be answerable from the state of the system itself.

The experience should be similar to examining a CPU instruction trace, a railroad dispatching diagram, or the proof generated by a constraint solver.

The interesting events are visible, and their causes are understandable.

## The Joy of Operating the Machine

A substantial part of the appeal of Denden is the fantasy of operating it.

I imagine opening an interface and seeing a living collection of projects.

Some are running.

Some are waiting for me.

Some are quietly performing inexpensive background computations.

Some are conducting large parallel experiments.

Some are blocked by resource limits.

Some have been preempted because something else matters more.

I can explore their execution graphs, inspect their Knowledge, browse computed results, make decisions, and change their priorities.

I can see the effects of allocating additional compute capacity.

I can watch a complicated computation unfold.

I can understand why the system made its decisions.

I can submit an idea and see it gradually become a real artifact.

This is not entirely different from the pleasure I derive from a model railroad or a virtual computer.

There is a persistent operational world with its own state and rules. I can inhabit that world, interact with it, and observe the consequences.

Except that this particular world is accomplishing useful work on my behalf.

I want Denden to feel alive without becoming mysterious.

## A Personal Computation Environment

I do not fundamentally want my relationship with AI to be a collection of disconnected chat sessions.

I want something closer to a persistent personal computation environment.

The primary interaction model should eventually be request and report, rather than constant conversation.

I browse the state of my projects and the Knowledge associated with them.

When I have an intention, I express it.

The system interprets that intention, decomposes the work, executes it, asks me questions when appropriate, and eventually produces a report of what happened.

The report is connected to actual artifacts and execution history.

I can walk away.

I can return later.

I do not have to maintain the execution session or reconstruct the mental state of a particular agent.

The system should remember the work because the work exists as persistent state.

This also changes the role of the user interface. Rather than making a chat transcript the central representation of the system, the interface presents the system itself.

Conversation is one way to act on it.

## Knowledge Rather Than Memory

I am interested in the distinction between the memory of an agent and the Knowledge of a system.

An agent's memory often consists of previous conversations, summaries, retrieved documents, or information supplied through some loosely structured mechanism.

I want Knowledge to be an independently meaningful distributed system.

It should represent things that are known, their versions, relationships, sources, and the computations that established them.

The same Knowledge can participate in many unrelated computations.

A project architecture description should not belong to the session that first generated it.

A design decision should not disappear when the agent that discussed it stops running.

A historical investigation should remain useful to future investigations.

The system should be able to accumulate understanding over time.

The distinction between Knowledge and Views is especially interesting to me because it separates the things the system knows from the computations it has already performed using those things.

Together, they establish a foundation for incremental computation, provenance, and increasingly economical reuse of previous work.

## Intellectual Lineage

### IRATA, PIRATA, and IRATA2

My virtual computer projects are probably the clearest expression of the kind of architecture I find beautiful.

The pleasure of those projects comes from the relationship between layers:

```text
Bits
    -> Hardware components
    -> Instructions
    -> Assembly
    -> Programs
    -> Games
```

Each layer establishes a small world with its own fundamental objects and rules.

The next layer builds upon what has already been made explicit.

IRATA2 remains my architectural gold standard because it combines strong typing, generated definitions, stable layering, comprehensive tests, and inspectable runtime behavior.

Denden has a similar shape:

```text
Platform
    -> Knowledge
    -> Views
    -> Tasks
    -> Useful compositions
    -> Applications
    -> Continuous improvement
```

The important principle is that each layer owns a particular kind of truth and exposes an interface on which subsequent layers can depend.

I want Denden to have the same architectural solidity that made IRATA2 satisfying.

### Pysh and Rule Lab

My programming language experiments repeatedly explored the idea of computation represented as composable rules.

I was interested in how small typed operations could be assembled into increasingly sophisticated behavior.

Pysh eventually demonstrated one of the dangers of this approach: the abstraction stack became so tall and interconnected that making changes required reconstructing too much of the system at once.

Rule Lab was a more deliberate return to those ideas. Its typed rule representation, structured failure, and inspectable composition demonstrated that a much more disciplined version of the concept could work.

Denden feels closely related.

Its contracts are effectively descriptions of meaningful computations. Their compositions can be represented explicitly, validated, and executed through different implementations.

The lesson I want to preserve is that composition should clarify a system, not make it harder to understand.

I also want to preserve Rule Lab's discipline of knowing when a particular research question has been answered and when it is time to stop expanding the implementation.

### Doki

Doki is perhaps the most obvious distributed systems ancestor of Denden.

I was fascinated by the persistent state, coordination, replication, recovery, and consistency semantics of a distributed database.

But the project grew into too many serious systems at once.

Replication, durability, leader election, sharding, SQL, and production-shaped operational requirements all became interesting problems in their own right.

The project eventually lost its explanatory center.

Denden gives me an opportunity to revisit many of those same distributed systems questions with a much clearer purpose.

I do not need to implement my own distributed database.

I can use PostgreSQL and focus on the distributed coordination problems that are distinctive to Denden:

- Atomic task transitions.
- Leasing.
- Crash recovery.
- Durable handoffs.
- Task decomposition.
- Version compatibility.
- Resource reservations.
- Concurrent attempts.
- Reconciliation of external effects.

These are interesting enough on their own.

The practical workload provides the constraint that Doki lacked.

### Sudologue, Sudoku, and Banana

My constraint-solving projects reflect an interest in understanding why an outcome follows from a set of facts and rules.

Finding a solution is satisfying.

Being able to explain the proof is even more satisfying.

Denden inherits that preference for structured evidence.

An execution history should show not only that a result was obtained, but how the result came to exist, which information contributed to it, and what conditions governed the process.

This is particularly relevant to applications like SRE investigation and model evaluation, where the derivation of an answer may matter as much as the answer itself.

### Tracky and Paper Railroad

My railroad projects reflect another aspect of the same intellectual interests.

Railroads are operational systems. They involve scheduling, capacity, resources, priorities, constraints, local decisions, and emergent global behavior.

I enjoy both the physical movement and the planning problem underneath it.

The economics and scheduling possibilities in Denden are closely related.

A computation consumes resources.

Projects compete for capacity.

Some work is urgent.

Some can wait.

Some is economically worthwhile only under particular circumstances.

Future work creates opportunities for anticipatory scheduling.

I find the idea of examining a computation system in much the same way as a railroad planning office particularly compelling.

### Faultline

Faultline represents another strand of my interests: distributed services whose operational behavior is itself a subject of exploration.

Denden incorporates the same interest in real service contracts, persistence, failure behavior, observability, and scaling.

However, the distinction is that Denden may eventually provide the machinery for building, operating, and improving systems like Faultline.

### Game Projects

My game projects have taught me the importance of having something alive early.

One playable room, a moving train, a rendered frame, or a working game loop is often more motivating than an elaborate architecture.

I want Denden to preserve the equivalent of that experience.

A visible task moving through the system, a worker disappearing and another taking over, a human answer activating future work, or a repeated computation being satisfied by an existing View should all be satisfying little moments.

These are not incidental demonstrations.

They are what give the project life.

## The Culmination

For a long time, my projects have alternated between abstract computation systems and concrete simulated worlds.

Denden potentially joins those two directions.

It is an abstract computation system with a concrete world of its own.

Its world is the work I want to do.

It is also a system that can help me develop all of the other worlds that interest me.

That is an unusual recursive relationship.

The projects I pursue through Denden become the pressure tests that shape Denden itself.

As Denden improves, the environment in which I develop those projects improves.

The system accumulates knowledge and capabilities through the ordinary process of being used.

## The Importance of Not Being Stuck

A major goal of my development practice is not being stuck.

This does not mean working quickly for its own sake. It means preserving a state of forward motion in which I can repeatedly identify the next meaningful piece of work, understand it, design it, implement it, verify it, and leave behind a stable building block.

I genuinely enjoy this mode of development.

Agent-driven development has been particularly valuable because it helps me maintain that flow while spending much more of my attention on design and supervision.

Denden is an attempt to make the mechanisms supporting that mode of work explicit and persistent.

Eventually, it could help manage the very process of remaining unstuck.

When a project reaches a difficult point, the system could:

- Identify what is actually blocking progress.
- Retrieve relevant previous work.
- Explore several approaches.
- Ask me to resolve a consequential ambiguity.
- Propose a smaller intermediate objective.
- Continue other independent work in the meantime.

I would like the system to preserve forward motion without turning development into a relentless stream of activity.

The goal is useful, satisfying progress, not maximizing the amount of work performed.

## The Role of the Human

The human is not an inconvenience to be removed from the computation graph.

Human judgment is one of the most valuable resources in the system.

I want to retain responsibility for the things I actually care about:

- Choosing what is worth building.
- Establishing priorities.
- Shaping creative direction.
- Making architectural judgments.
- Evaluating tradeoffs.
- Authorizing consequential actions.
- Understanding and enjoying the resulting artifacts.

What I want to reduce is the mechanical effort of coordinating work and repeatedly reconstructing information.

The goal is not to exclude me from development.

The goal is to make my participation more meaningful.

This is also why the idea of scheduling human attention is so interesting. The system can help me focus on related groups of decisions and avoid constantly switching between unrelated working contexts.

I want AI-assisted work to respect the way humans think, rather than requiring humans to adapt to the mechanics of asynchronous agents.

## Proof, Not Plausibility

Another enduring part of my philosophy is that tests are the deliverable.

A system should not be considered complete merely because it appears to do something interesting in a demonstration.

I want to know what its representations guarantee, how those guarantees are maintained, how failures are handled, and what evidence supports the claims made about it.

This becomes even more important when AI participates in the system.

A model's statement that a computation succeeded is not sufficient.

A model's explanation of a result is not necessarily the source of truth.

I want deterministic validation wherever it is practical, explicit evidence wherever validation is incomplete, and honest representation of uncertainty.

Part of the purpose of Denden is to provide a structure in which nondeterministic intelligence can operate without making the entire surrounding system nondeterministic.

The execution may be surprising.

The machinery that manages the execution should have well-understood semantics.

## Production Rigor Without Production Theater

Traditionally, my developer record has emphasized that I am more interested in executable models than in building production systems.

Denden is an interesting departure from that philosophy.

It actually needs to become operationally useful.

It needs persistent storage, recovery, reliable interfaces, backups, upgrades, and eventually resource management. Many of the administrative concerns I have deliberately avoided in other projects are legitimate parts of this project.

But I want those concerns to arise from real requirements.

I do not want to build an elaborate cloud-native platform simply because distributed infrastructure is intellectually interesting.

The right amount of operational sophistication is the amount that allows the current system to reliably support its actual users and workloads.

That is why the concept of Home is so important: an actual instance I rely on, distinct from development copies.

Operating Home will teach me which requirements matter.

I think my professional experience in SRE provides a particularly useful perspective here. Reliability, observability, and failure semantics are interesting, but they must serve the system's purpose.

## Bootstrapping and Dogfooding

The long-term architectural possibilities are exciting enough that I could easily spend years implementing foundations without producing something useful.

That is the major danger of the project.

I want to avoid it by making the development of Denden itself one of its earliest important applications.

The initial system established the fundamental task model through status drift.

The next step is to make the system visible and transfer a real development responsibility into it: reviewing changes.

After that, I want it to gradually take over additional parts of my development workflow.

The sequence is meaningful:

| Version | Fundamental progression |
| --- | --- |
| V1 | Establish durable, typed computation. |
| V2 | Observe work and perform meaningful review. |
| V3 | Execute real software development workflows. |
| V4 | Coordinate multiple projects and human attention. |
| V5 | Improve work based on operational evidence. |
| V6 and beyond | Expand capabilities as actual needs emerge. |

These are not simply milestones on a feature roadmap.

They describe a progressive transfer of responsibility into the system.

The external development agents that are currently building Denden are temporary scaffolding. I want their responsibilities to gradually become ordinary Denden computations.

Critically, each transfer of responsibility should make the system more useful before the next one begins.

I do not need to finish the original grand vision before benefiting from it.

## Continuous Improvement as Engineering

The long-term idea of self-improvement is compelling to me, but I want it to be understood in a particular way.

I am not imagining an intelligence that spontaneously rewrites itself and becomes increasingly autonomous.

I am imagining an engineering system that can observe how it works, identify problems, propose changes, evaluate experiments, and incorporate verified improvements.

The improvement process itself is composed of ordinary tasks.

The system's execution history becomes an important source of requirements.

Repeated failures might suggest that an implementation is inadequate.

Repeated Knowledge retrieval might suggest that a reusable View is missing.

Frequent escalation might suggest that a cheaper implementation is poorly suited to a particular contract.

Repeated human intervention might suggest that the system lacks an important capability or has insufficient Knowledge.

The response to these observations is normal engineering work.

I am particularly interested in the idea that the system can turn expensive intelligence into cheaper structured computation over time.

A task that initially requires frontier reasoning may eventually become a well-understood composition, then a deterministic implementation.

The system becomes more capable not merely because its models improve, but because it develops better representations of its work.

This is a kind of accumulated engineering intelligence.

## What I Do Not Want Denden to Become

I want to explicitly preserve some negative requirements.

I do not want Denden to become:

- A generic agent framework searching for a use case.
- A collection of elaborate prompts masquerading as a distributed system.
- An opaque autonomous agent that I cannot meaningfully inspect.
- An infrastructure project whose own operational complexity exceeds its utility.
- A system optimized for producing impressive-looking activity rather than valuable outcomes.
- A mechanism for endlessly generating new work.
- A substitute for human judgment or responsibility.
- A monolithic abstraction stack that must be redesigned every time another application is introduced.
- A system that spends money without meaningful accountability.
- A project that is always preparing to become useful someday.

These are not merely technical failure modes.

They are ways the project could lose the character that makes it interesting to me.

## The Character I Want to Preserve

Denden should feel:

- Small in its fundamental ideas.
- Rich in the behavior those ideas generate.
- Technically rigorous.
- Personal rather than corporate.
- Transparent rather than mysterious.
- Operationally interesting.
- Economically understandable.
- Pleasant to explore.
- Capable of surprising me.
- Useful in an accumulating, durable way.

I want its interface to convey a sense of activity and causality.

I want to be able to see computations moving through the system, understand their relationships, and intervene thoughtfully.

I like the idea that it can be busy while I am doing something else, quiet when I want to conserve resources, and intensely focused when I have something urgent or exciting to accomplish.

I want it to be a machine I enjoy having in my life.

## Open Source and Broader Utility

There is a possibility that Denden could eventually be interesting to people other than me.

The problems it addresses are not unique to my development practice.

Other people may want persistent AI-assisted work, explicit budgets, interchangeable models, human-in-the-loop computation, inspectable execution, and shared Knowledge.

An independently developed, free and open-source implementation could be a meaningful contribution in this space.

I can also imagine professional applications, especially in SRE and software engineering, subject to the appropriate ownership, security, and organizational approvals.

But I do not want the possibility of external adoption to distort the project's early development.

Its first user is me.

Its first requirements should come from my actual experience.

If I build something genuinely useful and conceptually coherent, its broader potential can emerge naturally.

## The Long-Term Fantasy

In the long term, I imagine having an environment that contains much of the active computational life of my projects.

I can think of something interesting while walking home, submit the idea, and find that the system has begun exploring it.

I can browse the current state of a research project without reconstructing several weeks of work.

I can see that a development project is waiting for an architectural decision, make that decision, and watch its next phase become active.

I can allocate a little money to a computational experiment and return later to examine the results.

I can discover that the system has identified an opportunity to improve one of its own capabilities, review the evidence, and decide whether to pursue it.

I can spend a focused session working through related decisions across several projects.

I can explore the Knowledge the system has accumulated and understand the provenance of what it knows.

I can watch it become more useful over time.

The projects are not merely a collection of repositories, and the work is not merely a collection of conversations.

There is a persistent world of ideas, computations, knowledge, artifacts, and decisions that I can inhabit.

## The Compass

I want to build a small world where computation becomes visible.

I want its rules to be clear, its behavior to be inspectable, its outcomes to be meaningful, and its growth to be earned.

I want to preserve the joy of understanding a machine from the inside.

I want to use AI without surrendering the architectural discipline, intellectual curiosity, or pleasure in craftsmanship that have always made software development interesting to me.

I want to build a system that helps me build other things.

And I want building that system to be one of the interesting things I do.

---

## Related Documents

- [Original concept](https://github.com/davecarr1024/davecarr1024/blob/main/future-project-designs/denden-origin.md) — the original architectural exploration.
- [Canonical design](design.md) — the implementation model and its invariants.
- [Roadmap](roadmap.md) — the current sequence of development questions and proofs.
- [Post-V1 concept](post-v1-concept.md) — bootstrapping and continuous improvement.
- [Developer record philosophy](https://github.com/davecarr1024/davecarr1024/blob/main/developer-record/project-philosophy.md) — the broader intellectual tradition from which Denden emerged.

This document is intended to preserve the identity and motivation of the project, not to prescribe its implementation. The architecture and roadmap should evolve as I learn. The underlying curiosity is what I want to keep.
