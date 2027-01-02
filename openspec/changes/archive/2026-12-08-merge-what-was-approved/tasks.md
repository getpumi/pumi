<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## 1. Schema (AMG-004, AMG-006, AMG-009)

- [x] 1.1 In `api/proto/pumi/harness/v1alpha1/harness.proto`, add `string decision = 8` to `ForgeAction`: for a merge, the decision.made that allowed it, as the protojson of its CloudEvent, which the adapter writes after the merge as the git note of the merge commit in `refs/notes/pumi` and pushes (AMG-006). Say in the comments that `merge_message` ends with the attestation trailers (AMG-003), that the merge status is asked with the merge's own `merge_message` and `head_commit` (AMG-009), and that the head state answers `pumi.facts.v1alpha1.HeadState` for the head commit (AMG-001).
- [x] 1.2 In `api/proto/pumi/events/v1alpha1/invocations.proto`, add `string harness = 11` to `InvocationResult`: the name, in the configuration, of the harness adapter that ran an agent run, of the fallback's adapter when the fallback ran; empty for an invocation that runs no model (AMG-004).
- [x] 1.3 In `api/events/append.go`, let `AppenderKernel` append `merge.performed`, for a merge in doubt that the forge adapter says happened (AMG-009), with a comment, and change `api/events/append_test.go` to match.

  Seen failing: `go test getpumi.dev/pumi/api/events`: TestAppendTableIsDecision0156, TestMayAppend
- [x] 1.4 Run `make generate` and `make buf`. Add the new fields to the tests of the `api` module that list the fields of `ForgeAction`, the runner's `Invocation` and `InvocationResult`, such as `api/harness_test.go`, `api/runner_test.go`, `api/workflow_test.go` and the tests in `api/events`, as their failures say.

  Seen failing: `go test getpumi.dev/pumi/api`: TestTheHarnessInvocationOfAnExternalActionHasTheForge, TestTheInvocationResultNamesTheHarness

## 2. Tests of the definition of done, written first (AMG-001 to AMG-010)

Write each test, run it with `go test` of its package (a package of the `api` module by its import path; the conformance module only with `make test`), and write the failing run in a `Seen failing:` line under the task. Each test has a `Verifies:` line that names its requirements.

- [x] 2.1 In `internal/kernel/firstworkflow/firstworkflow_test.go`, for AMG-001: `ready-to-merge` starts an external action with `forge_action: KIND_HEAD_STATE`, the task `read-head` and the output `pumi.facts.v1alpha1.HeadState`, and decides merge on result to `merging`, retry to implementing (or archived implementing) and otherwise escalates; on failed and in-doubt it retries itself, otherwise escalates; on cap_reached it escalates. Change the walks that reach `merged` so that `ready-to-merge` goes on on its result, not on entry, and add the task `read-head` to the tasks that must have a text file.

  Seen failing: `go test ./internal/kernel/firstworkflow`: TestEveryTaskHasItsTextFile, TestWalks, TestAFailedInvocationRunsAgainThenEscalates, TestReadyToMergeReadsTheHeadStateAndDecidesTheMergeOnIt
- [x] 2.2 In `internal/controlplane/projections`, a test for AMG-002: `head.state` is the value of the plan's last succeeded head state read whose document names the head commit of the keys; it is missing with no such read, for another head commit, and with keys that name no head commit. In `internal/controlplane/merge_gates_test.go` (or a new `internal/controlplane/merge_test.go`), with no extra projection and no test policy: the merge is allowed for a read that reports the head commit up to date at the decided tree, with VERIFY passed and no protected path, and its basis holds `head.state`; denied by `invariant.approved-head` when not up to date or at another tree; denied with no read. In `api/policy/core.tests.json`, cases for the new `core.merge` permit, which `make cedar` runs.

  Seen failing: `go test ./internal/controlplane ./internal/controlplane/projections -run "HeadState|MergeIsDecided"`: TestTheMergeIsDecidedByTheHeadStateRead, TestHeadStateIsTheLastSucceededReadOfTheHeadCommit
  Seen failing: `make cedar`: the case "merge is allowed to the kernel at a head up to date at the plan's tree"
- [x] 2.3 In `internal/runner`, tests for AMG-001, AMG-004 and AMG-008: a head state read whose output names another commit than the document's head commit fails with no output; an agent run's invocation.result names the harness adapter that ran it, and the fallback's adapter when it ran; a merge whose output has the commit `m` and the trailers of the merge message appends merge.performed of `m` with them, subject the invocation, before its invocation.finished; one with no commit, or whose trailers differ from the merge message's, fails with no merge.performed and a log line that says why. A test for AMG-009 of a new exported function of the runner, such as `MergeStatus`, which starts the forge adapter of the configuration, after its SHA-256 check and with the token's variable, with the document's forge action changed to merge status and the output `pumi.forge.v1alpha1.MergeStatus`, and returns whether it merged and its commit; it refuses an adapter with another SHA-256 and an output that does not parse or that is merged with no commit.

  Seen failing: `go test ./internal/runner ./internal/shared -run "Merge|HeadState|Harness|Trailers"`: TestAHeadStateReadOfAnotherCommitFails, TestTheResultOfAnAgentRunNamesItsHarness, TestAMergeIsReportedAsMergePerformed, TestAMergeWithNoCommitOrOtherTrailersFails, TestMergeStatusAsksTheForgeAdapter, TestMergeStatusGivesTheForgeAdapterTheTokenAndMasksIt, TestMergeStatusRefusesAWrongAdapterOrAnswer, TestTrailersAreTheLastBlockOfTheMessage
