<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## 1. Schema (WRN-001, WRN-002, WRN-010, WRN-011)

- [x] 1.1 In `api/proto/pumi/policy/v1alpha1/policy.proto`, add the enum `Response` (`RESPONSE_UNSPECIFIED`, which enforces, `RESPONSE_ENFORCE`, `RESPONSE_WARN`) and the fields `response` (4) and `approval_required` (5) to `GateSettings`.
- [x] 1.2 In `api/proto/pumi/events/v1alpha1/gates.proto`, add `plan` (5) and `decision` (6) to `WarningRaised`; in `plans.proto`, add `action` (7) and `plan` (8) to `DecisionMade`. Run `make generate`.
- [x] 1.3 In `api/events/append.go`, let the control plane append `warning.raised` beside a gate-role runner.

## 2. Cedar (WRN-002, WRN-003, WRN-005, WRN-006, WRN-008, WRN-009)

- [x] 2.1 In `api/policy/pumi.cedarschema`, add `response: String`, `approvalRequired: Bool` and `approvedBy: Set<String>` to the context of every settable gate (not confirmation), and `approvalRequired: Bool` and the optional `approvedBy?: Set<String>` to retry. Add `response` and `approvalRequired` to `policy.Settings()`, and add `policy.SettableGates()`, the gates of `policy.Gates()` but confirmation.
- [x] 2.2 In `api/policy/public/gates.cedar`, add `gate.warn` (a permit, annotated `@response("warn")`, for every settable gate when the response is warn and the open warnings are under the cap), `gate.override` (a permit for each settable gate that has no override permit yet, when the overrides hold its name), `gate.approval` (a forbid for every settable gate when approval is required, approvedBy is empty and the overrides do not hold its name) and `gate.approval.retry` (a forbid of retry when approval is required and the tree has no approval). Bump the set's version to 0.2.0, give the profile `default` the response warn for `budgets` and approval required for `mergeApproval`, and no response or approval for every other gate (design.md, q5), and add cases to `gates.tests.json`; add the new attributes to every case of `gates.tests.json`, `core.tests.json` and `testdata/*.tests.json`.

## 3. Profiles (WRN-001, WRN-007)

- [x] 3.1 In `internal/controlplane/config.go`, add `Responses map[string]string` and `ApprovalRequired map[string]bool` to `Settings`, and put `response` (enforce when the gate has none) and `approvalRequired` into the values of each decision; retry reads those of the gate it retries, and in-doubt has none.
- [x] 3.2 In `internal/controlplane/policysets`, turn a profile's responses and approvals into those settings, and refuse a profile that gives the confirmation gate a response or an approval, naming the gate.

## 4. Warnings in the control plane (WRN-002, WRN-003, WRN-009, WRN-011)

- [x] 4.1 Record on `Decision` whether it was allowed only by policies annotated `@response("warn")`. When a gate decision is such, `Decide` appends the `decision.made` and a `warning.raised` (gate, plan, tree, project, decision and a message that names the gate and the tree) in one append at the head it decided at, and decides again when the head moved, so the cap holds.
- [x] 4.2 Record the action and the plan in every `decision.made`.

## 5. Approval in the workflows (WRN-006, WRN-012, WRN-013)

- [x] 5.1 In `internal/kernel/firstworkflow/workflow.txtpb`, give each escalated state of a settable gate the trigger `dev.getpumi.approval.recorded`, decided by the gate to the state that its override goes to, and then escalate; do the same for the refinement check's escalated state in `internal/kernel/refinement/workflow.txtpb`.
- [x] 5.2 In `internal/kernel/run.go`, keep the determining policies of each decision, also of one read back from the log, and name them for each denied action in the escalation's question.

## 6. Commands (WRN-004, WRN-010, WRN-013)

- [x] 6.1 Add `pumi warnings`, `pumi review <warning>`, `pumi override <plan> <gate> <reason>...` and `pumi approve <plan>` to `internal/cli`, with their usage lines, and their refusals.

## 7. Tests and checks

- [x] 7.1 Tests with `Verifies:` lines for WRN-001 to WRN-013 in `internal/controlplane`, `internal/controlplane/policysets`, `internal/kernel`, `internal/cli` and `cmd/pumi`, with golden cases for a warned spec gate and for plan review waiting for approval; `go test ./cmd/pumi -run TestGoldenCases -update` writes the cases again.
- [x] 7.2 Run `make build`, `make test`, `make lint`, `make imports`, `make spdx`, `make cedar` and `make buf`.
