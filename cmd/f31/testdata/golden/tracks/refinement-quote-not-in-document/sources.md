<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
# refinement-quote-not-in-document

The check of the refinement plan refine-e sends the epic back with a finding whose quote the handoff document does not hold. refinement.check is neither a pass nor a send-back, so the gate and sendBack deny, and the plan escalates to check-escalated, where it waits for a person (requirement NCK-007).

Regime sources: none. ScaleWholesale's regime has no handoff of a groomed epic and no refinement plan; its changes start from OpenSpec changes that a person and Claude write in a session (`docs/regime.md` in `WalkingDisaster/scale-wholesale`, not checked for this case beyond that).
