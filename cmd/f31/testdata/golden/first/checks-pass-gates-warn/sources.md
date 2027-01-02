<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
# checks-pass-gates-warn

The checks pass the tree, as in checks-pass, and the profile's response for the scope, budgets, DCO and outside checks gates is warn. The check reports `paths.outside` with no path, so the scope gate passes by `gate.scope`, and the plan goes on to the budgets gate. The level sets no metric threshold, so the kernel requests no measurement, and the budgets gate passes by `gate.budgets` with no measurement (code-metrics MTR-008), where a warn response is not needed. The plan goes on to the DCO state: the kernel requests the DCO check with the plan's head commit, which reports `dco.signed` true for it, so the dco gate passes by `gate.dco`. The plan goes on to pushing, where the forge adapter pushes the head commit to `form31/plan-a` (pull-request PUL-001 and PUL-002), and advances to the outside checks. The level requires no outside check, so the outsideChecks gate passes by `gate.outsideChecks`, and the plan goes on to the coverage report. A warn response is not needed at any of the gates, and no warning is raised (merge gates MRG-003 to MRG-005 and MRG-008, warn-instead-of-stop WRN-002).
