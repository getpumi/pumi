<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
# checks-tests-fail

The check program reports `verify.passed` false for tree-1 with a finding. The checks gate is denied by `invariant.verify`, the retry has an attempt left, and the plan goes back to implementing, whose task holds the finding under the heading "The checks' findings" (decisions 0375 and 0376).

Requirements BAS-004, BAS-005 and BAS-007 of the change basics-never-land.