- [x] 2.4 In `internal/kernel/forge_test.go`, tests for AMG-002 to AMG-007 and AMG-009: the merge decision's keys name the plan's head commit; the merge's forge action holds the merge message of AMG-003 with the values of AMG-004 (an `Assisted-by` per distinct harness and model of the agent runs whose result moved the plan's tree, in order; a `Reviewed-by` per person whose approval.recorded approved the tree; no `Signed-off-by` for a plan with none; the kernel version that `Config` gives) and the decision field, which parses into the CloudEvent of the decision.made that allowed the merge, also after an override in `ready-to-merge-escalated`; it names the head commit of the approved tree; the push's body ends with the section of AMG-005; a head state read in doubt is retried with a `Resolve` that fails the test when called; for a merge in doubt, a `Resolve` that answers merged as `m` makes the kernel append merge.performed of `m` with the merge message's trailers and invocation.finished resolved on recovery, after which the plan enters `merged`, and one that answers not merged leads to a new merge.

  Seen failing: `go test ./internal/kernel`: TestThePushNamesTheBranchTheTitleAndTheBodyWithTheFollowUps, TestAFollowUpOfMoreThanOneLineStaysOneItem, TestAnEmptySummaryLeavesOnlyTheFollowUps, TestALaterImplementationOutputReplacesTheBody, TestTheMergeHasTheMergeMessageAndTheDecision, TestAPlanWithNoSignOffHasNoSignedOffByTrailer, TestTheWorkOfAStoppedRunThatARetryKeptIsCredited, TestAnOverrideOfTheDeniedMergeGivesTheMergeItsDecision, TestThePushShowsTheMergeMessage, TestTheMergeMessagesFenceOutlastsTheSummarys, TestAHeadStateReadInDoubtRunsAgainWithoutAsking, TestAMergeInDoubtThatHappenedIsRecordedAndThePlanMerges
- [x] 2.5 In `conformance/forge_test.go`, for AMG-006 and AMG-007: the good fake writes the decision as the note of the merge commit in `refs/notes/pumi` and passes; a fake that writes no note, one that writes another content, one whose merge commit has another tree and one that merges with another message each fail only the merge scenario.

  Seen failing: `make test`: TestRunForgeFailsOnlyTheScenarioOfTheFault, TestRunForgeFailsTheMergeThatPublishesNothingExact (no note, another note), TestTheFakeForgeMergesWithAMergeCommit
- [x] 2.6 In `cmd/pumi/forge_test.go`, for AMG-010: the test adapter, as the forge adapter, answers the head state with its head commit up to date at its input tree and the merge with a commit and the trailers of its merge message; `TestARunThatMergesKeepsTheTokenToTheForgeAdapter` gives no extra projection and no test policy, and `checkWhoHeldTheToken` counts four runs of the forge adapter: the push, the read of the check results, the head state and the merge. A new test: pumi run with the first workflow takes a plan to `merged` with only `pumi add` and `pumi approve`, and the log holds a merge.performed whose trailers are those of AMG-003. A test for AMG-009 of the Resolve that pumi run wires: with the test adapter as the forge adapter answering merged, it returns true and the commit.

  Seen failing: `go test ./cmd/pumi`: TestARunMergesWithNoPersonButTheOneWhoApproves, TestPumiRunsResolveAsksTheForgeAdapter, TestGoldenCases (before they were written again)

## 3. The workflow (AMG-001, AMG-006)

- [x] 3.1 In `internal/kernel/firstworkflow/workflow.txtpb`, make `ready-to-merge` an external action in the agent role with `task: "read-head"`, `output_message: "pumi.facts.v1alpha1.HeadState"` and `forge_action: KIND_HEAD_STATE`, gate `merge`, whose transitions of `entered` become transitions of `result`, with failed and in_doubt retrying it and then escalating and cap_reached escalating; change the comments of `ready-to-merge`, `ready-to-merge-escalated`, `merging` and `awaiting-approval`.
- [x] 3.2 Add `internal/kernel/firstworkflow/read-head.md`, the task of the head state read: report the head commit's tree and whether it is up to date with the trunk. In `internal/kernel/firstworkflow/merge.md`, say to merge with the merge message given, passing the head commit, and then write the decision given as the note of the merge commit in `refs/notes/pumi` and push that ref.
- [x] 3.3 Write `internal/kernel/firstworkflow/testdata/workflow.dot` again with `go test ./internal/kernel/firstworkflow -update`.

