# Keeping Denden's project knowledge current

The publisher for `davecarr1024/denden` observes `main` on startup and
every 15 minutes thereafter. This check has 30 seconds to install the
pinned rule and request work. The scheduler records each reconciliation
as a `ReconcileDocuments` task. Only the publisher offers that work.

## Inspect an edition

With the CLI pointed at the server, run

```sh
denden tasks
denden items project/davecarr1024/denden/
denden item project/davecarr1024/denden/documents
denden item project/davecarr1024/denden/documents 1
denden item project/davecarr1024/denden/invariants/atomic-workers 1
denden item project/davecarr1024/denden/outline
denden item project/davecarr1024/denden/pieces/docs/design.md/reviews
```

The first line of an item gives its version. The next gives its source and
revision. Keep the item name and version when using that evidence again.

The documents item holds a single map of paths to complete text from one
commit of `main`. It includes [AGENTS.md](../AGENTS.md), the
[README](../README.md), [project settings](../.denden/project.json) and
Markdown under `docs/`. The design and roadmap and the three top-level
inputs must all be present and nonempty. At most 64 documents and 512 KiB
of text fit. Unsafe paths, unreadable files, excess size or a recognized
credential stop the whole update. The publisher does not copy environment
settings, images, local files or credentials from its GitHub client.

**Each edition is also broken into pieces,** one item for each section, without the
sections below it, and one for each rule under Invariants in the agent guide. A piece is
named after its file and the anchor of its heading. `part-of` links it to the piece above
it, and `refers-to` to each piece that its text links to. `RecordPieces` does this once for
each edition, from Knowledge alone and without a model. Only a piece whose text or links
changed gets a new version, so whatever read an unchanged one is still up to date. The
outline names the version of each piece of the edition, in order. A piece that is gone is
missing there, and keeps its history. A new heading makes a new piece. If somebody else
wrote a version of a piece, the task stops and leaves it. The files on `main` stay the
original.

The atomic worker rule has its own item. The publisher installs the
definition shipped in the program as version one, even when GitHub is
unreachable. A different first version raises a conflict. A review pins the
version selected by the program. Changing a document or adding a newer
version cannot switch that review to a different rule.

## Reconcile a change

1. Propose edits to the reviewed files through the [delivery process](../AGENTS.md#delivery).
   Only the publisher's configured repository and its `main` can supply a new
   edition. A task or pull request cannot choose the source.
2. Find the task named `docs-COMMIT-VERSION` in the task list. Use
   `denden task ID` with that name to inspect attempts, waits and the
   resulting Knowledge ref. The commit is the full observed main SHA and
   the version is the one observed before starting, zero for a missing item.
   If the same commit has a successful version-zero task but no item, the observer checks again
   in case the task just finished. A second miss raises a database consistency
   warning. This check cannot detect loss after every later task. Restore
   tasks and Knowledge together and verify their refs before restarting.
3. Each attempt has two minutes. The worker verifies the pin against main,
   checks the old revision is an ancestor, and reproduces the old value from
   Git. It reads the new files by commit and checks main again before writing.
   The write names the exact version it replaces. A replay adds nothing.
   If the documents are identical, the task records the checked commit and
   returns the existing Knowledge ref. Its source remains the revision that
   supplied those contents. Polls can skip commits. Git retains that history.
4. A failed observation logs `project sync paused`. If an attempt cannot
   reach Git or Knowledge, the scheduler waits 15 minutes before another
   attempt. An outdated pin, unsafe input or conflicting edit stops that
   task. Compare the last item with its recorded source and inspect main.
   Correct missing or unsafe files through review. Preserve independent
   edits for the owner to reconcile.
5. The next observation checks a new main revision or a new Knowledge version
   under a new task name. If the preceding task already recorded the exact
   current version, the observer skips the fetch. Polling the same pair
   again preserves one task and its attempt history.

This records the public documents and a revision. It does not verify their
claims against behavior or describe the active deployment. The
[migration checklist](bootstrap-knowledge.md) covers the other evidence
needed for autonomous development.
