<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
# plan-review-disagrees

Planning lists one change, and plan review passes the plan but gives no agreement with the change, which counts as not agreeing: `plan.changes` names it as disagreed, the planReview gate denies, `gate.planReview.retry` forbids the retry because the review did not fail the plan, and the plan escalates, to wait for a person (decisions 0326 and 0333).

Requirement PRQ-004, scenario "Plan review does not agree with a change", of the change plans-write-their-requirements.
