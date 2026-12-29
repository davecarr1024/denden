# Denden recovery rehearsal

Use a separate local checkout of davecarr1024/denden at 21e7cfd10ac0aeef11e28aa7777737b0cb50a3ba, with its parent available. Run this from the rehearsal directory with Docker, Git, Python 3, Bash and Go 1.26 on PATH.

```sh
bash run.sh /path/to/denden-checkout
```

The test uses a Go overlay and the repository's own GitHub test server. It copies the two real commits to the temporary server and runs the scheduler, publisher's document worker and Knowledge service locally. It creates a disposable PostgreSQL 17 container on a random loopback port. The database dump stays in memory and the restored database is empty before import. No model calls or live GitHub changes are involved.

The first sync reads 34f9dd9. A restarted service checks the restored documents, invariant, task history and duplicate suppression. A fresh publisher worker sees 21e7cfd, updates the roadmap as part of a complete second edition and leaves the original version readable. The test compares both editions against their Git blobs.

This checks database recovery and resumed synchronization. It does not exercise hosted deployment, the production backup schedule, external backup storage, live credentials, owner signatures or self-directed planning.

## Review after recovery

The test installs a conflicting version 2 of the atomic worker rule only in the restored database. Denden runs two ReviewChange requests through its scheduler. For both, the assertions inspect the rule supplied to the reviewer, the task that read it and the recorded report. They check the reference to version 1, the exact Git revisions and a quotation from the changed file.

| Request | Scripted verdict | Required result |
| --- | --- | --- |
| Roadmap update from 34f9dd9 to 21e7cfd | Pass | No findings |
| Temporary commit adding a comment that describes a worker retrying a whole workflow | Fail | One blocking finding citing the restored rule at version 1 |

The synthetic comment describes the behavior without implementing it. The model responses are fixtures. Denden prepares the changes, reads the rule, validates the reports and assigns the blocking rank. This test checks how it uses evidence and cannot substitute for independent model review.

## Classify the handoff patches

From this directory run the following command with Git, Python 3, Bash and Go on PATH. Use a clean checkout of 21e7cfd that also has Git objects for afdf59c (#146) and 2d9754b (#145). Keep the bundled bootstrap-patches directory beside this directory.

```sh
bash classify.sh /path/to/denden-checkout
```

This separate offline check reconstructs each patch in a temporary index, verifies its tree ID, and calls Denden's approval.Parse and Standards.ForFile on every changed path against the trusted base. It writes Git objects without changing the checked-out branch or its index. The two trees based on #145 each include that pull request's original changes. The test never runs candidate code. It reads no live tasks and grants no approval. The output describes path rules only. Content, reviews, signature requirements and landing checks still apply.

## One open owner question per commit

Run this check separately. It **fails on 21e7cfd** at the assertion that exactly one question is open. It **passes with denden-guard.patch** applied to that base.

```sh
bash run.sh /path/to/denden-checkout approvals
```

A GitHub stand-in hosts a change requiring the owner. Two rounds use the same commit and independent task roots. Each runs two scripted reviews and the publisher constructs a question for that root. The test transports both complete inputs to a fresh database, where two schedulers each claim a development task and submit an approval child concurrently. Each scheduler reads the other's result and retries the accepted submissions. Replaying the same child returns the same ID. Both alpha/approve and beta/approve were ready for a person at once. The real For you handler returned both links. A simulated passkey response signed for alpha was rejected for beta and both links remained. The same response was accepted for alpha and only beta remained. The failing assertion uses the initial count before answers. No landing was attempted. This isolates submission from the development worker's normal orchestration. It does not establish that the live Den sent duplicate alerts.

On the guard branch the competing submission returns FailedPrecondition with “open question” and leaves no task. Replaying the accepted submission returns the same ID after switching servers. A fresh scheduler rejects an answer signed for the other request. A changed finding on the same head still cannot open another question. Once the owner defers the original, the second question can open. The test checks the For you links at each step. The patch also tests unrelated heads and repositories, cancellation and the normal deferred workflow. Use a stopped upgrade with preflight because older writers omit the new key.

## Verify a restored owner answer

```sh
bash run.sh /path/to/denden-checkout signed-restore
```

This passing test uses a simulated passkey and a question from the publisher after two scripted reviews. A development task in a disposable database asks the question and the scheduler records the signed yes. The test closes that pool, dumps the database, restores into another empty database and retrieves the task through a fresh scheduler. After closing the second pool it compares the complete task with the original. It independently checks the expected task ID, contract, version, human status, success, affirmative choice, original project owner and patch subject before calling Denden's signature checker.

Three controls exercise different checks. An altered brief fails signature verification. A different test key signing its own replacement question passes signature verification in isolation but fails the comparison with the trusted project. A deferred answer does not count as approval.

The test keeps the original fixture settings and patch outside the backup. It checks a stored answer only. It does not reconstruct the review history, give landing permission, use a real owner key, fetch a remote backup or verify on another machine.

## Check the combined changes

Run `bash combine.sh /path/to/denden-checkout` with the three Git revisions listed in the patch classification instructions above. It builds tree `23916ccb9c4915f841fee3174f952d91d9acec44` in a temporary index. The verification tree contains both underlying pull requests and the five sets of edits. The script checks the exact intermediate tree before applying integration.patch, which includes the findings tests at their new locations and reconciles the roadmap. Do not apply the original findings patch a second time. The script writes no working files or refs in Denden. The combined tree includes #145’s owner configuration, so keep it for testing only. Do not deploy it as a shortcut around delivery checks.

## Rehearse the stopped upgrade

Use the clean trusted checkout and a separate checkout at the same revision with only denden-guard.patch applied. From the rehearsal directory run

```sh
bash upgrade.sh /path/to/denden-baseline /path/to/denden-guard
```

This builds separate race-enabled scheduler test binaries. The original uses Denden schema 8 and version 1 of Approve. PostgreSQL 17 hosts the original database and three restored copies. Each copy receives migration 9 and then the new scheduler checks its unfinished work.

| Original work | Expected preflight on the copy |
| --- | --- |
| A worker has a pending approval child | Block on job/approve. The new scheduler marks this old question stalled. |
| The owner declined and the parent is still running | Block on job because its worker can repeat the old submission. |
| The parent has finished | Allow the upgrade. The declined and cancelled tasks remain readable. |

Every phase compares the original and restored histories using deterministic protobuf serialization. The test uses a study task as the worker parent so it can isolate approval compatibility from other contract changes. This exercises local scheduler preflight and migration. It does not run a live rollout or test simultaneous old and new writers.
