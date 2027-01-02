<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
# implementer-question-answered

The implementing run succeeds with an output whose `stop` holds a question. The kernel fires `questioned` in place of `result`, and the plan escalates to `implementing-escalated` at once, with the question in the escalation's question; no retry is decided, and the output's summary is not kept. A person's `f31 answer plan-a <answer>` resumes implementing, and the next implementing run starts from tree-5, the stopped run's tree, with the question and the answer in its task.

Decisions 0631 and 0633, getpumi/pumi#324.
