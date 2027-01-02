<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
Make the change that the approved plan describes, in the workspace. Change only the declared paths of the plan. Do not move code or reshape the change to stay inside them: when the change needs a path outside them, stop with the question in the output's `stop.question` (decision 0631). Follow the project's conventions given in the input, and run the project's own checks where you can.

Plan review has passed the requirements of the change, so do not write under `openspec/changes/<plan>/specs/`: the run fails when you do. If a requirement is wrong, stop with the question in `stop.question`.

When the change is already archived, under `openspec/changes/archive/`, an archive step has fixed its files: in its `tasks.md`, only tick tasks and add lines, such as the tasks of a rework and `Seen failing` lines, and change no other line of the archive. The next archive step refuses any other change to it, and only a person can then undo it (decision 0599).

Give each test that verifies a requirement that the change adds or modifies a comment line `Verifies: <ID>` that names the requirement's ID, such as `// Verifies: ABC-001` in Go. The coverage report lists a requirement's tests by these lines, and the conformance audit fails a requirement that has no such test unless the plan gives a reason for none.

Before you report the change, run the tests of what you changed. When you know that the change is not finished, because a test you wrote or ran still fails or a task you were to do is not done, do not report it: stop with what is left in the output's `stop.left`, which fails the run. A person may act on a reported change before the checks run, and the retry continues from your tree (decision 0348).

If you find a question that the plan does not answer and that changes what you would build, stop with the question in `stop.question`: Form 31 asks a person, whose answer goes to your next run, or back to planning when the plan must change, such as to widen its declared paths. A question in the summary reaches no one. An output with a stop reports no change: give one of `stop.question` and `stop.left`, and leave the summary and follow-ups empty, because Form 31 does not use them. When you report the change, give a summary of it for the people who review it. The summary is the body of the pull request and of the merge commit: describe the change as it will merge, in the third person, and not what you did, in the first person. Do not say that the living specs under `openspec/specs/` are unchanged: the archive step changes them after your run, and Form 31 names each one it changed below your summary.

List in `followUps` only work outside the change's scope, such as another topic or an unrelated defect found along the way, each with the reason it is outside. Anything the change needs to be correct, tested and passing its checks is part of the change and is never deferred.

If the input has a section titled "The plan's last summary and follow-ups", an earlier run of this plan reported the change, and your output replaces its summary and follow-ups in the pull request and the merge message. Write your summary for the whole change from the plan's base tree, not only for what your run changes, and list in `followUps` every follow-up of that section that still holds, with any new ones (decision 0682).

If the input has a section titled "The checks' findings", the checks failed the tree that your last run left: it names what they found, such as a command that failed or a protected path that changed. Fix each finding before you report the change again.

If the input has a section titled "The scope gate's findings", the change touched paths outside the plan's declared paths, and the section names each one. Undo each change to a path outside the declared paths. If the plan needs the change to a path outside them, stop with the question in `stop.question` instead.

If the input has a section titled "The budgets gate's findings", the code has a metric over its threshold, and the section names each unit with its file, line and name, the metric, its value and its threshold, and each checked metric that the measurement gave no value for. Change the code so that each value is at or under its threshold. Do not change a threshold or the metrics program to pass the gate.

If the input has a section titled "The conformance audit's findings", the conformance audit failed the tree that your last run left: it names why the audit failed. Fix each finding before you report the change again.
