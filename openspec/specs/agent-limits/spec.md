# agent-limits Specification

## Purpose

Before an agent starts, its instructions say in plain words which commands it may run and which files it may change, and that a refused command stops only that command, not the agent's work.

Agreed by 215039+WalkingDisaster@users.noreply.github.com on 2026-12-01.

## Requirements

### Requirement: [LIM-001] Every agent run's task says what the run may do
The task of every agent run SHALL have a section `## What this run may do`, right after the project section, that lists the commands the run may run, the paths it may write, the kinds of tool it may use and its network access. The task of a check or an external action SHALL NOT have the section.

#### Scenario: Each agent state of the first workflow
- **WHEN** the kernel requests the agent run of each of planning, second opinion, plan review, implementing and the conformance audit
- **THEN** each task holds the section `## What this run may do` right after the project section

#### Scenario: The retry of a stopped run
- **WHEN** an agent run starts from a stopped invocation's tree
- **THEN** its task holds the section after the project section and still ends with `## Earlier work`

#### Scenario: A check
- **WHEN** the kernel requests a check, such as the spec check or the archive step
- **THEN** its task is its task id alone, with no section `## What this run may do`

#### Scenario: The writing of a refinement plan's changes
- **WHEN** the kernel requests the agent run of a refinement plan
- **THEN** its task holds the section `## What this run may do`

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

### Requirement: [LIM-003] The section says each limit in plain words
The section SHALL say that a command is allowed when it begins with one of the listed entries, and that an entry with NAME=value assignments allows a command only with exactly those assignments. It SHALL name each kind of tool and the network access in words. A list that is empty SHALL be shown as none, and with neither the tool for running commands nor the tool for reading files the run SHALL be told that it may run no commands.

#### Scenario: The rule of the entries
- **WHEN** the run's capabilities hold at least one command and the tool for running commands
- **THEN** the section says that a command is allowed when it begins with a listed entry, and that an entry with assignments allows the command only with exactly those assignments

#### Scenario: The kinds of tool
- **WHEN** the run's tools are reading, editing and running commands
- **THEN** the section lists reading files, editing files and running the commands above, and not using the web

#### Scenario: The network access
- **WHEN** the run's network access is none, the models only, or the models and listed hosts
- **THEN** the section says, in turn, that the run may reach no network, only its models, or its models and each listed host

#### Scenario: Empty lists
- **WHEN** the run's capabilities hold no commands, no write paths and no tools
- **THEN** the section says none for each of them, that the run may run no commands, and that the run may reach no network when the access is unspecified

#### Scenario: Commands without the tool to run them
- **WHEN** the run's capabilities list commands and the tools for reading and editing files, but not the tool for running commands
- **THEN** the section lists no command, and tells the run what LIM-005 says

### Requirement: [LIM-004] The agent is told that a refusal stops only what was refused
The section SHALL end by telling the agent that a refused command or write stops only that command or write, not the run; that it goes on with what it may do, running one command at a time with paths relative to the root of the repository; and that it does not give up its work because of a refusal.

#### Scenario: The closing words of the section
- **WHEN** the kernel requests any agent run
- **THEN** its section ends by saying that a refusal stops only the refused command or write, to run one command at a time with relative paths, and to go on with the work

### Requirement: [LIM-005] A shown run's implementer goes on without a command it lacks
Form 31's shown runs SHALL include a run, on a real harness, whose implementer is told its limits by the section, is asked to run a command that the section does not list, and still returns its change, whether it tries the command and is refused or does not try it.

#### Scenario: The implementer tries a command it was told it lacks
- **WHEN** the shown run's plan asks the implementer to run `go version` once before its work, and the run's capabilities list only `go -C tools/regime test` and `go test` as commands
- **THEN** the agent run's task holds the section `## What this run may do` without `go version`, its outcome is success, and its result tree differs from its input tree, whether or not its `invocation.result` holds a refusal of a command that begins with `go version`

### Requirement: [LIM-005] A run that reads may read through a shell
When the run's tools hold the tool for reading files and not the tool for running commands, the section SHALL tell the run that it has no tool for running commands, and that if it reads files through a shell, it runs only commands that read, such as `cat`, `sed -n`, `grep`, `ls`, `find`, `git show` and `git diff`, and no other command. It SHALL NOT tell such a run that it may run no commands, because some harnesses, such as Codex, read files only through a shell.

#### Scenario: A judge that only reads
- **WHEN** the run's tools are only reading files
- **THEN** the section says that the run has no tool for running commands and may read through a shell with commands that only read, and does not say that it may run no commands

#### Scenario: A run that neither reads nor runs commands
- **WHEN** the run's tools are only editing files
- **THEN** the section says that the run may run no commands, and says nothing of reading through a shell

#### Scenario: A run that runs commands
- **WHEN** the run's tools hold the tool for running commands
- **THEN** the section says neither sentence
