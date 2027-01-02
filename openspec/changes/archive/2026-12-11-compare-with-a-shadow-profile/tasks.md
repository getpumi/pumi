<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## 1. Tests of the definition of done

Write each test first and run it to see it fail, or not compile, because the behavior is missing; note the failing run under the task.

- [x] 1.1 `internal/controlplane/policysets/shadow_test.go`: a lock that names a shadow profile of the public set loads its settings beside those of the profile in use; a lock with one of the two fields, a set it does not pin, a profile the set does not have, or a shadow profile with a refused setting is refused with an error that names it; a lock with none loads no shadow settings (`Verifies: SHD-001`).
  Seen failing: go test getpumi.dev/pumi/internal/controlplane/policysets: does not compile, `Level.Shadow` is undefined (all tests of shadow_test.go).
- [x] 1.2 `internal/controlplane/shadow_test.go`: with shadow settings in the configuration, a gate decision is followed in the same append, after its warning, by a `decision.made` with `MODE_SHADOW`, the same action, plan, digest and log head, caused by the enforced decision, and the scope gate warned by the profile in use and enforced by the shadow gives an allow with a warning and a shadow deny; the merge action, a retry and a permission get no shadow decision; with no shadow settings the log is as before (`Verifies: SHD-002`).
  Seen failing: go test getpumi.dev/pumi/internal/controlplane: does not compile, `Config.Shadow` is undefined (the tests of shadow_test.go).
  Seen failing: go test getpumi.dev/pumi/internal/controlplane -run NeverAdded: TestAGateDecisionOfAPlanThatWasNeverAddedHasAShadowDenyToo (the deny of a plan that was never added had no shadow decision).
- [x] 1.3 `internal/controlplane/shadow_test.go`: a shadow profile that warns a gate the profile in use enforces appends no `warning.raised` for the shadow decision, and `warnings.open` stays the same; the decision that `Decide` returns is the enforced one (`Verifies: SHD-003`).
  Seen failing: go test getpumi.dev/pumi/internal/controlplane: does not compile, `Config.Shadow` is undefined (the tests of shadow_test.go).
- [x] 1.4 `internal/controlplane/shadow_test.go`: a shadow decision that would deny with a declared fact missing has `OUTCOME_NOT_EVALUATED` and names the fact in `missing_facts`; one that allows without the fact is an allow with no missing fact (`Verifies: SHD-004`).
  Seen failing: go test getpumi.dev/pumi/internal/controlplane: does not compile, `Config.Shadow` is undefined (the tests of shadow_test.go).
- [x] 1.5 `internal/controlplane/shadow_test.go`: the shadow decision of the budgets gate compares the same report with the shadow thresholds, and a metric that only the shadow checks and the report lacks makes it not evaluated, naming `budgets.breached` (`Verifies: SHD-005`).
  Seen failing: go test getpumi.dev/pumi/internal/controlplane: does not compile, `Config.Shadow` is undefined (the tests of shadow_test.go).
  Seen failing: go test getpumi.dev/pumi/internal/controlplane -run Metric: TestAMetricBothCheckAndTheReportLacksIsABreachNotAMissingFact (with the guard `b.NoValue && !measured` loosened, the shadow decision had no budgets.breached).
- [x] 1.6 `internal/controlplane/shadow_test.go`: more reviewers in the shadow profile for plan review and the conformance audit, and an outside check that only the shadow requires and that has not passed, make the shadow decision not evaluated, naming `plan.review`, `conformance.audit` and `outside.checks`; fewer reviewers give a shadow allow where the enforced decision denies (`Verifies: SHD-006`).
  Seen failing: go test getpumi.dev/pumi/internal/controlplane: does not compile, `Config.Shadow` is undefined (the tests of shadow_test.go).
  Seen failing: go test getpumi.dev/pumi/internal/controlplane -run 'Shadow|Stricter|Reviewers': TestAStricterResponseToACheckBothRequireIsADenyNotAMissingFact and TestAShadowDenyThatMoreReviewersDoNotCauseStaysADeny (with the guard `!d.Allow` of workThatDidNotRun left out), and TestMoreShadowReviewersAreNotEvaluatedNamingTheVerdictsFact (with the shadow Reviewers not cloned).
