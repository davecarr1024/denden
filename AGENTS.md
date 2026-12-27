# Denden Agent Guide

Read the [README](README.md), [design](docs/design.md),
[v2 design](docs/v2.md), and [roadmap](docs/roadmap.md) before changing anything.
Work only on the milestone the roadmap marks as current.

The [philosophy](docs/philosophy.md) says what Denden is for. It changes no rule
here and adds nothing to the current milestone. Where the rules, the design, and
the milestone still leave a choice open, take the one that makes something useful
and visible sooner with fewer new concepts, and check it against
[what Denden must not become](docs/philosophy.md#what-i-do-not-want-denden-to-become).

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

**Every change reaches `main` through a pull request.** Never push a commit to
`main` that has none, not even for documents or a repair. For each one:

1. Work on a branch, with one purpose for each pull request.
2. Update the design and roadmap in the same change as the behavior.
3. Run `make all`.
4. Stage the change and get two independent reviews of it: a fresh subagent
   that did not write it, and `make review`, which asks Codex with the Astra
   model. Fix what is right, and repeat after material changes.
5. Commit, push the branch, and open the pull request to `main`. Say why, how it
   was checked, and what the reviews found and decided, without anything
   private.
6. Check that the pull request is open, is for `main`, and shows exactly your
   local commit, because `make submit` does not check it yet. After a rebase or
   a late fix, push the branch again. Then run `make submit` from the branch. It
   lands exactly the commit that was reviewed, after its `presubmit` check has
   passed, and GitHub then marks the pull request as merged.
7. When GitHub shows the pull request as merged, delete the branch, here and on
   GitHub.
