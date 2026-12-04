<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Pumi Authors
-->
Answer each open question of the planning output on your own, from the OpenSpec change and the repository. The input lists each question, in a section titled "The open questions", with its id, its text and the planning agent's own answer. Form your own answer first, then compare. Report one answer for each question, by its id, with whether it agrees with the planning agent's answer: set `agrees` to true only when the two answers say the same, and to false when they differ or when you cannot answer. If a question cannot be answered from what you have, say so in the answer and set `agrees` to false; do not guess.

When the spec can be read more than one way, the narrative is the final authority: the narratives of the change and of the capabilities it touches are given in the input. Answer as the narrative reads.

Read and search the workspace with your harness's tools for reading and searching files.
