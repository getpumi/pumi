<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
# Design: plans-write-their-requirements

The decisions that bind this change are in getpumi/design: 0304, 0318 and 0321, and 0326 to 0328, made on 2026-11-28 for getpumi/pumi#157. Read them before planning.

## What this run builds, and what it does not

This run changes the code of getpumi/pumi only: `api/`, `internal/`, `cmd/` and `conformance/`. Two parts of the issue are done outside the run, by the thread that runs it, after this change merges:

- the `check-narratives` task of the OpenSpec adapter, in getpumi/adapter-openspec;
- the files in `.pumi/`, which are protected paths: Pumi's own build workflow gains the door state, the spec state after planning and a plan review state, and `.pumi/pumi.txtpb` gains a `plan-reviewer` role.

So in this change, "the build workflow" of the requirements is the first workflow, `internal/kernel/firstworkflow/workflow.txtpb`.

## The door check (0318, 0327)

- The first workflow's initial state is `door`. It is a gate state with the gate `door`, and it invokes the check program of the component `spec` with the task `check-narratives` and the output message `pumi.workflow.v1alpha1.NarrativesCheckOutput`.
- `NarrativesCheckOutput` holds the fact `narratives.valid` and the narratives, as `SpecCheckOutput` holds `spec.valid` and the narratives (decision 0279): field 1 `pumi.facts.v1alpha1.NarrativesValid narratives_valid`, field 2 `string change_narrative`, field 3 `map<string, string> capability_narratives`.
- `pumi.facts.v1alpha1.NarrativesValid` is the fact `narratives.valid`, a Cedar `Bool` from a machine, produced by the spec adapter, keyed by the tree and the spec adapter's version, as `SpecValid` is.
- The Cedar action `door` has a gate policy in `api/policy/gates.cedar`: the kernel may pass it when `narratives.valid` is true for the tree, or a person overrode the door gate for the tree. The invariants and the caps apply to it as to the other gates.
- The narratives that the door check returns are the narratives given to the invocations that ask for them, such as plan review.
- The door check fails into its escalated state, where a person fixes the change or overrides the gate, as the spec state does today.

## The spec gate after planning (0318)

- The state `spec` keeps the task `validate-spec` and the gate `spec`, and runs after planning on the tree that planning left. A change that fails it goes back to planning, with the gate's findings in the next planning invocation's input.
- The planning task tells the agent to write the change's requirements and scenarios in the spec deltas of `openspec/changes/<plan>/specs/` when they are missing or incomplete, from the narrative and the rough definition of done, and keeps the questions, the declared paths and the requirements with no test.

## The list of changes and plan review's agreement (0304, 0321, 0326)

- `pumi.workflow.v1alpha1.PlanningOutput` gains a list of the plan's changes to its rough definition of done and to its background. Each item says which of the two it changes, what the change is, why, and, when it changes a decision that a person already made, which decision.
- Plan review reports, beside its verdict on the plan, whether it agrees with each listed change.
- The planReview gate's policy permits the kernel only when plan review passed the plan, agreed with every listed change, and no listed change is to a recorded decision. A plan review that fails the plan goes back to planning. A disagreement, or a change to a recorded decision, escalates to a person, also when plan review agrees.
- Epic E10 owns the other gate policies and the profiles; write only what this needs.
- The list is shown to the person with the plan's approval request, at awaiting approval.

## Requirement writes after plan review (0328)

- Once plan review has passed a plan, the runner fails any agent (harness) invocation of the plan that writes under `openspec/changes/<plan>/specs/`, as it fails a write outside the allowed paths (decision 0159). Checks, such as the archive step, are not affected.

## Answers to the planning questions

The planner chooses the shapes, names and numbers of fields, messages and enums itself, within the decisions this file names. It asks a question only when the narrative or a recorded decision leaves the behavior open or conflicts with the work, and it records its other choices in the plan for plan review to judge.

Michael accepted the planner's answers to these questions on 2026-11-28. Plan with them and do not ask them again.

### Q1

How do the spec gate's findings reach the next planning invocation (design 0318)? Decision 0277 sends the check's findings to its log, not to its output, and the kernel cannot read logs.

Answer: Add `repeated string findings = 4` to SpecCheckOutput. The OpenSpec adapter fills it; that adapter work is outside this run, and adapters at the pinned commits leave it empty. When the plan's last spec check reported spec.valid false, the kernel adds a "The spec gate's findings" section to the next planning task, with each finding or "none given". Decision 0331 records this change to 0277.

### Q2

In what form does plan review report its agreement with each listed change, given that its output is pumi.events.v1alpha1.VerdictRecorded today?

Answer: A new message, pumi.workflow.v1alpha1.PlanReviewOutput: verdict, reason, and agreements by change id. Only the plan-review state uses it; the conformance audit keeps VerdictRecorded. Each listed Change gets an `id` that agreements refer to. A change that has no agreement counts as one plan review did not agree with.

### Q3

When plan review passes the plan but disagrees with a change, or a change is to a recorded decision, the planReview gate denies. The next transition is then `retry` to planning, which would fire before `escalate`. How does the plan escalate instead?

Answer: Give the `retry` action's Cedar context two optional attributes, `planReview?` and `planChanges?`. They are projected only when the plan's last invocation is a plan review; for any other invocation they are absent. A forbid policy `gate.planReview.retry` in gates.cedar denies the retry when the review did not fail, and when any listed change is to a recorded decision. So a failing review with no decision change goes back to planning, and the other cases escalate. Core retry behavior does not change for other states.

