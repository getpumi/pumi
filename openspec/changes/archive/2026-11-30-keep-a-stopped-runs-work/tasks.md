<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## 1. The runner keeps a stopped agent run's tree (SRW-001)

- [x] 1.1 Write failing tests in `internal/runner` (with `Verifies: SRW-001`), with new modes of the fake adapter where needed: an agent run that changes a file and exits with status 1 and no result at the gateway's token cap ends cap reached with the workspace's tree; one whose adapter reports failed ends failed with the tree; one that changes a file, ignores the stop and is killed after the grace period at its wall-time limit ends cap reached with the tree; one whose gateway totals cannot be read ends failed with the tree; one that changed a path outside its write paths and ends failed, or ends cap reached at the gateway's cap, keeps its outcome with no tree and a log line naming the path; one that completes after it wrote outside its paths still ends failed with no tree; one that is cancelled and killed with no result has no tree; the fallback after a limit that changes another file and reports failed carries the fallback's tree without the first adapter's file; a failed check that returns no tree still has none.
- [x] 1.2 Change the existing tests that state the old rule for agent runs that changed files before they failed: the `output file link` case of `TestABadOutputFileFailsTheInvocation` and `TestAFailedUploadFailsTheInvocation` in `internal/runner/run_test.go` now expect the workspace's tree, still with no output and no output files. Tests of failed runs that changed nothing, wrote outside their paths (`TestAWriteOutsideThePathsFailsTheInvocation`, `TestTheConfinementCheckHoldsOnTheSignInPath`, `TestOutputFilesOfAnInvocationThatFailsAreNotUploaded`) or wrote fixed paths (`internal/runner/fixed_test.go`), and failed checks (`internal/runner/checks_test.go`), keep expecting no tree. Cancelled runs keep today's behavior (`TestACancelStopsTheAdapter`).
- [x] 1.3 In `judge` of `internal/runner/adapter.go`, when the outcome is failed or cap reached and the invocation is an agent run, compute the resulting tree with `resultingTree` on every return path, including a missing or unreadable result, a non-zero exit, a meter failure, an output that does not parse and a failed upload; put it in the result, or, when `resultingTree` fails, keep the outcome and note in the log why there is no tree. Do the same in `attempt` of `internal/runner/run.go` when the adapter ran and the gateway's totals could not be read. Leave the success path, cancelled runs and checks as they are, and update the comments of `judge`, `RunOne` and `do` that cite decision 0249.

## 2. Output files only on success (SRW-005)

- [x] 2.1 Write failing tests in `internal/runner` (with `Verifies: SRW-005`), one for each outcome: succeeded stores and lists the files; an adapter that reports failed with an output file, one stopped at its wall-time limit that reports stopped with an output file, and one cancelled that reports stopped with an output file end with no output files in the result and only the log in the blob store.
- [x] 2.2 In `judge`, upload the output files only when the outcome is succeeded, so that the comment ("so that the blob store gets none of an invocation that fails") and the code agree; update the comment to name the outcomes.

## 3. The kernel starts the retry from the stopped tree (SRW-002, SRW-003)

- [x] 3.1 Write failing tests in `internal/kernel` and `cmd/pumi/trunk_test.go` (with `Verifies: SRW-002` and `SRW-003`): a retry after failed, a resume after cap reached with escalation, an in-doubt retry, a stop with no tree, another state next, a stop with no tree of another state between the stop and the retry, a restart between the stop and the retry, and a retry that succeeds with and without a tree of its own. Replace `TestAFailedResultsTreeIsNotThePlansTree`, which states the old rule.
- [x] 3.2 In `internal/kernel/run.go`, record the state of each of the plan's invocations when the kernel follows its `invocation.requested` (the plan's `state` at that point in log order, live and on replay, also for a reentry on `in-doubt`), and keep on `planRun` the stopped invocation, its tree, its outcome and its state, set when an `invocation.finished` with outcome failed or cap reached ends an invocation whose result carried a tree, and cleared when an invocation of the plan succeeds. On success with no result tree, move `head` to the invocation's input tree (from `k.documents`) when that is the stopped tree. In `request`, use the stopped tree as the input tree when the requesting state is the stopped invocation's state. The base tree and base commit stay the plan's.

## 4. pumi branch (SRW-003)

- [x] 4.1 Write failing tests in `internal/cli/branch_test.go` (with `Verifies: SRW-003`): a retry that succeeds with no tree after a stop makes `pumi branch` write the stopped tree and name the stopped invocation; a plan whose only changing invocation stopped is refused.
- [x] 4.2 In `internal/cli/branch.go`, as the kernel does, remember the last stopped invocation that carried a tree, replace it when another one stops with a tree and clear it on any success; read the input tree of each of the plan's `invocation.requested`; on a success with no result tree whose input tree is the remembered tree, take that tree as the plan's tree with the stopped invocation's name.

## 5. The agent is told (SRW-004)

- [x] 5.1 Write failing tests in `internal/kernel` (with `Verifies: SRW-004`): the task of an agent run that starts from a stopped tree ends with `## Earlier work`, naming the stopped invocation and how it ended; a first run, a run of another state and a check get no such section.
- [x] 5.2 Add `earlierWorkSection` to `internal/kernel/project.go` and append it last in `agentTask` when the request uses a stopped tree.

## 6. Checks

- [x] 6.1 Write the golden cases again with `go test ./cmd/pumi -run TestGoldenCases -update` if any changes, and check that the diff is only the new behavior.
- [x] 6.2 Run `make build`, `make test`, `make lint`, `make imports` and `make spdx`.
