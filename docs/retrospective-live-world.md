# Live World Retrospective

What building [milestone 1](roadmap.md#milestone-1-the-live-world) showed, and what it
changes. It covers the evening of 2026-12-27, from the crashes of the worker on my
Chromebook, through the merge that rescued its work (#11), to the last part of the
map (#29). In that time development moved to parallel cloud sessions, which also built
most of milestone 2, so this looks at that too.

The sources are the pull requests, GitHub's checks and deployments, and the notes that
the sessions kept while working.

## Numbers

| What | This time | V1 |
| --- | --- | --- |
| Changes landed after #11 | 16 pull requests in 10 landings, within about an hour | |
| New lines in them | about 10,000 without generated code, nearly half of them for tests | |
| From an open pull request to `main` | 5 to 35 minutes, half of them over 14 | |
| GitHub's check | 3.5 to 5 minutes; 11 runs, 1 failed | 2 minutes |
| Share of the hour in which a check ran | about three quarters | |
| Reviews of each change | one, by Claude | several, by Claude and Codex |
| Reviews by Codex | **none** | 20 |
| Money | a small server, paid by the month; the models run on subscriptions | subscriptions |
| My time for the server | about 22 minutes, and five pasted commands, two of which failed | |
| What the sessions used of my Claude plan | **unknown** | **unknown** |
| Findings, and the share that was right | **unknown**, as some reviews are not on GitHub | **unknown** |

## What Went Well

- **Contracts first.** The publishing contracts, the workspace, and the model interface
  were agreed early, so the writer, the publisher, and the reviewer were built side by
  side.
- **Tables before the map.** I could see everything the same evening, and the map
  was finished from the unfinished one instead of begun again.
- **The server updates itself.** The lasting repair of its first failure arrived without me.

## What Went Wrong Or Was Slow

1. **Work lived on one machine that kept turning off.** It was rescued by merging
   everything at once, without the two reviews. One review afterwards found a small bug.
2. **What was tested against a stand-in failed in the real place.** The tests of the
   server's script replaced `den.sh`, so nobody saw that it needs Go, which the server
   lacks. The first deployment failed in front of me. The publisher, the model logins,
   and the writer have so far met only stand-ins too.
3. **The second reviewer was missing.** Codex cannot run where the sessions do, so
   everything since #11 rests on one review by the same provider that wrote it.
4. **Landing was the bottleneck, not writing.** Changes landed one at a time, and each
   landing made every other author merge `main` again. Checking approved changes
   together fixed that. The check itself has more than doubled, and three of its five
   minutes are the tests of Den, which run after the other container tests.
5. **Work was started that was already done.** Two sessions were opened for things that
   #11 had landed. Both stopped within a minute.
6. **An upgrade could have cost a patch twice.** The server deploys often, and stopped a
   writer in the middle of its work. That was found in review, before the first real
   run, and is fixed (#30).

## What Is Still Done By Hand

| Step | Who does it now | What takes it over |
| --- | --- | --- |
| Splitting work, and carrying messages between sessions | the coordinating session | requests to Denden; planning several at once in V3 |
| Writing, publishing, fixing | sessions | milestone 2, which waits for the publisher and my logins |
| Reviewing | one session | milestone 3 |
| Combining and landing | the same session | milestone 5, and the queue in V3 |
| Creating keys and logins | me | nothing: these stay mine, but come as one list |

## What Is Unknown

- **Whether Denden is cheaper.** That is a reason for moving onto it, yet nothing records
  what the sessions use, so there is nothing to compare with.
- **Whether a real model writes a change that passes.** None has tried yet.

## Is It Becoming Something Unwanted?

Measured against [the list](philosophy.md#what-i-do-not-want-denden-to-become): the danger
of the last retrospective, preparing forever, is smaller, because the map and the server
are in use. The new one is **building faster than anything is used or checked.** About
10,000 lines landed in an hour, and Denden has not yet made one change. So the first real
change comes before any further feature, and a second look at this code directly after.

## What Changes

Nothing is added before the first real change. The [roadmap](roadmap.md) now says:

1. **Codex reviews next,** directly after the first change and before the worker secret, which
   can wait only while nobody but my devices reaches Den and a person lands each change.
   Its first real job is the code that landed since #11, in pieces that fit. That uses the
   plan that is idle, and tests the reviewer on real work.
2. **The loop stops when the cap cannot cover another round,** before a second change is
   asked for. Today it waits instead.
3. **The check gets faster,** by running the tests of Den beside the other container
   tests. Each round of the loop waits for this check, so it pays every time.
4. **One list of all work after the first change:** what went to Denden and whether anyone
   had to step in, and what still went to a session and why. The second part is the list
   of missing features. Denden's own costs are recorded, so they can be compared with each
   other, though not with what sessions used.
5. **Several approved changes are checked and landed together,** in V3. Until then a
   pull request made only of merges does it.

The [agent guide](../AGENTS.md) has a new known trap, about stand-ins, and says that
reviewed changes may land together. `docs/status.md`, the note that handed the work over,
is gone, because the roadmap says the rest.

**Looked at, and left alone:** a check whether a request is already done, because a writer
that finds nothing to change already says why; and recording what a task looks up in
Knowledge for itself, because the map shows what it was given, which is enough to follow a
change.
