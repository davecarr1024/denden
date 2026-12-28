# Denden — World View

*Rough visual concept, 2026-12-27. Exploratory, not an implementation plan.*

The [visual identity](visual-identity.md) describes the living map as a direction.
These three generated mockups are experiments with how that direction might
look. Their names, counts, layout, and depicted activity are illustrative, not
screenshots of the running system.

## The Feeling

I want the world view to look like the slightly ridiculous computer displays
in the background of science-fiction films: dense, electric, alive with little
pulses of light and intricate structures that appear to reorganize themselves.

The difference is that all of the interesting activity would actually mean
something.

Tasks appear, branch, resolve, and produce values that other tasks use. Different
parts of the world become more or less active as I change priorities or as the
scheduler allocates resources. A single question for me might hold up a large
region. Answering it might bring that region to life.

It is part debugger, part railroad dispatching panel, part artificial-life
simulation, and part the little electronic city of Denden's name. The world
should feel busy when useful work is happening, not because it is running a
decorative animation.

## Three Experiments

### Organic

![Organic world view: clusters of branching tasks and knowledge hubs connected by luminous paths](images/world-view/organic.webp)

Related work forms irregular regions. Activity and relationships between
computations suggest a larger, almost organic structure. The map is not a
fixed layout into which projects are placed; the task graph and relationships
between Knowledge items help determine its shape.

I like the sense of a coherent computational ecosystem. It would be important
to preserve stable positions as tasks come and go, so that I can learn to
recognize regions and follow activity rather than watch the map rearrange
itself arbitrarily. The central hub in this image is illustrative, not an
additional coordinator or authority.

### Electronic City

![Electronic city world view: an axonometric circuit-board city with project neighborhoods and illuminated routes](images/world-view/electronic-city.webp)

A more literal interpretation of Den Den Town: an electric city of project
neighborhoods, Knowledge repositories, compute capacity, and connecting
routes. There is something appealing about watching it in the way I watch
a model railroad or a simulation game. The scale and activity of the regions
could be grounded in their actual work and use of resources.

This is the most playful of the experiments. I would be wary of turning the
interface into a city simulation whose decorative buildings obscure the
computation it is meant to explain.

### Schematic

![Schematic world view: precise dependency paths, project clusters, task icons, and a historical timeline](images/world-view/schematic.webp)

A more functional, two-dimensional instrument. The distinction between an
active task, a human decision, a Knowledge reference, and a waiting task is
immediately legible. The paths allow me to investigate dependencies.

The schematic is the closest to something I could actually use as a debugger.
The pictured task names and examples are just placeholders; they do not
define new contracts or describe the named projects. I like the possibility of
combining its precise semantics with the organic arrangement of the first
experiment.

## A Visual Grammar

What I want to explore is a grammar with small, composable parts, rather than
one diagram for each kind of work.

| Element | Possible meaning |
| --- | --- |
| Region | A project or related group of work |
| Node | A task; more detail reveals its contract and attempts |
| Branch | Decomposition or explicitly distinguished execution dependency |
| Persistent hub | A Knowledge item or reusable View, with a distinguishable shape |
| Travelling pulse | A recorded transfer or consumption of a value |
| Illuminated task | Actual current activity, not merely a pending request |
| Amber point | A pending human decision |
| Dim path | Work waiting, with a discoverable reason |
| Outline or other mark | Retry, failure, cancellation, or speculative work |
| Resolution | Completion and the resulting durable value |

Ownership and dependencies must remain distinguishable: a parent owns a
child, while a dependency expresses what must be available for other work to
proceed. Predicted execution, live execution, and recorded history also need
different treatments. Watching the map should not require interpreting color
or motion alone; textual states and reduced-motion alternatives matter.

The existing [V2 watching design](v2.md#watching) governs the first pages.
In particular, stale information must not look active and the representation
of a running attempt must reflect its valid lease.

## How I Imagine Using It

At the highest scale, the world view shows everything I have going on. I
can zoom into a project, inspect a request and its execution graph, and
eventually open an individual task's inputs, outcome, attempts, and costs.
I can see what a decision holds up, what Knowledge is being reused, and why
a region is quiet.

I would like to use it as an operational surface as well as a way of observing
the system. I might select a region, make a contextual request, change its
priority within allowed policy, or inspect the history leading to the
current state. Such actions would still go through the ordinary task and
scheduler interfaces, not directly alter the graph's authoritative state.

In the much longer term, historical replay could let me scrub back through
the life of the world. A hypothetical investigation might become a clearly
marked conditional branch, distinct from observations and authorized effects.
The map could make these structures visible in the same way it makes
ordinary execution visible.

## Scope

I want to keep these images as inspiration, not as a demand to build a
particular UI or renderer. The map should emerge from the useful things
Denden actually does, and its visual vocabulary should be earned through
observation of real work. The [roadmap](roadmap.md) remains authoritative for
what is being built now.

The little electronic world should be a consequence of disciplined
computational machinery, not a substitute for it.
