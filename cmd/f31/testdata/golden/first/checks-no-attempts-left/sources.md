<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
# checks-no-attempts-left

The profile gives the checks gate one attempt, and the tests fail. The checks gate is denied by `invariant.verify`, `core.attempts-left` denies the retry, and the plan escalates to `checking-escalated` for a person to answer (decision 0375).

Requirement BAS-004 of the change basics-never-land.
