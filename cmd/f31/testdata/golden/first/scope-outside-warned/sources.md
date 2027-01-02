<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
# scope-outside-warned

The check program reports `paths.outside` holding `Makefile` for tree-1, and the profile's response for the scope gate is warn with a warnings cap of 10. The scope gate passes by `gate.warn`, and the control plane records a `warning.raised` for it. The level sets no metric threshold, so the kernel requests no measurement and the budgets gate passes by `gate.budgets` with no measurement (code-metrics MTR-008). The plan then goes on to the DCO state, where the case ends: the kernel has written the plan's head commit and requested the DCO check with it (merge gates MRG-004).

Requirement SCP-005 of the change stay-inside-the-plan.
