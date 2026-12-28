# Current State

As of 2026-12-27. A snapshot, not a plan: the [roadmap](roadmap.md) says what
comes next.

## Landed together, without reviews

The owner asked for the waiting work to be merged as it was. Pull request #11
combines:

- a retired view stays out of reuse (already landed by #10)
- more reliable browser, launcher, and lease tests
- the pull request rule in `submit.sh` and `review.sh`
- one plan for the documents, replacing several older ones
- the list of published contract versions
- the build, models, and time of the usage report of each attempt

The two independent reviews of the combination were skipped, and `make all` was
not run locally. In `Attempt`, `retired_view` has field 13, so `build`,
`usage_reported_at`, and `models` moved to 14, 15, and 16.

Known problem: in [v2](v2.md), the rule under "Ready" that one reviewer is never
the writer fails when both providers wrote parts of a change.

## Saved on branches, not on main

| Branch | State |
| --- | --- |
| `model-interface` | Conflicts with the final form of attempt provenance in `internal/claude` and `internal/drift`. |
| `passkey-trial` | Trial of approving with a passkey. Not merged yet. |
| `wip/isolated-workspace` | Isolated workspace and patch checks, unfinished. |
| `wip/prepare-review` | `PrepareReview`, unfinished, with no tests of its own yet. |
| `wip/world` | The world view, unfinished. |

The other branches are older or superseded copies, kept only as a backup. The
concepts for the world view are in #8, still open.

## Next

1. Review what landed without a review.
2. Land the rest one at a time, the model interface first.
