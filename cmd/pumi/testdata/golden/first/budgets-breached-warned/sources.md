<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Pumi Authors
-->
# budgets-breached-warned

The level sets the thresholds `function.cyclomatic_complexity` 15 and `function.parameters` 7, and the profile's response for the budgets gate is warn with a warnings cap of 10. The report of the metrics check gives the unit `Run` at `src/a.go` line 3 with `function.parameters` 9, over 7. The budgets gate passes by `gate.warn`, and the control plane records a `warning.raised` for it. The plan goes on to the DCO and outside checks gates and then to the coverage report.

Requirement MTR-008 of the change measure-the-code.
