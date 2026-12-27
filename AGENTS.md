# Denden Agent Guide

Read the [README](README.md), [design](docs/design.md), and
[roadmap](docs/roadmap.md) before changing anything. Work only on the layer the
roadmap marks as current.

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
- **Build only what the status-drift demo needs.**

## Checks

Commands arrive with the Platform layer. Combined unit and integration coverage
of hand-written production code must be 100%. Never lower the gate to make a
change pass. Put setup and waiting in shared test harnesses so each test reads
as set up, act, expect. Ordinary checks never spend money or call a model.

## Safety

This repository is public. Never commit credentials, private repository
content, or model transcripts that contain either.

## Delivery

Work goes straight to `main` in focused commits. Before each push, run the local
checks and do a fresh-context self review of the exact contents. Update the
design and roadmap in the same change as the behavior they describe.
