<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
# refinement-sent-back

The check of the refinement plan refine-e sends the epic back with a contradiction whose two quotes the handoff document holds, in the parts they name, and which says what a plan could not do. refinement.check is a send-back, the workflow action sendBack is allowed, and the plan ends in sent-back, a final state that does not merge; no other plan is added (requirements NCK-005 and NCK-007, decision 0319).

Regime sources: none. ScaleWholesale's regime has no handoff of a groomed epic and no refinement plan; its changes start from OpenSpec changes that a person and Claude write in a session (`docs/regime.md` in `WalkingDisaster/scale-wholesale`, not checked for this case beyond that).
