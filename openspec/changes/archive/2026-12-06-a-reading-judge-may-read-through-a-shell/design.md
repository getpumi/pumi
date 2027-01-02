<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## Background

- Decision 0459 (getpumi/design) records this change. The limits section is decision 0354; the shell offered to a role with only the read kind on Codex is getpumi/adapter-codex#7 and decision 0440.
- The examples are the commands that the adapter's hook treats as read-only and that the spike ran with no refusal: `cat`, `sed -n`, `grep`, `ls`, `find`, `git show` and `git diff`. The adapter's hook, not the text, is what refuses any other command.
- On Claude Code a role with only the read kind is given no shell, so the sentence changes nothing it can do.

## Rough definition of done

A run that reads but has no tool for running commands is told that it may read through a shell with commands that only read; a run that neither reads nor runs commands is told as before that it may run no commands; a run with the tool for running commands is told neither.
