<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Pumi Authors
-->
## 1. Schema (PGR-001, PGR-003 to PGR-005, PGR-009)

- [ ] 1.1 In `api/proto/pumi/workflow/v1alpha1/outputs.proto`, add `PlanningOutput.Command` (`string command = 1`, `string reason = 2`, `string task = 3`) and `repeated Command commands = 6`, commented as the commands the plan's work needs beyond the project's checks, in the prefix form of decision 0248, each with its reason and the task of `tasks.md` that uses it (decision 0356).
- [ ] 1.2 In `api/proto/pumi/workflow/v1alpha1/workflow.proto`, add `bool plan_grants = 12` to `Invoke`: the kernel gives the agent run the project's check commands and the plan's commands in place of its grant's commands (PGR-009). Only a state that starts a harness may set it; make the loader in `internal/kernel/workflow` refuse it elsewhere, as it does for `narratives`.
- [ ] 1.3 Add `api/proto/pumi/events/v1alpha1/grants.proto` with `GrantRequested` (`plan`, `invocation`, `repeated GrantRequested.Command commands`, its own message with `command`, `reason` and `task`, so that the events package does not import the workflow package), `GrantAllowed` and `GrantRefused` (each `plan`, `request` = the id of the `grant.requested` event, `person`, `reason`). Register `dev.getpumi.grant.requested`, `dev.getpumi.grant.allowed` and `dev.getpumi.grant.refused` in `api/events/events.go` (constants and `dataOf`) and update the tests that count or list the event types.
- [ ] 1.4 In `api/proto/pumi/facts/v1alpha1/workflow.proto`, add the fact `GrantPending` (`grant.pending`, `Long`, producer `grant.requested`, `SOURCE_MACHINE`, keys `plan` and `invocation`).
- [ ] 1.5 In `api/policy/pumi.cedarschema`, add the action `requestGrant` with the context `{ grantPending: Long }`; in `api/policy/core.cedar`, add `requestGrant` to `core.workflow-actions` and a forbid `core.grant-pending` unless `context.grantPending > 0`, as `core.questions-open` does for `ask`; add cases for both to `api/policy/core.tests.json`.
- [ ] 1.6 Run `make generate` and commit `api/gen`, including the JSON Schemas.

## 2. Tests first

- [ ] 2.1 `internal/kernel/commands_test.go` (`Verifies: PGR-002, GRT-007`): table tests of `CommandWithin` (the GRT-007 cases, moved from `cmd/pumi/grants_test.go` only if they test the moved function directly) and of `PlanCommandWithin` with the scenarios of PGR-002, including `;`, `&&`, `|`, `$(`, a backquote and a newline after `go test`.
- [ ] 2.2 `internal/kernel/plangrants_test.go` with `firstWorkflowKernel` (`Verifies: PGR-001, PGR-003, PGR-007, PGR-008, PGR-009, GRT-002, LIM-002`): the planning output section lists commands, reasons and tasks, "no reason given"/"no task named" and the no-commands line; `grant.requested` is appended once, before the result's decision, only with the commands beyond the ceiling and not allowed for the plan, also across a restart; a command allowed for p1 is not asked again for p1 but is for p2; after `grant.refused` the next planning task holds `## Refused commands` with the command and reason; implementing gets exactly the check commands then the plan's commands without repeats, includes a person-allowed command, leaves out an unanswered or refused one, keeps the role's write paths, tools and network, and its retry gets the same; planning and plan review keep their role's grant.
- [ ] 2.3 `internal/kernel/firstworkflow/firstworkflow_test.go` (`Verifies: PGR-001, PGR-004, PGR-010`): `plan.md` asks for the commands with reason and task; `review-plan.md` tells the reviewer to fail a command with no reason, one no task uses and one broader than needed; planning's result transitions start with `requestGrant` into `granting`; `granting` goes on by `grant.allowed` (ask, then advance, then escalate) and back to planning by `grant.refused` (resume, then escalate); implementing sets `plan_grants`.
- [ ] 2.4 `internal/controlplane/projections/projections_test.go` (`Verifies: PGR-004`): `grant.pending` is the request's count, 0 once a `grant.allowed` or `grant.refused` names the request, 0 for an invocation with no request and for a plan with none, and missing for an unknown plan. `api/policy/policy_test.go` or the Cedar tests: `requestGrant` is allowed for the kernel only with `grantPending > 0`.
- [ ] 2.5 `internal/controlplane` permission test (`Verifies: PGR-005`): a `grant.allowed` or `grant.refused` appended by the kernel or a runner is refused with permission denied; one from a person is appended with its `decision.made`.
- [ ] 2.6 `internal/cli/grant_test.go` (`Verifies: PGR-005, PGR-006`): `pumi grant p1 yes` and `pumi grant p1 no <reason>` append the events naming the plan, the last open request, the person and the reason; `no` without a reason and a plan with no open request fail and append nothing; `pumi status` shows the open request's commands, reasons and tasks and the two answers, and shows nothing once it is answered.
- [ ] 2.7 Golden cases in `cmd/pumi` (`Verifies: PGR-003, PGR-004, PGR-007, PGR-008`): add a seed step that answers a grant request and the cases `grant-allowed` (planning lists a command beyond the ceiling, the plan waits in `granting`, the person says yes, the plan goes through the spec gate and plan review to implementing, whose document holds the command) and `grant-refused` (the person says no, planning runs again with the refusal in its task). The golden cases have no grants; give their Base a ceiling for these two cases only if the seeds need one.
- [ ] 2.8 Update `TestRunTellsTheAgentTheCapabilitiesOfTheConfiguration` in `cmd/pumi/project_test.go` (`Verifies: LIM-002, GRT-002`) to check the planning run's grant and the implementing run's check commands plus plan commands.
- [ ] 2.9 Run the new tests and keep the failing output for the pull request.

