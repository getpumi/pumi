<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Pumi Authors
-->
## 1. Tests of the definition of done

Write each test first and run it with `go test` on its package to see it fail, or not compile, because the behavior is missing; note the failing run under the task.

- [x] 1.1 `api/events/events_test.go`: validation accepts an event whose `time` attribute is a timestamp and refuses one whose `time` is a string (`Verifies: WAI-004`).
  Seen failing: go test getpumi.dev/pumi/api/events: TestValidateRefusesATimeThatIsNotATimestamp
- [x] 1.2 `internal/controlplane/conformance/append.go`, run by `internal/controlplane/conformance_test.go`: an appended event comes back with the control plane's clock time as its `time` attribute, also when the appender gave another time, and its prevhash chains the stored event with that time (`Verifies: WAI-004`).
  Seen failing: go test ./internal/controlplane -run 'TestConformance.*/AppendWritesTheTime': TestConformanceInProcess/AppendWritesTheTimeFromTheClock, TestConformanceOverASocket/AppendWritesTheTimeFromTheClock, TestConformanceOverHTTP/AppendWritesTheTimeFromTheClock
- [x] 1.3 `internal/kernel/waits_test.go`: the `transition.fired` into a wait for a person has its cause and every other has none, for each cause of WAI-002: `cap_reached`, a retry denied by `invariant.caps`, `in_doubt`, `requestGrant` into an asking state, entering `awaiting-approval`, a gate denied by `gate.approval`, a retry denied by `core.attempts-left`, `failed` with a retry denied otherwise, an exception that cannot be argued and the wait for the tasks for a person; and the `escalation.raised` that follows holds the same cause beside its plan and question (`Verifies: WAI-001, WAI-002, WAI-003`).
  Seen failing: go test ./internal/kernel -run TestAWaitForAPersonHasItsCause: TestAWaitForAPersonHasItsCause/a_cap_reached, /a_retry_denied_by_the_caps, /in_doubt, /a_request_for_commands, /awaiting_the_approval_of_the_tree, /a_gate_denied_by_the_approval_policy, /a_retry_denied_for_no_attempts_left, /a_failed_run_whose_retry_no_policy_of_the_causes_denied, /an_exception_that_cannot_be_argued, /the_tasks_for_a_person
- [x] 1.4 `internal/cli/waits_test.go`: `pumi status` shows, for a plan whose last `transition.fired` has a wait cause, the cause in words and the time of that event, and no cause for a plan that runs or whose wait ended at a later `transition.fired` (`Verifies: WAI-004, WAI-005`).
  Seen failing: go test ./internal/cli -run 'TestStatusShowsTheCauseOfAnOpenWait|TestStatusNamesEveryCauseInWords': TestStatusShowsTheCauseOfAnOpenWait, TestStatusNamesEveryCauseInWords
- [x] 1.5 `cmd/pumi/golden_cap_test.go` and `cmd/pumi/golden_failed_test.go`: in the golden cases, the escalation on a cap has the cause cap reached and the one after a failed run whose retry `core.attempts-left` denied has the cause attempts used up (`Verifies: WAI-002, WAI-003`).
  Seen failing: go test ./cmd/pumi -run 'TestAnAgentRunAtItsWallTimeLimitEscalates|TestAnAgentRunAtItsTokenCapEscalates|TestAFailedAgentRunWhoseRetryIsDeniedEscalates': TestAnAgentRunAtItsTokenCapEscalates, TestAnAgentRunAtItsWallTimeLimitEscalates, TestAFailedAgentRunWhoseRetryIsDeniedEscalates (run once with the kernel's wait cause switched off, as the tests were written after the kernel code)

## 2. The work

- [x] 2.1 The protobuf schema: in `api/proto/pumi/events/v1alpha1/people.proto`, the enum `WaitCause` (`WAIT_CAUSE_UNSPECIFIED`, `WAIT_CAUSE_QUESTION`, `WAIT_CAUSE_APPROVAL`, `WAIT_CAUSE_ATTEMPTS`, `WAIT_CAUSE_CAP`, `WAIT_CAUSE_FAILED`, `WAIT_CAUSE_IN_DOUBT`) and `WaitCause cause = 3` on `EscalationRaised`; in `plans.proto`, `WaitCause wait_cause = 9` on `TransitionFired`; run `make generate`.
- [x] 2.2 `api/events`: validation refuses a `time` attribute that is not a timestamp.
- [x] 2.3 `internal/controlplane`: the service writes each appended event's `time` from its clock, in place of any the appender gave, beside the tenant.
- [x] 2.4 `internal/kernel`: work out the wait cause of each transition by WAI-001 and WAI-002 from the trigger, the action, the target state and the policies that denied the transitions tried before it, and write it on the `transition.fired` and on the `escalation.raised`.
- [x] 2.5 `internal/cli`: `pumi status` reads the wait cause and the time of each plan's last `transition.fired` and shows them in a column of the plans' table.
- [x] 2.6 `cmd/pumi`: write the golden cases again with `go test ./cmd/pumi -run TestGoldenCases -update`; when the `time` of the events differs from run to run, normalize it in `cmd/pumi/golden_play_test.go` as prevhash is.
