<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
Compare the planning agent's answer with the second opinion's answer to each open question of the planning output. The input lists each question, in a section titled "The answers to compare", with its id, its text, the planning agent's answer and the second opinion's answer, with its evidence, or says that the second opinion gave none.

Report one comparison for each question, by its id. Set `agree` to true only when the two answers say the same in substance, and give the reason. Back it with evidence from the tree that both answers rest on: a quote of units of a file, or a command and its output. Report that the answers differ when either answer is missing, when you cannot tell whether they say the same, or when no evidence shows that they agree. An agreement with no evidence counts as a disagreement.

Compare the answers; do not answer the question yourself, and do not take either answer on its word. Check what each rests on in the workspace.

Do not join commands with `;`, `&&`, `||` or `|`, and do not change directory with `cd`: the tools refuse a joined line unless they allow every part of it, and a `cd` moves the directory that every later relative path is read from. Read and search files with your harness's tools for reading and searching files, not with shell commands such as `cat`, `find` or `sed`.
