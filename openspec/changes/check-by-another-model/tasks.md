<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Pumi Authors
-->
## 1. Tests of the definition of done (JDG-001 to JDG-012)

Write these first and run each with `go test` to see it fail; a build failure because a field or function is missing counts.

- [ ] 1.1 In `cmd/pumi`, a test with a `Verifies:` line for JDG-012 that loads the level from a lock that chooses the public set's profile `default`, and from `.pumi/pumi.txtpb` of the repository, as the test of basic-checks BAS-010 does, and decides in turn: the conformance gate and its retry for a passing audit, a failing audit and an audit with no verdict; the ambiguity gate for a second opinion that agrees and one that disagrees; and the checks gate for a checking result that reports the empty implementation of JDG-011.
- [ ] 1.2 In `internal/controlplane`, tests that decide with the public set's policies and the projections, with `Verifies:` lines for JDG-002 (pass, fail with attempts, fail with none, no verdict, fewer passing verdicts than reviewers) and JDG-006 (agree, disagree, override). In `internal/controlplane/policysets`, a test with a `Verifies:` line for JDG-010 that refuses a profile giving reviewers to `refinementCheck`.
- [ ] 1.3 In `internal/controlplane/projections`, tests with `Verifies:` lines for JDG-001, JDG-005 and JDG-009, each scenario of the three requirements a case.
- [ ] 1.4 In `internal/kernel`, tests with `Verifies:` lines for JDG-003, JDG-004, JDG-007 and JDG-008 (two reviewers, no setting, restart in the middle of a round, a failed review), and for the kernel's part of JDG-011: the check's `ProjectChecks` names the plan's change.
- [ ] 1.5 In `cmd/pumi-checks/main_test.go`, tests with a `Verifies:` line for JDG-011, one for each of its first four scenarios. Give each existing workspace of the tests of BAS-001 that expects `verify.passed` true a changed file outside the change, as the modified BAS-001 says.
- [ ] 1.6 In `cmd/pumi/golden_play_test.go`, seeds of golden cases in `cmd/pumi/testdata/golden/first` for: the audit passes, the audit fails and the plan goes back to implementing, the audit gives no verdict and the plan escalates, the second opinion agrees, the second opinion disagrees, plan review with 2 reviewers, and an implementation that changes nothing stops at the checks gate.

## 2. Schema (JDG-001, JDG-003, JDG-004, JDG-005, JDG-011)

- [ ] 2.1 In `api/proto/pumi/facts/v1alpha1/review.proto`, change `AmbiguityOpinions` to the keys `plan` (1) and `invocation` (2), the second opinion's run, and the value `Opinions` (3) with `int64 questions = 1`, `repeated string disagreed = 2` and `repeated string models = 3`; document each field. In `api/facts`, raise `CatalogVersion` to `0.2.0`, since the change breaks the fact, and update `facts_test.go`.
- [ ] 2.2 In `api/proto/pumi/workflow/v1alpha1/outputs.proto`, add `bool agrees = 3` to `SecondOpinion.Answer`: whether the answer agrees with the planning agent's own answer.
- [ ] 2.2a In `api/workflow_test.go`, update `TestTheSecondOpinionAnswersEachQuestion`, which checks the exact fields of `SecondOpinion.Answer`, to expect `agrees` as well.
- [ ] 2.3 In `api/proto/pumi/events/v1alpha1/gates.proto`, add `string reason = 9` to `VerdictRecorded`: the reason for the verdict, which the kernel gives the next implementing run after a fail.
- [ ] 2.4 In `api/proto/pumi/harness/v1alpha1/harness.proto`, add `string change = 4` to `ProjectChecks`: the plan's change, whose folder the check leaves out when it decides whether the implementation changes anything.
- [ ] 2.5 Run `make generate`, then `make buf`. Until task 10.1 is done, `buf breaking` reports the change of `AmbiguityOpinions` in `review.proto`, and nothing else.

## 3. Cedar (JDG-002, JDG-006)

