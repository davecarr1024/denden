# Denden Agent Guide

Read the [README](README.md), [design](docs/design.md),
[roadmap](docs/roadmap.md), and the parts of the [proposal](docs/v2.md) that you need
before changing anything. Work goes down [one list](docs/roadmap.md#the-order), and
[where things stand](docs/standing.md) says how far each piece is.

## How Sessions Work

This is for the sessions that develop Denden for now. A writer or reviewer inside Denden keeps to its task.

**You own the development and its pace.** The owner would rather correct something that runs than
be asked beforehand or have to push. So build the first small version, show it working, and take the
correction from there. Nothing stands still to wait for an opinion.

1. **Look it up first:** the [philosophy](docs/philosophy.md), which changes no rule, the owner's [decisions](docs/decisions.md),
   and the document of the subject. Never have the owner repeat what stands there.
2. **Then decide and go on,** if they answer it or the step can be undone, and say what you chose.
   Of several ways, take the one that makes something useful and visible sooner with fewer new concepts.
   Check it against [what Denden must not become](docs/philosophy.md#what-i-do-not-want-denden-to-become).
3. **Ask the owner only** about money, a step that cannot be undone and that no decision covers, such as
   deleting data, a limit, a permission, or a rule for reviews or landing that
   [would become looser](docs/decisions.md#who-decides), a real change of the goals, and what only the
   owner can know or do. If it isn't clear whether something is one of these, ask.
   Recommend an answer, and go on with everything else meanwhile.
   A new feature that the owner did not ask for is [proposed](docs/design.md#proposals) first, whoever thought of it.
4. **Write it down the same day,** as [below](#documents) says. What stands only in a conversation is lost.

What the owner comes back to most:

- **[The strongest means that fits](docs/design.md#rules-on-trial):** enforce at runtime, or else verify with a
  program, or else judge with a model, or else measure in use.
- **[Small pieces with rich links](docs/v2.md#what-the-design-rests-on)** make up tasks, knowledge, documents and projects.
- **[Policy goes down](docs/v2.md#from-knowledge-to-work),** and costs, abilities and results come up.
- **[Recovery has a bound](docs/design.md#rules-on-trial).** What can pass by itself is no failure of the
  work, and what gives up says honestly why.
- **Say only what is recorded,** and say so where something is missing.
- **[Authority is checked where the effect happens](docs/design.md#who-may-do-what),** not only where work is handed out.
- **[What is meant to last is not what runs now](docs/v2.md#what-a-project-is).** A job that succeeded has not
  yet fulfilled what it was for.
- **[Data decides a question of tuning](docs/roadmap.md#what-stays-firm),** and not an opinion, also not the owner's.
- **The smallest step that is really used** comes first. Nothing dead or throwaway is built on the way.

## Invariants

- **The contract rule.** Any implementation satisfies its contract, and a caller
  cannot depend on which one was used.
- **Workers do one job.** A worker implements a contract and reports what it
  can do, what it used, and what prevented it from finishing. It never chooses
  a substitute or depends on the worker before or after it. Compose tasks to
  express a workflow. Put selection, timing, quota and recovery in execution.
  Test with implementations exchanged, delayed and absent. At each
  [retrospective](docs/roadmap.md#finishing-a-milestone), check the boundaries
  again against the code that actually ran.
- **Layers point down.** Platform, Knowledge, Views, Tasks: a layer never
  imports, names, or assumes anything about a layer above it.
- **The core knows no application.** What runs, records and pays for work does
  not know what a pull request, a review or a recipe is. A new package says in
  `internal/scheduler/parts_test.go` which of the two it is.
- **PostgreSQL is the authority.** Services keep no authoritative state in
  memory, and correctness never depends on only one copy running.
- **Containers are disposable.** Nothing may rely on a clean stop, a shared
  disk, or a fixed address.
- **Use the names in the design.** In particular, do not call knowledge
  "context", because Go already uses that word.
- **Build only what the list needs now.**

## Known Traps

Reviews of v1 found most of these [again and again](docs/retrospective-v1.md), and
[a real server](docs/retrospective-live-world.md) the one about stand-ins. Check each one
while writing.

- **Secrets in logs.** An address or a setting can hold a password, also in the
  error of a parser. Never log or wrap one as it is.
- **Withdrawn values.** No retry, race, or late worker may bring back a view
  that was retired.
- **Mixed versions.** During an upgrade, old and new servers and workers run
  together. One that does not know a version leaves the work alone.
- **Stricter contracts.** A contract whose rule or meaning changes gets a new
  version, because old values may still be stored. If it only gains optional
  things, unfinished tasks of the old version go on under the new one, so a
  missing field must mean what its absence meant before.
- **Stand-ins hide the real place.** What was tested only against a stand-in has not
  run. Try it once where it will live, such as a bare server without Go, or say in the
  pull request that nobody has.
- **Lost answers.** A request may arrive twice. A task submitted again under its
  name is the same task, and different contents under that name are refused. A
  repeated `Finish` is accepted. `Claim` is the exception: a lost one expires.

## Checks

- `make all` runs every check, as GitHub does. To run one part, use
  `make unit`, `make test`, `make cluster-test`, `make lint`, or
  `make coverage`.
- `scripts/install-tools.sh` installs the pinned lint and generator tools.
  Tests also need Docker.
- A push to a branch under `quick/` starts the *quick check* on GitHub: lint, and the tests
  of the packages that a change touches or that import those, without coverage. It answers in
  two to four minutes and never counts as the check.
- `make generate` rebuilds `gen/` after a change under `proto/`.

Combined unit and integration coverage of hand-written production code must be
100%. Never lower the gate to make a change pass. Put setup and waiting in
shared harnesses under `internal/testkit` so each test reads as set up, act,
expect. Ordinary checks never spend money or call a model.

A change to how a page behaves brings a test that [uses the page as a hand
does](docs/developing.md#using-a-page-in-a-test), with real mouse or touch input, on the
screens that it is for. It checks what a reader would notice, and fails without the change.

## Documents

Each subject has one home, and other places link to it. The design says only what runs.
What is planned is in the roadmap and the proposal, and moves to the design when it ships.
Check the claims about today against the code. A test checks that links lead somewhere.

| What | Who brings it up to date, and when |
| --- | --- |
| [Decisions](docs/decisions.md) | Whoever hears one, on the same day, in the words of its limits. The one it replaces goes out in the same change, and so does what contradicts it elsewhere |
| [Design](docs/design.md) and the pages on use | Whoever changes the behavior, in the same change |
| [Where things stand](docs/standing.md) | Whoever coordinates, on each day with work and when a piece lands |
| [Roadmap](docs/roadmap.md) and [proposal](docs/v2.md) | Whoever finishes or changes something planned |
| This file | Whoever finds that a session had to be told something twice |

The [daily review](docs/design-reviews.md#how-it-goes) checks that they still agree with the decisions and with `main`.

**Each section of the [design](docs/design.md), [developing](docs/developing.md),
[watching](docs/watching.md), [decisions](docs/decisions.md), [roadmap](docs/roadmap.md) and
[standing](docs/standing.md) has a name that stays,** on a line right above its heading. A link
uses the name. Whoever words the heading anew or moves the section keeps the name, and a new
section gets a new one, which no other section of any document has. Where a section of the design,
developing or watching says how code behaves, its last line names that code, as in "Code:
`internal/task`.", because a review is shown the sections that name what its change touches.

## Safety

This repository is public. Never commit credentials, private repository
content, or model transcripts that contain either.

## Delivery

**Denden may land its own [ordinary changes](docs/design.md#landing-ordinary-changes),** and what the
owner signed in the few [areas that a signature covers](docs/decisions.md#who-decides).
Whoever coordinates development for the owner lands every other change, and always one that
touches what guards security, budgets, plan ceilings, or landing itself.
`.denden/project.json` turns it on, and names the passkey and those areas. Denden cannot change that file.

**Every change reaches `main` through a pull request.** Never push a commit to
`main` that has none, not even for documents or a repair. For each one:

1. Work on a branch, with one purpose for each pull request. Reviewed changes may land
   together, through a pull request that only merges them and is checked as one.
2. Update the design in the same change as the behavior, and the roadmap if the change
   finishes or alters something planned there. Denden may change the roadmap only if its
   request names it, and an ordinary change cannot touch the design either. What it
   leaves out for that reason is updated by whoever coordinates, soon after it lands, and is
   no finding.
3. Run `make all`. A patch that Denden wrote is never built or run here before it is on
   `main`: GitHub's [check of exactly that head](docs/roadmap.md#milestone-2-write-check-fix)
   takes the place of this, and reviewers read the patch and do not run it.
   **Whoever changes a page looks at it first,** in a browser, at the size of a phone and of
   a desktop, [with made-up data only](docs/developing.md#looking-at-a-page). Compare it with
   its neighbours, and say in the pull request what was looked at. For a page that Denden
   changed, whoever coordinates looks after it lands, and that nobody has is no finding.
4. Stage the change and get it reviewed by somebody who did not write it. One review is needed and
   [two are wanted](docs/decisions.md#who-decides), the second only from another provider: a fresh
   Claude, and `make review`, which asks Codex with the Astra model. A change that [loosens a limit,
   a permission or a rule, costs money or can't be undone](docs/decisions.md#who-decides) needs the owner's yes
   beside it. The reviewer says whether it is one, and not its writer. Any other change
   to a protected part lands after its review, and the owner hears of it. A review covers the
   whole pull request: every commit since `main` with its message, and the full
   difference from the merge base to the staged tree. Each gives a verdict on each rule of
   `.denden/invariants.json` as it is on `main`: pass, fail or unknown, with a line that shows
   it. The pull request gives each one in a line such as `- setbacks-wait: pass, REASON`, and
   `make submit` refuses a session's change without them, or with a `fail` of a rule that
   blocks. A break of one under `rules` counts as its `rank` says. **Reviewers of a change
   that Denden wrote only read it,** and the request for the review says so. A reviewer
   whose quota is used up is recorded as *skipped*, never as completed, and is not asked again
   to get around the limit.

   From the second round on, `make review NOTES=file` tells Codex what was found
   before, and what was fixed or turned down and why. Fix what is right, and repeat
   after material changes. Stop after five rounds, or when the number of blocking
   findings has not fallen in two rounds running. The coordinator then decides
   whether to land, defer, or change the approach. Nothing lands with a known
   blocking problem, and a fix for one is checked by a fresh reviewer, for that fix
   alone. The pull request names smaller fixes that were not reviewed again.
5. Commit, push the branch, and open the pull request to `main`. Say why, how it
   was checked, and for each finding that matters whether it was right and
   what was done. Leave out anything private. The coordinator reads each kept
   report of `make review` for private content, and decides whether it may be
   posted. `make review POST=file` then puts it there.
6. Run `make submit` from the branch, which has the same name on GitHub.
   `origin` must fetch from and push to one address on github.com. The script
   refuses a commit that is not the head of the branch's open pull request to
   `main`, and a draft, so push the branch again after a rebase or a late fix. It
   lands exactly that commit, after its own `presubmit` run and every other one
   for that commit, such as one an interrupted submission left, has passed. If one
   failed by chance, run it again on GitHub.
   GitHub checks only then, so a pull request shows no checks before. A change that
   Denden published is the exception: GitHub checked that commit before the pull request
   was opened, and the script takes that run in place of its own. The pull request
   can still change between the script's last look and its push, which only
   GitHub could prevent.
7. `make submit` deletes the branch on GitHub once the pull request shows as
   merged, unless the branch has moved on. If it was interrupted or could not,
   run it again from the same commit. Do not delete the branch there by hand,
   because it may hold newer work. Delete your local branch yourself.

## Finishing A Milestone

Each milestone and major version ends with a retrospective and an update of the design
and plan, both on `main`. The [roadmap](docs/roadmap.md#finishing-a-milestone) says what
they contain.
