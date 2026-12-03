<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Pumi Authors
-->
# scope-outside

The check program reports `paths.outside` holding `Makefile` for tree-1, which the plan's declared paths do not cover. The scope gate, enforced with two attempts, is denied, the retry goes back to implementing, and its task holds `Makefile` under the heading "The scope gate's findings". The next check reports no path outside, and the scope gate passes by `gate.scope`. The level sets no metric threshold, so the kernel requests no measurement and the budgets gate passes by `gate.budgets` with no measurement (code-metrics MTR-008). The plan then escalates at the DCO gate, whose fact has no producer yet (decision 0143).

Requirements SCP-004 and SCP-006 of the change stay-inside-the-plan.
