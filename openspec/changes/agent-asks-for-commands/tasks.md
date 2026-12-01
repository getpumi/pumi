<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Pumi Authors
-->
## 1. Schema (ASK-001, ASK-003, ASK-004)

- [ ] 1.1 In `api/proto/pumi/harness/v1alpha1/harness.proto`, add the message `CommandRequest` (`string command = 1`, `string reason = 2`, `string task = 3`), commented as a command that an agent run asks for because its work needs it, in the prefix form of decision 0248, with the reason and the task of the change's `tasks.md` it serves (decision 0357). It is in the harness package so that both the workflow outputs and `VerdictRecorded` in the events package can use it. No field of `Invocation` or `Result` changes, so the pinned adapters are not affected.
- [ ] 1.2 Add `repeated pumi.harness.v1alpha1.CommandRequest command_requests` to `PlanningOutput` (7), `PlanReviewOutput` (4), `RefinementCheckOutput` (5), `SecondOpinion` (2), `RefiningOutput` (3) and `ImplementationOutput` (2) in `api/proto/pumi/workflow/v1alpha1/outputs.proto`, and to `VerdictRecorded` (8) in `api/proto/pumi/events/v1alpha1/gates.proto`, each commented: the commands the run stopped to ask for; an output that lists any is a request, and the rest of the output is only as far as the work got (decision 0357). On `VerdictRecorded`, say that only the output of an agent run sets it.
- [ ] 1.3 In `api/proto/pumi/workflow/v1alpha1/workflow.proto`, add `Trigger.InvocationAsked` and `InvocationAsked asked = 7` to the oneof, commented as in ASK-003.
- [ ] 1.4 In `api/proto/pumi/events/v1alpha1/grants.proto`, add `string model_role = 4` and `string state = 5` to `GrantRequested`: for a request of an agent run that stopped to ask (decision 0357), the run's model role and the state it ran in; both empty for the commands of a planning output (decision 0361). Change the comments of `GrantRequested`, its `invocation` and `commands`, `GrantAllowed` and `GrantRefused` so that they cover both kinds of request; the refusal's reason is told to the agent.
- [ ] 1.5 In `api/policy/pumi.cedarschema`, change only the comment of `requestGrant` to cover an agent's request too. The action, its context and `core.grant-pending` stay.
- [ ] 1.6 Run `make generate` and commit `api/gen`, the JSON Schemas included.

## 2. Tests first

Write these tests and run them to see them fail before the code of task 3 (AGENTS.md, decision 0119). Keep the failing output for the pull request.

- [ ] 2.1 `api/requests_test.go` (`Verifies: ASK-001`): each of the seven messages has the field `command_requests` of `pumi.harness.v1alpha1.CommandRequest`; the JSON Schema that `api.Output` returns for each has the property `commandRequests` with `command`, `reason` and `task`; the output of the scenario of ASK-001 parses into `ImplementationOutput` with protojson.
- [ ] 2.2 `internal/kernel/workflow/workflow_test.go` (`Verifies: ASK-003`): a valid workflow in `testdata/` with a transition on `asked` in a state that starts a harness loads; `testdata/asked-on-check.txtpb` and `testdata/asked-on-wait.txtpb` are refused with an error that names the state and `asked`; a harness state with no transition on `asked` still loads.
- [ ] 2.3 `internal/kernel/asks_test.go`, with the helpers of `plangrants_test.go` (`Verifies: ASK-002, ASK-004, ASK-007, ASK-008, ASK-009, ASK-010, PGR-009, GRT-002`): every scenario of those requirements, including the section text of ASK-002 for implementing and none for a state with no `asked`; `grant.requested` with plan, invocation, model role, state and each command once, before the first decision on `asked`, once across a restart, and no `result` transition; a planner's request keeps the last non-asking planning output's declared paths, commands, plan text and changes, and appends no PGR-003 request; after `grant.allowed`, the rerun and later runs of the role hold the commands after the grant's or PGR-009's commands, with the tool for running commands added, and runs of another role or plan do not; the rerun starts from the asking run's tree, with `## Earlier work` saying it stopped to ask, and from its input tree with no such section when it has no tree; a rerun that succeeds with no tree makes the asking run's tree the plan's tree; after `grant.refused`, `## Refused commands` with the command and the reason for every later run of the role, and a new request when it asks again; a request with a command that is not one simple command, or from a state with no `asked`, fires `failed`, appends nothing, also across a restart, names the command in the next task of the role and in the escalation's question.
- [ ] 2.4 `internal/kernel/firstworkflow/firstworkflow_test.go` (`Verifies: ASK-005`): `planning`, `second-opinion`, `plan-review`, `implementing` and `conformance-audit` each have, on `asked`, `requestGrant` into `<state>-asking` and then `escalate` into their escalated state; each `-asking` state waits and has `grant.allowed` and `grant.refused` to its state by `resume`, each then `escalate` to itself. The same in `internal/kernel/refinement/refinement_test.go` for `check` (escalating to `check-escalated`) and `refining` (escalating to `confirming-escalated`).
- [ ] 2.5 `internal/controlplane/projections/projections_test.go` (`Verifies: ASK-006`): the attempts of a gate do not count a transition that leaves a state entered on `asked`, also when the `-asking` state was entered again by `escalate` before it was left, and still count the gate's other entries; the in-doubt attempts are unchanged by such a rerun.
- [ ] 2.6 `internal/cli/grant_test.go` (`Verifies: ASK-011`): `pumi status` shows an agent's open request with the run, the model role, the state and the words that the agent stopped to ask, shows a refinement plan's open request, and `pumi grant p1 yes` answers the request of an agent run.
- [ ] 2.7 Golden cases in `cmd/pumi` (`Verifies: ASK-004, ASK-005, ASK-007, ASK-008, ASK-009`): add the seeds `first/agent-asks-allowed` (implementing reports, with `reportOutputOf`, an output that asks for a command with a tree; the plan waits in `implementing-asking`; `grantStep` says yes; implementing runs again from that tree with the command in its document and finishes) and `first/agent-asks-refused` (the person says no with a reason; implementing runs again from the tree without the command, with the reason in its task).
- [ ] 2.8 Run the new tests and keep the failing output.

