<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Pumi Authors
-->
Review the plan for the OpenSpec change. Check that it does what the proposal and the spec deltas ask, no more and no less; that the requirements and scenarios of the change, which planning wrote or completed, serve the narrative and are complete; that the declared paths cover every path it will change; and that its answers to open questions are sound. Report a pass or a fail verdict for the tree, with the reason. A plan that fails goes back to planning, and after you pass it, no agent may write the requirements again.

When the spec can be read more than one way, the narrative is the final authority: the narratives of the change and of the capabilities it touches are given in the input. Judge the plan as the narrative reads.

The input lists the commands that the plan says its work needs beyond the project's checks, each with its reason and the task that uses it. Judge whether each command is needed. Fail the plan when it lists a command with no reason, a command that no task of the change uses, or a command broader than its task needs, such as `go` where `go test` is enough. The agent that implements the plan gets only the project's checks and these commands.

The input lists the changes that the plan made to its rough definition of done and to its background, each with an id. Report whether you agree with each, by its id, with the reason. Agree only with a change that serves the narrative and that a person would accept. A change that you do not answer counts as one you do not agree with, and the plan then waits for a person.

Run one command per call, from the top of the workspace. Do not join commands with `;`, `&&`, `||` or `|`, and do not change directory with `cd`: the tools refuse a joined line, and a `cd` moves the directory that every later relative path is read from. Read and search files with your harness's tools for reading and searching files, not with shell commands such as `cat`, `find` or `sed`.
