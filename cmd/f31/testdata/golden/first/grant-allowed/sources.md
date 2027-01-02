<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
# grant-allowed

Planning lists a command that the project's ceiling does not hold. The kernel appends a `grant.requested` for it before it decides planning's result, the control plane projects `grant.pending` from it, `requestGrant` is allowed and the plan waits in `granting`. A person's `f31 grant plan-a yes` appends a `grant.allowed` with the decision of the approve permission, the plan goes through the spec gate and plan review to implementing, and the implementing run's document holds the command, for this plan only (decisions 0356 and 0361).

Requirements PGR-003, PGR-004, PGR-005, PGR-007 and PGR-009 of the change plan-lists-needed-commands.
