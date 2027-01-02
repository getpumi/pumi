<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## 1. Tests of the definition of done (LIM-003, LIM-005)

- [x] 1.1 In `internal/kernel/limits_test.go`, add `TestARunThatReadsButRunsNoCommandsMayReadThroughAShell` with a `Verifies: LIM-005` line: a run with only the tool for reading files is told `readThroughAShell` and not `noCommands`; a run with only the tool for editing files is told `noCommands` and not `readThroughAShell`; a run with the tool for running commands is told neither. Change `TestCommandsWithoutTheToolToRunThemAreNotListed`, whose run reads and edits, to want `readThroughAShell`.
  Seen failing: go test getpumi.dev/pumi/internal/kernel -run 'TestARunThatReads|TestCommandsWithoutTheTool|TestTheSectionSaysNone': TestCommandsWithoutTheToolToRunThemAreNotListed (the section does not hold the shell sentence), TestARunThatReadsButRunsNoCommandsMayReadThroughAShell (the section of a run that only reads does not let it read through a shell)

## 2. The code (LIM-003, LIM-005)

- [x] 2.1 In `internal/kernel/limits.go`, in `limitsSection`, tell a run with the tool for reading files and not the tool for running commands the sentence of LIM-005, and keep the sentence of LIM-003 for a run with neither.
- [x] 2.2 Run the tests of `internal/kernel`; all pass.

## 3. Checks

- [x] 3.1 Run `make build`, `make test`, `make lint`, `make imports` and `make spdx`.
