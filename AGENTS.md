# Denden Agent Guide

Read the [README](README.md), [design](docs/design.md),
[v2 design](docs/v2.md), and [roadmap](docs/roadmap.md) before changing anything.
Work only on the milestone the roadmap marks as current.

`~/projects/davecarr1024` holds the cross-project guide and coding standards.
Use them where this repository is silent, and promote reusable lessons there.

## Invariants

- **The contract rule.** Any implementation satisfies its contract, and a caller
  cannot depend on which one was used.
- **Layers point down.** Platform, Knowledge, Views, Tasks: a layer never
  imports, names, or assumes anything about a layer above it.
- **PostgreSQL is the authority.** Services keep no authoritative state in
  memory, and correctness never depends on only one copy running.
- **Containers are disposable.** Nothing may rely on a clean stop, a shared
  disk, or a fixed address.
- **Use the names in the design.** In particular, do not call knowledge
  "context", because Go already uses that word.
- **Build only what the current milestone needs.**

## Checks

- `make all` runs every check, as GitHub does. To run one part, use
  `make unit`, `make test`, `make cluster-test`, `make lint`, or
  `make coverage`.
- `scripts/install-tools.sh` installs the pinned lint and generator tools.
  Tests also need Docker.
- `make generate` rebuilds `gen/` after a change under `proto/`.

Combined unit and integration coverage of hand-written production code must be
100%. Never lower the gate to make a change pass. Put setup and waiting in
shared harnesses under `internal/testkit` so each test reads as set up, act,
expect. Ordinary checks never spend money or call a model.

## Safety

This repository is public. Never commit credentials, private repository
content, or model transcripts that contain either.

## Delivery

Work goes to `main` in focused commits, without pull requests until milestone 0
of v2 changes that. For each one:

1. Update the design and roadmap in the same change as the behavior.
2. Run `make all`.
3. Stage the change and get two independent reviews of it: a fresh subagent
   that did not write it, and `make review`, which asks Codex with the Astra
   model. Fix what is right, and repeat after material changes.
4. Commit, then run `make submit`. GitHub accepts a commit on `main` only after
   its `presubmit` check has passed.
