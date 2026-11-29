<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Pumi Authors
-->
# refinement-takes-no-slot

With parallelism 1, a person hands over a groomed epic, and its refinement plan refine-e waits in refining. The plan a1 of another track, added after it, starts at once and merges, because a refinement plan holds no slot of the parallelism setting (decision 0338). Under decision 0189 alone, a1 would wait for the slot.

Regime sources: none. ScaleWholesale's regime has no refinement plan. Its parallelism rule, [PAR-003] in `openspec/specs/parallel-execution/spec.md` at `9842f55`, is the one that tracks/parallelism-1 covers.
