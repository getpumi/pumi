<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
# checks-nothing-changed

The implementing run changes nothing outside the plan's change. The check program reports `verify.passed` false with the finding that the implementation changes nothing, the checks gate is denied by `invariant.verify`, and the plan goes back to implementing while the gate has attempts left (requirement JDG-011 of the change check-by-another-model, and BAS-005).
