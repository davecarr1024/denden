# Roadmap

Each layer uses only the layers below it, and is done when its proof passes.
The [design](design.md) explains what each layer means.

| Layer | Status | Proof |
| --- | --- | --- |
| 1. Platform | Next | A trivial service keeps its data when killed and restarted, and works with two copies running. |
| 2. Knowledge | Not started | Facts and claims are imported from pinned repositories. Two racing writers cannot silently overwrite each other. |
| 3. Views | Not started | A fact table is computed once, reused, and explains each reuse or rebuild. |
| 4a. Task rules | Not started | Child tasks and handoffs work in memory and survive randomized crash and ordering tests. |
| 4b. Distributed tasks | Not started | Killing workers and schedulers loses and duplicates nothing. |
| 4c. Models and humans | Not started | One contract is fulfilled by a program, a model, a person, and a composition. |
| 4d. End-to-end demo | Not started | A question is answered later, with no worker running, and the report arrives. V1 ends here. |

## Layer 1: Platform

Deliver, in order:

1. Go module, `make all`, the 100% coverage gate, and CI that GitHub requires
   before a change reaches `main`.
2. A Protocol Buffers API skeleton and a service with health and readiness
   checks, structured logs, and a clean stop.
3. PostgreSQL with migrations run as a separate step.
4. Docker Compose, and tests that kill and restart real containers.
5. Test harnesses for the database, the service, and the container cluster.

The trivial service stores and returns one small record. It exists only to
prove the platform, and is removed when Knowledge gives the platform real data.
