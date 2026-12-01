# role-grants Specification

## Purpose

A project says the most that any agent may ever be allowed, and what each kind of agent gets within that: the one that plans, the ones that review, and the one that does the work. Pumi's own repository uses the limits decided for it.

Agreed by 215039+WalkingDisaster@users.noreply.github.com on 2026-12-01.

## Requirements

### Requirement: [GRT-001] The configuration holds a ceiling and a grant for each agent role
The configuration file SHALL hold the ceiling, the most that any agent run may be granted, as the capabilities of its `base` section, and a grant for each agent role in a `grants` map from the name of a model role, such as `planner` or `implementer`, to a capability list of the same form as the ceiling: commands, write paths, kinds of tool and network access (decisions 0355 and 0359). pumi SHALL read the grants as written, and SHALL accept a grant for a model role that no workflow uses.

#### Scenario: A file with a ceiling and grants
- **WHEN** the configuration file's `base.capabilities` holds the commands `make test` and `go test`, and its `grants` give `planner` the command `go test` and `implementer` the command `make test`
- **THEN** pumi reads the file, and the grant of `planner` holds only `go test` and that of `implementer` only `make test`

#### Scenario: A grant for a role that no workflow uses
- **WHEN** the configuration file gives a grant within the ceiling to `auditor`, and neither its workflow nor the refinement workflow has an agent run of `auditor`
- **THEN** pumi accepts the file and the workflow

### Requirement: [GRT-002] Each agent run gets only its role's grant
The kernel SHALL give the invocation document of every agent run the grant of the run's model role as its capabilities, in place of the ceiling, so that the runner, the adapter and the section `## What this run may do` of the run's task all have the grant and nothing else. Only PGR-009 and ASK-007 SHALL change the commands of that grant, and only ASK-007 its tools. A check and an external action SHALL keep the ceiling as their capabilities.

#### Scenario: Two roles get two grants
- **WHEN** pumi run runs a plan whose planning runs on `planner` and whose implementing runs on `implementer`, with grants that differ from each other and from the ceiling
- **THEN** the capabilities of the planning run's `invocation.requested` are the grant of `planner`, those of the implementing run are the grant of `implementer` with the commands of PGR-009, and neither holds a command, write path, tool or host that PGR-009 or its grant does not give it

#### Scenario: The task lists the grant
- **WHEN** the ceiling holds the commands `make test` and `GOWORK=off go vet` and the grant of `planner` holds only `make test`
- **THEN** the section `## What this run may do` of the planning run's task lists `make test` and not `GOWORK=off go vet`

#### Scenario: The retry of a stopped run
- **WHEN** the kernel requests the retry of a stopped agent run of `planner`
- **THEN** its capabilities are the grant of `planner`

#### Scenario: A command a person allowed the role
- **WHEN** a planning run of the plan asked for `go test ./internal/...`, and a person allowed it
- **THEN** the capabilities of the next planning run are the grant of `planner` with `go test ./internal/...` after its commands, and the write paths, tools and network access of that grant

#### Scenario: A check keeps the ceiling
- **WHEN** the kernel requests a check, such as the spec check or the archive step
- **THEN** its capabilities are the ceiling

### Requirement: [GRT-003] A workflow that uses a role with no grant is refused before any work starts
pumi run SHALL refuse to start, before it opens the log, when the workflow of the configuration file or the refinement workflow has an agent run whose model role the configuration's `grants` does not name, with an error that names each such role and decision 0355. A default role of the model configuration (decision 0257) SHALL NOT stand in for a grant.

#### Scenario: The plan reviewer has no grant
- **WHEN** a plan waits in the log, and pumi run starts with a configuration whose workflow has an agent run of `plan-reviewer` and whose `grants` do not name `plan-reviewer`
- **THEN** pumi run fails with an error that names `plan-reviewer`, and the log has no new `invocation.requested`

#### Scenario: The refinement workflow's roles
- **WHEN** the configuration's `grants` name every model role of its workflow but not `refinement-checker`, which the refinement workflow uses
- **THEN** pumi run fails with an error that names `refinement-checker`

