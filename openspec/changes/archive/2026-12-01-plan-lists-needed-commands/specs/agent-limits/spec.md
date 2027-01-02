<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## MODIFIED Requirements

### Requirement: [LIM-002] The section is written from the run's own capability list
The kernel SHALL write the section from the capabilities of the invocation document that it records in `invocation.requested` and from which the runner gives the adapter its capabilities, which are the run's grant (GRT-002 and PGR-009), and from the paths that plan review fixed for the run. The section SHALL list every entry of that list as written, in its order, and nothing that the list does not hold.

#### Scenario: The configured commands and paths
- **WHEN** the configuration's grant of the run's model role holds the commands `make test` and `GOWORK=off go vet`, the write paths `internal/**` and `go.mod`, and the hosts `proxy.golang.org`, and the run's state does not set `plan_grants`
- **THEN** the section lists `make test` and `GOWORK=off go vet` as the commands, `internal/**` and `go.mod` as the write paths, and `proxy.golang.org` as a host, as written and in that order

#### Scenario: The section matches the recorded document
- **WHEN** the kernel requests an agent run
- **THEN** every command, write path and host in the task's section is in the capabilities of the document that `invocation.requested` records, and every one of those is in the section

#### Scenario: The plan's commands
- **WHEN** the kernel requests implementing for a plan whose planning output lists `go test ./internal/kernel/...` within the ceiling
- **THEN** the section lists the project's check commands and then `go test ./internal/kernel/...`, as the recorded document holds them

#### Scenario: Paths fixed by plan review
- **WHEN** plan review has passed the plan p1 and the kernel requests implementing
- **THEN** the section says that the run may not write `openspec/changes/p1/specs/**`, even where the write paths cover it

#### Scenario: Before plan review
- **WHEN** the kernel requests planning before plan review has passed the plan
- **THEN** the section names no fixed paths
