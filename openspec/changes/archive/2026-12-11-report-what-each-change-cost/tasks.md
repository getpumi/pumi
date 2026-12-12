<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Pumi Authors
-->
## 1. Tests of the definition of done

Write each test first and run it with `go test` on its package to see it fail, or not compile, because the behavior is missing; note the failing run under the task.

- [x] 1.1 `internal/cli/report_test.go`: on a `fakeLog` with two tracks, `pumi report` prints for each plan under its track and for each track the tokens, the cost in dollars, the wall time from `plan.added` to the last `transition.fired`, the attempts per gate (a `transition.fired` with `checks_pending` counts none), the enforced allows and denies per gate, and the counts of `warning.raised`, `override.recorded` and `ruling.reversed`; `--plan` and `--track` leave out the other plans; a plan whose events have no time has its wall time not known (`Verifies: RPT-001`).
  Seen failing: go test getpumi.dev/pumi/internal/cli -run Report: does not compile, Env.ReadLog and jsonReport are undefined (TestReportPrintsTheRunMetricsPerPlanAndTrack, TestReportLimitsItselfToTheNamedPlansAndTracks)
- [x] 1.2 `internal/cli/report_test.go`: the report lists each wait with its cause, start, end and length, an open wait with its length up to the log's last event, and per plan and track the number and total length of the waits of each cause (`Verifies: RPT-002`).
  Seen failing: go test getpumi.dev/pumi/internal/cli -run Report: does not compile, Env.ReadLog and jsonReport are undefined (TestReportListsEachStopWithItsCauseAndLength)
- [x] 1.3 `internal/cli/report_test.go`: the report pairs each `decision.made` with `MODE_SHADOW` with the enforced decision of its `cause`, counts agreements, disagreements and not evaluated per gate, lists the disagreements and the not evaluated with plan, gate, both outcomes and missing facts, and says that a log with no shadow decisions has none (`Verifies: RPT-003`).
  Seen failing: go test getpumi.dev/pumi/internal/cli -run Report: does not compile, Env.ReadLog and jsonReport are undefined (TestReportComparesTheEnforcedAndTheShadowDecisions)
- [x] 1.4 `internal/cli/report_test.go`: `pumi report --json` prints one JSON object that parses, with the cost in microdollars and lengths in seconds, and the same tokens, cost, attempts, stops and comparison counts as the text of the same log (`Verifies: RPT-004`).
  Seen failing: go test getpumi.dev/pumi/internal/cli -run Report: does not compile, Env.ReadLog and jsonReport are undefined (TestReportJSONHasTheNumbersOfTheText)
- [x] 1.5 `internal/cli/report_test.go`: the tokens and cost of each plan, track and the whole report are the sums of the usage of the `invocation.result` events of the plans they cover; an invocation with `invocation.started` and no `invocation.result` is listed as cut off with its spend not known, and the totals that cover it say how many runs cut off they leave out (`Verifies: RPT-006`).
  Seen failing: go test getpumi.dev/pumi/internal/cli -run Report: does not compile, Env.ReadLog and jsonReport are undefined (TestReportTotalsAreTheSumsOfTheRecordedUsage, TestReportWithALogReadsNoSession)
- [x] 1.6 `internal/controlplane/embeddedlog/copy_test.go`: `ReadCopy` reads the events of a copy of `log.jsonl` in a directory that is in no git clone, leaves out the lines after the position of a `head` file beside it, reads every line that chains when there is none, fails naming the line on a line that does not parse or does not chain, and creates, locks and changes no file (`Verifies: RPT-005`).
  Seen failing: go test getpumi.dev/pumi/internal/controlplane/embeddedlog -run ReadCopy: does not compile, ReadCopy is undefined (TestReadCopyReadsTheEventsOfACopyOutsideAClone, TestReadCopyLeavesOutTheLinesAfterTheHead, TestReadCopyReadsEveryLineWithNoHead, TestReadCopyFailsNamingTheLineThatDoesNotChainOrParse)
- [x] 1.7 `cmd/pumi/report_test.go`: a plan is played to its end with the fake adapters of `cmd/pumi`, its `log.jsonl` and `head` are copied to a new temporary directory, and `pumi report --log <copy>`, run with a working directory outside any git clone and no `--config`, prints the plan's report, whose tokens and cost, and those of `--json`, equal the sums of the usage of the copy's `invocation.result` events (`Verifies: RPT-005, RPT-006`).
  Seen failing: go test getpumi.dev/pumi/cmd/pumi -run TestReportReadsALogCopiedOutOfItsClone: does not compile, cli.Env has no field ReadLog (TestReportReadsALogCopiedOutOfItsClone)

