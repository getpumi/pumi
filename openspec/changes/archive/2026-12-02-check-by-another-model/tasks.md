<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Pumi Authors
-->
## 1. Tests of the definition of done (JDG-001 to JDG-012)

Write these first and run each with `go test` to see it fail; a build failure because a field or function is missing counts.

- [x] 1.1 In `cmd/pumi`, a test with a `Verifies:` line for JDG-012 that loads the level from a lock that chooses the public set's profile `default`, and from `.pumi/pumi.txtpb` of the repository, as the test of basic-checks BAS-010 does, and decides in turn: the conformance gate and its retry for a passing audit, a failing audit and an audit with no verdict; the ambiguity gate for a second opinion that agrees and one that disagrees; and the checks gate for a checking result that reports the empty implementation of JDG-011.
  Written in `cmd/pumi/judgment_test.go` after the kernel and the policies were in place, so it was not seen failing; its first run failed at the own level, see 10.2.
- [x] 1.2 In `internal/controlplane`, tests that decide with the public set's policies and the projections, with `Verifies:` lines for JDG-002 (pass, fail with attempts, fail with none, no verdict, fewer passing verdicts than reviewers) and JDG-006 (agree, disagree, override). In `internal/controlplane/policysets`, a test with a `Verifies:` line for JDG-010 that refuses a profile giving reviewers to `refinementCheck`.
  The tests of `internal/controlplane/judgment_test.go` were written after the policies and the projections, so they were not seen failing; the policy cases of 3.2 and the projection tests of 4.2 were seen failing first.
- [x] 1.3 In `internal/controlplane/projections`, tests with `Verifies:` lines for JDG-001, JDG-005 and JDG-009, each scenario of the three requirements a case.
- [x] 1.4 In `internal/kernel`, tests with `Verifies:` lines for JDG-003, JDG-004, JDG-007 and JDG-008 (two reviewers, no setting, restart in the middle of a round, a failed review), and for the kernel's part of JDG-011: the check's `ProjectChecks` names the plan's change.
- [x] 1.5 In `cmd/pumi-checks/main_test.go`, tests with a `Verifies:` line for JDG-011, one for each of its first four scenarios. Give each existing workspace of the tests of BAS-001 that expects `verify.passed` true a changed file outside the change, as the modified BAS-001 says.
- [x] 1.6 In `cmd/pumi/golden_play_test.go`, seeds of golden cases in `cmd/pumi/testdata/golden/first` for: the audit passes, the audit fails and the plan goes back to implementing, the audit gives no verdict and the plan escalates, the second opinion agrees, the second opinion disagrees, plan review with 2 reviewers, and an implementation that changes nothing stops at the checks gate.
  The cases are `audit-passes`, `audit-fails`, `audit-no-verdict`, `second-opinion-agrees`, `second-opinion-disagrees`, `plan-review-two-reviewers` and `checks-nothing-changed`, and one more, `checks-pass-gates-warn`, which shows that a warn response does not rescue a gate whose fact is missing. The scope, budgets, DCO and outside checks gates have no producer of their facts and no policy of their own in the public set, so the three audit cases give them their facts with the new case setting `gateFacts` and pass them by warning.

## 2. Schema (JDG-001, JDG-003, JDG-004, JDG-005, JDG-011)

- [x] 2.1 In `api/proto/pumi/facts/v1alpha1/review.proto`, change `AmbiguityOpinions` to the keys `plan` (1) and `invocation` (2), the second opinion's run, and the value `Opinions` (3) with `int64 questions = 1`, `repeated string disagreed = 2` and `repeated string models = 3`; document each field. In `api/facts`, raise `CatalogVersion` to `0.2.0`, since the change breaks the fact, and update `facts_test.go`: the version in `TestCatalogVersionAndBudget`, the keys of `ambiguity.opinions` in `want` (`plan`, `invocation`) and its value type in `TestValueTypeIsTheCedarType` (`{disagreed: Set<String>, models: Set<String>, questions: Long}`). The other `api/*_test.go` files and `conformance/` need no change: `conformance/scenarios.go` compares a `SecondOpinion` with `proto.Equal`, which a new field left false does not break.
- [x] 2.2 In `api/proto/pumi/workflow/v1alpha1/outputs.proto`, add `bool agrees = 3` to `SecondOpinion.Answer`: whether the answer agrees with the planning agent's own answer.
- [x] 2.2a In `api/workflow_test.go`, update `TestTheSecondOpinionAnswersEachQuestion`, which checks the exact fields of `SecondOpinion.Answer`, to expect `agrees` as well.
  Seen failing: `go test getpumi.dev/pumi/api getpumi.dev/pumi/api/facts`: TestTheSecondOpinionAnswersEachQuestion, TestCatalogIsTheV1Catalog, TestCatalogVersionAndBudget, TestValueTypeIsTheCedarType
