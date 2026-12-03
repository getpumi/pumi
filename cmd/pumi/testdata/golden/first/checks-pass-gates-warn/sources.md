<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Pumi Authors
-->
# checks-pass-gates-warn

The checks pass the tree, as in checks-pass, and the profile's response for the scope, budgets, DCO and outside checks gates is warn. The check reports `paths.outside` with no path, so the scope gate passes by `gate.scope`, and the plan goes on to the budgets gate. The level sets no metric threshold, so the kernel requests no measurement, and the budgets gate passes by `gate.budgets` with no measurement (code-metrics MTR-008), where a warn response is not needed. The plan goes on to the DCO gate, whose fact `dco.signed` has no producer yet. The control plane denies that decision before any policy, `gate.warn` too, and the plan escalates at the DCO gate. A warn response does not rescue a gate whose fact is missing (decision 0143, warn-instead-of-stop WRN-002). The conformance audit cases give the DCO and outside checks gates their facts with the case setting `gateFacts`, and then `gate.warn` passes them.
