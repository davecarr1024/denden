# First Change Retrospective

What Denden's first change to itself showed, and what comes next. On the morning of
2026-12-28 Denden wrote, checked, and opened #35, the command `denden version`. It landed
exactly as Denden wrote it. The [last retrospective](retrospective-live-world.md) covers
the building before that.

The sources are the pull request, GitHub's checks, the output of the first Codex review,
and the notes of the sessions.

## Numbers

| What | This time |
| --- | --- |
| Asked for, to `main` | about 15 minutes |
| Writing | under a minute |
| GitHub's check, run twice on the same commit | about 9 of the 15 minutes |
| Rounds, and edits by hand | 1, and none |
| New lines | 42 |
| Codex's review | 28 seconds; 4 answers, 2 of them thrown away |
| Findings by Codex | 3, none of which changed this code |
| Money | none beyond the plans |
| Share of the plans used | **not recorded here** |
| My time | about half an hour of setup, once, and a few commands |

## What Went Well

- **The whole path worked at the first try,** with a real model and the real GitHub, after
  meeting only stand-ins.
- **Two providers reviewed a change** for the first time since development moved to the
  cloud.
- **Building nothing else first was right.** The first real run showed within minutes what
  another night of building would not have.

## What Went Wrong Or Was Slow

1. **Paid answers were thrown away.** One badly formed finding cost each of two whole
   answers, and the review used all of its cap. One more would have ended it with nothing.
2. **The same commit was checked twice,** once by Denden and once to land it. The roadmap
   already plans to reuse the first check, but `submit.sh` does not.
3. **The reviewer asks for what the writer may not do.** Codex wanted the roadmap updated,
   which the writer can touch only if the request names it. Unless the reviewer is told
   that, this can come back with every change.
4. **A reviewer ran the patch.** The agent guide forbids that before the patch is on
   `main`. The reviewer had not noticed the rule, and nothing in the request said it.
5. **I was the cable.** No session can reach the server, so I typed the commands and pasted
   the results. During setup I also met web pages that had moved, and steps that did not
   say on which machine to run them.
6. **Costs misled me.** The review showed $2.00, which was a limit set aside and not money
   spent.

## What This Does Not Show

- **The fix loop on real work.** The first patch passed, so nothing was repaired.
- **Harder changes.** This one was tiny.
- **Whether Denden is cheaper** than the sessions, whose use is still not measured.

**Most past work would not have fitted.** Denden may write only under `cmd/`, `internal/`,
and `docs/`. Of the 20 changes from #12 to #34 that did more than merge others, 6 stayed
inside that. The others most often also needed the scripts, the README, or generated code.
That was groundwork, so later changes may fit better, but requests have to be chosen for it.

## What Is Still Done By Hand

| Step | Who does it now | What takes it over |
| --- | --- | --- |
| Starting work and reading results | me, on the server | requests through GitHub, from trusted accounts only |
| Asking for reviews, and judging findings | sessions and me | review inside the loop |
| Landing | the review session | milestone 5 |
| Choosing the next change | the coordinating session | V5 |

## Is It Becoming Something Unwanted?

Measured against [the list](philosophy.md#what-i-do-not-want-denden-to-become): building
faster than anything is used was the last danger, and this change is the first answer to
it. The risk now is that sessions go on building because it is easier than asking Denden.
So each new piece of work is offered to Denden first, and what it cannot do is written down
with the reason.

## What Changes

In this order, because each step makes the later ones cheaper or possible:

1. **A reviewer's answer is no longer lost to a file name that it got wrong,** and the
   [agent guide](../AGENTS.md#delivery), which reviewers are shown, says that whoever lands
   a change by Denden updates the roadmap.
2. **Work is requested, and its result read, through GitHub,** so that nobody has to be at
   the server.
3. **A passed check of the exact commit is reused for landing.** That saves about five
   minutes for each change.
4. **Denden makes the next changes,** small and inside what it may write. The first is to
   show the use of a plan as a share of it and not in dollars. Codex reviews the code that
   landed without it at the same time.
5. **Review joins the loop.** Findings that matter go to Denden's own fixer, and not to a
   session.
6. **The README may be changed if a request names it.** Generated code waits until a
   request needs it.

**Counting to five:** #35 is the first change that nobody but Denden edited. It does not
count toward the five changes of [the goal](roadmap.md#the-goal), because sessions reviewed
and landed it. That goal now also asks that Denden repaired at least one of the five
itself, because otherwise five easy changes would prove little.

**Still open, and mine to decide:** whether Denden may then land ordinary changes without
my passkey, when a review by Claude, one by Codex, and GitHub's check have all passed. Until
I answer, the [agent guide](../AGENTS.md#delivery) and
[milestone 5](roadmap.md#milestone-5-my-approval-and-landing) hold as they are.
