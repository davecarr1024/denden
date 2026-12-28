# First Landings Retrospective

What the first five changes that Denden landed by itself showed, and what comes next. On
the afternoon of 2026-12-28, #70, #73, #74, #76, and #77 went one after another from a
request to `main`, and nobody touched them on the way. The
[last retrospective](retrospective-first-change.md) covers the first change that Denden
wrote.

The sources are the pull requests, the tasks as Denden printed them there, GitHub's checks,
and the notes of the sessions.

## Is Denden Bootstrapped?

**Not yet.** Five in a row is the number that [the goal](roadmap.md#the-goal) names, but the
goal asks for more than a number:

| The goal asks that | Shown |
| --- | --- |
| nobody does a step between the request and `main` | yes, for all five |
| `main` moves under a request, which is then checked and reviewed again | yes, #74 and #77 |
| Denden repairs one itself | yes, #77, after a failed check |
| I wanted each for its own sake | partly: #73 yes, and the other four repair at least one thing that a review of an earlier change had found |
| Denden uses what one of them shipped to make a later one | **no** |
| one was asked for in a sentence or two, without naming files or tests | **no**; this retrospective adds it to the goal |

They were also not the only changes: after #70 a session landed two of its own, and one of
them, #72, is what brings a change up to a moved `main`.

All five are about Den's pages, one of the two folders where Denden may land alone. The
folders that decide how Denden develops are closed to it by a list in the code. So more
changes of this kind would not reach the goal, however many there are.

## Numbers

| What | #70 | #73 | #74 | #76 | #77 |
| --- | --- | --- | --- | --- | --- |
| Minutes from request to `main` | 8 | 7 | 13 | 8 | 21 |
| Minutes of these in GitHub's check | 6 | 5 | 12 | 5 | 17 |
| Checks | 1 | 1 | 2 | 1 | 3 |
| Rounds | 1 | 1 | 1 | 1 | 2 |
| New lines, tests included | 39 | 45 | 13 | 13 | 25 |
| Findings: blocking, should fix, minor | 0, 3, 3 | 0, 0, 3 | 0, 0, 1 | 0, 0, 2 | 0, 0, 1 |
| Counted against the cap | $1.46 | $1.35 | $1.24 | $1.23 | $1.49 |

- **No money was spent** beyond the plans. $1.00 of each sum is a fixed amount for the two
  answers by Codex, and measures nothing.
- **The share of the plans** that they used is not known to the sessions.
- **My time:** none for these five. Once, before them, I let Denden's App past a ruleset.
- **Since the first change,** Denden wrote 18 of the 59 commits on `main` that are not
  merges, and about 1,400 of 9,100 new lines.

## What Went Well

- **Landing did what it says.** Each time `main` moved to exactly the commit that was
  checked and that both providers had read. The review session looked at each afterwards.
- **Two requests at once worked at the first try,** twice. The second was brought up to the
  first, checked, and reviewed again.
- **A real repair without anyone.** The first patch of #77 failed a test, and the fixer
  mended it in 14 seconds.
- **The trial came first.** #68 showed that my setting was the only thing in the way, before
  it was turned on.

## What Went Wrong Or Was Slow

1. **Nearly all the time is GitHub's check:** 44 of 58 minutes. The models needed less than
   a minute for each step. The container tests take most of each check, and three
   of their four to five minutes are the tests of Den.
2. **A check was paid for that could not count.** #76 landed 35 seconds before the repair of
   #77 was published, still on the old `main`. It was checked there for six and a half
   minutes, then brought up to the new one and checked again.
3. **One cell of one table took four changes:** #68, #70, #74, and #77. In #70 the writer
   itself pointed out the weak place under "A choice to check", and Codex ranked it *should
   fix*. Only a blocking finding starts another round, so it landed as it was, and mending
   it took a new request with its own checks and reviews.
4. **The planning is still done by a session.** It chose all five, and its requests name the
   files, the rules, and the tests. For the two smallest changes the request is about as long
   as the new code. So the five do not show that Denden can start from a wish in my own words.
5. **Landing by hand races with Denden.** Each such landing needs a check of five to seven
   minutes, and fails if Denden lands meanwhile. #75 failed like that, waited twenty minutes,
   and needed #78 to land.
6. **The documents lag behind.** An ordinary change may not touch the design or the roadmap,
   so a session writes what is missing afterwards.

## What Is Still Done By Hand

| Step | Who does it now | What takes it over |
| --- | --- | --- |
| Choosing the next change, and wording it | the coordinating session | open until a request in my own words has been tried; choosing stays mine until V5 |
| Reading each landing afterwards | two sessions | nothing: it [ends](roadmap.md#when-reviews-by-hand-end) when I decide so, on evidence |
| Changes outside the pages | the review session lands them | more ordinary folders, then my approval in milestone 5 |
| Building what Denden cannot write, such as contracts and scripts | sessions | generated code first |
| Updating the design and the roadmap | the coordinating session | a request that names them |

## What Is Unknown

- **Whether Denden is cheaper** than the sessions. What it uses is recorded, and what they
  use is not. Reading, wording, and watching five small changes is a cost too.
- **Whether two reviewers are worth it for changes this small.** Claude found one minor thing
  in five reviews, and Codex had found it too. On larger changes that day each of them found
  faults that the other missed, so nothing changes until the known cases can tell.
- **How it does on a hard change.** The largest of the five has 45 new lines. The session that
  read them afterwards found nothing that both reviews had missed, which says little about
  changes this small.

## Is It Becoming Something Unwanted?

Measured against [the list](philosophy.md#what-i-do-not-want-denden-to-become), the new
danger is **a machine that keeps inventing work.** Each review finds something small, each
finding can become a request, and each request brings another review. Four of the five
began like that. It is cheap and lands by itself, so nothing stops it, and it looks like
progress. So a finding that is only minor is no reason for a request of its own.

## What Changes

The [roadmap](roadmap.md#the-goal) says how far the goal is and holds
[the order](roadmap.md#milestone-2-write-check-fix) of what comes next. New in it, each
because of something above:

- **The check gets faster, and none is run on an old base,** because nearly all the time goes
  there, and #77 paid for one check too many.
- **The list of closed folders is gone through,** because the goal cannot be reached while
  whatever improves Denden needs a session to land it. `internal/drift/` opens now, and
  `internal/develop/` once landing no longer trusts it.
- **A finding ranked *should fix* gets a round,** because of the four changes to one cell.
- **A finding that is only minor gets no request of its own,** so that no work is invented.
- **Two rules go that nobody followed or needed:** a third review of documents by `agy`, and a
  row in the roadmap for every request, which Den's page of changes shows by itself.
- **One request in my own words belongs to the goal,** because a session planned all five.
