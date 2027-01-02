<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
# plan-review-ruling-reversed

Plan review passes the plan and does not agree with one of its changes, so it is argued out, and an arbitration from other makers rules for the work. The plan goes on and waits at `awaiting-approval`. The person reverses the ruling with a reason on the tree to approve: the control plane decides `approve` for the person and appends `ruling.reversed`, `reverse` is allowed by `core.reverse`, the plan goes back to `planning`, the state that the ruling's work is done in, and its next task holds `## A person's reversal of a ruling` with the ruling and the person's reason (requirements RVS-002 to RVS-006, decision 0429).

Requirements RVS-002, RVS-003, RVS-004, RVS-005 and RVS-006 of the change person-reverses-rulings.
