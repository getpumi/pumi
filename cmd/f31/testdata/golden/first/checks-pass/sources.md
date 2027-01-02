<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
# checks-pass

The project has no archive step. Implementing reports its tree tree-1, and the check program reports `verify.passed` true for tree-1 and `paths.protected` empty for the base tree tree-0 and tree-1. The checks gate is decided by `core.checks`, which the invariants `invariant.verify`, `invariant.protected-paths` and `invariant.caps` do not forbid (decision 0375), and the plan goes on to the scope gate.

Requirements BAS-004 and BAS-005 of the change basics-never-land.