- [x] 2.3 In `api/proto/pumi/events/v1alpha1/gates.proto`, add `string reason = 9` to `VerdictRecorded`: the reason for the verdict, which the kernel gives the next implementing run after a fail.
- [x] 2.4 In `api/proto/pumi/harness/v1alpha1/harness.proto`, add `string change = 4` to `ProjectChecks`: the plan's change, whose folder the check leaves out when it decides whether the implementation changes anything.
- [x] 2.5 Run `make generate`, then `make buf`. Until task 10.1 is done, `buf breaking` reports the change of `AmbiguityOpinions` in `review.proto`, and nothing else.

## 3. Cedar (JDG-002, JDG-006)

- [x] 3.1 In `api/policy/pumi.cedarschema`, give `ambiguity` the context attribute `ambiguityOpinions: {disagreed: Set<String>, models: Set<String>, questions: Long}` in place of the two opinions, and remove the type `Opinion`; give `retry` the optional attribute `conformanceAudit?: Counts`, documented as given only in the conformance audit's state. Update the schema tests in `internal/controlplane` and the literal in `internal/controlplane/warnings_test.go`.
- [x] 3.2 In `api/policy/public/gates.cedar`, add `gate.conformance` (pass > 0, pass >= reviewers, fail == 0), `gate.conformance.retry` (forbid retry when `context has conformanceAudit && context.conformanceAudit.fail == 0`) and `gate.ambiguity` (questions > 0 and no disagreed question). Add cases for each to `gates.tests.json`.
  Seen failing: `make cedar`: the new cases of `api/policy/public/gates.tests.json` (7 of 59 failed: the ambiguity cases fail to parse their context against the schema, and the conformance gate and retry cases are denied or allowed without their policy)
- [x] 3.3 In `api/policy/public/set.txtpb`, raise the version to `0.4.0`; update `api/policy/policy_test.go`.
- [x] 3.4 Run `make cedar`.

## 4. Projections (JDG-001, JDG-005, JDG-009)

- [x] 4.1 In `internal/controlplane/projections`, add a helper that returns the plan's round of the named invocation: the plan's invocations requested after its last `transition.fired` before the named invocation's request, with their results.
- [x] 4.2 Add the projection of `conformance.audit`, from the round's runs whose document names `pumi.events.v1alpha1.VerdictRecorded` and whose input tree is the head tree, missing for a retry whose gate is not `conformance`; change `plan.review` and `plan.changes` to read the round. Add the projection of `ambiguity.opinions`. Register both in `All()`.
  Seen failing: `go test getpumi.dev/pumi/internal/controlplane/projections`: TestConformanceAuditCountsTheVerdictsOfTheLastRound, TestPlanReviewCountsItsRound, TestPlanChangesAreDisagreedWhenAnyReviewOfTheRoundDoesNotAgree, TestAmbiguityOpinionsAreWhatTheSecondOpinionCameTo (no projection registered, and the round not counted)

## 5. Profiles (JDG-010)

- [x] 5.1 In `internal/controlplane/policysets` (`policysets.Load`), refuse a reviewers setting for a gate other than `planReview` and `conformance`, naming the gate.
  Seen failing: `go test getpumi.dev/pumi/internal/controlplane/policysets`: TestOnlyPlanReviewAndTheAuditCountJudges (7 subtests, `load` gave no refusal)

## 6. Kernel (JDG-003, JDG-004, JDG-007, JDG-008, JDG-011)

