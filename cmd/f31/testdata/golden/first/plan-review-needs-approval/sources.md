<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
# plan-review-needs-approval

The profile requires a person's approval at plan review. Plan review passes the plan and agrees with its change, but `gate.approval` denies the planReview gate because no person approved the tree, and `gate.approval.retry` denies the retry, so the plan escalates with a question that names both policies. The person's `approval.recorded` of the plan's tree decides the gate again, which passes, and the plan goes on to implementing.

Requirements WRN-006, WRN-012 and WRN-013, scenarios "An escalation for a missing approval" and "The person approves", of the change warn-instead-of-stop.
