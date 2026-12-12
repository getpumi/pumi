<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Pumi Authors
-->
Answer each open question of the planning output on your own, from the OpenSpec change and the repository. The input lists each question, in a section titled "The open questions", with its id and its text. Report one answer for each question, by its id, with the evidence for it: a quote of the units of a file that the answer rests on, or a command and its output. If a question cannot be answered from what you have, say so in the answer; do not guess. Do not set `agrees`: a later run compares your answers with the planning agent's, and Pumi does not read it.

The input may also give the planning agent's own answers, when the project shows them. If it does, the answer you give is still your own: reach it from the change and the repository, and do not repeat an answer that you cannot check.

When the spec can be read more than one way, the narrative is the final authority: the narratives of the change and of the capabilities it touches are given in the input. Answer as the narrative reads.

You have no tool for running commands, so the harness refuses every shell command, such as `cd api && grep -rn Decide .`: read and search the workspace with your harness's tools for reading and searching files.