## 3. Code

- [ ] 3.1 `internal/kernel/workflow`: add the trigger `Asked = "asked"`, map it in `triggerOf`, and in `checkTransition` refuse it in a state that does not start a harness, naming the state and the trigger (ASK-003). Do not add it to `checkRequired`. Update the `Load` comment.
- [ ] 3.2 `internal/kernel/project.go` and `run.go`:
  - In `followOutput`, for any agent run, read the output's command requests through the generated message of `doc.OutputMessage` (`protoregistry.GlobalTypes` and an interface with `GetCommandRequests() []*harnessv1alpha1.CommandRequest`), keep them by invocation, and for an output that asks keep none of its planning output, spec or other fields as the plan's (ASK-004).
  - Add `canAsk(state)`: the workflow has a transition on `Asked` declared by the state or a superstate that holds under the project's archive step.
  - In the follower of `invocation.finished`, treat a succeeded agent run whose output asks as a stop: with a tree, set `r.stopped` with a flag that it asked, and do not move `r.head`; with no tree, change neither (ASK-008). When the request cannot be granted (a command that is not `SimpleCommand`, or `!canAsk`), record each such command with its reason for the run's model role (ASK-010). Doing this in the follower keeps it after a restart.
  - In `fireFor`, before `checkCommands`, for the `result` of an asking run: return `Failed` when the request cannot be granted; otherwise append `grant.requested` (plan, invocation, model role, state, each command once with reason and task), caused by the `invocation.finished`, unless `grantAsked` has the invocation, and fire on `Asked` (ASK-004, ASK-010).
  - Follow `grant.allowed` and `grant.refused` of a request with a model role into per-role grants and refusals of the plan, and keep the plan-level `allowed` and `refused` only for requests with no model role (ASK-007, ASK-009, PGR-007).
  - In `prepareAgent`, after `grant` and `planGrants`, add the role's granted commands without repeats and the tool for running commands when missing (ASK-007).
  - Pass to `limitsSection` whether the state can ask and the output message has `command_requests`, and write the paragraph of ASK-002 before the closing words.
  - Make `refusedSection` serve every agent run: for a planning run, the plan's refusals, the not-simple plan commands and the planner's role refusals, with the lead text for planning; for another role, its role refusals with a lead text that says to do the work without them and not to ask for them again.
  - `earlierWorkSection`: say "stopped to ask for commands" for an asked stop.
  - `question`: for `failed` after a request that cannot be granted, name the commands; for `asked`, name the request when `requestGrant` is denied.
- [ ] 3.3 `internal/controlplane/projections`: in `attempts`, keep for each plan whether its last fired transition entered a state on `asked` (or re-entered that state), and do not count the next transition that leaves it (ASK-006). Add the constant `Asked`.
- [ ] 3.4 `internal/kernel/firstworkflow/workflow.txtpb` and `internal/kernel/refinement/workflow.txtpb`: add the transitions on `asked` and the `-asking` states of ASK-005, with comments that cite decision 0357, and update the file's header comment. Do not change the task texts: the kernel's section tells every agent how to ask.
- [ ] 3.5 `internal/cli`: keep the model role, state and invocation of each grant request in `readPlans`; in `writeGrantRequests`, show the request of a refinement plan too, and for an agent's request name the run, the role and the state and say that the agent stopped to ask; change the error of a no without a reason to say that the agent is told the reason.
- [ ] 3.6 Update the comments that say only a planning output asks for commands, such as `kernel.Config.Grants`, `planRun.allowed` and `grantRequests`.

## 4. Existing tests

- [ ] 4.1 Run `go test ./internal/kernel/firstworkflow -run TestTheGraphIsCurrent -update` and read the diff of `testdata/workflow.dot`: only the new states and transitions.
- [ ] 4.2 Run `go test ./cmd/pumi -run TestGoldenCases -update`: the section of every agent run in the first workflow now says how to ask, and the cedarschema comment may change the digest. Read the diff of a few cases to see that nothing else changed.
- [ ] 4.3 Fix the other tests that the new trigger, states, fields and section text change.

## 5. Checks

- [ ] 5.1 Run `make build`, `make test`, `make lint`, `make imports`, `make spdx` and `make buf AGAINST=HEAD` (the workspace's `.git` has one commit and no `origin/main`).

## 6. After the run, by hand (ASK-012)

- [ ] 6.1 The build thread adds to `.pumi/workflows/build/workflow.txtpb` the transitions on `asked` of `planning`, `plan-review` and `implementing`, and the states `planning-asking`, `plan-review-asking` and `implementing-asking`, as in ASK-005.
- [ ] 6.2 In the same commit, the build thread adds a test in `cmd/pumi/own_config_test.go` that loads the own build workflow and checks it against ASK-012 (`Verifies: ASK-012`).
- [ ] 6.3 The build thread records the design decisions of this change in getpumi/design: the request in each agent output, the trigger `asked` and the `-asking` states, the grant to the role for the rest of the plan with the tool for running commands, no attempt for a stop to ask, and the simple command rule for a requested command.
