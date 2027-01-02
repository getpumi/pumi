<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## Purpose

An agent that finds it needs a command it was not given stops and asks for it, saying why and for which task. A person answers. A yes lets the work go on from where it stopped, with the command for the rest of the plan; a no lets the work go on without it, with the person's reason.

Agreed by 215039+WalkingDisaster@users.noreply.github.com on 2026-12-01.

## ADDED Requirements

### Requirement: [ASK-001] An agent's output can ask for commands
The message `pumi.harness.v1alpha1.CommandRequest` SHALL hold a command in the prefix form of decision 0248, the reason the work needs it and the task it serves. The agent output messages `PlanningOutput`, `SecondOpinion`, `PlanReviewOutput`, `ImplementationOutput`, `RefinementCheckOutput`, `RefiningOutput` and `VerdictRecorded` SHALL each have the field `command_requests` of them. An output that lists one or more asks for them: its run stopped to ask (decision 0357).

#### Scenario: An implementer's output that asks
- **WHEN** an implementing run completes with the output `{"summary": "", "commandRequests": [{"command": "make license", "reason": "the change adds a module", "task": "3.1"}]}`
- **THEN** the runner parses the output into `ImplementationOutput`, the invocation succeeds, and the output holds one command request of `make license` with that reason and the task `3.1`

#### Scenario: The output schemas
- **WHEN** the runner gives an adapter the output schema of any of the seven messages
- **THEN** its JSON Schema has the property `commandRequests`, whose items have `command`, `reason` and `task`

#### Scenario: An output that does not ask
- **WHEN** an agent run's output lists no command requests
- **THEN** it is not a request, and the kernel handles its result as before this change

### Requirement: [ASK-002] The agent is told how to ask
For an agent run whose state has a transition on `asked` (ASK-003) and whose output message has `command_requests`, the section `## What this run may do` SHALL say, before its closing words (LIM-004), that when the work needs a command that the section does not list, the agent stops and lists each such command in `commandRequests` with its reason and task, and that a person answers. The section of any other agent run SHALL say nothing about asking.

#### Scenario: An implementing run
- **WHEN** the kernel requests implementing in the first workflow
- **THEN** the section `## What this run may do` of its task names `commandRequests`, says to give each command with its reason and the task it serves, says that a person answers, and still ends with the closing words of LIM-004

#### Scenario: A state that cannot ask
- **WHEN** the kernel requests an agent run of a state that has no transition on `asked`
- **THEN** its section does not name `commandRequests`

### Requirement: [ASK-003] The workflow has the trigger asked
The workflow schema SHALL have the trigger `asked`, which fires instead of `result` on the `invocation.finished` of the agent run that the state started when the run succeeded and its output asks for commands (ASK-004). The loader SHALL accept it only in a state that starts a harness and refuse it in any other state with an error that names the state. A state that starts a harness need not declare it.

#### Scenario: A state that starts a harness
- **WHEN** a workflow's implementing state, which starts a harness, has a transition on `asked`
- **THEN** the loader accepts the workflow

#### Scenario: A state that starts a check
- **WHEN** a state that starts a check has a transition on `asked`
- **THEN** the loader refuses the workflow with an error that names the state and the trigger `asked`

#### Scenario: A state that waits
- **WHEN** a wait state has a transition on `asked`
- **THEN** the loader refuses the workflow with an error that names the state

### Requirement: [ASK-004] The kernel records an agent's request
When the plan's current agent run succeeds, its output asks for commands that are each one simple command (PGR-002), and its state has a transition on `asked`, the kernel SHALL append `grant.requested` naming the plan, the run, its model role, its state and each command once with its reason and task, before it decides, at most once for the run also after a restart, and SHALL fire the state's transitions on `asked`. The output SHALL NOT replace the plan's planning output.

#### Scenario: The implementer asks
- **WHEN** the implementing run p1/7 of the model role `implementer` succeeds with an output that asks for `make license` with the reason `the change adds a module` and the task `3.1`
- **THEN** the kernel appends one `grant.requested`, caused by the run's `invocation.finished`, that names p1, p1/7, `implementer`, `implementing` and `make license` with that reason and task, before the `decision.made` of the first transition on `asked`, and fires no transition on `result`

#### Scenario: The same command twice
- **WHEN** the output asks for `go test ./cmd/...` twice
- **THEN** the `grant.requested` lists it once

#### Scenario: A restart
- **WHEN** the kernel stops after it appended the `grant.requested` of p1/7 and before it decided the transitions on `asked`, and starts again
- **THEN** the log holds one `grant.requested` for p1/7, and the transitions on `asked` fire once

