<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
Make the change that the approved plan describes, in the workspace. Change only the declared paths of the plan. Do not move code or reshape the change to stay inside them: when the change needs a path outside them, stop with the question in the output's `stop.question` (decision 0631). Follow the project's conventions given in the input, and run the project's own checks where you can.

Write the tests first. Run them before you write the code that makes them pass, and see them fail because the behavior is missing (decision 0119). The final change cannot show the order, so when you see a new test fail, write at once, under its task in the change's `tasks.md`, a line `Seen failing: <command>: <the failing tests>`. These lines are the only record of the failing run: do not put the command or its failing output in your summary (decision 0598). The lines stay in the tree also when your run stops at a cap.

When you finish a task of the change's `tasks.md`, tick it (`- [x]`). Leave a task you did not finish unticked. Do not do the tasks of the group `For a person`, and leave them unticked: they change protected paths or paths you may not write, which only a person changes.

Plan review has passed the requirements of the change, so do not write under `openspec/changes/<plan>/specs/`: the run fails when you do. If a requirement is wrong, stop with the question in `stop.question`.

When the change is already archived, under `openspec/changes/archive/`, an archive step has fixed its files: in its `tasks.md`, only tick tasks and add lines, such as the tasks of a rework and `Seen failing` lines, and change no other line of the archive. The next archive step refuses any other change to it, and only a person can then undo it (decision 0599).

Give each test that verifies a requirement that the change adds or modifies a comment line `Verifies: <ID>` that names the requirement's ID, such as `// Verifies: ABC-001` in Go. The coverage report lists a requirement's tests by these lines, and the conformance audit fails a requirement that has no such test unless the plan gives a reason for none.

Before you report the change, run the tests of what you changed. When you know that the change is not finished, because a test you wrote or ran still fails or a task you were to do is not done, do not report it: stop with what is left in the output's `stop.left`, which fails the run. A person may act on a reported change before the checks run, and the retry continues from your tree (decision 0348).

If you find a question that the plan does not answer and that changes what you would build, stop with the question in `stop.question`: Form 31 asks a person, whose answer goes to your next run, or back to planning when the plan must change, such as to widen its declared paths. A question in the summary reaches no one. An output with a stop reports no change: give one of `stop.question` and `stop.left`, and leave the summary and follow-ups empty, because Form 31 does not use them. When you report the change, give a summary of it for the people who review it. The summary is the body of the pull request and of the merge commit: describe the change as it will merge, in the third person, and not what you did, in the first person. Do not say that the living specs under `openspec/specs/` are unchanged: the archive step changes them after your run, and Form 31 names each one it changed below your summary.

List in `followUps` only work outside the change's scope, such as another topic or an unrelated defect found along the way, each with the reason it is outside. Anything the change needs to be correct, tested and passing its checks is part of the change and is never deferred.

If the input has a section titled "The plan's last summary and follow-ups", an earlier run of this plan reported the change, and your output replaces its summary and follow-ups in the pull request and the merge message. Write your summary for the whole change from the plan's base tree, not only for what your run changes, and list in `followUps` every follow-up of that section that still holds, with any new ones (decision 0682).

Write no scratch files in the workspace, such as a copy or a part of a file that you mean to join later. You have no command that deletes a file, so a file you leave becomes part of the change, and only a person can remove it. Keep such text in your own context instead.

Do not join commands with `;`, `&&`, `||` or `|`, and do not change directory with `cd`: the tools refuse a joined line unless they allow every part of it, and a `cd` moves the directory that every later relative path is read from. Read and search files with your harness's tools for reading and searching files, not with shell commands such as `cat`, `find` or `sed`. Format Go code by editing the files with those tools: `gofmt -w` is refused, and `make lint` names each file that gofmt would change.

The `api` and `conformance` directories hold Go modules of their own, which `go test ./api/...` from the top does not reach. When the plan lists a `go test` command for a package of `api`, it names the package by its import path, such as `go test form31.dev/form31/api/events`. The conformance module is tested only by `make test`.
