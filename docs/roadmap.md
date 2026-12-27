# Roadmap

Each layer uses only the layers below it, and is done when its proof passes.
The [design](design.md) explains what each layer means.

| Layer | Status | Proof |
| --- | --- | --- |
| 1. Platform | Done | A trivial service keeps its data when killed and restarted, and works with two copies running. |
| 2. Knowledge | Done | Two racing writers cannot silently overwrite each other. |
| 3. Views | Done | A value derived from knowledge is computed once, reused, and explains each reuse or rebuild. |
| 4a. Task rules | Done | Child tasks and handoffs work in memory and survive randomized crash and ordering tests. |
| 4b. Distributed tasks | Done | Killing workers and schedulers loses and duplicates nothing. |
| 4c. Models and humans | Done | One contract is fulfilled by a program, a model, a person, and a composition. |
| 4d. End-to-end demo | Done | Facts and claims are imported from pinned repositories. A question is answered later, with no worker running, and the report arrives. V1 ends here. |

## Layer 1: Platform

Delivered:

1. Go module, `make all`, the 100% coverage gate, and CI that GitHub requires
   before a change reaches `main`.
2. A Protocol Buffers API skeleton and a service with health and readiness
   checks, structured logs, and a clean stop.
3. PostgreSQL with migrations run as a separate step.
4. Docker Compose, and tests that kill and restart real containers.
5. Test harnesses for the database, the service, and the container cluster.

The trivial service that proved this was replaced by Knowledge.

## Layer 2: Knowledge

Delivered: `KnowledgeService`, which stores versioned items with typed values,
links and sources. A writer names the version it replaces, so a racing writer is
refused rather than overwritten, and a repeated request changes nothing.

Importing repositories and browsing from the command line moved to layer 4d,
where the demo gives them something real to import.

## Layer 3: Views

Delivered:

1. Contracts, declared as annotated Protocol Buffers methods.
2. `ViewService`, which finds, stores, retires, fetches and lists views. When
   writers race, the first stored value wins and everyone receives it.
3. `view.Get`, which reuses a view or computes it, and says why.
4. The contracts of status drift, as definitions only. Their implementations
   came with the task layer.

## Layer 4a: Task Rules

Delivered:

1. `task.Apply`, one pure function that decides every change to a tree of tasks:
   children, dependencies, handoffs, attempts, leases, money, human answers,
   cancellation, and reuse of views. Storing the views, and going on with
   tasks that a server with another contract version had to leave, belong to
   layer 4b.
2. `tasktest`, a scheduler in memory with a simulated clock, which prints a
   timeline when a test fails.
3. Tests that run random commands against random trees and check that the rules
   in the design always hold.

## Layer 4b: Distributed Tasks

Delivered:

1. `TaskService`, which applies the rules inside PostgreSQL transactions. Any
   number of servers may run it. Each also ends expired leases, and goes on with
   tasks that a server with other contract versions had to leave.
2. `internal/work`, the SDK: typed `Submit`, `Await`, `Bind` and `HandOff`, and a
   worker that claims tasks, renews leases, and stops cleanly.
3. `denden work`, which runs a worker.
4. `worktest`, which runs workers against real or simulated schedulers, and
   container tests of the proof: a killed worker, a paused worker, and a killed
   server.

## Layer 4c: Models And Humans

Delivered:

1. Four ways to compare claims with facts: rules, Claude through the unmodified
   Claude Code program, a person, and a group of tasks that judge one project
   each. One conformance test runs them all, and the scheduler refuses findings
   that quote no claim from any of them.
2. A cap for each root task, enforced before a paid attempt starts.
3. Waiting instead of failing when a subscription's usage limit is reached.

Ordinary checks use recorded answers and never call a model.

## Layer 4d: End-To-End Demo

Delivered:

1. Status drift: `CheckDrift` reads public repositories at pinned commits, stores
   what it found as knowledge, compares, asks a person which findings are real,
   and writes a report.
2. A command line to start, inspect, answer and cancel tasks, and to browse
   knowledge and views.

## After V1

The design lists [later directions](design.md#later-directions). Real use decides
which comes first.