- [ ] 3.1 In `api/policy/pumi.cedarschema`, give `ambiguity` the context attribute `ambiguityOpinions: {disagreed: Set<String>, models: Set<String>, questions: Long}` in place of the two opinions, and remove the type `Opinion`; give `retry` the optional attribute `conformanceAudit?: Counts`, documented as given only in the conformance audit's state. Update the schema tests in `internal/controlplane` and the literal in `internal/controlplane/warnings_test.go`.
- [ ] 3.2 In `api/policy/public/gates.cedar`, add `gate.conformance` (pass > 0, pass >= reviewers, fail == 0), `gate.conformance.retry` (forbid retry when `context has conformanceAudit && context.conformanceAudit.fail == 0`) and `gate.ambiguity` (questions > 0 and no disagreed question). Add cases for each to `gates.tests.json`.
- [ ] 3.3 In `api/policy/public/set.txtpb`, raise the version to `0.4.0`; update `api/policy/policy_test.go`.
- [ ] 3.4 Run `make cedar`.

## 4. Projections (JDG-001, JDG-005, JDG-009)

- [ ] 4.1 In `internal/controlplane/projections`, add a helper that returns the plan's round of the named invocation: the plan's invocations requested after its last `transition.fired` before the named invocation's request, with their results.
- [ ] 4.2 Add the projection of `conformance.audit`, from the round's runs whose document names `pumi.events.v1alpha1.VerdictRecorded` and whose input tree is the head tree, missing for a retry whose gate is not `conformance`; change `plan.review` and `plan.changes` to read the round. Add the projection of `ambiguity.opinions`. Register both in `All()`.

## 5. Profiles (JDG-010)

- [ ] 5.1 In `internal/controlplane/policysets` (`policysets.Load`), refuse a reviewers setting for a gate other than `planReview` and `conformance`, naming the gate.

## 6. Kernel (JDG-003, JDG-004, JDG-007, JDG-008, JDG-011)

- [ ] 6.1 Add `Reviewers map[string]int64` to `kernel.Config`, and wire it from the control plane's settings in `cmd/pumi/embedded.go` and in the harness of the golden cases. On the result of a run in a state whose invoke is a harness run in the gate role, while the round has fewer results than the gate's reviewers setting (at least one), request the state's next run caused by that result and fire no transition; rebuild the round from the log after a restart, so that a result causes at most one request.
- [ ] 6.2 Give the task of a run whose output message is `SecondOpinion` the section `## The open questions` from the plan's last planning output. Keep the plan's last second opinion output, and give the next planning task the section `## The second opinion` while that output is later than the plan's last planning output.
- [ ] 6.3 Keep the reasons of the failing verdicts of the plan's last audit round, and give each implementing task the section `## The conformance audit's findings` while the plan's last audit round did not pass its tree.
- [ ] 6.4 Set `ProjectChecks.change` to the plan's name for every check that asks for the project's checks.
- [ ] 6.5 In `internal/kernel/firstworkflow`, say in `answer-questions.md` that the input lists each question with the planning agent's answer and that the run reports its own answer and whether it agrees, with `agrees` false when it cannot answer; in `plan.md`, that the section `## The second opinion`, when there, gives the answers; in `audit-conformance.md`, to give the reason in `reason`; in `implement.md`, that the section `## The conformance audit's findings`, when there, names why the audit failed. Update the comments of the second-opinion, plan-review and conformance-audit states of `workflow.txtpb`.

## 7. Check program (JDG-011)

- [ ] 7.1 In `cmd/pumi-checks`, after the protected-path check, report `verify.passed` false with the finding of JDG-011 when every changed path is under `openspec/changes/<change>/` of `ProjectChecks.change` or is left out as the archive of the archived change, and run no check command then.

## 8. Golden cases

- [ ] 8.1 Run `go test ./cmd/pumi -run TestGoldenCases -update` to write every case again, since the policy set digest changes, and check the new cases of task 1.6.

## 9. Checks

- [ ] 9.1 Run `make build`, `make test`, `make lint`, `make imports`, `make spdx`, `make cedar` and `make buf`.

## 10. For a person

- [ ] 10.1 In `buf.yaml`, list `api/proto/pumi/facts/v1alpha1/review.proto` under `breaking.ignore`, with a comment that the change `check-by-another-model` reshapes the fact `ambiguity.opinions` (catalog 0.2.0) and that the next change to `buf.yaml` removes the entry, so that CI's `buf` job passes this pull request.