#### Scenario: The planner asks
- **WHEN** the planning run p1/3 asks for `go test ./internal/...`, and the last planning output before it lists the declared paths `internal/**` and the command `make generate`
- **THEN** the kernel appends the `grant.requested` of p1/3 with the model role `planner`, appends no request for the commands of a plan (PGR-003), and the planning output section of later tasks still gives the declared paths `internal/**` and the command `make generate`

### Requirement: [ASK-005] The plan waits for a person in a state of its own
In the first workflow and the refinement workflow, each state that starts an agent run SHALL go, on `asked`, to its wait state `<state>-asking` by `requestGrant`, and otherwise escalate to its escalated state. That wait state SHALL go back to the state by `resume` on `grant.allowed` and on `grant.refused`, and otherwise stay by `escalate`. No invocation of the plan SHALL be requested while it waits.

#### Scenario: The plan waits
- **WHEN** the implementing run of p1 asks for a command
- **THEN** p1 moves to `implementing-asking`, and no invocation of p1 is requested until a person answers

#### Scenario: A yes or a no
- **WHEN** a person answers the request of p1 in `implementing-asking` with `pumi grant p1 yes`, or with `pumi grant p1 no` and a reason
- **THEN** p1 moves to `implementing` by `resume` on the answer, and the kernel requests a new implementing run

#### Scenario: Every agent state
- **WHEN** the first workflow and the refinement workflow are loaded
- **THEN** `planning`, `second-opinion`, `plan-review`, `implementing`, `conformance-audit`, `check` and `refining` each try `requestGrant` into their own `-asking` state first on `asked`, and each `-asking` state goes back to its state by `resume` on `grant.allowed` and on `grant.refused`

### Requirement: [ASK-006] A stop to ask uses no attempt
A stop to ask SHALL NOT be a failed run. The attempts fact SHALL NOT count a transition on `grant.allowed` or `grant.refused` that leaves a state that the plan entered on `asked`, so that the rerun of a gate's state after an answer uses none of the gate's attempts; the in-doubt attempts SHALL count no such rerun either. A transition on anything else that leaves such a state, such as the resolved escalation of a request that could not wait, SHALL count as usual (decision 0369).

#### Scenario: Plan review asks
- **WHEN** p1 entered `plan-review` once, its plan review run asks for a command, and after a person's answer p1 enters `plan-review` again from `plan-review-asking`
- **THEN** the attempts of the gate `planReview` for p1 are 1 before and after the answer

#### Scenario: A request that could not wait
- **WHEN** p1 entered `plan-review` once, its plan review run asks, `requestGrant` is denied so that p1 escalates to `plan-review-escalated`, and after the escalation is resolved p1 enters `plan-review` again
- **THEN** the attempts of the gate `planReview` for p1 are 2

#### Scenario: Implementing asks
- **WHEN** the implementing run of p1 asks, a person answers, and implementing runs again
- **THEN** the in-doubt attempts of p1 are the same as before the request

### Requirement: [ASK-007] A yes grants the command to the role for the rest of the plan
On `grant.allowed` of an agent's request, each of its commands SHALL be granted, exactly as written, to every later agent run of the plan with the request's model role: after its grant's commands, or those of PGR-009, without repeats, with the tool for running commands added when the run lacks it, also beyond the ceiling. It SHALL NOT be granted to another role or plan, nor count as allowed for PGR-003.

#### Scenario: The rerun has the command
- **WHEN** the ceiling does not hold `make license`, the implementer of p1 asked for it, and a person allowed it
- **THEN** the capabilities of the next implementing run of p1 hold the project's check commands, the plan's commands and then `make license`, and its section `## What this run may do` lists `make license`

#### Scenario: Later runs of the same role
- **WHEN** implementing of p1 runs again later, as after the conformance audit sends the plan back
- **THEN** its commands still hold `make license`

#### Scenario: Another role or plan
- **WHEN** the kernel requests a planning run of p1, or an implementing run of p2
- **THEN** its commands do not hold `make license`

#### Scenario: A role with no tool for running commands
- **WHEN** the grant of `plan-reviewer` holds only the tool for reading files, its run asked for `go test ./internal/kernel/...`, and a person allowed it
- **THEN** the next plan review run of the plan has the command and the tool for running commands, and its section lists the command

### Requirement: [ASK-008] The work goes on from where it stopped
The run that stopped to ask SHALL be a stopped invocation for SRW-002 and SRW-003: when its result carries a tree, the rerun of its state starts from that tree, and that tree becomes the plan's tree only through an invocation that succeeds. The rerun's task SHALL end with the section `## Earlier work` of SRW-004, which says that the invocation stopped to ask for commands.

