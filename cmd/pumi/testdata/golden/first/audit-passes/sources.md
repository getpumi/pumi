<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Pumi Authors
-->
# audit-passes

The plan goes through implementing and the checks. The case gives the DCO and outside checks gates their facts with `gateFacts`, and the profile's response for the scope, budgets, DCO and outside checks gates is warn. The level sets no metric threshold, so the budgets gate passes by `gate.budgets` with no measurement, and `gate.warn` passes the DCO and outside checks gates with a warning, and the coverage report is empty. The conformance audit reports the verdict pass for the tree. The control plane projects `conformance.audit` with one passing verdict, the gate policy `gate.conformance` permits the conformance gate, and the plan goes on to awaiting approval (requirements JDG-001 and JDG-002 of the change check-by-another-model).
