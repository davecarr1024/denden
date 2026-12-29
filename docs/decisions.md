# What I Decided

The decisions that hold for all work on Denden, newest first in each part. Whoever plans,
writes, or reviews looks here before asking me. Each entry says what I decided and when, in
UTC. How it works is in the document that it links to.

- **A newer decision replaces an older one.** The older one is then taken out, and Git keeps it.
- **What is not here is not decided.** The [roadmap](roadmap.md) is decided as a plan. A new
  feature is a [proposal](design.md#proposals).
- **Only what I said goes in,** in a few words that keep its limits. A guess at what I would
  say is marked as one, under [Not Confirmed](#not-confirmed).
- **This file is public.** A decision that names private things stays out.

## The Goal

| Decided | On |
| --- | --- |
| Whatever the sessions have had to do to build Denden is what Denden must be able to do. That includes checking invariants, keeping the design and invariants in Knowledge, reviews of the design and of the fit to the goal, retrospectives, and improving the plan step by step. | 2026-12-29 |
| Denden is bootstrapped when no session is needed to run its development. | 2026-12-28 |
| Bootstrapping comes first, and being able to look inside comes second. | 2026-12-28 |
| Low cost of models and machines is a main goal, through planning and scaling. | 2026-12-28 |

## How It Is Built

| Decided | On |
| --- | --- |
| Workers are small, atomic, and interchangeable. The execution plane and the processor plane stay apart. | 2026-12-29 |
| When a plan is used up, work falls back to another way instead of stopping. Definitions of tasks and the scheduler hold that logic, and never a worker. | 2026-12-29 |
| Claude and Codex are interchangeable. The scheduler sees how much of each plan is left, and picks Codex as long as it has far more. | 2026-12-29 |
| Nothing dead is built on the way to the goal, and nothing throwaway. | 2026-12-29 |
| Knowledge is small pieces with rich links between them, each with versions of its own, such as the parts of a design and each invariant. That allows reuse of what has not changed, and work side by side, such as one reviewer for each invariant. Tasks are built the same way. | 2026-12-29 |
| All of the project's configuration that is not code should move into Knowledge, so that Denden can act on it. I am open to counterarguments. | 2026-12-29 |
| Fetching knowledge is one processor, with parameters for what and how much around it. Preparing it for whoever consumes it is another. | 2026-12-28 |
| Retrospectives at the milestones look for lessons, missing features, and changes to the plan. | 2026-12-28 |

## Who Decides

| Decided | On |
| --- | --- |
| While Claude is out of quota, a second review by Codex may stand in for Claude's, for ordinary changes with a low impact. Not built yet, so [the rules for landing](design.md#landing-ordinary-changes) stay. | 2026-12-29 |
| What an approval needs depends on what users could notice, measured by service levels if possible. | 2026-12-29 |
| The standards for approvals are settings with sensible defaults. They include policies for changes that affect production, and for spending. | 2026-12-28 |
| Changes are approved without me if they are obvious, by a stronger model if that makes sense, and by me if needed. Every decision can take that path. | 2026-12-28 |
| What the plan has decided goes ahead. A new feature is proposed to me first. Pull requests are not for me to read. | 2026-12-28 |
| Merging is a setting of an organization, a project, or a person. In this project Denden may merge. | 2026-12-28 |
| Nothing new that costs money starts without my yes. | 2026-12-28 |

## What I See

| Decided | On |
| --- | --- |
| Decisions, alerts, and reports for me are pages in Den: summarized, drawn, and linked to what is around them. | 2026-12-28 |
| A decision offers likely answers, putting it off, more context, and a text of my own. Putting it off moves it to the end of my list. | 2026-12-28 |
| Details open on demand instead of filling the page. | 2026-12-28 |
| The use of a plan is shown as a share of it, and not as money. | 2026-12-28 |

## Not Confirmed

Taken for now, until I say otherwise:

- Until Knowledge has reviews of its own, the files on `main` stay the original of whatever
  gives or limits rights.
- Raising a limit on spending, and changing the rules of approval, always reach me.
- The [proof run](roadmap.md#the-goal) lasts seven days and at least five releases.
