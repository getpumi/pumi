<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
# spec-not-valid

The spec gate runs after planning, and the OpenSpec adapter reports `spec.valid` false for tree-1 with a finding: the spec gate denies, the retry is allowed, and the plan goes back to planning, whose task lists the gate's findings (decisions 0318 and 0331).

Requirement PRQ-002, scenario "Planning wrote requirements that fail the gate", of the change plans-write-their-requirements. Regime sources, in `WalkingDisaster/scale-wholesale` at `9842f55`: openspec PEX-037.1, PEX-037.3, PEX-037.4, PEX-078.2, PEX-078.3, PEX-078.5, PEX-079.2, PEX-079.4, PEX-079.7 and CIP-021.2; the regime's lint fails each such change.