#### Scenario: The rerun starts from the stopped tree
- **WHEN** the implementing run p1/7 started from tree-a, asked for a command and carries tree-asked in its result, and a person answers
- **THEN** p1/8 starts from tree-asked, with the plan's base tree as its base tree, and its task ends with `## Earlier work`, which names p1/7 and says that it stopped to ask for commands

#### Scenario: The plan's tree
- **WHEN** p1/7 stopped to ask with tree-asked, and p1/8 starts from it and succeeds with no tree in its result
- **THEN** the plan's tree is tree-asked, and the next state starts from it

#### Scenario: A stop to ask with no tree
- **WHEN** the plan review run p1/5 asks for a command and its result carries no tree
- **THEN** the rerun starts from the tree that p1/5 started from, and its task has no `## Earlier work`

### Requirement: [ASK-009] A no lets the work go on without the command
On `grant.refused` of an agent's request, its commands SHALL NOT be granted to any later run of the plan unless a later `grant.allowed` allows them, and the task of every later agent run of the plan with the request's model role SHALL hold `## Refused commands`, listing each refused command with the person's reason and telling the agent to work without them and not to ask for them again.

#### Scenario: The rerun after a no
- **WHEN** a person refuses the implementer's request of p1 for `make license` with the reason `the license check runs in CI`
- **THEN** the next implementing run of p1 has no `make license` in its capabilities, and its task holds `## Refused commands` with `make license` and `the license check runs in CI`

#### Scenario: The same command asked again
- **WHEN** a later implementing run of p1 asks for `make license` again
- **THEN** the kernel appends a new `grant.requested` that lists it, and the plan waits for a person again

### Requirement: [ASK-010] A request that cannot be granted fails the run
When the plan's current agent run succeeds with an output that asks for a command that is not one simple command (PGR-002), or its state has no transition on `asked`, the kernel SHALL append no `grant.requested` and SHALL fire the state's transitions on `failed`. The task of every later agent run of the plan with the run's model role SHALL name each such command in `## Refused commands` with the reason, and an escalation's question SHALL name it.

#### Scenario: A chained command
- **WHEN** the implementing run of p1 asks for `go test ./... ; rm -rf .`
- **THEN** the kernel appends no `grant.requested`, p1 goes back to implementing by `retry` on `failed`, and the next implementing task's `## Refused commands` names the command and says that a requested command must be one simple command

#### Scenario: A state that cannot ask
- **WHEN** the agent run of a state that has no transition on `asked` asks for `make license`
- **THEN** the kernel appends no `grant.requested` and fires the state's transitions on `failed`, and the task of the next run of that model role names `make license` in `## Refused commands` with the reason that its state cannot stop to ask

#### Scenario: No attempts left
- **WHEN** such a run's retry is denied and the plan escalates
- **THEN** the question of `escalation.raised` names the command that was asked for

#### Scenario: A restart
- **WHEN** the kernel stops after such a result and before it fired its transitions, and starts again
- **THEN** it fires the transitions on `failed` once, and appends no `grant.requested`

### Requirement: [ASK-011] A person sees and answers an agent's request
`pumi status` SHALL show the open grant request of every plan that is not final, a refinement plan's included; for an agent's request it SHALL name the run, its model role and its state and say that the agent stopped to ask for the commands. `pumi grant` SHALL answer it as PGR-005 says.

#### Scenario: The status of an agent's request
- **WHEN** p1 waits in `implementing-asking` for the request of p1/7, of `implementer`, for `make license` with its reason and the task `3.1`
- **THEN** `pumi status` shows a grant request of p1 that names p1/7, `implementer` and `implementing`, says that the agent stopped to ask, lists `make license` with the reason and the task `3.1`, and names `pumi grant p1 yes` and `pumi grant p1 no <reason>`

#### Scenario: A refinement plan
- **WHEN** the check run of the refinement plan r1 waits in `check-asking` for a request
- **THEN** `pumi status` shows the grant request of r1

#### Scenario: The answer
- **WHEN** a person runs `pumi grant p1 yes` while p1 waits in `implementing-asking`
- **THEN** the log holds a `grant.allowed` from that person that names p1 and the request of p1/7

### Requirement: [ASK-012] Pumi's own build workflow lets its agents ask
Pumi's own build workflow in `.pumi/workflows/build` SHALL give its `planning`, `plan-review` and `implementing` states the transitions of ASK-005 on `asked`, with the wait states `planning-asking`, `plan-review-asking` and `implementing-asking`. A person writes these files, which are protected.

#### Scenario: Pumi's own build workflow
- **WHEN** `.pumi/workflows/build/workflow.txtpb` is loaded
- **THEN** each of `planning`, `plan-review` and `implementing` tries `requestGrant` into its `-asking` state first on `asked` and otherwise escalates, and each `-asking` state goes back to its state by `resume` on `grant.allowed` and on `grant.refused`