## 2. The work

- [x] 2.1 `internal/controlplane/embeddedlog`: `ReadCopy(path string)` returns the events of a copied `log.jsonl`, checked as `Open` checks the lines (each parses as a Pumi event and chains by prevhash, up to the head of a `head` file beside it when there is one), through an `os.Root` of the copy's directory, without the clone, the lock or any write; share the line checks with `Open` rather than writing them twice.
- [x] 2.2 `internal/cli/report.go`: the report built from the events of a log in their order (tracks and plans from `plan.added`, invocations' plans from `invocation.requested`, usage from `invocation.result`, cut-off runs, attempts per gate, enforced and shadow `decision.made`, warnings, overrides, reversals and waits from `transition.fired` and its times), written as text and as JSON with `encoding/json`.
- [x] 2.3 `internal/cli/cli.go`: the command `report [--config <file>] [--log <file>] [--json] [--plan <plan>]... [--track <track>]...` in `commands` and in the usage text, whose closing paragraph also says that `report --log` reaches no control plane; without `--log` it reads every event through the person's session with `Query`, as `pumi status` does, and with `--log` it reads them through the new `Env.ReadLog func(path string) ([]*cloudeventsv1.CloudEvent, error)` and opens no session.
- [x] 2.4 `cmd/pumi/main.go`: wire `Env.ReadLog` to `embeddedlog.ReadCopy`.

## 3. Rework of the code review

- [x] 3.1 `internal/cli/report_fold_test.go`, `internal/cli/report.go`: an open wait ends at the last event of the whole log, whatever its type, so that the session and a copy report the same length (`Verifies: RPT-002`); the report queries every type.
  Seen failing: go test getpumi.dev/pumi/internal/cli -run Report: TestReportEndsAnOpenStopAtTheLastEventOfTheLog, TestReportListsEachStopWithItsCauseAndLength
- [x] 3.2 `internal/cli/report_fold_test.go`, `internal/cli/report_fold.go`: only the actions in `policy.Gates()` are gate outcomes (`Verifies: RPT-001`).
  Seen failing: go test getpumi.dev/pumi/internal/cli -run Report: TestReportCountsOnlyTheGatesAsGateOutcomes, TestReportPrintsTheRunMetricsPerPlanAndTrack, TestReportJSONHasTheNumbersOfTheText
- [x] 3.3 `internal/controlplane/embeddedlog`: `ReadCopy` resolves symbolic links first and reads the head file beside the resolved file, and says in its comment what it checks; `Open` and `ReadCopy` read the lines with one function, `readCommitted` (`Verifies: RPT-005`).
  Seen failing: go test getpumi.dev/pumi/internal/controlplane/embeddedlog -run ReadCopy: TestReadCopyFollowsALink
- [x] 3.4 `internal/cli`: `--plan` with a `--track` that does not hold the plan is an error; numbers and money with a sign are written sign first (`Verifies: RPT-001`).
  Seen failing: go test getpumi.dev/pumi/internal/cli -run Report: TestReportRefusesAPlanOutsideTheTracksNamed, TestReportWritesNumbersWithTheSignFirst
- [x] 3.5 Tests that could not fail now can: runs cut off with a start and a result, plans and stops with no times, the wall time of tracks and of the report, the open stop in the JSON, the plan named in the disagreement; the head hash, a head past the end, a malformed head and a last line with no newline in `ReadCopy`; the JSON keys written out in the test; `cmd/pumi` checks numbers through `--json` and the bytes of the copy.
- [x] 3.6 `internal/cli`: the event decoding and the first-`plan.added`-wins index are shared with `readPlans` (`eventData`, `indexPlan`); `report.go` is split into `report.go`, `report_types.go`, `report_fold.go`, `report_assemble.go` and `report_text.go`, and its tests into `report_test.go`, `report_fold_test.go`, `report_json_test.go` and `report_text_test.go`.
- [ ] 3.7 Write the rule of the attempts fact once, in `internal/shared`, and call it from `internal/cli` and `internal/controlplane/projections`: not done, because it touches paths outside the plan's declared paths (`internal/shared`, `internal/controlplane/projections`); the run stops with the question.
