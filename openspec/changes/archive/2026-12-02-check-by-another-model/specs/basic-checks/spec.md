<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## MODIFIED Requirements

### Requirement: [BAS-001] The check program runs the project's check commands
Pumi SHALL ship a check program, `pumi-checks`, for the check component `checks`. For the task `run-checks` it SHALL run the project's check commands that its input gives, in order, in the workspace, stop at the first that fails, write their output to its log, and report `verify.passed` for the input tree with its own version: true only when there is at least one command, each exits with status 0, and the implementation changes something (model-judgment JDG-011).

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
