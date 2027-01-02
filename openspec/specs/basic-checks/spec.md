# basic-checks Specification

## Purpose

Failing tests, a change to a file the project protects, a stale head and spending over the hard limits stop the work at every level.

Agreed by 215039+WalkingDisaster@users.noreply.github.com on 2026-11-30.

## Requirements

### Requirement: [BAS-001] The check program runs the project's check commands
Form 31 SHALL ship a check program, `form31-checks`, for the check component `checks`. For the task `run-checks` it SHALL run the project's check commands that its input gives, in order, in the workspace, stop at the first that fails, write their output to its log, and report `verify.passed` for the input tree with its own version: true only when there is at least one command, each exits with status 0, and the implementation changes something (model-judgment JDG-011).

#### Scenario: Every command passes
- **WHEN** the input tree changes `internal/kernel/run.go`, the input gives the check commands `make build` and `make test`, and both exit with status 0
- **THEN** the output's `verify.passed` is true for the input tree, with the program's version as its gate version

#### Scenario: A command fails
- **WHEN** the input gives `make build` and `make test`, and `make build` exits with status 2
- **THEN** `verify.passed` is false, `make test` does not run, and a finding names `make build`, its exit status and the last lines of its output

#### Scenario: No check commands
- **WHEN** the input gives no check commands
- **THEN** `verify.passed` is false, and a finding says that the project has no check commands

#### Scenario: An unknown task
- **WHEN** the task is not `run-checks`
- **THEN** the program reports the status failed, naming the task

### Requirement: [BAS-002] The check program reports the protected paths that changed
For `run-checks` the program SHALL report `paths.protected` for the input's base tree and input tree: each path added, changed or deleted between the two trees that matches one of the project's protected path patterns, which it reads as the runner reads write paths, sorted, with a finding that names them. With no base tree in its input, it SHALL report the status failed.

#### Scenario: A protected file is edited
- **WHEN** the protected paths are `AGENTS.md` and `.github/**`, and the input tree changes `AGENTS.md` and `internal/kernel/run.go`
- **THEN** `paths.protected` holds only `AGENTS.md`, for the base tree and the input tree, and a finding names it

#### Scenario: A protected file is deleted
- **WHEN** the input tree deletes `.github/workflows/ci.yml`
- **THEN** `paths.protected` holds `.github/workflows/ci.yml`

#### Scenario: No protected file changes
- **WHEN** the input tree changes only `internal/kernel/run.go`
- **THEN** `paths.protected` is empty

#### Scenario: No base tree
- **WHEN** the input has no base tree
- **THEN** the program reports the status failed, saying that it has no base tree

### Requirement: [BAS-003] The archive of the plan's change is not a protected change
When the input names the plan's change as archived, `paths.protected` SHALL leave out `openspec/specs/<capability>/spec.md` for each capability that the change's archived folder, added under `openspec/changes/archive/` with a date before the change's name, has a delta for, and the removal of each file of `openspec/changes/<change>/` that the archived folder holds unchanged at the same path. Every other protected change SHALL count.

#### Scenario: The archive step's tree
- **WHEN** the input names the change `c` as archived, the protected paths are `openspec/specs/**` and `openspec/changes/*/proposal.md`, and the input tree moves `openspec/changes/c/` to `openspec/changes/archive/2026-12-02-c/` and changes `openspec/specs/basic-checks/spec.md`, which the archived folder has a delta for
- **THEN** `paths.protected` is empty

#### Scenario: Another living spec
- **WHEN** the same tree also changes `openspec/specs/other/spec.md`, for which the archived folder has no delta
- **THEN** `paths.protected` holds `openspec/specs/other/spec.md` and nothing else

#### Scenario: A proposal edited before the archive
- **WHEN** the archived folder's `proposal.md` differs from the base tree's `openspec/changes/c/proposal.md`
- **THEN** `paths.protected` holds `openspec/changes/c/proposal.md`

#### Scenario: No archived change named
- **WHEN** the input names no archived change and the input tree changes `openspec/specs/basic-checks/spec.md`
- **THEN** `paths.protected` holds `openspec/specs/basic-checks/spec.md`

### Requirement: [BAS-004] The kernel gives a check the project's checks
For a state whose invocation asks for the project's checks, the kernel SHALL give the check the project's check commands and protected path patterns, and SHALL name the plan's change as archived only when the check's input tree is the tree that the plan's last archive step that succeeded left. The workflow loader SHALL refuse the request on a state that does not start a check.

#### Scenario: After the archive step
- **WHEN** the archive step of the plan `c` succeeds with the tree tree-archived and the checking state's check starts from tree-archived
- **THEN** the check's input holds the project's check commands and protected paths, and names `c` as the archived change

#### Scenario: Before the archive step
- **WHEN** the project archives after the conformance audit and the checking state's check starts from the implementing run's tree
- **THEN** the check's input holds the project's check commands and protected paths, and names no archived change

#### Scenario: No archive step
- **WHEN** the project's archive step is off
- **THEN** no check's input names an archived change

#### Scenario: Asked for by an agent run
- **WHEN** a workflow's state that starts a harness asks for the project's checks
- **THEN** the workflow loader refuses the workflow, naming the state

### Requirement: [BAS-005] The checks gate stops a plan that breaks the basics
Each checking state SHALL go on only through the gate `checks`, which a core policy permits and `invariant.verify` and `invariant.protected-paths` forbid unless `verify.passed` is true and `paths.protected` is empty for the plan's tree, from the plan's last check of that tree. A denied gate SHALL send the plan back to implementing while the gate has attempts left, and otherwise escalate. A missing fact SHALL deny.

