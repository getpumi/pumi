<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Pumi Authors
-->
## 1. Schema (BAS-001, BAS-002, BAS-003, BAS-004, BAS-007)

- [ ] 1.1 In `api/proto/pumi/harness/v1alpha1/harness.proto`, add the message `ProjectChecks` (`check_commands` 1, `protected_paths` 2, `archived_change` 3) and the field `project_checks` (5) to `Input`, documented as given only to a check whose state asks for it, so that an adapter that does not know the field never receives it.
- [ ] 1.2 In `api/proto/pumi/workflow/v1alpha1/workflow.proto`, add `bool project_checks = 13` to `Invoke`: the kernel gives the check the project's checks; only a state that starts a check may set it.
- [ ] 1.3 In `api/proto/pumi/workflow/v1alpha1/outputs.proto`, add `repeated string findings = 6` to `CheckingOutput`, the findings of a check that failed VERIFY or found a protected path, which the kernel adds to the next implementing task.
- [ ] 1.4 Run `make generate` and `make buf`.

## 2. Cedar (BAS-005, BAS-006, BAS-008, BAS-009)

- [ ] 2.1 In `api/policy/pumi.cedarschema`, add the action `checks` (principal Kernel, resource Plan, context `hardCaps`, `pathsProtected`, `usage`, `verifyPassed`), and document it as the gate of the checking states.
- [ ] 2.2 In `api/policy/invariants.cedar`, make `invariant.verify` and `invariant.protected-paths` forbid `merge` and `checks`, and add `checks` to the actions of `invariant.caps`. In `api/policy/core.cedar`, add the permit `core.checks` for the kernel's `checks`. Add cases to `core.tests.json` for `checks`: allowed, denied by each of the three invariants, and denied with a missing fact.
- [ ] 2.3 In `api/policy/policy.go`, add `checks` to `Gates()` and leave it out of `SettableGates()`, as confirmation is; update `policy_test.go` and the tests of the schema's actions in `internal/controlplane`.
- [ ] 2.4 In `api/policy/public/set.txtpb`, give the profile `default` the gate `checks` with `max_attempts: 2`, and raise the set's version to `0.3.0`.
- [ ] 2.5 Run `make cedar`.

## 3. Path patterns (BAS-002)

- [ ] 3.1 Move the glob matching of `internal/runner/paths.go` into `internal/shared` as an exported function that reports whether a path matches one of a list of globs and refuses a glob it cannot read, with its tests, and have the runner use it.

## 4. The check program (BAS-001, BAS-002, BAS-003)

- [ ] 4.1 Add the `main` package `cmd/pumi-checks`: it reads one `pumi.harness.v1alpha1.Invocation` line from standard input, writes one `Line` with the `Result` to standard output and its log to standard error, and for `--version` prints its name and version as the other binaries do. A task other than `run-checks` and an input with no base tree give the status failed.
- [ ] 4.2 For `run-checks`, first list the paths that differ between `refs/pumi/base` and the workspace's `HEAD` tree with git, using constant arguments only, and report `paths.protected` for the input's base tree and tree with the archive left out as BAS-003 says; then run the check commands in order through `sh` with constant arguments (the command in the environment), stop at the first that fails, and report `verify.passed` with `shared.Version()` as the gate version, and a finding for each failure with the command, its exit status and the last 40 lines of its output.
- [ ] 4.3 Tests in `cmd/pumi-checks/main_test.go`, each on a workspace made with git as the runner makes it, with `Verifies:` lines for BAS-001, BAS-002 and BAS-003.

## 5. Projections (BAS-005, BAS-008)

- [ ] 5.1 In `internal/controlplane/projections`, add the projections of `verify.passed` and `paths.protected`: from the plan's last invocation whose document names `pumi.workflow.v1alpha1.CheckingOutput` and that has a result, among those whose fact is for the head tree; `verify.passed` needs a gate version, and `paths.protected` needs the base tree of the invocation's document. Missing otherwise. Register both in `All()`, with tests.

## 6. Workflow (BAS-004, BAS-005)

- [ ] 6.1 In `internal/kernel/firstworkflow/workflow.txtpb`, give the states `checking` and `archived-checking` the gate `checks` and `project_checks: true`, and on result the transitions to scope (or archived-scope) on `checks`, back to implementing on `retry`, and to the escalated state on `escalate`. In `checking-escalated` and `archived-checking-escalated`, an answer goes back to implementing on `resume`. Update the comments, `testdata/workflow.dot` and `firstworkflow_test.go`.
- [ ] 6.2 In `internal/kernel/workflow/workflow.go`, refuse `project_checks` on a state that does not start a check, with a test case in `testdata`.

## 7. Kernel (BAS-004, BAS-007)

- [ ] 7.1 In `internal/kernel`, give the document of a check whose state sets `project_checks` the project's check commands and protected paths, and the plan's name as `archived_change` only when its input tree is the tree that the plan's last archive step that succeeded left, also after a restart.
- [ ] 7.2 Keep the findings of the plan's last checking result, and add the section `## The checks' findings` to the implementing task while the plan's last check did not pass its tree, as the spec gate's findings go to planning. Say in `internal/kernel/firstworkflow/implement.md` that the section, when there, names what the checks found.
- [ ] 7.3 Kernel tests with `Verifies:` lines for BAS-004 and BAS-007.

## 8. Tests at both levels (BAS-005, BAS-006, BAS-008, BAS-009, BAS-010)

- [ ] 8.1 In `internal/controlplane`, tests that decide `checks` and `merge` with the public set's policies and the projections of section 5, with `Verifies:` lines for BAS-005, BAS-008 and BAS-009, and for BAS-006 a case that warns and overrides every settable gate. In `internal/controlplane/policysets`, a test that refuses a profile that warns the checks gate or requires approval for it; in `internal/cli`, a test that `pumi override` refuses the gate `checks`.
- [ ] 8.2 Golden cases in `cmd/pumi/testdata/golden/first` for: the checks gate passes, failing tests go back to implementing, a protected path goes back to implementing, and no attempts left escalates; then run `go test ./cmd/pumi -run TestGoldenCases -update` to write every case again, since the policy set digest changes.
- [ ] 8.3 In `cmd/pumi`, a test with a `Verifies:` line for BAS-010 that loads the level from a lock that chooses the public set's profile `default`, and from `.pumi/pumi.txtpb` of the repository, appends a checking invocation and its result to the log, and decides `checks` and `merge` for failing tests, a changed protected path, a stale head and usage over a hard cap.

## 9. Checks

- [ ] 9.1 Run `make build`, `make test`, `make lint`, `make imports`, `make spdx`, `make cedar` and `make buf`.

## 10. For a person

- [ ] 10.1 In `AGENTS.md`, under "Layout" and "Commands", name `cmd/pumi-checks`, the check program of the component `checks`, and say that `make build` writes six binaries to `bin/`.
