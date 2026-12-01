<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Pumi Authors
-->
## Purpose

A project says the most that any agent may ever be allowed, and what each kind of agent gets within that: the one that plans, the ones that review, and the one that does the work. Pumi's own repository uses the limits decided for it.

Agreed by 215039+WalkingDisaster@users.noreply.github.com on 2026-12-01.

## ADDED Requirements

### Requirement: [GRT-001] The configuration holds a ceiling and a grant for each agent role
The configuration file SHALL hold the ceiling, the most that any agent run may be granted, as the capabilities of its `base` section, and a grant for each agent role in a `grants` map from the name of a model role, such as `planner` or `implementer`, to a capability list of the same form as the ceiling: commands, write paths, kinds of tool and network access (decisions 0355 and 0359). pumi SHALL read the grants as written, and SHALL accept a grant for a model role that no workflow uses.

#### Scenario: A file with a ceiling and grants
- **WHEN** the configuration file's `base.capabilities` holds the commands `make test` and `go test`, and its `grants` give `planner` the command `go test` and `implementer` the command `make test`
- **THEN** pumi reads the file, and the grant of `planner` holds only `go test` and that of `implementer` only `make test`

#### Scenario: A grant for a role that no workflow uses
- **WHEN** the configuration file gives a grant within the ceiling to `auditor`, and neither its workflow nor the refinement workflow has an agent run of `auditor`
- **THEN** pumi accepts the file and the workflow

### Requirement: [GRT-002] Each agent run gets only its role's grant
The kernel SHALL give the invocation document of every agent run the grant of the run's model role as its capabilities, in place of the ceiling, so that the runner, the adapter and the section `## What this run may do` of the run's task all have the grant and nothing else. A check and an external action SHALL keep the ceiling as their capabilities, since no agent runs in them.

#### Scenario: Two roles get two grants
- **WHEN** pumi run runs a plan whose planning runs on `planner` and whose implementing runs on `implementer`, with grants that differ from each other and from the ceiling
- **THEN** the capabilities of the planning run's `invocation.requested` are the grant of `planner`, those of the implementing run are the grant of `implementer`, and neither holds a command, write path, tool or host that its grant does not

#### Scenario: The task lists the grant
- **WHEN** the ceiling holds the commands `make test` and `GOWORK=off go vet` and the grant of `implementer` holds only `make test`
- **THEN** the section `## What this run may do` of the implementing run's task lists `make test` and not `GOWORK=off go vet`

#### Scenario: The retry of a stopped run
- **WHEN** the kernel requests the retry of a stopped agent run of `implementer`
- **THEN** its capabilities are the grant of `implementer`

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
pumi SHALL refuse a configuration file, when it reads it, in which a grant goes beyond the ceiling, with an error that names the role and each command, write path, tool, network access or host of the grant that goes beyond it. A grant is within the ceiling when:

- each of its commands is within a command of the ceiling: the two have exactly the same leading NAME=value assignments, in the same order, and the other words of the ceiling's entry are the first words of the grant's entry (decision 0248);
- each of its write paths is within a write path of the ceiling: pumi compares the two segment by segment, where a `**` of the ceiling covers any number of segments of the grant, a `*` of the ceiling covers any one segment of the grant other than `**`, and any other segment of the ceiling covers a segment of the grant that is the same text or that has no wildcard and matches it; a write path that pumi cannot show to be within the ceiling this way goes beyond it;
- each of its kinds of tool is among the ceiling's;
- its network access is no wider than the ceiling's, in the order no network, the models only, and the models and listed hosts, and each host it lists is listed by the ceiling.

#### Scenario: A narrower command
- **WHEN** the ceiling holds the command `go test` and a grant holds `go test ./internal/...` and `go test`
- **THEN** pumi accepts the grant

#### Scenario: A command beyond the ceiling
- **WHEN** the ceiling holds `make test` and `go test`, and the grant of `implementer` holds `make license` and `GOWORK=off go test`
- **THEN** pumi refuses the file with an error that names `implementer`, `make license` and `GOWORK=off go test`

#### Scenario: A shorter command is broader
- **WHEN** the ceiling holds `make test` and a grant holds `make`
- **THEN** pumi refuses the file with an error that names `make`

#### Scenario: Write paths
- **WHEN** the ceiling holds the write paths `openspec/**` and `go.mod`, and a grant holds `openspec/changes/**`, `openspec/changes/a/specs/x/spec.md` and `go.mod`
- **THEN** pumi accepts the grant

#### Scenario: A write path beyond the ceiling
- **WHEN** the ceiling holds the write path `internal/**` and a grant holds `**` and `cmd/**`
- **THEN** pumi refuses the file with an error that names `**` and `cmd/**`

#### Scenario: A wildcard the ceiling does not cover
- **WHEN** the ceiling holds the write path `openspec/*/x.md` and a grant holds `openspec/**/x.md`
- **THEN** pumi refuses the file with an error that names `openspec/**/x.md`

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

### Requirement: [GRT-006] Pumi's own configuration holds its decided limits
Pumi's own configuration, `.pumi/pumi.txtpb`, SHALL hold as its ceiling the commands `make build`, `make test`, `make lint`, `make imports`, `make spdx`, `make generate`, `make buf`, `make cedar`, `make dco`, `go test`, `go build`, `go vet`, `gofmt`, `go list`, `go doc`, `go mod tidy`, `git status`, `git diff`, `git log` and `git show`, the write paths and network access of decision 0310, and the tools for reading, editing and running commands; and SHALL hold a grant for each of `planner`, `plan-reviewer`, `refinement-checker` and `implementer` (decisions 0358 and 0360):

- `planner`: reading, editing and running commands; the commands `go list`, `go doc`, `git status`, `git diff`, `git log` and `git show`; the write path `openspec/changes/**`; the ceiling's network access.
- `plan-reviewer` and `refinement-checker`: reading only; no commands; no write paths; the models only.
- `implementer`: reading, editing and running commands; the ceiling's write paths and network access; the five check commands, and, until the plan grants of getpumi/pumi#188 are built, also `make generate`, `make buf`, `make cedar`, `go test`, `go build`, `go vet` and `gofmt`.

A person writes the file by hand, because `.pumi/**` is protected.

#### Scenario: Pumi's own runs start
- **WHEN** a person runs `pumi run --config .pumi/pumi.txtpb` with the build workflow in a clone of getpumi/pumi
- **THEN** pumi neither refuses a grant beyond the ceiling nor a model role with no grant, and the planning run's `invocation.requested` holds the grant of `planner`
