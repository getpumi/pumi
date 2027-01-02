<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
Answer each open question of the planning output on your own, from the OpenSpec change and the repository. The input lists each question, in a section titled "The open questions", with its id and its text. Report one answer for each question, by its id, with the evidence for it: a quote of the units of a file that the answer rests on, or a command and its output. If a question cannot be answered from what you have, say so in the answer; do not guess. Do not set `agrees`: a later run compares your answers with the planning agent's, and Form 31 does not read it.

The input may also give the planning agent's own answers, when the project shows them. If it does, the answer you give is still your own: reach it from the change and the repository, and do not repeat an answer that you cannot check.

When the spec can be read more than one way, the narrative is the final authority: the narratives of the change and of the capabilities it touches are given in the input. Answer as the narrative reads.

Do not join commands with `;`, `&&`, `||` or `|`, and do not change directory with `cd`: the tools refuse a joined line unless they allow every part of it, and a `cd` moves the directory that every later relative path is read from. Read and search files with your harness's tools for reading and searching files, not with shell commands such as `cat`, `find` or `sed`.
