<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## 1. Schema (SCP-001, SCP-003)

- [x] 1.1 In `api/proto/pumi/harness/v1alpha1/harness.proto`, add `repeated string declared_paths = 5` to `ProjectChecks`: the declared path patterns of the plan's last planning output, as globs relative to the workspace, none when the plan has none; the check reports the changed paths outside them and outside the plan's change folder as `paths.outside`. Say in the comment of `CheckingOutput` in `api/proto/pumi/workflow/v1alpha1/outputs.proto` that `pumi-checks` gives `paths_outside`.
- [x] 1.2 Run `make generate` and `make buf`.

## 2. Tests of the definition of done, written first (SCP-001 to SCP-007)

Write each test, run it, and record the failing run in a `Seen failing:` line under the task, as the earlier changes do.

- [x] 2.1 In `cmd/pumi-checks/main_test.go`, on workspaces made with git as the runner makes them, tests with a `Verifies:` line for SCP-001 and one for SCP-002, covering each of their scenarios: every change declared, a path outside (added, changed and deleted), the plan's own change folder, no declared paths, a pattern that cannot be read (status failed), the archive step's tree, another living spec after the archive, and no archived change named. Check that `paths.outside` names the input's change as its plan and the input's base tree and tree.
  Seen failing: go test ./cmd/pumi-checks: TestEveryChangeIsDeclared, TestAPathOutsideTheDeclaredPaths, TestThePlansOwnChangeFolderIsInside, TestNoDeclaredPaths, TestADeclaredPatternThatCannotBeReadFails, TestTheArchiveStepsTreeIsInsideThePlan, TestAnotherLivingSpecAfterTheArchiveIsOutside, TestNoArchivedChangeNamedLeavesTheLivingSpecsOutside (the output has no paths.outside)
- [x] 2.2 In `internal/controlplane/projections/checks_test.go`, tests of the projection of `paths.outside`: the value of the plan's last check of the head tree; missing when that check gives none, when its fact is for another plan, head tree or base tree than the check's document, and when the document has no base tree. Add `paths.outside` to the table of `projections_test.go` that covers each registered projection.
  Seen failing: go test ./internal/controlplane/projections: TestPathsOutsideIsTheLastCheckingResultForTheHeadTree, TestPathsOutsideIsMissingWhenTheLastCheckGivesNoneOrOneForAnother, TestPathsOutsideIsMissingWithNoBaseTreeInTheDocument (no projection is registered for paths.outside)
- [x] 2.3 In `api/policy/public/gates.tests.json`, cases for the scope gate: allowed by `gate.scope` with `pathsOutside` empty; denied with a path and the response enforce; allowed by `gate.warn` with a path and the response warn under the cap; denied at the cap; allowed by `gate.override`; denied by `gate.approval` with the approval required, nobody approved and `pathsOutside` empty.
  Seen failing: make cedar: the scope gate allows a tree with no path outside the plan (expected Allow, got Deny)
- [x] 2.4 In a new `internal/controlplane/scope_test.go`, tests that decide `scope` with the public set's policies and the real projections over a log with checking requests and results (as `basics_test.go` does for `checks`), with `Verifies:` lines for SCP-004 and SCP-005: no path outside passes by `gate.scope`; a path outside is denied under enforce; passes warned under warn, with a `warning.raised` for the gate; denied at the warnings cap; passes by a person's override with no warning; denied with the approval required and nobody approved; denied with no check of the head tree and with a fact for another plan or base tree; and `retry` after a denial is allowed with attempts left and denied with none.
  Seen failing: go test ./internal/controlplane (run with the policy `gate.scope` made `when { false }`, because the policy and the projection were written before this file): TestTheScopeGatePassesATreeWithNoPathOutside, TestTheApprovalRequiredForTheScopeGateDeniesATreeNobodyApproved (no policy permits the request)
