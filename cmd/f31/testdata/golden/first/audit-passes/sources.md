<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
# audit-passes

The plan goes through implementing and the checks. The DCO check reports the plan's head commit signed off, the forge adapter pushes it to `form31/plan-a` (pull-request PUL-001 and PUL-002), and the outside checks gate has no check to wait for, so both pass by their own policies, `gate.dco` and `gate.outsideChecks`, with no warning (merge gates MRG-003 to MRG-005 and MRG-008). The profile's response for the scope, budgets, DCO and outside checks gates is warn. The level sets no metric threshold, so the budgets gate passes by `gate.budgets` with no measurement, and the coverage report is empty. The conformance audit reports the verdict pass for the tree. The control plane projects `conformance.audit` with one passing verdict, the gate policy `gate.conformance` permits the conformance gate, and the plan goes on to awaiting approval (requirements JDG-001 and JDG-002 of the change check-by-another-model).