#### Scenario: A default role is not a grant
- **WHEN** the model configuration gives `implementer` only through its default role, and `grants` do not name `implementer`
- **THEN** pumi run fails with an error that names `implementer`

### Requirement: [GRT-004] A grant beyond the ceiling is refused before any work starts
pumi SHALL refuse a configuration file, when it reads it, in which a grant goes beyond the ceiling, with an error that names the role and each command, write path, tool, network access or host of the grant that goes beyond it. GRT-007 to GRT-009 say when each of these is within the ceiling.

#### Scenario: One error names every item beyond the ceiling
- **WHEN** the ceiling holds the command `make test`, the write path `internal/**` and the tool for reading files, and the grant of `implementer` holds the command `make license`, the write path `cmd/**` and the tools for reading files and using the web
- **THEN** pumi refuses the file before any work starts, with an error that names `implementer`, `make license`, `cmd/**` and using the web

### Requirement: [GRT-007] A command of a grant is within the ceiling only as a prefix
A command of a grant SHALL be within the ceiling only when some command of the ceiling has exactly the same leading NAME=value assignments, in the same order, and the other words of the ceiling's command are the first words of the grant's command (decision 0248).

#### Scenario: A narrower command
- **WHEN** the ceiling holds the command `go test` and a grant holds `go test ./internal/...` and `go test`
- **THEN** pumi accepts the grant

#### Scenario: A command beyond the ceiling
- **WHEN** the ceiling holds `make test` and `go test`, and the grant of `implementer` holds `make license` and `GOWORK=off go test`
- **THEN** pumi refuses the file with an error that names `implementer`, `make license` and `GOWORK=off go test`

#### Scenario: A shorter command is broader
- **WHEN** the ceiling holds `make test` and a grant holds `make`
- **THEN** pumi refuses the file with an error that names `make`

### Requirement: [GRT-008] A write path of a grant is within the ceiling segment by segment
A write path of a grant SHALL be within the ceiling only when the runner accepts it as a write path and pumi shows, segment by segment, that some write path of the ceiling covers it: a `**` of the ceiling covers any number of segments of the grant, but a last `**` covers one or more, as the runner matches it, a `*` any one segment other than `**`, and any other segment a segment that is the same text or that has no wildcard and matches it.

#### Scenario: Write paths
- **WHEN** the ceiling holds the write paths `openspec/**` and `go.mod`, and a grant holds `openspec/changes/**`, `openspec/changes/a/specs/x/spec.md` and `go.mod`
- **THEN** pumi accepts the grant

#### Scenario: A write path beyond the ceiling
- **WHEN** the ceiling holds the write path `internal/**` and a grant holds `**` and `cmd/**`
- **THEN** pumi refuses the file with an error that names `**` and `cmd/**`

#### Scenario: A wildcard the ceiling does not cover
- **WHEN** the ceiling holds the write path `openspec/*/x.md` and a grant holds `openspec/**/x.md`
- **THEN** pumi refuses the file with an error that names `openspec/**/x.md`

#### Scenario: A last ** does not cover its directory
- **WHEN** the ceiling holds the write path `openspec/**` and a grant holds `openspec`
- **THEN** pumi refuses the file with an error that names `openspec`

#### Scenario: A write path the runner refuses
- **WHEN** the ceiling holds the write path `internal/**` and a grant holds `internal/../cmd/**`
- **THEN** pumi refuses the file with an error that names `internal/../cmd/**`

### Requirement: [GRT-009] The tools and network access of a grant are within the ceiling's
Each kind of tool of a grant SHALL be within the ceiling only when the ceiling has it. A grant's network access SHALL be within the ceiling only when it is no wider than the ceiling's, in the order no network, the models only, and the models and listed hosts, and each host it lists is listed by the ceiling.

#### Scenario: A tool beyond the ceiling
- **WHEN** the ceiling's tools are reading and editing, and a grant's tools are reading and using the web
- **THEN** pumi refuses the file with an error that names using the web

