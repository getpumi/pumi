<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## Background

Epic [getpumi/pumi#182](https://github.com/getpumi/pumi/issues/182). Decisions of this grooming: [0673](https://github.com/getpumi/design/blob/main/decisions/0673-the-runner-fix-epic-works-from-a-fresh-review-at-main.md) to [0675](https://github.com/getpumi/design/blob/main/decisions/0675-six-runner-fix-plans-git-plumbing-first.md) (getpumi/design#253). Takes in getpumi/pumi#180, #181 and #322; #319 is out; #316 is closed; the API key leak was fixed by hand in getpumi/pumi#347.

- **Specification rule (0674).** Each plan is specified by the defects it fixes. The cleanup of the code a fix touches (one outcome decision, state returned rather than set inside steps, names that mean one thing, a rule written once, tests that can fail) is in the plan's design and tasks; the code review trial judges it. Cleanup that no fix touches, including moving files by purpose, waits for the refactor epics (0661).
- **Defects found by the full review of internal/runner at fb2a597**, by plan:
  - Git: copyObjects (git pack-objects piped into index-pack) blocks for good when index-pack ends early (reproduced); reading a file of a missing commit returns nothing and no error, so a quote uses no parser module (against QIX-003); readMarkers fails an update on a path with a space.
  - Lease and outcome: the report is sent after the keeper found the lease lost; one unreachable log batch at the report drops a known result and stops Run (both reproduced); an evidence rerun starts after the lease is lost (all against 0666). settle's outcome depends on how the adapter exits (an unpriced figure gives CAP_REACHED or CANCELLED instead of FAILED), and the meter-failure return drops the adapter's refusals (against 0249). A FAILED evidence check keeps output, output files and tree (against settle's rule and 0351). model_role.switched is recorded when no budget is left for the fallback run, which never runs; no decision covers it.
  - Evidence and quotes: quote resolution has no wall limit and is not counted in what the judge spent; a cancel during quotes keeps half-resolved output; usage seconds end at the adapter's exit, before quotes and reruns (0204's reading needs a decision).
  - Adapter start and credentials: #180, the adapter is hashed, then started by path, and the wait between them can last a whole check interval. Follow-ups of #347: the forge token and the credential variables are two implementations of one rule; pumi run's own git commands inherit its whole environment; outputOf refuses an output that holds the forge token but not one that holds a provider key.
  - Tests: #181's four tests; 37 of 109 removed guards left the tests passing; tests that wait out real time (about 25 s) or copy a 25 MB binary per test.
  - Spend: #322, a run's usage reaches only the log while it runs, and HeartbeatRequest carries no usage; a fix needs an api change and a decision.
- **First plan's build (0675)** also tries 0506 (update to main) and 0548 (follow-up proposals) on real GitHub: a comment-only review and a hand merge to main while the plan waits for approval.

## Rough definition of done

the spend so far of a running invocation is in the log during the run, per Michael's decision on how; `pumi status` or `pumi report` shows it; a test shows it for a run that is cut off.

## Decision on how the spend is recorded

Michael chose on 2026-12-17, before this plan's build, how a run's spend is recorded while it runs (getpumi/pumi#322; recorded as decision 0685 in getpumi/design):

- Each heartbeat that the runner sends carries the runner's count of the invocation's usage so far: the tokens, the cost in microdollars and the seconds since the adapter started. On the gateway path the count is the gateway's totals so far; on the sign-in path it is the runner's count of the adapter's usage figures. HeartbeatRequest gets a field for it (an api change).
- When the count differs from the last one recorded for the invocation, the control plane appends an event with the usage so far. A heartbeat with the same count appends nothing.
- A run that ends without a report, such as one whose process is killed or whose lease expires, counts the last usage so far that was recorded for it, so a plan's totals include it; the loss is at most one heartbeat interval.
- `pumi status` or `pumi report` shows the usage so far of a running invocation. A harness that passes no usage figures while it runs, such as Codex, shows none until it ends, and a cut-off run with none recorded is shown as having no reported spend.
- The usage of invocation.result stays the one that counts for a run that reports.

## The api change

- `pumi.runner.v1alpha1.HeartbeatRequest` gets `pumi.events.v1alpha1.InvocationResult.Usage usage = 3`, the runner's count so far, unset when it has none (SPD-001). runner.proto already imports invocations.proto. Adding a field and a message is not breaking for `buf breaking`.
- A 29th event type, `dev.getpumi.usage.recorded`, with the data `pumi.events.v1alpha1.UsageRecorded` in invocations.proto: `string invocation = 1`, `int64 lease_number = 2`, `InvocationResult.Usage usage = 3`. Only the control plane appends it (`AppenderControlPlane` in `api/events/append.go`), with the control plane's source, as it appends the lease events, and the invocation as its subject. The budget of 28 event types of decision 0017 in `api/events/events_test.go` becomes 29, by the decision recorded on the budget (#322), and the change's delta `specs/arbitration/spec.md` modifies ARB-016 to 29 event types within a budget of 29, with its scenario of the event types expecting 29 and `usage.recorded`'s only appender, the control plane.
- `make generate` writes `api/gen` again, the new JSON Schema bundle of `UsageRecorded` included.

## The runner

- One place counts the usage so far: a small `spend` value of the run (`internal/runner/spend.go`) with its own mutex, because the keeper's goroutine sends heartbeats while the run goroutine opens and closes the gateway after a supervision restarts the keeper. It holds the usage of the attempts that ended (the first run's on a fallback), the time the first adapter started, and the current attempt's source: the open gateway token, or the meter, or nothing. `soFar()` returns nil when no count exists (no gateway and no figure yet), else the earlier attempts' usage plus the gateway's `Totals(token)` or the meter's `current()`, and the whole seconds since the first adapter started, rounded up as `wholeSeconds` rounds the result's seconds. When the gateway is closed, `closeGateway` hands its final totals to `spend`, so that the keeper's heartbeats during an evidence check carry the adapter's final count. A gateway whose totals cannot be read leaves that heartbeat without usage; the error is noted once in the log.
- `run.heartbeat` puts `soFar()` in the request; it is the one place that builds a HeartbeatRequest, for the supervisor and the keeper alike.
- The meter keeps counting as before; `meter.current` is what `soFar` reads, and the meter says whether it has seen a figure, so that a sign-in run with none carries no usage.

## The control plane

- `invocationState.apply` keeps the last `usage.recorded` of the invocation.
- Heartbeat, after `current` and `renew`, calls `recordUsage(invocation, number, usage)`: when the usage is set and its tokens or cost differ from the last recorded (none counting as zero), it appends `usage.recorded` on the condition that the invocation is still at the version it read, reading the state again and retrying on a conflict, as `appendExpiry` does, and stopping with the aborted error when the lease is no longer held. Seconds alone do not make a new event.
- Report, Claim and the expiry already retry or re-read on a conflict of the invocation's version, so an event between them changes no outcome.

## The report

- `reportTypes` adds `usage.recorded` and the three lease events. For each invocation of a plan, the fold keeps the last `usage.recorded` and whether its last lease ended (`lease.granted` opens it, `lease.released` and `lease.expired` end it).
- `finish` adds, for each started invocation with no result, its last recorded usage to the plan's tokens and cost, and lists it as running (last lease not ended) or cut off. One with no recorded usage counts as a run with no reported spend.
- JSON: `cut_off` and `cut_off_runs` keep their meaning, the invocations cut off and their number; a plan gains `running`, the invocations running, and `spend_so_far`, one entry `{invocation, running, reported, tokens, cost_microdollars, seconds}` for each invocation with no result; the metrics gain `unreported_runs`, the runs with no result and no recorded usage, whose spend the totals leave out. The text writes `running: <invocation>, spend so far <tokens> tokens, <cost>, <length>` or `running: <invocation>, no reported spend yet`, `cut off: <invocation>, last recorded spend <tokens> tokens, <cost>` or `cut off: <invocation>, no reported spend`, and `leaves out: the spend of 1 run with no reported spend`.
- The usage fact (`internal/controlplane/projections`) does not change: a result counts, and an invocation in doubt counts its whole budget (decision 0199). A test shows that `usage.recorded` changes neither (SPD-003).
- `pumi status` does not change; the report shows the spend so far.

## Cleanup of the code the fix touches (decision 0674)

- The run's usage so far is computed in one place, `spend`, and returned, not set inside the supervisor and the keeper.
- The control plane's rule for when a usage is recorded is written once, in `recordUsage`, and the report's rule for a run with no result once, in `finish`.

## The tests

- api: the field of HeartbeatRequest and the event type, its data and its appender, by name, so that they compile before the code.
- runner: fake service records the usage of each heartbeat; fake gateway totals that grow; a fake adapter mode that passes two figures and then waits.
- control plane: a case of the conformance suite in `internal/controlplane/conformance/runner.go`.
- report: built logs in `internal/cli/report_test.go`.
- end to end: `cmd/pumi`, with `shortLease`, so that heartbeats come every 2 s, and a new test adapter mode that makes one model call through the gateway and then waits; it stops pumi run while the run holds its lease, and the next pumi run expires that lease at start (decision 0588).
