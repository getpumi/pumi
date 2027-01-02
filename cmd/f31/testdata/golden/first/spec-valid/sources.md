<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
# spec-valid

The door check passes, and planning reports its plan with the tree tree-1. The full spec gate then runs on the change as planning left it (decision 0318): the OpenSpec adapter reports `spec.valid` true for tree-1, the gate policy `gate.spec` permits the spec gate (decision 0299), and the plan goes on to plan review. Plan review's task holds the door's narratives, not the narrative that the spec check returns after planning edited it (decision 0333), and the planning output (decision 0332).

Requirement PRQ-002, scenario "Planning wrote valid requirements", of the change plans-write-their-requirements. Regime sources, in `WalkingDisaster/scale-wholesale` at `9842f55`: openspec PEX-037.2 (a valid change), PEX-078.1, PEX-079.1, PEX-079.3 and CIP-021.1; the regime's lint reports nothing for a valid change.