- [x] 6.1 Add `Reviewers map[string]int64` to `kernel.Config`, and wire it from the control plane's settings in `cmd/pumi/embedded.go` and in the harness of the golden cases. On the result of a run in a state whose invoke is a harness run in the gate role, while the round has fewer results than the gate's reviewers setting (at least one), request the state's next run caused by that result and fire no transition; rebuild the round from the log after a restart, so that a result causes at most one request.
  Seen failing: `go test getpumi.dev/pumi/internal/kernel`: a build failure, `k.cfg.Reviewers undefined (type Config has no field or method Reviewers)`; then, with only the field added, TestTwoReviewersTheSecondReviewIsCausedByTheFirstResult (the kernel decided planReview after the first review's result and requested no second review) and TestARestartInTheMiddleOfARoundRequestsNoOtherReview
- [x] 6.2 Give the task of a run whose output message is `SecondOpinion` the section `## The open questions` from the plan's last planning output. Keep the plan's last second opinion output, and give the next planning task the section `## The second opinion` while that output is later than the plan's last planning output.
  Seen failing: `go test getpumi.dev/pumi/internal/kernel`: TestTheSecondOpinionTaskListsTheOpenQuestions, TestPlanningAfterTheSecondOpinionGetsItsAnswers, TestAQuestionTheSecondOpinionDidNotAnswerDoesNotAgree
- [x] 6.3 Keep the reasons of the failing verdicts of the plan's last audit round, and give each implementing task the section `## The conformance audit's findings` while the plan's last audit round did not pass its tree.
  Seen failing: `go test getpumi.dev/pumi/internal/kernel`: TestImplementingAfterAFailingAuditGetsItsReasons, TestAFailingAuditWithNoReasonSaysNoneWasGiven
- [x] 6.4 Set `ProjectChecks.change` to the plan's name for every check that asks for the project's checks.
  Seen failing: `go test getpumi.dev/pumi/internal/kernel`: TestTheChecksNameThePlansChange (the check's change is "")
- [x] 6.5 In `internal/kernel/firstworkflow`, say in `answer-questions.md` that the input lists each question with the planning agent's answer and that the run reports its own answer and whether it agrees, with `agrees` false when it cannot answer; in `plan.md`, that the section `## The second opinion`, when there, gives the answers; in `audit-conformance.md`, to give the reason in `reason`; in `implement.md`, that the section `## The conformance audit's findings`, when there, names why the audit failed. Update the comments of the second-opinion, plan-review and conformance-audit states of `workflow.txtpb`.

## 7. Check program (JDG-011)

- [x] 7.1 In `cmd/pumi-checks`, after the protected-path check, report `verify.passed` false with the finding of JDG-011 when every changed path is under `openspec/changes/<change>/` of `ProjectChecks.change` or is left out as the archive of the archived change, and run no check command then.
  Seen failing: `go test getpumi.dev/pumi/cmd/pumi-checks`: TestAnImplementationThatOnlyTicksTheChangesTasksDoesNotPass, TestTheArchiveStepsWorkAloneDoesNotPass, TestNoChangeAtAllDoesNotPass (verify.passed true, a check command ran, no finding)

## 8. Golden cases

- [x] 8.1 Run `go test ./cmd/pumi -run TestGoldenCases -update` to write every case again, since the policy set digest changes, and check the new cases of task 1.6.

## 9. Checks

- [x] 9.1 Run `make build`, `make test`, `make lint`, `make imports`, `make spdx`, `make cedar` and `make buf`. Until task 10.1 is done, the only finding of `make buf` is `buf breaking`'s report of the change of `AmbiguityOpinions` in `review.proto`.
  `make buf` needs `AGAINST=HEAD` in the run's workspace, where `origin/main` is not a commit; its only finding is that report, and `buf lint` passes.

## 10. For a person

- [ ] 10.1 In `buf.yaml`, list `api/proto/pumi/facts/v1alpha1/review.proto` under `breaking.ignore`, with a comment that the change `check-by-another-model` reshapes the fact `ambiguity.opinions` (catalog 0.2.0) and that the next change to `buf.yaml` removes the entry, so that CI's `buf` job passes this pull request.
- [ ] 10.2 In `.pumi/pumi.txtpb`, which no change of a plan may touch, add `max_attempts { key: "conformance" value: 1 }` and `max_attempts { key: "ambiguity" value: 1 }` to `settings`, so that JDG-012's own-level scenario holds with the file as it stands: a decision about a gate with no `max_attempts` is denied (decision 0143), so without them the conformance and ambiguity gates are denied at that level. The test of 1.1 gives each of them one attempt when the file has none, and uses the file's own value once it has one.
