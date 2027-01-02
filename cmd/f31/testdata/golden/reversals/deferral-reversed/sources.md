<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
# deferral-reversed

The implementer asks to defer "the Windows build" (rule 0092), and an arbitration grants the deferral. The plan goes on and waits at `awaiting-approval`. The person reverses the ruling with a reason: `reverse` is allowed on the tree to approve, the plan goes back to `implementing`, the state that asked, and the next implementing task lists the deferral under `## Refused exceptions` with the person's reason and not under `## Granted exceptions` (requirements RVS-004, RVS-005 and RVS-007, decision 0429).

Requirements RVS-004, RVS-005, RVS-006 and RVS-007 of the change person-reverses-rulings.
