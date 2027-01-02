<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
# plan-review-two-reviewers

The profile sets 2 reviewers for the planReview gate. The first review passes the plan and agrees with its change, and the kernel requests a second review on the same tree, caused by the first review's result, and fires no transition. The second review passes the plan too, `plan.review` counts 2 passing verdicts, the planReview gate passes, and the plan goes on to implementing (requirements JDG-008 and JDG-009 of the change check-by-another-model).