- [x] 2.5 In a new `internal/kernel/scope_test.go`, kernel tests with a `Verifies:` line for SCP-003: the checking state's check gets the declared paths of the plan's last planning output, only the later one after planning ran again, none before any planning output, and the same after a restart. With a `Verifies:` line for SCP-006: after a `decision.made` that denies `scope` the implementing task has `## The scope gate's findings` naming each path of the last checking output's `paths.outside` (or none given); after a later scope decision that allows, it has none; the first implementing run and other tasks have none; and the denial is found again after a restart. Also a walk in `internal/kernel/firstworkflow/firstworkflow_test.go`, if one is missing, from scope denied with attempts left to implementing and with none to scope-escalated.
  Seen failing: go test ./internal/kernel: TestTheCheckGetsTheDeclaredPathsOfTheLastPlanningOutput, TestEveryCheckThatAsksForTheProjectChecksGetsTheDeclaredPaths, TestImplementingAfterTheScopeGateDeniedGetsThePathsOutside, TestAScopeDenialWithNoPathsGivenSaysNoneWasGiven, TestTheScopeDenialIsFoundAgainAfterARestart (no declared paths in the check's input; no section "## The scope gate's findings"). The walk of `firstworkflow_test.go` holds already, because the workflow has the scope state, so it was not seen failing.
- [x] 2.6 In `cmd/pumi`, a test with a `Verifies:` line for SCP-007, beside `TestTheBasicsHoldAtTheLevelsAProjectRuns`: at the level of a lock that chooses the public set's profile `default` and at the level of `.pumi/pumi.txtpb`, a checking request and result in the log with `paths.outside` empty decide `scope` allowed by `gate.scope`, and with `Makefile` in it denied.
  Seen failing: go test ./cmd/pumi -run TestTheScopeGateHoldsAtTheLevelsAProjectRuns: the repository's own file, no path outside the plan (scope: outcome OUTCOME_DENY by [], want allow true). Cause: `.pumi/pumi.txtpb` sets no `max_attempts` for the scope gate, and a decision about a gate with no `max_attempts` is denied (decision 0143), also with `paths.outside` empty. Given `max_attempts` for scope the same case passes. `.pumi/**` is protected, so the run could not add it. Michael chose on 2026-12-03 to give the scope gate two attempts, which a person added to `.pumi/pumi.txtpb`; the skip is removed and the case passes.

## 3. The check program (SCP-001, SCP-002)

- [x] 3.1 In `cmd/pumi-checks`, add a file `scope.go` with a function that returns, sorted and without repeats, the changed paths that match none of the declared patterns, leaving out every path for which `inChange` holds for the input's change, and, when an archived change is named, the paths of `leftOutByArchive` and each file of the change's archived folder (`archivedFile`). It refuses a pattern that `shared.CheckGlob` refuses.
- [x] 3.2 In `execute` of `main.go`, compute it from the same changed paths as the protected paths, give the status failed with the pattern in the log when a declared pattern cannot be read, and set `paths_outside` of the output with the plan `project_checks.change`, the input's base tree and the input tree. Update the package comment to say that the program also reports the paths outside the plan's declared paths.

## 4. The fact and the gate (SCP-004, SCP-005)

- [x] 4.1 In `internal/controlplane/projections/checks.go`, add the projection of `paths.outside`: the `paths_outside` of the check that `lastCheck` returns, only when it is for `keys.Plan`, the head tree and the base tree of the check's document, which must give one; missing otherwise. Register it in `All()`.
- [x] 4.2 In `api/policy/public/gates.cedar`, add the permit `gate.scope`: the kernel may pass the scope gate when `context.pathsOutside.isEmpty()`, with a comment that names this change's requirement SCP-004. Run `make cedar`.
- [x] 4.3 In `api/policy/public/set.txtpb`, raise the set's version to `0.5.0`, and update the tests that name `0.4.0` in `api/policy/policy_test.go`, `internal/controlplane/policysets/policysets_test.go` and `internal/controlplane/policysets/responses_test.go`.

## 5. The kernel (SCP-003, SCP-006)

- [x] 5.1 In `internal/kernel/project.go`, give `projectChecks` the plan's declared paths (`r.declared`, none when the plan has no planning output), and keep in `followChecks` the value of the last checking output's `paths_outside`.
- [x] 5.2 In `internal/kernel/run.go`, record for each plan whether its last `decision.made` for the action `scope` denied, as `auditDenied` is recorded for the conformance gate, and give an implementing task the section `## The scope gate's findings` while it did, with a `scopeFindingsSection` in `project.go` built with `findingsList` from the kept paths, each as code. In `internal/kernel/firstworkflow/implement.md`, say what the section means: the change touched paths outside the plan's declared paths; undo each change outside them, or stop and fail the run with the question when the plan needs it. Update the comment of state 7a in `internal/kernel/firstworkflow/workflow.txtpb` to say that the check gives `paths.outside` and the implementing task gets the paths after a denial.

## 6. Golden cases (SCP-004, SCP-005)

- [x] 6.1 In `cmd/pumi/golden_play_test.go`, give `checksGoodOutput`, `checksFailOutput`, the protected-path output and `checksNothingOutput` a `pathsOutside` for the case plan, `tree-0` and `tree-1`, with no value; in `cmd/pumi/golden_test.go`, take `paths.outside` out of `gateFacts` and its comment. Update `sources.md` of `checks-pass-gates-warn`: the scope gate now has its fact and passes warned, and the plan escalates at the budgets gate, whose fact is still missing.
- [x] 6.2 Add the golden cases `first/scope-outside`, where the check reports `Makefile` outside, the scope gate (enforce, 2 attempts) denies, the implementing task gets `## The scope gate's findings`, and the next check passes scope; and `first/scope-outside-warned`, where the response warn passes the scope gate with a warning; each with `settings.json`, `sources.md` and the seed.
- [x] 6.3 Run `go test ./cmd/pumi -run TestGoldenCases -update` to write every case again, since the policy set digest changes, and read the new cases' logs.

## 7. Checks

- [x] 7.1 Run `make build`, `make test`, `make lint`, `make imports`, `make spdx`, `make cedar` and `make buf`.

## 8. For a person

- [x] 8.1 In `AGENTS.md`, under "Layout", say that `cmd/pumi-checks` also lists the changed paths outside the plan's declared paths, which the scope gate reads.
