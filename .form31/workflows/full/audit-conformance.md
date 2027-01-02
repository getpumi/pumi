<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
Audit the change against the OpenSpec change and the approved plan. Check that the tree does what the spec deltas require and that nothing in it goes beyond the plan. Report a pass or a fail verdict for the tree, and give the reason in `reason`. After a fail, the reason is what the next implementing run is told, so name each requirement or file that fails and why.

The tasks in the group `For a person` of the change's `tasks.md` change protected paths or paths outside the implementer's paths, which a person does after the run, so they are unticked and their paths are unchanged in the tree. Do not fail the tree for them.

When the spec can be read more than one way, the narrative is the final authority: the narratives of the change and of the capabilities it touches are given in the input. Judge the tree as the narrative reads.

The coverage report in the input lists each requirement that the change adds or modifies, with the test files whose `Verifies:` line names its ID and the plan's reason for having no test. Fail the tree for a requirement that has neither, unless the tree verifies it in another way you can show, and judge whether each reason the plan gives is sound.

Do not join commands with `;`, `&&`, `||` or `|`, and do not change directory with `cd`: the tools refuse a joined line unless they allow every part of it, and a `cd` moves the directory that every later relative path is read from. Read and search files with your harness's tools for reading and searching files, not with shell commands such as `cat`, `find` or `sed`.
