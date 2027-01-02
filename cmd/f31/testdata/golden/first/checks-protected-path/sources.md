<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
# checks-protected-path

The check program reports `verify.passed` true, but `paths.protected` holds a path of the project's protected paths that the change touched. The checks gate is denied by `invariant.protected-paths`, and the plan goes back to implementing with the finding that names the path (decisions 0375 and 0376).

Requirements BAS-002, BAS-005 and BAS-007 of the change basics-never-land.
