<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
# answers-differ-argued

Planning lists one open question with its own answer, and the second opinion answers it blind with another answer. The compare run reports that the two answers differ, so the ambiguity gate and its retry are denied, and arbitrate moves the plan to `comparing-advocating`. The advocate, the challenger and the arbitrator run on another maker, the arbitrator rules for the work, the kernel records the ruling, core.arbitration passes the ambiguity gate, and the plan goes back to planning (requirements BSO-003 and BSO-009 of the change blind-second-opinion, ARB-001 and ARB-002 of the change disputes-are-argued-out, decision 0432).
