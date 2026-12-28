# Denden Agent Guide

Read the [README](README.md), [design](docs/design.md),
[v2 design](docs/v2.md), and [roadmap](docs/roadmap.md) before changing anything.
Work only on the open steps of the
[path](docs/roadmap.md#path-to-bootstrapping) in the roadmap.

The [philosophy](docs/philosophy.md) says what Denden is for. It changes no rule
here and adds nothing to the open steps. Where the rules, the design, and
those steps still leave a choice open, take the one that makes something
useful and visible sooner with fewer new concepts, and check it against [what
Denden must not become](docs/philosophy.md#what-i-do-not-want-denden-to-become).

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
- **Build only what the open steps of the path need.**

## Known Traps

Reviews of v1 found these [again and again](docs/retrospective-v1.md). Check each
one while writing.

- **Secrets in logs.** An address or a setting can hold a password, also in the
  error of a parser. Never log or wrap one as it is.
- **Withdrawn values.** No retry, race, or late worker may bring back a view
  that was retired.
- **Mixed versions.** During an upgrade, old and new servers and workers run
  together. One that does not know a version leaves the work alone.
- **Stricter contracts.** A contract whose rule or meaning changes gets a new
  version, because old values may still be stored.
- **Lost answers.** A request may arrive twice. A task submitted again under its
  name is the same task, and different contents under that name are refused. A
  repeated `Finish` is accepted. `Claim` is the exception: a lost one expires.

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

Nothing in Denden may move `main` until [step 5](docs/roadmap.md#path-to-bootstrapping) is complete.

**Every change reaches `main` through a pull request.** Never push a commit to
`main` that has none, not even for documents or a repair. For each one:

1. Work on a branch, with one purpose for each pull request.
2. Update the design and roadmap in the same change as the behavior.
3. Run `make all`. For a patch written by Denden, GitHub's
   [isolated check](docs/roadmap.md#before-denden-writes-a-change) takes its place
   until both independent reviews pass. Until then, never build or test the patch
   or put it in an image on this machine.
4. Stage the change and get two independent reviews of it: a fresh subagent that
   did not write it, and `make review`, which asks Codex with the Astra model.
   From the second round on, `make review NOTES=file` tells it what was found
   before, and what was fixed or turned down and why. Fix what is right, and
   repeat after material changes. Stop after five rounds, or when the number of
   blocking findings has not fallen in two rounds running. Whoever coordinates
   development for the owner then decides whether to land, defer, or change the
   approach. Nothing lands with a known blocking problem, and a fix for one is
   checked by a fresh reviewer, for that fix alone. The pull request names
   smaller fixes that were not reviewed again.
5. Commit, push the branch, and open the pull request to `main`. Say why, how it
   was checked, and for each finding that matters whether it was right and
   what was done. Leave out anything private.
6. Check that the pull request is open, is for `main`, and shows exactly your
   local commit, because `make submit` does not check it yet. After a rebase or
   a late fix, push the branch again. Then run `make submit` from the branch. It
   lands exactly the pull request's commit, after its `presubmit` check has
   passed, and GitHub then marks the pull request as merged.
7. When GitHub shows the pull request as merged, delete the branch, here and on
   GitHub.

Every milestone, and every step of the path, ends with a retrospective, by the
rule in the [roadmap](docs/roadmap.md#v2-seeing-and-reviewing).