### Q4

Where is 'the plan's approval request' shown, since no approval command or event exists yet?

Answer: In `pumi status`: after the table, for each plan in awaiting-approval, print a section with the plan's approval request and the list of changes from its last planning output: part, change, reason and decision. It shows "none" when the list is empty. Approval UIs added later (E11/E12) reuse the same data.

### Q5

Now that the spec state runs after planning, where does a person's answer from spec-escalated go: back to spec or to planning?

Answer: To planning, on resume, so that the planning agent fixes the requirements with the answer. An override still goes on to plan-review on the spec gate.

### Q6

How does the runner know that plan review has passed, so that it can fail requirement writes (0328)?

Answer: Add a field `fixed_paths` to pumi.runner.v1alpha1.Invocation. It goes on the runner's document, not on harness.v1alpha1.Capabilities, because the pinned adapters reject unknown fields. Once the plan has fired a planReview transition, the kernel sets it to `openspec/changes/<plan>/specs/**` on every later harness invocation of the plan. The kernel finds the transition by matching the from-state, trigger and to-state, so it also works after a restart. The runner fails a non-check invocation whose changed paths match it. Checks such as the archive step never get the field.

### Q7

Plan review must say whether it agrees with each change that the planning output lists (PRQ-004, design 0326). Today the kernel adds nothing from the planning output to plan review's task: only the project section and the narratives. So plan review cannot see the list or the ids it must answer by. How does plan review get the list?

Answer: Add `bool planning_output = 10` to `pumi.workflow.v1alpha1.Invoke`. The loader accepts it only on a harness state, as `narratives` and `coverage` (decision 0298). The plan-review state sets it. With it, the kernel adds a section "The planning output" to the task: the plan, the declared paths, and the list of changes from the plan's last planning output, each with its id, part, change, reason and decision, or "none". review-plan.md tells the reviewer to report an agreement for each id. A change with no agreement counts as one plan review did not agree with (Q2). Decision 0332 records this.

### Q8

How does plan review's PlanReviewOutput become the plan.review Counts that the planReview gate reads, given the reviewers setting (decision 0138) and that today no projection gives plan.review at all, so the gate always denies?

Answer: The plan.review fact is projected from the PlanReviewOutput of the plan's named (last) invocation, keyed by plan and head tree. pass is 1 on PASS, fail is 1 on FAIL, and UNSPECIFIED counts as neither, so the gate denies and the retry is forbidden, which escalates. models holds the invocation's model role. gate.planReview requires pass > 0, pass >= reviewers and fail == 0, so a profile with reviewers unset (0) still needs one passing review. Counting several reviews per tree is left to E10's profiles.

### Q9

In what form does the planReview gate read the agreements and the changes to recorded decisions?

Answer: A new fact, plan.changes (PlanChanges, Cedar Record, source model, keyed by plan and the plan review invocation). Its value is {disagreed: Set<String>, decisions: Set<String>}, computed from the plan review's agreements and the changes of the plan's last planning output before that invocation. It is given only when the named invocation's output is a PlanReviewOutput. So it is the planChanges attribute of planReview (required) and of retry (optional, Q3).

### Q10

Now that both the door check and the spec check return narratives, which ones go to the invocations that ask for them? The planning agent can edit the capability Purpose in the spec deltas before the spec check runs.

Answer: The narratives come from the plan's last NarrativesCheckOutput (the door), as design.md says, so an agent's edit during planning does not change what plan review and the audit treat as the final authority. A plan with no door check output, as on a workflow without a door state such as Pumi's own .pumi build workflow and the kernel's test workflows, keeps today's behavior: the narratives come from the last SpecCheckOutput.

Decision 0333 records the answers to Q8, Q9 and Q10.

### Q-A

The fact catalog gains narratives.valid and plan.changes (17 to 19 facts, within the budget of 20). Does api/facts.CatalogVersion change, and to what? The change and the decisions it cites do not say.

Answer: Raise it from 0.1.0 to 0.1.1. Until Pumi is stable its versions are 0.y.z, and a change that breaks nothing, such as adding facts, raises z (decision 0334).

### Q-B

Q4 says pumi status prints 'the plan's approval request' with the list of changes, but no approval request event or command exists. What does the approval request section hold besides the list?

Answer: A heading 'Approval request: <plan>' and the tree to approve: the input tree of the plan's last invocation, which is the head tree that the mergeApproval gate's approved.by is keyed to. Below it are the changes from the plan's last planning output (part, change, reason, decision), or 'none'.

### Q-C

What shape do PlanReviewOutput's verdict and agreements take?

Answer: PlanReviewOutput has its own nested enum Verdict (VERDICT_UNSPECIFIED, VERDICT_PASS, VERDICT_FAIL), so outputs.proto does not import the events package, and `repeated Agreement agreements = 3`. Each Agreement has `change_id`, a bool `agrees` and a `reason`. A change id with no agreement, or one with `agrees` false, counts as one plan review did not agree with.

### Q-D

How does a listed change say which part it changes, and how is the recorded decision named?

Answer: PlanningOutput.Change has `string id`, an enum Part (PART_DEFINITION_OF_DONE or PART_BACKGROUND), `string change`, `string reason` and `string decision`. The decision field holds the decision's number, such as 0277, and is empty when the change is not to a recorded decision. The kernel treats a change with PART_UNSPECIFIED as a background change, and plan review judges it.

### Q-E

Which field number does `Invoke.planning_output` take?

Answer: 10, the next free number. Decision 0332 names no number.
