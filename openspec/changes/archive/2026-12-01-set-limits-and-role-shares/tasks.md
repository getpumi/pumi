<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## 1. Schema (GRT-001)

- [x] 1.1 In `api/proto/pumi/config/v1alpha1/config.proto`, add `map<string, pumi.harness.v1alpha1.Capabilities> grants = 12;` to `Config`, commented as the grant of each agent role by the name of its model role, within the ceiling (decision 0355), and change the comment of `base` to say that its capabilities are the ceiling, which checks and external actions keep.
- [x] 1.2 Run `make generate` and commit the generated code in `api/gen`.

## 2. Tests first

- [x] 2.1 In a new `cmd/pumi/grants_test.go` (with `Verifies:` lines for GRT-001, GRT-004, GRT-005, GRT-007, GRT-008 and GRT-009), write failing table tests of `readConfig`: a file with a ceiling and grants is read with each grant as written, a grant for an unused role is accepted; the scenario of GRT-004 (one error names every item beyond the ceiling), each scenario of GRT-007 (narrower command, command beyond, shorter command), GRT-008 (write paths within, write paths beyond, a wildcard the ceiling does not cover), GRT-009 (tool, network access, host, narrower network) and GRT-005 (a grant with no network), each refusal naming the role and the item.
- [x] 2.2 In the same file (with a `Verifies:` line for GRT-003), test `checkGrants` on loaded workflows: a workflow with `plan-reviewer` and no grant for it, the refinement workflow's `refinement-checker`, and a role served only by `models.default_role`; and, through the whole command on a test clone, that `pumi run` with a waiting plan and a missing grant fails naming the role and leaves no new `invocation.requested` in the log.
- [x] 2.3 In a new `internal/kernel/grants_test.go` (with a `Verifies:` line for GRT-002), with `Config.Grants` set: the planning and implementing runs of the first workflow get the grants of `planner` and `implementer` as the capabilities of their recorded documents and in their sections; the retry of a stopped run gets its role's grant; a check gets `Base`'s capabilities; an agent run whose model role has no grant fails the request with an error that names the role.
- [x] 2.4 Update `TestRunTellsTheAgentTheCapabilitiesOfTheConfiguration` in `cmd/pumi/project_test.go` (`Verifies: LIM-002, GRT-002`) so that the ceiling holds `make test` and `GOWORK=off go vet` and the implementer's grant only `make test`, and check that the recorded document and the section hold only the grant.
- [x] 2.5 Run the new tests and keep the failing output for the pull request.

## 3. Code

- [x] 3.1 Add `Grants map[string]*harnessv1alpha1.Capabilities` to `kernel.Config` in `internal/kernel/run.go`. In `request`, for an agent run, set `doc.Capabilities` to a clone of the grant of `inv.GetModelRole()` before `agentTask` is called, and fail with an error that names the role when `Grants` is not nil and has none; when `Grants` is nil, as in wiring with no configuration file such as the golden cases, the run keeps `Base`'s capabilities. Update the comments of `Config.Base`, `request` and `agentTask` to cite decision 0355.
- [x] 3.2 Add a new `cmd/pumi/grants.go` with `checkGrantsWithin(path, file)` called from `readConfig`, which returns the errors of GRT-004 and GRT-005 for each grant in sorted role order, using `commandWithin` (GRT-007), `writePathWithin` (segment by segment, as GRT-008 says), and the tool and network comparisons of GRT-009, and `checkGrants(cfg, wfs...)`, which refuses the model roles of the workflows' agent runs (`wf.ModelRoles()`) that `grants` does not name (GRT-003). Update the comment of `readConfig`.
- [x] 3.3 In `runEmbedded` of `cmd/pumi/embedded.go`, call `checkGrants(cfg, wf, refinementWf)` right after `checkPrograms`, before the log is opened, and pass `Grants: cfg.file.GetGrants()` to `kernel.Config`; update its comment.

## 4. Existing tests

- [x] 4.1 Give the configuration files of the tests that run `pumi run` a grant for every model role of their workflows and of the refinement workflow, through a helper in `cmd/pumi` (`newCommandCloneWith` in `commands_test.go`, `levelConfig` in `level_test.go`, `shownConfig` and `specConfig` of the shown runs), and change the tests that add write paths or commands to the base capabilities (`branch_test.go`, `confirm_test.go`, `project_test.go`) to add them to the grants as well.
- [x] 4.2 Run `go test ./cmd/pumi -run TestGoldenCases`; the golden cases set no grants, so their logs must not change.

## 5. Checks

- [x] 5.1 Run `make build`, `make test`, `make lint`, `make imports` and `make spdx`.

## 6. After the run, by hand (GRT-006, GRT-010 to GRT-012)

- [x] 6.1 The build thread writes the ceiling of GRT-006 and the grants of GRT-010 to GRT-012 into `.pumi/pumi.txtpb`, which is protected, and shows that `pumi run --config .pumi/pumi.txtpb` starts with the build workflow and that the planning run's `invocation.requested` holds the planner's grant.
- [x] 6.2 In the same commit as the file, the build thread adds a test that reads `.pumi/pumi.txtpb` and checks its ceiling and grants against GRT-006 and GRT-010 to GRT-012, with `Verifies:` lines for those IDs.
