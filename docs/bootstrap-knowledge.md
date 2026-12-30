# What Den Needs To Know

See [document sync](knowledge-sync.md) for what is implemented.
This is the migration checklist for [the bootstrap proof](roadmap.md#the-goal).
A copy of a file proves only that it could be read. For each row, check whether
a fresh worker can find the right version, apply it, show its evidence and
recover after a restart without asking a development session.

| What | Authority during migration | Recovery test |
| --- | --- | --- |
| Development rules | Reviewed AGENTS.md, approved cross-project guide and coding standards | Explain the rules for one real change, including conflicts and exceptions. Flag unavailable guidance. |
| Invariants | Approved definitions and the versions each review used | Show the rule, evidence and verdict for a delivered change and for a counterexample. |
| Configuration | Reviewed project settings and effective non-secret deployment settings | Reproduce path permissions, ceilings, contracts and landing gates. Record only the role of a credential. |
| Intent and decisions | Owner decisions, proposal tasks and approved plan | Explain why work began or stopped, and distinguish a proposal from an approval. |
| Project state | Git commits, deployments, task trees, checks and reviews | Reconstruct the running revision, unfinished work, waits, costs and the next safe action. Link to live records so an obsolete snapshot never grants a lease or approval. |
| Design and operations | Reviewed README, design, hosting guide, related documents and runbooks | Trace a behavior to its implementation and reproduce the documented check on the recorded version. |
| History | Past changes, incidents, interventions and retrospectives | Repeat the historical comparison from its pinned revisions, including unsuccessful requests. |

## Recover A Decision

Test the [proposed boundaries](v2.md#who-owns-what) with one request that
has a finished review, a waiting decision and an interrupted paid attempt
in its history. Begin in isolation with external effects disabled.

1. Recover the original intent, pinned logical steps, selected offers,
   review evidence, policy sources, attempts and outstanding commitments.
   Reproduce the choice **as of then**. Report missing readings as unknown.
2. Remove every warm session. With a newer rule or a revoked key, compute
   what is allowed **now**. The historical choice should still be
   explainable. An obsolete offer, approval or lease must not authorize
   the next step. A missing final usage report must not free a reservation.
3. Compare with the authoritative records, including any effect that
   might have happened after the backup. Show what can safely resume,
   what needs fresh evidence and what remains stopped. Repeat recovery.
   Require the same accounting and no duplicate effect or question.

Keep the source of each answer clear. Knowledge can recover a rule or
observation. The task store, accounting records and current authority
decide whether action is possible. A successful document import alone
proves none of this.

## Reconcile A Change

1. Pin a project, a trusted revision and the versions of the rules, decisions
   and documents that the work uses. Keep the source and revision of each.
   A proposed change cannot select the rules for its own review.
2. Find affected claims when code, a decision or a document changes. Compare
   each with its evidence. Report missing sources, deletions, conflicts and
   unknowns. Equality of bytes alone cannot verify a behavioral claim.
3. Propose related edits together. Use the usual permissions, checks and
   reviews. If the base moves or a concurrent edit changes the Knowledge
   version, reconcile again. Preserve the last accepted state on failure.
4. After landing, record the accepted versions and their links. Repeating the
   same work should add nothing. Recheck dependent claims and leave an open
   task for anything still unresolved. Test by changing a rule, restarting
   between steps, then trying the same update again.

Move authority one subject at a time. Until an approved transition, keep
reviewed files authoritative for file-backed rules. Rules and settings are
[state of the project](v2.md#who-owns-what) and stay with those files. Keep private
records scoped to the project and out of public review material. Secrets
remain in their dedicated stores.