## 3. Code

- [ ] 3.1 Add `internal/kernel/commands.go` with the exported `CommandWithin(command string, ceiling []string) bool` (the prefix rule of GRT-007, moved from `cmd/pumi/grants.go` with `splitCommand` and `isAssignment`) and `PlanCommandWithin`, which also refuses `;`, `&`, `|`, `$(`, a backquote, `\n` and `\r`. Make `cmd/pumi/grants.go` call `kernel.CommandWithin`; its behavior does not change.
- [ ] 3.2 In `internal/kernel/project.go` and `run.go`: keep the commands of the last planning output in `followOutput`; follow `grant.requested` (by request id and by invocation, so that a restart does not append it again), `grant.allowed` (the request's commands join the plan's allowed set) and `grant.refused` (the commands and reason join the plan's refusals); in `fireFor`, before `fire` for the `result` trigger of a planning invocation of a plan that is not a refinement plan, append `grant.requested` caused by the `invocation.finished` when any command is beyond the ceiling (`Base`'s commands) and not allowed; add the commands to `planningOutputSection`; add `refusedSection` to planning tasks when the plan has refusals; in `request`, for `plan_grants`, replace the grant's commands as PGR-009 says.
- [ ] 3.3 In `internal/controlplane/projections`, add the projection `grantPending` and register it in `All`. In `internal/controlplane/permission.go`, map both person events to the `approve` permission and take the plan from their data in `keysOf`.
- [ ] 3.4 In `internal/kernel/firstworkflow`: add the state `granting` and the transitions of 2.3 to `workflow.txtpb`, with comments that cite decision 0356; set `plan_grants: true` on implementing; add the command list to `plan.md` and the three rules to `review-plan.md`.
- [ ] 3.5 In `internal/cli`: add `pumi grant <plan> yes [reason]` and `pumi grant <plan> no <reason>` to the commands and the usage text, read the grant events in `readPlans`, and write the open requests in `status`.
- [ ] 3.6 Update the comments that say the implementer's grant is fixed, such as `kernel.Config.Grants` and `grant`.

## 4. Existing tests

- [ ] 4.1 Run `go test ./cmd/pumi -run TestGoldenCases -update`: the core policies changed and planning's result decides `requestGrant` first, so every case's log changes. Read the diff of a few cases to see that only the digest and the new denied `requestGrant` decisions changed.
- [ ] 4.2 Fix the other tests that the new state, transitions, fact, action and event types change, such as the schema and catalog tests of `internal/controlplane` and `api/facts`.

## 5. Checks

- [ ] 5.1 Run `make build`, `make test`, `make lint`, `make imports`, `make spdx`, `make cedar`, and `make buf AGAINST=HEAD` (the workspace's `.git` has one commit, the input tree, and no `origin/main`).

## 6. After the run, by hand (PGR-011, GRT-012)

- [ ] 6.1 The build thread adds to `.pumi/workflows/build/workflow.txtpb` the state `granting` and the planning transitions of PGR-004, PGR-007 and PGR-008 (in this workflow, `grant.allowed` goes to `planning-escalated` by `ask` when questions are open, as planning's result does, and else to `spec` by `advance`), sets `plan_grants: true` on implementing, and adds the command list and the three rules to `plan.md` and `review-plan.md` beside it.
- [ ] 6.2 The build thread removes `make generate`, `make buf`, `make cedar`, `go test`, `go build`, `go vet` and `gofmt` from the grant of `implementer` in `.pumi/pumi.txtpb`.
- [ ] 6.3 In the same commit, the build thread updates `TestTheOwnImplementerGrant` (`Verifies: GRT-012`) and adds a test that loads the own build workflow and checks it against PGR-011 (`Verifies: PGR-011`).
