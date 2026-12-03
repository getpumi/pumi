<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Pumi Authors
-->
# scope-outside-warned

The check program reports `paths.outside` holding `Makefile` for tree-1, and the profile's response for the scope gate is warn with a warnings cap of 10. The scope gate passes by `gate.warn`, and the control plane records a `warning.raised` for it. The plan then escalates at the budgets gate, whose fact has no producer yet (decision 0143).

Requirement SCP-005 of the change stay-inside-the-plan.
