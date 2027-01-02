<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## MODIFIED Requirements

### Requirement: [ASK-002] The agent is told how to ask
For an agent run whose state has a transition on `asked` and whose output message has `command_requests`, `## What this run may do` SHALL say, before its closing words (LIM-004), that the agent stops to list each command it needs and lacks in `commandRequests` with its reason and task, and that an arbitration answers one within the ceiling where the state tries `arbitrate` on `asked` (EXC-005), and a person any other. Any other agent run's section SHALL say nothing about asking.

#### Scenario: An implementing run
- **WHEN** the kernel requests implementing in the first workflow
- **THEN** the section `## What this run may do` of its task names `commandRequests`, says to give each command with its reason and the task it serves, says that an arbitration decides a command within the project's ceiling and a person any other, and still ends with the closing words of LIM-004

#### Scenario: A refinement run
- **WHEN** the kernel requests the refining run of a refinement plan, whose state has a transition on `asked` but does not try `arbitrate`
- **THEN** its section names `commandRequests` and says that a person answers

#### Scenario: A state that cannot ask
- **WHEN** the kernel requests an agent run of a state that has no transition on `asked`
- **THEN** its section does not name `commandRequests`

### Requirement: [ASK-005] The plan waits for a person in a state of its own
In the first workflow and the refinement workflow, each state that starts an agent run SHALL go, on `asked`, to its wait state `<state>-asking` by `requestGrant`, and otherwise escalate; in the first workflow it SHALL first try `arbitrate` to `request-advocating` (EXC-005). That wait state SHALL go back to the state by `resume` on `grant.allowed` and on `grant.refused`, and otherwise stay by `escalate`. No invocation of the plan SHALL be requested while it waits.

#### Scenario: The plan waits
- **WHEN** the implementing run of p1 asks for a command beyond the project's ceiling
- **THEN** p1 moves to `implementing-asking`, and no invocation of p1 is requested until a person answers

#### Scenario: A yes or a no
- **WHEN** a person answers the request of p1 in `implementing-asking` with `pumi grant p1 yes`, or with `pumi grant p1 no` and a reason
- **THEN** p1 moves to `implementing` by `resume` on the answer, and the kernel requests a new implementing run

#### Scenario: Every agent state
- **WHEN** the first workflow and the refinement workflow are loaded
- **THEN** `planning`, `second-opinion`, `comparing`, `plan-review`, `implementing`, `conformance-audit`, `archived-implementing`, `check` and `refining` each try `requestGrant` into their own `-asking` state on `asked`, the seven of the first workflow after `arbitrate` to `request-advocating`, and each `-asking` state goes back to its state by `resume` on `grant.allowed` and on `grant.refused`
