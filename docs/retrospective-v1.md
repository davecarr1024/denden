# V1 Retrospective

What building v1 showed, and what it changes. V1 was built on 2026-12-27, from the
first commit at 01:25 to the last fix at 12:54, with a pause of about six hours.

The sources are the commits, GitHub's checks, and the reviews. `review.sh`
deleted its own output at that time, but the sessions of the models kept the
final text of every review found so far. What was decided about each finding is
mostly lost. The texts stay private on my machine. This page has only what was
learned.

## Numbers

These are what V3 will be compared with.

| What | V1 |
| --- | --- |
| Reviews by Codex | 20, of which none ended with *ready* |
| Findings in them | 31 blocking, 99 should fix, 15 minor, with repeats counted again |
| Time for one of them | mostly 1.5 to 3.5 minutes |
| Tokens for them, with their helpers | 27 million, about nine tenths of it the same text read again |
| Reviews by Claude | several passes for each layer, which ended with *ready*; not counted |
| GitHub's check | 2 minutes, and never failed on `main` |
| Messages from me | about two dozen, commands included |
| Money | subscriptions, so there is no amount for each task |
| Share of findings that were right | **unknown** |
| My waiting time | **unknown** |

The counts were made by a program from the text of the reviews, so they can be off
by a few.

## What Went Well

- **Layers with a proof each.** They landed in order, while later ones were already
  being built in copies. None had to be rebuilt.
- **Rules as one pure function.** Races and crashes could be tested in memory, with
  thousands of random trees and without a database.
- **Two reviewers who differ.** The Claude reviewer ran experiments and tried to
  break the code. Codex mostly read it. Each found blocking problems that the other
  did not report.

## What Was Repeated

Four kinds of problem came back in review after review, in new places:

1. **Secrets in logs and errors.** A database or server address with a password in
   it could be printed. Six reviews found a way.
2. **Withdrawn values that return.** A retry or a race could store a value again
   after it had been retired: five reviews, first in the views and then in the
   tasks.
3. **Servers of different versions.** During an upgrade, an older server could fail,
   hold up, or lose work that a newer one understood.
4. **Requests sent again** because the first answer was lost. They were refused, or
   accepted with different contents.

A fifth was the same finding four times in a row: two contracts got a stricter
rule and kept their version. It had been left on purpose, because nothing was
stored under the old rule yet. Codex was not told, so it raised it each time.

## What Was Slow

- **There was no rule for stopping.** Reviews went on until whoever coordinated
  decided that it was enough. Waiting for *ready* from Codex would not have
  ended v1.
- **Each review by Codex began again.** It read everything anew, and did not
  know what had been found, fixed, or turned down. The Claude reviewer was
  continued and did know, and it reached *ready*. That is evidence for telling
  reviewers what is closed, as Denden's [record](v2.md#the-record) does.
- **By hand:** starting reviews, sorting their findings, carrying them between
  models, and deciding when to go on.

## Is It Becoming Something Unwanted?

Measured against [the list](philosophy.md#what-i-do-not-want-denden-to-become):

- **Not a framework without a use.** V1 did one real job from start to end. But
  nobody uses it regularly yet.
- **The nearest danger is preparing forever.** After v1, a whole afternoon went into
  documents: a design for v2, a roadmap to v6, and this page. They were wanted, but
  none of them can be used. So the next changes must each show something that works,
  and the first is a page on which I can watch a task.
- **Coordinating by hand is heavy,** but that is the outside process and not Denden.
  It is the work that v2 is meant to take over.

## What Changes

- These kinds of problem are now [known traps](../AGENTS.md#known-traps) in the
  agent guide. They are checked while writing, and not only found in review.
- They are also the first [known cases](roadmap.md#milestone-2-first-review) for
  testing Denden's reviewers, built on a base from before this page.
- Reviews by hand get [limits](../AGENTS.md#delivery): five rounds at
  most, and fewer if the number of blocking findings does not fall in two rounds
  running. A fix for something blocking is still checked before it lands.
- `make review` can now tell Codex what was found, fixed, and turned down
  before, and keeps each report on my machine, in
  `~/.local/share/denden/reviews`.
- Each pull request says, for every finding that matters, whether it was right and
  what was done. So that share will be known for v2.
- The order of the v2 milestones stays. The rounds, the record, and small reviews of
  single files answer just what was slow here. *Changed later:* reviews and writing
  now come before reports, and reviews of single files wait for evidence. The
  [roadmap](roadmap.md) has the new order and numbers.
