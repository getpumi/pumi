<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Pumi Authors
-->
# second-opinion-agrees

Planning lists one open question with its own answer, and the plan goes to a second opinion, whose task lists the question with that answer. The second opinion answers it and agrees. The control plane projects `ambiguity.opinions` from the output, the gate policy `gate.ambiguity` permits the ambiguity gate, and the plan goes back to planning, whose task holds the second opinion's answers (requirements JDG-004 to JDG-007 of the change check-by-another-model).
