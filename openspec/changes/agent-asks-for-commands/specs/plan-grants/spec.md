<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Pumi Authors
-->
## MODIFIED Requirements

### Requirement: [PGR-009] The working agent gets the project's checks and the plan's commands
For an agent run whose state sets the field `plan_grants` of `Invoke`, the kernel SHALL give the run its model role's grant with the commands replaced by the project's check commands, then each command of the plan's last planning output that is within the ceiling or allowed for the plan, then the commands that ASK-007 grants the role, without repeats, and nothing else. The first workflow's implementing state SHALL set it, and the run's `invocation.requested` records the grant with its plan.

#### Scenario: The checks and the plan's commands
- **WHEN** the project's check commands are `make build` and `make test`, the grant of `implementer` holds `make test` and `gofmt`, and the plan's planning output lists `go test ./internal/kernel/...` within the ceiling
- **THEN** the implementing run's `invocation.requested` names the plan and its capabilities hold exactly the commands `make build`, `make test` and `go test ./internal/kernel/...`, and its section `## What this run may do` lists those three

#### Scenario: A command a person allowed
- **WHEN** a person allowed `make license`, which is beyond the ceiling, for the plan
- **THEN** the implementing run's commands hold `make license`

#### Scenario: A command nobody allowed
- **WHEN** the plan's last planning output lists a command beyond the ceiling that no `grant.allowed` of the plan allows
- **THEN** the implementing run's commands do not hold it

#### Scenario: A command a person allowed the implementer to ask for
- **WHEN** the implementer of the plan asked for `make notices`, and a person allowed it (ASK-007)
- **THEN** the next implementing run's commands are the check commands, then the plan's commands, then `make notices`

#### Scenario: The retry of a stopped implementing run
- **WHEN** the kernel requests the retry of a stopped implementing run
- **THEN** its commands are the same checks and plan commands

#### Scenario: A state without the field
- **WHEN** the kernel requests planning or plan review
- **THEN** the run's commands are those of its model role's grant, then those that ASK-007 grants the role