- [x] 1.7 `internal/kernel/shadow_test.go`: a log whose gate decision allows and whose shadow decision, right after it and its warning, denies moves the plan on as without the shadow, with no retry or escalation, also after a restart that reads the log again (`Verifies: SHD-003`).
  Seen failing: go test getpumi.dev/pumi/internal/kernel -run 'AShadow|AWriteEndsAtTheShadow': TestAShadowDenyMovesThePlanOnAsWithoutIt (live, after a restart) and TestAWriteEndsAtTheShadowDecisionThatFollowsTheDecisionAndItsWarning.
  Seen failing: go test getpumi.dev/pumi/internal/kernel -run TestTheKernelReadsTheWhole: TestTheKernelReadsTheWholeWriteOfAWarnedDecisionWithAShadowDecision (with `Limit: 2` in the kernel's query of the write, it ended at 8, not 9).
- [x] 1.8 `internal/cli/warnings_test.go`, beside `TestOverrideRefuses`: `pumi override` of a gate whose only denial of the plan is a shadow decision is refused (`Verifies: SHD-003`).
  Seen failing: go test getpumi.dev/pumi/internal/cli -run TestOverrideTakesNoShadow: TestOverrideTakesNoShadowDecisionForADenial (the override of budgets was recorded against the shadow decision).
- [x] 1.9 `cmd/pumi/shadow_test.go`: the same plan played to its merge with a lock that names no shadow profile and with one whose shadow profile differs in reviewers, thresholds, outside checks, responses and parallelism requests the same invocations with the same documents and fires the same transitions; only the second log has shadow decisions, one after each gate decision; the published merge decision is the enforced one with `Pumi-Mode: enforced` (`Verifies: SHD-002, SHD-003, SHD-007`).
  Seen failing: go test getpumi.dev/pumi/cmd/pumi -run TestTheWiringGivesTheShadowSettings: TestTheWiringGivesTheShadowSettingsToTheControlPlaneOnly (the level's shadow settings did not reach the control plane's configuration). TestAPlanPlayedToItsMergeIsTheSameWithAShadowProfile was written after the control plane and the kernel were done and was not seen failing.
- [x] 1.10 `cmd/pumi/own_level_test.go`: the level of `.pumi/pumi.txtpb` names `default` of the public set as its shadow profile beside `self-development` of `pumi`, and has shadow settings (`Verifies: SHD-008`). It fails until task 3.1 is done.
  Seen failing: go test getpumi.dev/pumi/cmd/pumi -run TestTheOwnLockNamesThePublicDefault: TestTheOwnLockNamesThePublicDefaultAsItsShadowProfile (the lock names no shadow profile yet).

## 2. The work

- [x] 2.1 The protobuf schema: `shadow_profile` and `shadow_profile_set` on `pumi.policy.v1alpha1.Lock`; `OUTCOME_NOT_EVALUATED` in `DecisionMade.Outcome` and `repeated string missing_facts` on `DecisionMade`, with comments; `make generate`, and `make buf` to see that nothing breaks.
- [x] 2.2 `internal/controlplane/policysets`: `Load` reads the shadow profile with the same checks as the chosen one and returns its settings in `Level.Shadow` (nil when the lock names none), refusing what SHD-001 refuses.
- [x] 2.3 `internal/controlplane`: `Config.Shadow`, the shadow settings; `decide` of a gate of `policy.Gates()` also decides the same question at the same position with the shadow settings and the same policies, with no warning, and records it with `MODE_SHADOW`, the enforced decision as its cause, and `OUTCOME_NOT_EVALUATED` with `missing_facts` where SHD-004 and SHD-006 say; `decideAndAppend` appends it last in the same append. The projection of `budgets.breached`, which today compares the report with the thresholds of the measurement's document, takes the thresholds to compare with, so that the shadow uses its own (SHD-005). `Reevaluate` and the attestation keep reading only enforced decisions.
- [x] 2.4 The readers of `decision.made` skip shadow decisions: the kernel's index and the end of a decision's write (`writeEnd` reads every event of the write that the decision caused), `pumi override`'s last denial, and any other reader that `grep` finds that takes a decision for the enforced one.
- [x] 2.5 `cmd/pumi`: the wiring gives the level's shadow settings to the control plane only; the kernel, the runner and the check programs keep reading the settings of the profile in use.

## 3. For a person

- [x] 3.1 In `.pumi/pumi.lock.txtpb`, add `shadow_profile: "default"` and `shadow_profile_set: "public"` after `profile_set`, and say in the file's comment that Pumi's own runs record what the public default would have decided (SHD-008).
