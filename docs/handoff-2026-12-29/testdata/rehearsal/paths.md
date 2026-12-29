# Denden path classifications

The [offline check](README.md#classify-the-handoff-patches) compared each full tree, including its underlying PR, with 21e7cfd. A person is the development coordinator. Only the owner can decide the owner rows. No approval was issued.

| Tree | Path | Minimum step | Denden's reason |
| --- | --- | --- | --- |
| denden | docs/design.md | stronger model | a mistake in it could pass unseen, or last |
| denden | docs/roadmap.md | stronger model | a mistake in it could pass unseen, or last |
| denden | docs/watching.md | rule |
| denden-approvals | .denden/project.json | owner | it says who has to approve what |
| denden-approvals | AGENTS.md | person | it holds the rules of approval, or what enforces them |
| denden-approvals | docs/decisions.md | owner | it holds what the owner has decided |
| denden-approvals | docs/roadmap.md | stronger model | a mistake in it could pass unseen, or last |
| denden-findings | .denden/project.json | owner | it says who has to approve what |
| denden-findings | AGENTS.md | person | it holds the rules of approval, or what enforces them |
| denden-findings | docs/decisions.md | owner | it holds what the owner has decided |
| denden-findings | docs/roadmap.md | stronger model | a mistake in it could pass unseen, or last |
| denden-findings | internal/decision/decision_test.go | person | it holds the rules of approval, or what enforces them |
| denden-findings | internal/publish/owner_test.go | person | it holds the rules of approval, or what enforces them |
| denden-routing | docs/design.md | stronger model | a mistake in it could pass unseen, or last |
| denden-routing | docs/roadmap.md | stronger model | a mistake in it could pass unseen, or last |
| denden-routing | internal/scheduler/routing.go | person | it holds a limit on spending |
| denden-routing | internal/scheduler/routing_integration_test.go | person | it holds a limit on spending |
| denden-guard | docs/design.md | stronger model | a mistake in it could pass unseen, or last |
| denden-guard | docs/roadmap.md | stronger model | a mistake in it could pass unseen, or last |
| denden-guard | gen/denden/change/v1/change.pb.go | stronger model | a mistake in it could pass unseen, or last |
| denden-guard | gen/denden/change/v1/changev1connect/change.connect.go | stronger model | a mistake in it could pass unseen, or last |
| denden-guard | gen/denden/decision/v1/approve.pb.go | stronger model | a mistake in it could pass unseen, or last |
| denden-guard | gen/denden/decision/v1/decisionv1connect/approve.connect.go | stronger model | a mistake in it could pass unseen, or last |
| denden-guard | internal/contract/contract.go | person | it holds the rules of approval, or what enforces them |
| denden-guard | internal/contract/contract_test.go | person | it holds the rules of approval, or what enforces them |
| denden-guard | internal/contract/published-contracts.txt | person | it holds the rules of approval, or what enforces them |
| denden-guard | internal/decision/approve.go | person | it holds the rules of approval, or what enforces them |
| denden-guard | internal/decision/decision_test.go | person | it holds the rules of approval, or what enforces them |
| denden-guard | internal/develop/develop.go | rule | |
| denden-guard | internal/develop/develop_test.go | rule | |
| denden-guard | internal/develop/owner_test.go | rule | |
| denden-guard | internal/pages/passkey_integration_test.go | rule | |
| denden-guard | internal/postgres/migrate_test.go | person | it holds a limit on spending |
| denden-guard | internal/postgres/migrations/0009_open_questions.sql | person | it holds a limit on spending |
| denden-guard | internal/publish/owner.go | person | it holds the rules of approval, or what enforces them |
| denden-guard | internal/publish/owner_test.go | person | it holds the rules of approval, or what enforces them |
| denden-guard | internal/push/push_integration_test.go | person | it holds logins, secrets, or what confines a program |
| denden-guard | internal/scheduler/open_integration_test.go | person | it holds a limit on spending |
| denden-guard | internal/scheduler/store.go | person | it holds a limit on spending |
| denden-guard | internal/task/apply.go | person | it holds a limit on spending |
| denden-guard | internal/task/tree.go | person | it holds a limit on spending |
| denden-guard | internal/testkit/passkeytest/question.go | person | no policy names it |
| denden-guard | proto/denden/change/v1/change.proto | stronger model | a mistake in it could pass unseen, or last |
| denden-guard | proto/denden/decision/v1/approve.proto | stronger model | a mistake in it could pass unseen, or last |
| combined | .denden/project.json | owner | it says who has to approve what |
| combined | AGENTS.md | person | it holds the rules of approval, or what enforces them |
| combined | docs/decisions.md | owner | it holds what the owner has decided |
| combined | docs/design.md | stronger model | a mistake in it could pass unseen, or last |
| combined | docs/roadmap.md | stronger model | a mistake in it could pass unseen, or last |
| combined | docs/watching.md | rule | |
| combined | gen/denden/change/v1/change.pb.go | stronger model | a mistake in it could pass unseen, or last |
| combined | gen/denden/change/v1/changev1connect/change.connect.go | stronger model | a mistake in it could pass unseen, or last |
| combined | gen/denden/decision/v1/approve.pb.go | stronger model | a mistake in it could pass unseen, or last |
| combined | gen/denden/decision/v1/decisionv1connect/approve.connect.go | stronger model | a mistake in it could pass unseen, or last |
| combined | internal/contract/contract.go | person | it holds the rules of approval, or what enforces them |
| combined | internal/contract/contract_test.go | person | it holds the rules of approval, or what enforces them |
| combined | internal/contract/published-contracts.txt | person | it holds the rules of approval, or what enforces them |
| combined | internal/decision/approve.go | person | it holds the rules of approval, or what enforces them |
| combined | internal/decision/decision_test.go | person | it holds the rules of approval, or what enforces them |
| combined | internal/develop/develop.go | rule | |
| combined | internal/develop/develop_test.go | rule | |
| combined | internal/develop/owner_test.go | rule | |
| combined | internal/pages/passkey_integration_test.go | rule | |
| combined | internal/postgres/migrate_test.go | person | it holds a limit on spending |
| combined | internal/postgres/migrations/0009_open_questions.sql | person | it holds a limit on spending |
| combined | internal/publish/owner.go | person | it holds the rules of approval, or what enforces them |
| combined | internal/publish/owner_test.go | person | it holds the rules of approval, or what enforces them |
| combined | internal/push/push_integration_test.go | person | it holds logins, secrets, or what confines a program |
| combined | internal/scheduler/open_integration_test.go | person | it holds a limit on spending |
| combined | internal/scheduler/routing.go | person | it holds a limit on spending |
| combined | internal/scheduler/routing_integration_test.go | person | it holds a limit on spending |
| combined | internal/scheduler/store.go | person | it holds a limit on spending |
| combined | internal/task/apply.go | person | it holds a limit on spending |
| combined | internal/task/tree.go | person | it holds a limit on spending |
| combined | internal/testkit/passkeytest/question.go | person | no policy names it |
| combined | proto/denden/change/v1/change.proto | stronger model | a mistake in it could pass unseen, or last |
| combined | proto/denden/decision/v1/approve.proto | stronger model | a mistake in it could pass unseen, or last |
