<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
# plan-review-passes

Planning lists one change to its rough definition of done, the spec gate passes, and plan review passes the plan and agrees with the change by its id. The control plane projects `plan.review` and `plan.changes` from the plan review output, the gate policy `gate.planReview` permits the planReview gate, and the plan goes on to implementing. From then on the plan's agent runs name the change's spec deltas as fixed paths, which the runner refuses to let them write (decisions 0326, 0328 and 0333).

Requirements PRQ-003 and PRQ-004, scenario "Plan review agrees with a change", of the change plans-write-their-requirements.
