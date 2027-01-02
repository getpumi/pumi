<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## MODIFIED Requirements

### Requirement: [GRT-002] Each agent run gets only its role's grant
The kernel SHALL give the invocation document of every agent run the grant of the run's model role as its capabilities, in place of the ceiling, so that the runner, the adapter and the section `## What this run may do` of the run's task all have the grant and nothing else. For a run whose state sets `plan_grants`, the commands of that grant SHALL be those of PGR-009. A check and an external action SHALL keep the ceiling as their capabilities.

#### Scenario: Two roles get two grants
- **WHEN** pumi run runs a plan whose planning runs on `planner` and whose implementing runs on `implementer`, with grants that differ from each other and from the ceiling
- **THEN** the capabilities of the planning run's `invocation.requested` are the grant of `planner`, those of the implementing run are the grant of `implementer` with the commands of PGR-009, and neither holds a command, write path, tool or host that PGR-009 or its grant does not give it

#### Scenario: The task lists the grant
- **WHEN** the ceiling holds the commands `make test` and `GOWORK=off go vet` and the grant of `planner` holds only `make test`
- **THEN** the section `## What this run may do` of the planning run's task lists `make test` and not `GOWORK=off go vet`

#### Scenario: The retry of a stopped run
- **WHEN** the kernel requests the retry of a stopped agent run of `planner`
- **THEN** its capabilities are the grant of `planner`

#### Scenario: A check keeps the ceiling
- **WHEN** the kernel requests a check, such as the spec check or the archive step
- **THEN** its capabilities are the ceiling

### Requirement: [GRT-012] Pumi's own implementer grant
Pumi's own configuration SHALL grant `implementer` the tools for reading, editing and running commands, the ceiling's write paths and network access, and the commands `make build`, `make test`, `make lint`, `make imports` and `make spdx`; each plan's implementing run gets the project's check commands and the commands its plan justified in place of these (PGR-009, decisions 0356, 0358 and 0360).

#### Scenario: The implementer's grant
- **WHEN** the grant of `implementer` in `.pumi/pumi.txtpb` is read
- **THEN** it holds exactly those five commands and the ceiling's write paths and network access, and not `make generate`, `make buf`, `make cedar`, `make dco`, `go test`, `go build`, `go vet`, `gofmt`, `go list` or `go mod tidy`
