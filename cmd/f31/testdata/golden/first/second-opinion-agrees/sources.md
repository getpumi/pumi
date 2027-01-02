<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
# second-opinion-agrees

Planning lists one open question with its own answer, and the plan goes to a blind second opinion, whose task lists the question and not that answer. The second opinion answers it on its own, and the plan goes on to comparing. The compare run reports with evidence that the two answers agree. The control plane projects `ambiguity.opinions` from the compare run's output, the gate policy `gate.ambiguity` permits the ambiguity gate, and the plan goes back to planning, whose task holds both answers (requirements JDG-004 to JDG-007 of the change check-by-another-model, BSO-001 to BSO-005 of the change blind-second-opinion, decision 0432).