#### Scenario: The basics hold
- **WHEN** the checking state's check reports `verify.passed` true and `paths.protected` empty for the plan's tree
- **THEN** the checks gate passes and the plan goes on to scope

#### Scenario: Failing tests
- **WHEN** the check reports `verify.passed` false and the checks gate has attempts left
- **THEN** the checks gate is denied by `invariant.verify`, and the plan goes back to implementing

#### Scenario: A protected file changed
- **WHEN** the check reports `paths.protected` holding `AGENTS.md`
- **THEN** the checks gate is denied by `invariant.protected-paths`, and the plan goes back to implementing

#### Scenario: No attempts left
- **WHEN** the check reports `verify.passed` false and the checks gate has no attempts left
- **THEN** the plan escalates, and the escalation's question names `invariant.verify`

#### Scenario: A fact for another tree
- **WHEN** the only `verify.passed` of the plan is for another tree than the plan's tree
- **THEN** the checks gate denies

#### Scenario: The archived tree is checked again
- **WHEN** the project archives after the conformance audit and the archived-checking state's check reports `verify.passed` false
- **THEN** the checks gate is denied, and the plan goes back to implementing

### Requirement: [BAS-006] Nothing loosens the checks gate
No profile, project set, warning, override or approval SHALL pass the checks gate or the merge when an invariant denies them. A profile SHALL be able to give the checks gate its attempts, and f31 SHALL refuse to start with a profile that gives it a response or an approval requirement. `f31 override` SHALL refuse the checks gate.

#### Scenario: Every settable gate warned and overridden
- **WHEN** the profile warns every settable gate, a person overrode every settable gate and approved the plan's tree, and the check reports `verify.passed` false
- **THEN** the checks gate is denied by `invariant.verify`, and no `warning.raised` is appended

#### Scenario: A profile that warns the checks gate
- **WHEN** the lock chooses a profile that gives the checks gate the response warn
- **THEN** f31 run refuses to start, naming the checks gate

#### Scenario: An override of the checks gate
- **WHEN** a person runs `f31 override` for a plan and the gate checks
- **THEN** f31 override refuses, naming the gate, and appends nothing

### Requirement: [BAS-007] The implementer is told what the checks found
After the checks gate denied the plan's tree, the task of each implementing run SHALL have a section `## The checks' findings` that lists the findings of the plan's last checking result, or says that none were given, until a later check passes the plan's tree. Any other task SHALL have no such section.

#### Scenario: The retry after failing tests
- **WHEN** the check reported `verify.passed` false with a finding that names `make test`, and the plan goes back to implementing
- **THEN** the implementing task has the section `## The checks' findings` with that finding

#### Scenario: The first implementing run
- **WHEN** the plan's first implementing run is requested
- **THEN** its task has no section `## The checks' findings`

### Requirement: [BAS-008] The merge needs the basics and an up-to-date head
The merge SHALL be denied unless `verify.passed` is true and `paths.protected` is empty for the plan's tree, from the plan's last check of that tree, and `head.state` says that the head is up to date and has the plan's tree. A missing `verify.passed`, `paths.protected` or `head.state` SHALL deny the merge.

#### Scenario: A stale head
- **WHEN** the plan's tree passed its checks and `head.state` says that the head is not up to date
- **THEN** the merge is denied by `invariant.approved-head`

#### Scenario: A head with another tree
- **WHEN** `head.state` is up to date and its tree is not the plan's tree
- **THEN** the merge is denied by `invariant.approved-head`

#### Scenario: No head state
- **WHEN** the plan's tree passed its checks and no `head.state` is given
- **THEN** the merge is denied

#### Scenario: Failing tests at the merge
- **WHEN** `head.state` is up to date at the plan's tree and the plan's last check of that tree reported `verify.passed` false
- **THEN** the merge is denied by `invariant.verify`

### Requirement: [BAS-009] Over a hard cap the work stops
When the plan's usage is over a hard cap, the checks gate, the merge, and every retry, advance and resume SHALL be denied by `invariant.caps`, also when the plan's tree passed its checks.

#### Scenario: The checks gate over the token cap
- **WHEN** the check reports `verify.passed` true and `paths.protected` empty, and the plan's usage is over the token hard cap
- **THEN** the checks gate is denied by `invariant.caps`

#### Scenario: The retry over the cost cap
- **WHEN** the checks gate denied the plan's tree and the plan's usage is over the cost hard cap
- **THEN** the retry to implementing is denied by `invariant.caps`, and the plan escalates

### Requirement: [BAS-010] The same at both levels
BAS-005, BAS-008 and BAS-009 SHALL hold for a run whose lock chooses the public set's profile `default`, and for a run with Form 31's own configuration file, `.form31/form31.txtpb`, as it stands on trunk.

#### Scenario: The default level
- **WHEN** the lock chooses the public set's profile `default`, and in turn the check reports failing tests, a changed protected path, the head is stale, or the usage is over a hard cap
- **THEN** in each case the checks gate or the merge is denied by the invariant that the case breaks

#### Scenario: Form 31's own level
- **WHEN** form31 reads `.form31/form31.txtpb`, and in turn the check reports failing tests, a changed protected path, the head is stale, or the usage is over a hard cap
- **THEN** in each case the checks gate or the merge is denied by the invariant that the case breaks
