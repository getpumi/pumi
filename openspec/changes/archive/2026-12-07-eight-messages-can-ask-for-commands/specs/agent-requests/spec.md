<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## MODIFIED Requirements

### Requirement: [ASK-001] An agent's output can ask for commands
The message `pumi.harness.v1alpha1.CommandRequest` SHALL hold a command in the prefix form of decision 0248, the reason the work needs it and the task it serves. The agent output messages `PlanningOutput`, `SecondOpinion`, `AnswerComparison`, `PlanReviewOutput`, `ImplementationOutput`, `RefinementCheckOutput`, `RefiningOutput` and `VerdictRecorded` SHALL each have the field `command_requests` of them. An output that lists one or more asks for them: its run stopped to ask (decision 0357).

#### Scenario: An implementer's output that asks
- **WHEN** an implementing run completes with the output `{"summary": "", "commandRequests": [{"command": "make license", "reason": "the change adds a module", "task": "3.1"}]}`
- **THEN** the runner parses the output into `ImplementationOutput`, the invocation succeeds, and the output holds one command request of `make license` with that reason and the task `3.1`

#### Scenario: The output schemas
- **WHEN** the runner gives an adapter the output schema of any of the eight messages
- **THEN** its JSON Schema has the property `commandRequests`, whose items have `command`, `reason` and `task`

#### Scenario: An output that does not ask
- **WHEN** an agent run's output lists no command requests
- **THEN** it is not a request, and the kernel handles its result as before this change
