# plan-scope Specification

## Purpose

A change that reaches outside the files its plan said it would touch is stopped or warned.

Agreed by 215039+WalkingDisaster@users.noreply.github.com on 2026-11-30.

## Requirements

### Requirement: [SCP-001] The check program reports the paths outside the plan
For `run-checks`, `form31-checks` SHALL report `paths.outside` for the input's change, base tree and input tree: each path added, changed or deleted between the trees that matches none of the declared path patterns of its input, read as the runner reads write paths, sorted. A path in the plan's own change folder, `openspec/changes/<change>/`, SHALL never count. A declared pattern that it cannot read SHALL match no path, and a finding SHALL name it.

#### Scenario: Every change is declared
- **WHEN** the declared paths are `internal/kernel/**` and `openspec/changes/c/tasks.md`, the change is `c`, and the input tree changes `internal/kernel/run.go` and `openspec/changes/c/tasks.md`
- **THEN** `paths.outside` is empty, for the plan `c`, the base tree and the input tree

#### Scenario: A change outside the declared paths
- **WHEN** the declared paths are `internal/kernel/**`, and the input tree changes `internal/kernel/run.go` and `Makefile` and deletes `cmd/f31/main.go`
- **THEN** `paths.outside` holds `Makefile` and `cmd/f31/main.go`, sorted

#### Scenario: The plan's own change folder
- **WHEN** the declared paths are `internal/**`, the change is `c`, and the input tree adds `openspec/changes/c/specs/x/spec.md` and `openspec/changes/c/design.md`
- **THEN** `paths.outside` is empty

#### Scenario: No declared paths
- **WHEN** the input gives no declared paths and the input tree changes `internal/kernel/run.go`
- **THEN** `paths.outside` holds `internal/kernel/run.go`

#### Scenario: A pattern that cannot be read
- **WHEN** the declared path patterns are `internal/[`, and the input tree changes `a.go`
- **THEN** the program completes, `paths.outside` holds `a.go`, a finding names `internal/[`, and the check commands run

### Requirement: [SCP-002] The archive step's work is inside the plan
When the input names the plan's change as archived, `paths.outside` SHALL leave out what BAS-003 leaves out of `paths.protected`, and each file of the change's archived folder, added under `openspec/changes/archive/` with a date before the change's name. Every other change outside the declared paths SHALL count.

#### Scenario: The archive step's tree
- **WHEN** the input names the change `c` as archived, the declared paths are `internal/**`, and the input tree moves `openspec/changes/c/` to `openspec/changes/archive/2026-12-03-c/` and changes `openspec/specs/plan-scope/spec.md`, which the archived folder has a delta for
- **THEN** `paths.outside` is empty

#### Scenario: Another living spec after the archive
- **WHEN** the same tree also changes `openspec/specs/other/spec.md`, for which the archived folder has no delta
- **THEN** `paths.outside` holds `openspec/specs/other/spec.md` and nothing else

#### Scenario: No archived change named
- **WHEN** the input names no archived change, the declared paths are `internal/**`, and the input tree changes `openspec/specs/plan-scope/spec.md`
- **THEN** `paths.outside` holds `openspec/specs/plan-scope/spec.md`

### Requirement: [SCP-003] The kernel gives the check the plan's declared paths
For a state whose invocation asks for the project's checks, the kernel SHALL give the check the declared paths of the plan's last planning output, and none when the plan has no planning output, also after a restart.

#### Scenario: After planning
- **WHEN** the plan's last planning output declares `internal/**` and `go.mod`, and the checking state's check is requested
- **THEN** the check's input holds the declared paths `internal/**` and `go.mod`

#### Scenario: Planning ran again
- **WHEN** a first planning output declares `internal/**`, a later one declares `cmd/**`, and the checking state's check is requested
- **THEN** the check's input holds only `cmd/**`

#### Scenario: After a restart
- **WHEN** the kernel restarts after the planning output and before the check is requested
- **THEN** the check's input holds the declared paths of the plan's last planning output

