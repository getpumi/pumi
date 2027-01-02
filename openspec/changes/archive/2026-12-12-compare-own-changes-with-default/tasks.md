<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## 1. Tests of the definition of done

The behavior these tests check is on main since E12.1 to E12.3, so each may pass when it is first run. Run each with `go test` of `./cmd/pumi` and `-run` before any other change, and record under the task whether it failed and why, or that it passed at once and on which code it relies.

- [x] 1.1 `cmd/pumi/own_shadow_test.go`: the shadow settings of the level of `.pumi/pumi.txtpb` (`ownLevel`) are the settings of the public `default` (`publicDefaultLevel`), compared whole with `reflect.DeepEqual`, and the test names the first field that differs (`Verifies: SHD-008`).
  Passed at once: `go test ./cmd/pumi -run TestTheOwnLevelsShadowSettingsArethePublicDefaults` relies on the own lock's `shadow_profile` of E12.1 on main.
- [x] 1.2 `cmd/pumi/own_shadow_test.go`: a plan is played to its merge as `playToMerge` does, with an adjust that sets the control plane's `Shadow` to the own level's shadow settings; `pumi report --json` on its log (with `--log` on a copy, as `copyLogOf` makes, or in the clone) gives, for each gate with enforced decisions in the log, agreements plus disagreements plus not evaluated equal to that number, a stop of the cause approval, the log's tokens (`recordedUsage`) and the log's attempts. The log's attempts come from a new helper `recordedAttempts` beside `recordedUsage`: it walks the plan's `transition.fired` events of the log in order, counts each with the rule of `shared.Attempts` (`Counts`) under its gate when the gate is not empty, and fails the test when it counts none, so that the comparison proves something. The test compares the report's attempts map of the plan with that map whole, and names each gate whose count differs with both numbers. The test's comment says why it takes over a second (`Verifies: SHD-008`).
  Seen failing: go test ./cmd/pumi -run TestTheReportOfAPlanPlayedWithTheOwnShadowSettings: TestTheReportOfAPlanPlayedWithTheOwnShadowSettings (the log recorded no tokens, because the first-workflow test adapter made no model call).
  Once the adapter calls the model once in each agent run (`firstWorkflowRun`), it passes on the report code of E12.3.
  Seen failing: go test ./cmd/pumi -run TestTheReportOfAPlanPlayedWithTheOwnShadowSettings: TestTheReportOfAPlanPlayedWithTheOwnShadowSettings (after the rejection, with `compare` in `internal/cli/report_fold.go` counting no agreement, the report's comparison differed from the log's shadow decisions).
- [x] 1.3 `cmd/pumi/own_shadow_test.go`: a level clone whose configuration names the first workflow and no program for `metrics`, whose profile in use sets no metric threshold and whose lock names `default` of `public` as its shadow profile loads with shadow settings that have metric thresholds, with no refusal of MTR-005 (`Verifies: SHD-001`).
  Passed at once: `go test ./cmd/pumi -run TestShadowThresholdsLoadWithNoMetricsProgram` relies on `cmd/pumi/config.go` applying MTR-005 to the profile in use only (#317).
  After the rejection the test is `TestOnlyTheProfileInUsesThresholdsNeedAMetricsProgram` in `cmd/pumi/shadow_test.go`, going through `thresholdsChecked` of `cmd/pumi/embedded.go`.
  Seen failing: go test ./cmd/pumi -run TestOnlyTheProfileInUsesThresholdsNeedAMetricsProgram: TestOnlyTheProfileInUsesThresholdsNeedAMetricsProgram (with `thresholdsChecked` returning the shadow's thresholds, checkPrograms refused with MTR-005).

## 2. The work

- [x] 2.1 Where a test of section 1 fails, change the code of `cmd/pumi` or `internal/cli` that it shows wrong, and no other, until it passes; where none fails, change no code. Helpers that the tests share with `shadow_test.go`, `report_test.go`, `own_level_test.go` or `metrics_test.go` may move or gain a parameter, with their callers changed to match.
  No product code changed: `playToMerge` in `shadow_test.go` gained `playToMergeIn`, which returns the clone, and the test adapter's `firstWorkflowRun` in `forge_test.go` calls the model once per agent run.
- [x] 2.2 Run `make build`, `make test`, `make lint`, `make imports` and `make spdx`, and fix what they report.
