# Denden Agent Guide

Read the [README](README.md), [current design](docs/design.md),
[roadmap](docs/roadmap.md) and [proposed design](docs/v2.md) before changing
anything. Work only on the open steps of the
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

Nothing in Denden may move `main` here until [step 5](docs/roadmap.md#path-to-bootstrapping)
passes. Until then the coordinator lands each change.

**Every change reaches `main` through a pull request.** Never push a commit to
`main` that has none, not even for documents or a repair. For each one:

1. Work on a branch, with one purpose for each pull request.
2. Update the design and roadmap in the same change as the behavior.
   Move shipped details from the proposal into the design. Link to each rule
   where it lives. Check the status, commands and local links before review.
3. Run `make all`. For a patch written by Denden, GitHub's
   [isolated check](docs/roadmap.md#before-denden-writes-a-change) takes its place
   until both independent reviews pass. Until then, never build or test the patch
   or put it in an image on this machine. For that case alone, commit, push and
   open the pull request first under the [publication rules](docs/roadmap.md#path-to-bootstrapping).
   Check the head in isolation and get both reviews before local checks. Run
   `make all` after both pass. Repeat for each head. A new head after a fix
   needs its own isolated check before review. Use the coordinator to publish
   until [step 4](docs/roadmap.md#path-to-bootstrapping) permits the publisher.
   If anyone changes a patch before both reviews, keep it isolated.
4. Stage the change and get both independent reviews of it: a fresh subagent that
   did not write it, and `make review`, which asks Codex with the Astra model.
   Both cover the whole pull request: every commit since `main` with its
   message, and the full difference from the merge base to the staged tree.
   From the second round on,
   `make review NOTES=file` tells it what was found
   before, and what was fixed or turned down and why. Fix what is right, and
   repeat after material changes. Stop after five rounds, or when the number of
   blocking findings has not fallen in two rounds running. Whoever coordinates
   development for the owner then decides whether to land, defer, or change the
   approach. Nothing lands with a known blocking problem, and a fix for one is
   checked by a fresh reviewer, for that fix alone. The pull request names
   smaller fixes that were not reviewed again.
5. Commit, push and open the pull request to `main` if still needed.
   In every case explain the purpose, checks and for each important finding
   whether it was right and what was done. Leave out anything private. Whoever coordinates development
   reads each kept report of `make review` for private content, and decides
   whether it may be posted. `make review POST=file` then puts it there.
6. Run `make submit` from the branch, which has the same name on GitHub. It
   refuses a commit that is not the head of the branch's open pull request to
   `main`, and a draft, so push the branch again after a rebase or a late fix. It
   lands exactly that commit, after its `presubmit` check has passed. GitHub
   runs that check on submission. The pull request
   can still change between the script's last look and its push, which only
   GitHub could prevent.
7. `make submit` deletes the branch on GitHub once the pull request shows as
   merged, unless the branch has moved on. If it was interrupted or could not,
   run it again from the same commit. Do not delete the branch there by hand,
   because it may hold newer work. Delete your local branch yourself.

## Every Push

After final local checks, review the exact contents in a fresh context. Give
agy only file reads and the relevant rules, design and plan. Use
`agy --mode plan` with sandboxing where supported. Forbid shell, terminal,
Git, tests and editing. Never bypass permissions. Fix obvious problems and
repeat checks and reviews after material changes. Follow the owner's global Codex guide. Mark each
confirmed agy quota or Claude usage limit separately as `quota-skipped` and
retain all local and Codex checks. A skip never counts as a pass. Never retry
to bypass a limit. Any other missing or
incomplete review blocks a push until the owner explicitly waives it.
Raise real tradeoffs before pushing. Report what ran and what changed since.

## After A Retrospective

Follow the [roadmap](docs/roadmap.md#retrospectives) after every milestone and
step. After a major version or other major change in how Denden works, write
the retrospective first. Then simplify the design, documents and plan together
from actual use and feedback. Check what shipped, what needs proof and how
Denden can take over another manual job sooner.

After local checks, ask three independent reviewers in parallel to read the
same revision and challenge its design, order and proofs. Use a new Claude
session, an uninvolved fresh subagent and agy under the restrictions above.
Each may read files only. Prohibit shell commands, Git, tests and edits. Resolve findings and repeat checks and fresh reviews after
material changes. Record decisions and bring real tradeoffs to the owner.
Keep every delivery and push check, including `make review`. Apply any exception only to the reviewer
it covers. The three critiques add to normal checks. One fresh subagent can
cover delivery and this review if it checks the whole pull request. For each
push, use a fresh-context self review and a fresh agy review after the final
checks. Earlier critiques cannot stand in for these.
