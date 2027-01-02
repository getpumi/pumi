<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## 1. Tests of the definition of done (PRS-001 to PRS-005)

- [x] 1.1 In `api/workflow_test.go`, `TestWaitCarriesOnlyTasksForAPerson` and the field list of `PlanningOutput` with `tasks_for_a_person` (PRS-001).
- [x] 1.2 In `internal/kernel/persontasks_test.go`, the tests of the wait, the person's tree, an answer to another escalation, a restart and a wait kept after a denied resume (PRS-002 to PRS-004).
- [x] 1.3 In `internal/kernel/firstworkflow/firstworkflow_test.go`, the walk of a plan with tasks for a person (PRS-001).
- [x] 1.4 In `internal/cli/answer_test.go` and `cmd/pumi/trees_test.go`, the answer with a tree and its refusal, and the changes read from git (PRS-003).
- [x] 1.5 In `cmd/pumi-checks/main_test.go`, a person's change and a person's deletion are neither protected nor outside (PRS-005).

## 2. The code

- [x] 2.1 The schema: `Wait.tasks_for_a_person`, `PlanningOutput.tasks_for_a_person`, `EscalationResolved.tree` and `tree_changes`, `ProjectChecks.person_changes`; `make generate`.
- [x] 2.2 The state `tasks-for-a-person` in `internal/kernel/firstworkflow/workflow.txtpb` and `.pumi/workflows/full/workflow.txtpb`, and the planning task texts of both.
- [x] 2.3 The kernel, the CLI, the wiring of `cmd/pumi` and the check program.
- [x] 2.4 The golden cases with `-update`.

## 3. Checks

- [x] 3.1 Run `make build`, `make test`, `make lint`, `make imports`, `make spdx` and `make buf`.
