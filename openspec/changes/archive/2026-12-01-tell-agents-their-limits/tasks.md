<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## 1. Tests first (LIM-001 to LIM-004)

- [x] 1.1 In a new `internal/kernel/limits_test.go` (with `Verifies:` lines for LIM-001, LIM-002, LIM-003 and LIM-004), write failing tests: every agent state of the first workflow gets `## What this run may do` right after the project section; a check and an external action get only their task text; the retry of a stopped run has the section and still ends with `## Earlier work`; the configured commands, write paths and hosts appear as written and in order; the section's entries equal the capabilities of the document that `invocation.requested` records; the fixed paths appear only after plan review; the entry rule, the tool names, the three kinds of network access, empty lists, commands without the tool for running commands; and the closing words on refusals.
- [x] 1.2 In `internal/kernel/refinement_test.go`, check that the writing of a refinement plan's changes gets the section (LIM-001).
- [x] 1.3 In `cmd/pumi/project_test.go`, give the test configuration base capabilities and check that a run's recorded task lists them (LIM-002), through the whole command.
- [x] 1.4 Run the tests and keep the failing output for the pull request.

## 2. The section (LIM-001 to LIM-004)

- [x] 2.1 Add `limitsSection(c *harnessv1alpha1.Capabilities, fixed []string) string` to a new `internal/kernel/limits.go`, using `list` and `quoted` from `project.go`.
- [x] 2.2 In `request` of `internal/kernel/run.go`, pass `doc.GetCapabilities()` and `doc.FixedPaths` to `agentTask`, after both are set on the document, and in `agentTask` append the section right after the project section. Update the comments of `request` and `agentTask` to cite decision 0354.

## 3. Existing tests

- [x] 3.1 Update `TestEveryAgentTaskOfTheFirstWorkflowHasTheProjectSection`, `checkAgentTasks`, `TestALaterPlanningOutputReplacesTheDeclaredPaths` and `TestAnEmptyProjectSectionSaysEachListIsEmpty` in `internal/kernel/project_test.go`, which compare the whole text after the task text, so that they expect the new section after the project section.
- [x] 3.2 Run `go test ./cmd/pumi -run TestGoldenCases`; if a case's log changes, write it again with `-update` and check that the diff is only the new section's effect.

## 4. The shown run (LIM-005)

- [x] 4.1 In a new `cmd/pumi/shown_limits_test.go` (with a `Verifies:` line for LIM-005), add `TestShownImplementerGoesOnAfterARefusal`, skipped as the other shown runs are when `PUMI_SHOWN_CLONE` and `PUMI_SHOWN_PLAN` name no clone and plan: after `prepare`, put a first line in `.pumi/plan.md` that asks the agent to run `go version` once before its work, write the input tree again, run `embedded` on the spike workflow with `shownBase`, and check that the agent run's task has the section without `go version`, that its `invocation.result` has a refusal of a command beginning with `go version`, that its outcome is success and that its result tree is not the input tree. Show the log with `showLog`.
- [x] 4.2 Run it on a sign-in with Claude Code, in a cloud thread or on a person's computer, and keep its output for the pull request.

## 5. Checks

- [x] 5.1 Run `make build`, `make test`, `make lint`, `make imports` and `make spdx`.
