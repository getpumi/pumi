<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
# implementer-question-replanned

The implementing run stops with a question, as in implementer-question-answered. A person answers with `f31 answer --replan plan-a <answer>`: the `escalation.resolved` has replan set, the kernel takes the transition of `implementing-escalated` marked replan, and the plan goes back to planning by resume. The planning run starts from tree-5, the stopped run's tree, with the question and the answer in its task.

Decisions 0632 and 0633, getpumi/pumi#324.