#### Scenario: Network access beyond the ceiling
- **WHEN** the ceiling's network access is the models only, and a grant's is the models and the host `proxy.golang.org`
- **THEN** pumi refuses the file with an error that names the grant's network access

#### Scenario: A host beyond the ceiling
- **WHEN** the ceiling's network access is the models and the host `proxy.golang.org`, and a grant's is the models and the hosts `proxy.golang.org` and `example.com`
- **THEN** pumi refuses the file with an error that names `example.com`

#### Scenario: Narrower network access
- **WHEN** the ceiling's network access is the models and the host `proxy.golang.org`, and a grant's is the models only
- **THEN** pumi accepts the grant

### Requirement: [GRT-005] A grant reaches its models
pumi SHALL refuse a configuration file, when it reads it, in which a grant's network access is none or unspecified, with an error that names the role, because the runner refuses an agent run that cannot reach its models (decision 0226).

#### Scenario: A grant with no network
- **WHEN** the grant of `plan-reviewer` has the tool for reading files and no network access
- **THEN** pumi refuses the file with an error that names `plan-reviewer` and its network access

### Requirement: [GRT-006] Pumi's own configuration holds its decided ceiling
Pumi's own configuration, `.pumi/pumi.txtpb`, SHALL hold as its ceiling the commands `make build`, `make test`, `make lint`, `make imports`, `make spdx`, `make generate`, `make buf`, `make cedar`, `make dco`, `go test`, `go build`, `go vet`, `gofmt`, `go list`, `go doc`, `go mod tidy`, `git status`, `git diff`, `git log` and `git show`, the write paths and network access of decision 0310, and the tools for reading, editing and running commands (decision 0358).

#### Scenario: Pumi's own runs start
- **WHEN** a person runs `pumi run --config .pumi/pumi.txtpb` with the build workflow in a clone of getpumi/pumi
- **THEN** pumi neither refuses a grant beyond the ceiling nor a model role with no grant, and the planning run's `invocation.requested` holds the grant of `planner`

#### Scenario: The ceiling leaves out the commands that were not decided
- **WHEN** the ceiling of `.pumi/pumi.txtpb` is read
- **THEN** it holds each command listed above and not `make license`, `make notices`, `make pins` or `make image`

### Requirement: [GRT-010] Pumi's own planner grant
Pumi's own configuration SHALL grant `planner` the tools for reading, editing and running commands, the commands `go list`, `go doc`, `git status`, `git diff`, `git log` and `git show`, the write path `openspec/changes/**` and the ceiling's network access (decisions 0358 and 0360).

#### Scenario: The planner's grant
- **WHEN** the grant of `planner` in `.pumi/pumi.txtpb` is read
- **THEN** it holds exactly those commands, the write path `openspec/changes/**` and the ceiling's network access, and no other command or write path

### Requirement: [GRT-011] Pumi's own reviewer grants
Pumi's own configuration SHALL grant each of `plan-reviewer` and `refinement-checker` the tool for reading files only, no commands, no write paths and network access to the models only (decisions 0358 and 0360).

#### Scenario: The reviewers' grants
- **WHEN** the grants of `plan-reviewer` and `refinement-checker` in `.pumi/pumi.txtpb` are read
- **THEN** each holds only the tool for reading files, no command, no write path and the models only as its network access

### Requirement: [GRT-012] Pumi's own implementer grant
Pumi's own configuration SHALL grant `implementer` the tools for reading, editing and running commands, the ceiling's write paths and network access, and the commands `make build`, `make test`, `make lint`, `make imports` and `make spdx`; each plan's implementing run gets the project's check commands and the commands its plan justified in place of these (PGR-009, decisions 0356, 0358 and 0360).

#### Scenario: The implementer's grant
- **WHEN** the grant of `implementer` in `.pumi/pumi.txtpb` is read
- **THEN** it holds exactly those five commands and the ceiling's write paths and network access, and not `make generate`, `make buf`, `make cedar`, `make dco`, `go test`, `go build`, `go vet`, `gofmt`, `go list` or `go mod tidy`