## 4. The control plane (AMG-002)

- [x] 4.1 In `internal/controlplane/projections`, add the projection of `head.state` to `All`, reading the invocation events as `dco.signed` does. Change the comment of `ExtraProjections` in `internal/controlplane/config.go`.
- [x] 4.2 In `api/policy/core.cedar`, add `core.merge`, which permits merge to the kernel, with a comment that the invariants guard it (decision 0142).
- [x] 4.3 Change the tests that gave `head.state` as an extra projection, such as `internal/controlplane/basics_test.go`, `internal/controlplane/decide_test.go` and `cmd/pumi/basics_test.go`, to write a head state read's result into the log instead, and drop the test policies that permitted merge, as their failures show.

## 5. The kernel (AMG-002 to AMG-007, AMG-009)

- [x] 5.1 In `internal/kernel/run.go`, name the plan's head commit in the keys of the merge decision. Follow each approval.recorded that approved a tree of the plan, and each agent run's harness and model whose result moved the plan's tree, also when the kernel reads them again from the log on start.
- [x] 5.2 In `forgeAction`, for the forge action merge, set the merge message and the decision: the decision.made of merge that allowed the transition into `merging`, read from the log by its position. Build the message in one function that the push's body also uses with `<set at merge>` (AMG-005). Add `KernelVersion` to `Config`.
- [x] 5.3 In `recoverInDoubt`, treat the head state like the read of the check results (AMG-001). Change `Resolve` to also return the merge commit; when the merge happened, append merge.performed, subject the invocation, with the commit and the trailers of the document's merge message, and then invocation.finished resolved on recovery, in one append (AMG-009). Change the tests of `internal/kernel` whose plans reach `ready-to-merge` or whose `Resolve` has the old type, as their failures show.

## 6. The runner (AMG-001, AMG-004, AMG-008, AMG-009)

- [x] 6.1 In `internal/runner`, set `harness` of the result of each agent run to the name of the adapter that ran it.
- [x] 6.2 Beside `internal/runner/reads.go`, fail a head state read whose output names another commit than the head commit, and, for a merge that succeeds, append merge.performed from its output, failing one with no commit or with trailers other than those of the merge message.
- [x] 6.3 Add the exported function of task 2.3 that asks the forge adapter for the merge status, with the log of its run masked as an invocation's is.

## 7. The conformance suite (AMG-006, AMG-007)

- [x] 7.1 In `conformance/forge.go` and `conformance/forgefake.go`, give the merge scenario a decision to publish, and fail an adapter whose merge commit's tree is not the head commit's, whose message is not the merge message, or that leaves no note in `refs/notes/pumi` of the fake's repository on the merge commit with exactly the decision. Accept a squash commit and a merge commit. Update the good fake of `conformance/forge_test.go` and the package comment in `conformance/doc.go`.

## 8. pumi (AMG-004, AMG-009, AMG-010)

- [x] 8.1 In `cmd/pumi/embedded.go`, give the kernel a `Resolve` that calls the runner's function of task 6.3 with the runner's configuration, and the `KernelVersion` of the main module's build information; change the comment of `runEmbedded` that says the release gives no head.state. Change `cmd/pumi/golden_test.go`'s fake `Resolve` to the new type.
- [x] 8.2 In `cmd/pumi/golden_play_test.go`, add the head state's result to the seeds that reach `ready-to-merge` and renumber the invocations that follow; then write the golden cases again with `go test ./cmd/pumi -run TestGoldenCases -update` and read the changed lines of their logs: the policy set digest changed with `core.merge`, each push's body has the merge message section, and each merge's document has the merge message and the decision.

## 9. Checks

- [x] 9.1 Run `make build`, `make test`, `make lint`, `make imports`, `make spdx`, `make generate`, `make buf` and `make cedar`.

## 10. For a person

- [x] 10.1 In `AGENTS.md`, under "Pull requests", say that for a change Pumi merges, `pumi approve` replaces the thread approval of decision 0178: Pumi merges at the approved head commit with the message the pull request showed, whose trailers name the decision published in `refs/notes/pumi`; CI and the maintainer's approval still decide every merge (decision 0065).
- [x] 10.2 In getpumi/adapter-github, have the merge pass the head commit and the merge message, write the forge action's `decision` as the note of the merge commit in `refs/notes/pumi` and push that ref, and run `RunForge` at this change's commit of the conformance module (AMG-006, AMG-007, FRG-008).
- [x] 10.3 In `.pumi/pumi.txtpb`, pin the GitHub adapter built from the commit of task 10.2, with its SHA-256, in the `forge` section and the build comment (decision 0308).