### Requirement: [SCP-004] The scope gate decides on the paths outside the plan
A policy of the public set SHALL permit the scope gate when `paths.outside` is empty. `paths.outside` SHALL be the one of the plan's last check of the head tree, and only when it is for the plan, the head tree and the base tree of the check's document. A missing fact SHALL deny. A denied gate SHALL send the plan back to implementing while it has attempts left, and otherwise escalate.

#### Scenario: The plan stays inside its declared paths
- **WHEN** the plan's last check of its tree reports `paths.outside` empty
- **THEN** the scope gate passes, by the policy `gate.scope`

#### Scenario: A path outside the plan
- **WHEN** the plan's last check of its tree reports `paths.outside` holding `Makefile`, the response is enforce, and the scope gate has attempts left
- **THEN** the scope gate is denied, and the plan goes back to implementing

#### Scenario: No attempts left
- **WHEN** the check reports `paths.outside` holding `Makefile` and the scope gate has no attempts left
- **THEN** the plan escalates

#### Scenario: No fact
- **WHEN** the plan's only check is of another tree, or its `paths.outside` is for another plan or base tree
- **THEN** the scope gate is denied

### Requirement: [SCP-005] The level decides whether a path outside stops or warns
With `paths.outside` holding a path, the scope gate SHALL be denied under the response enforce, and SHALL pass with a warning under the response warn while the open warnings are under the warnings cap. A person's override of the scope gate for the tree SHALL pass it. A profile that requires a person's approval for the scope gate SHALL deny a tree that no person approved, also when `paths.outside` is empty.

#### Scenario: Warned
- **WHEN** the response of the scope gate is warn, the open warnings are under the cap, and `paths.outside` holds `Makefile`
- **THEN** the scope gate passes, and a `warning.raised` names the scope gate

#### Scenario: Warned at the cap
- **WHEN** the response is warn, the open warnings are at the cap, and `paths.outside` holds `Makefile`
- **THEN** the scope gate is denied

#### Scenario: Overridden
- **WHEN** `paths.outside` holds `Makefile` and a person overrode the scope gate for the tree
- **THEN** the scope gate passes, and no warning is raised

#### Scenario: Approval required
- **WHEN** the profile requires a person's approval for the scope gate, `paths.outside` is empty, and no person approved the tree
- **THEN** the scope gate is denied

### Requirement: [SCP-006] The implementer is told which paths were outside the plan
After the scope gate denied the plan's tree, the task of each implementing run SHALL have a section `## The scope gate's findings` that lists each path of the plan's last `paths.outside`, or says that none were given, until a later scope decision for the plan allows. Any other task SHALL have no such section.

#### Scenario: The retry after a path outside
- **WHEN** the check reported `paths.outside` holding `Makefile`, the scope gate denied the tree, and the plan goes back to implementing
- **THEN** the implementing task has the section `## The scope gate's findings` naming `Makefile`

#### Scenario: After the scope gate passed
- **WHEN** a later check reported `paths.outside` empty and the scope gate passed, and the plan goes back to implementing for another gate
- **THEN** the implementing task has no section `## The scope gate's findings`

#### Scenario: The first implementing run
- **WHEN** the plan's first implementing run is requested
- **THEN** its task has no section `## The scope gate's findings`

### Requirement: [SCP-007] The same at both levels
SCP-004 and SCP-005 SHALL hold for a run whose lock chooses the public set's profile `default`, which enforces the scope gate, and for a run with Form 31's own configuration file, `.form31/form31.txtpb`, at the level its lock chooses on trunk, which warns it.

#### Scenario: The default level
- **WHEN** the lock chooses the public set's profile `default`, and in turn the check reports `paths.outside` empty or holding `Makefile`
- **THEN** the scope gate passes by `gate.scope`, and is denied, in that order

#### Scenario: Form 31's own level
- **WHEN** form31 reads `.form31/form31.txtpb`, no warning is open, and in turn the check reports `paths.outside` empty or holding `Makefile`
- **THEN** the scope gate passes by `gate.scope` with no warning, and then passes by `gate.warn` with a `warning.raised` that names the scope gate
