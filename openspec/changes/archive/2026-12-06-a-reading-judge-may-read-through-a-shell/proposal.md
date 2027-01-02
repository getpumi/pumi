<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## Narrative

A judge that may only read is told so in words that every harness can follow: on a harness that reads files through a shell, such as Codex, the judge reads with commands that only read, instead of believing it cannot read at all.

Agreed by 215039+WalkingDisaster@users.noreply.github.com on 2026-12-06.

## Why

A role with only the tool for reading files, as every judge has, is told "You may run no commands, because you have no tool for running commands." Claude Code reads files with a tool of its own, but Codex reads files only through its shell, which getpumi/adapter-codex#7 offers such a role and limits to commands that read (decision 0440). Given the same plan review on Codex, the judge read nothing and failed two of its three points with no evidence, saying it had no tool to read the files; with the sentence changed to allow commands that only read, it gave six points with evidence and eleven quotes (E17.4 spike, 2026-12-06).

## What Changes

- The section on what a run may do tells a run that reads files but has no tool for running commands that, if it reads files through a shell, it runs only commands that read, with examples, and no other command.
- A run with neither the tool for reading files nor the tool for running commands is still told that it may run no commands.
