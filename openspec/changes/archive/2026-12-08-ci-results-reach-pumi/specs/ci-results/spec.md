<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## Purpose

While a change waits for the project's CI, Pumi reads the results for that exact code from GitHub and goes on when they are in. A person can still report the result of a check that GitHub does not know about.

Agreed by 215039+WalkingDisaster@users.noreply.github.com on 2026-12-08.

## ADDED Requirements

### Requirement: [CIR-001] The outside checks read the forge's results
The first workflow's `outside-checks` and `archived-outside-checks` states SHALL each start an external action with the forge action check results, the task `read-checks` and the output `pumi.forge.v1alpha1.CheckResults`, and SHALL decide the outsideChecks gate on its result, to `report-coverage` and to `awaiting-approval` as before. A read that fails SHALL run again, then escalate.

#### Scenario: After the push
- **WHEN** the plan's push succeeds in `pushing`
- **THEN** the plan enters `outside-checks`, which starts an external action with the forge action check results, the task `read-checks` and the output `pumi.forge.v1alpha1.CheckResults`

#### Scenario: Every required check passed
- **WHEN** the read of `outside-checks` reports `ci` passed for the head commit, and the level requires only `ci`
- **THEN** the outsideChecks gate passes on the read's result, and the plan goes on to `report-coverage`

#### Scenario: Under the archive step after the conformance audit
- **WHEN** the archived tree's push succeeds in `archived-pushing`
- **THEN** the plan enters `archived-outside-checks`, which reads the check results of the archived tree's head commit, and on a pass goes on to `awaiting-approval`

#### Scenario: A read that fails
- **WHEN** the read fails and the retry is denied
- **THEN** the plan waits in `outside-checks-escalated`

### Requirement: [CIR-002] Only the current head commit is read
The kernel SHALL put in the forge action of a read the plan's head commit of the read's input tree, the plan's newest tree, and the trunk. The runner SHALL fail a read whose output names another head commit, or holds a result for another commit, a result with no check name or a result that is not passed, failed or pending, and SHALL then record none of its results.

#### Scenario: The document of the read
- **WHEN** the plan `a1` with the trunk `main` enters `outside-checks` with the tree `t2`, after an earlier round read the head commit of `t1`
- **THEN** the document of the read names the forge action check results, the plan's head commit of `t2` and the trunk `main`

#### Scenario: A result for an older commit
- **WHEN** the forge adapter's output for the head commit `h2` holds a result for the commit `h1`
- **THEN** the read fails, no check.ingested is appended, and the log says that the result is for another commit

### Requirement: [CIR-003] Each result read is recorded
For a read that succeeds, the runner's report SHALL append one `check.ingested` for each result of the output, with the check's name, the head commit and the result, before the read's `invocation.finished`, so that the gate decided on the read's result reads them in `outside.checks`.

#### Scenario: Two results
- **WHEN** the read of the head commit `h` reports `ci` passed and `lint` pending
- **THEN** the log holds a check.ingested of `ci` passed and one of `lint` pending, both for `h`, appended by the runner's report of the read, before its invocation.finished

### Requirement: [CIR-004] A pending result keeps the plan waiting
When the outsideChecks gate denies the tree on a read's result, and the read reported a pending result or no result at all, the plan SHALL enter the reading state again, on advance, and read again, without escalating. When no result is pending, a denial SHALL escalate as before: a failed check stops the plan until a person acts.

#### Scenario: Pending, then passed
- **WHEN** the first read reports `ci` pending and the second `ci` passed, and the level requires `ci`
- **THEN** after the first read the plan enters `outside-checks` again with no escalation.raised, and after the second the gate passes

#### Scenario: Nothing reported yet
- **WHEN** the read reports no result, as before CI has started
- **THEN** the plan enters `outside-checks` again and reads again

#### Scenario: Failed
- **WHEN** the read reports `ci` failed and nothing pending, and the level enforces `ci`
- **THEN** the gate is denied, and the plan escalates to `outside-checks-escalated` and reads no more

#### Scenario: Failed while another is pending
- **WHEN** the read reports `ci` failed and `lint` pending
- **THEN** the plan reads again, and escalates once a read reports nothing pending

### Requirement: [CIR-005] Reads are spaced by an interval
The runner SHALL wait the configuration's `forge.check_interval`, one minute when it is not set, before it starts the forge adapter for each read, renewing the read's lease and stopping on a cancel; the wait SHALL not count in the read's usage. pumi SHALL refuse a negative interval. No field SHALL be added to the harness invocation for it.

#### Scenario: The interval
- **WHEN** the configuration sets `forge.check_interval` to 2 seconds and the runner runs a read
- **THEN** the forge adapter starts no sooner than 2 seconds after the runner claimed the read, and the read's seconds do not hold the wait

#### Scenario: Not set
- **WHEN** the `forge` section sets no `check_interval`
- **THEN** the runner waits one minute before each read

#### Scenario: Negative
- **WHEN** the `forge` section sets `check_interval` to -1 second
- **THEN** pumi refuses the configuration, naming `forge.check_interval`

#### Scenario: Cancelled while waiting
- **WHEN** the plan is cancelled while the runner waits before a read
- **THEN** the runner does not start the forge adapter, and reports the read cancelled

### Requirement: [CIR-006] A read in doubt runs again
For an external action in doubt whose forge action is check results, the kernel SHALL NOT ask the forge adapter whether it happened, and SHALL fire the state's transitions on in-doubt, whose retry reads again: a read changes nothing on the forge.

#### Scenario: pumi run stops during a read
- **WHEN** pumi run starts again while a read of the plan was requested and never finished
- **THEN** the kernel does not ask whether the read happened, and the plan's `outside-checks` state retries the read as a new invocation

### Requirement: [CIR-007] A person can still report a result
`pumi ingest` SHALL stay. A person's check.ingested for the head commit SHALL count in the decision on the next read's result, as the forge's do, and SHALL decide the gate again while the plan waits in `outside-checks-escalated` or `archived-outside-checks-escalated`.

#### Scenario: A check the forge does not see
- **WHEN** the level requires `ci` and `manual`, a person ran `pumi ingest <head> manual passed`, and the next read reports `ci` passed
- **THEN** the gate passes on that read's result

#### Scenario: After an escalation
- **WHEN** the plan waits in `outside-checks-escalated` after `ci` failed, and a person ingests `ci` passed for the head commit
- **THEN** the gate is decided again and passes

### Requirement: [CIR-008] No person brings CI results in
pumi run with the first workflow, also until merge approval, SHALL take a plan through its outside checks on the results that the forge adapter reads, with no `pumi ingest`.

#### Scenario: A run to merge approval
- **WHEN** pumi run takes a plan of the first workflow until merge approval with the test adapter as its forge adapter, whose reads report `ci` pending and then passed, and the level requires `ci`
- **THEN** the plan reaches `done` after `pumi approve`, the log has the forge's check.ingested of `ci` for the plan's head commit, and no `pumi` command other than `add` and `approve` was run
