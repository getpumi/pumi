<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## Background

- **Where it comes from.** Decision 0494 (getpumi/design, E17 closeout, 2026-12-07), issue getpumi/pumi#256, from the closeout's bloat finding B1. It changes how decision 0412 is carried out, not what 0412 decides.
- **What exists.** `.pumi/pumi.txtpb` names `workflow: "workflows/full/workflow.txtpb"`, which `cmd/pumi/config.go` (`config.workflow`) loads with `workflow.Load` from the file's directory; the loader reads each task text named by a state from the same directory. The first workflow and its task texts are embedded in `internal/kernel/firstworkflow` (`firstworkflow.Load`). The copy differs from the first workflow only in its name (`pumi-full`), its comments, the target `done` in place of `ready-to-merge` (three transitions), and the missing states `ready-to-merge`, `ready-to-merge-escalated`, `merging`, `merging-escalated` and `merged`.
- **Pumi's own task texts.** `.pumi/workflows/full/` holds `plan.md`, `implement.md`, `review-plan.md`, `answer-questions.md`, `compare-answers.md`, `audit-conformance.md`, `argue-case.md`, `challenge-case.md` and `rule-on-case.md`, which differ from the first workflow's. Every other task the derived workflow names, if any, comes from the first workflow.
- **Tests that read the copy.** `cmd/pumi/own_config_test.go` (`TestTheOwnWorkflowsLoad`, the equality test with `ownMergeStates`, `ownFullWorkflowLoaded`, the checks of the plan and review-plan texts), `cmd/pumi/own_level_test.go`, and `internal/kernel/archived_test.go` and `internal/kernel/judging_test.go`, which load `../../.pumi/workflows/full/workflow.txtpb`. The judging-rules requirement JRL (decision 0433) names `.pumi/workflows/full` for the core section of judge tasks. own-level OWN-003 describes the full workflow.
- **The spec workflow.** `.pumi/workflows/spec/workflow.txtpb` (decision 0288) is not a copy of the first workflow and stays as it is.
- **Which first workflow.** A run uses the first workflow embedded in the `pumi` that runs it, so a plan that changes the first workflow runs on the first workflow of its base commit, as it does today with the copy on the trunk.
- **Not in scope.** The merge states (epic E11), the refinement workflow, and the first workflow itself.

## Open question for planning

- How the configuration names the derived workflow and the folder of task texts (decision 0494 leaves it to this planning). Ask Michael with a draft decision record.
- **Answer of the planning, with which the second opinion agrees.** `Config` gets `FirstWorkflow first_workflow = 13`, a message with `bool until_merge_approval = 1` and `string tasks = 2`, beside the string `workflow`; a file names exactly one of the two, and pumi refuses both or neither with an error that names both fields. With `until_merge_approval`, each transition to `ready-to-merge` goes to a final state `done` that does not mark the plan merged, and the states the plan can then no longer reach are left out, worked out by reachability rather than from a fixed list. Each `<task>.md` of `tasks`, relative to the configuration file's directory or absolute, replaces that task's text, and pumi refuses any other file there. Pumi's own file says `first_workflow { until_merge_approval: true tasks: "workflows/full" }`; the spec-only run keeps `workflow: "workflows/spec/workflow.txtpb"`. Michael accepts or refuses this at the plan's approval, with the draft decision record of the plan.

## Rough definition of done

`.pumi/workflows/full/` holds only Pumi's own task texts, `pumi run --config .pumi/pumi.txtpb` runs the first workflow up to merge approval with those texts, ending in `done`, and a test shows that a state added to the first workflow appears in Pumi's own workflow with no change under `.pumi/`.
