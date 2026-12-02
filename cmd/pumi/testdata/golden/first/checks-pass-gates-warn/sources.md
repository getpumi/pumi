<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Pumi Authors
-->
# checks-pass-gates-warn

The checks pass the tree, as in checks-pass, and the profile's response for the scope, budgets, DCO and outside checks gates is warn. The scope gate's fact `paths.outside` has no producer yet, so the control plane denies the decision before any policy, `gate.warn` too, and the plan escalates. A warn response does not rescue a gate whose fact is missing (decision 0143, warn-instead-of-stop WRN-002). The conformance audit cases give these gates their facts with the case setting `gateFacts`, and then `gate.warn` passes them.
