<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Pumi Authors
-->
## Narrative

Pumi's own runs move from terminals and Remote Control to the website, and what the move teaches is fixed or written down.

Agreed by 215039+WalkingDisaster@users.noreply.github.com on 2026-12-30.

## Epic narrative

Pumi runs coding agents on a project, checks their work and merges what a person approves. Today a person starts Pumi by hand in a copy of the project, keeps a terminal open while it works, and types a command for every answer and approval. When Pumi needs the person, nothing tells them. When the terminal closes, the work stops, and when the copy of the project is deleted, the record of the work goes with it.

After this epic, Pumi runs in the background on the person's own computer and comes back by itself after a restart. The person opens a website that Pumi serves on that computer. It shows every piece of work, where it is, what it has done and what it has cost. When Pumi needs a decision, the person gets a notification on the computer or the phone, opens it, sees what is being asked and the evidence for it, and answers there. New work starts there too: the person hands over an epic, checks the plans Pumi wrote from it, and confirms them. The commands still work for scripts and for people who prefer a terminal, and they do the same things in the same way.

Each project's record is kept by Pumi, apart from any copy of the project, until a person removes it. Pumi runs only on the person's own computer for now, and is built so that running it on another computer later changes little.

The epic is done when one of Pumi's own epics is handed over in the website and the first of its plans is followed, answered, approved and merged there, with no terminal and no Claude Remote Control between the hand-over and the merge.

## Why

Pumi's own builds still run from terminals and Claude Remote Control. This plan moves them to the website: one of Pumi's own epics, the code review epic (getpumi/pumi#384), is handed over there and its first plan is merged there, which is how the epic is done, and what the move teaches is fixed or written down, with the time runs waited for the person compared with the runner fix epic's.

## What Changes

- The code review epic (getpumi/pumi#384) is handed over in the website, and its first plan is followed, answered, approved and merged there, with no terminal and no Claude Remote Control between the hand-over and the merge.
- What the move teaches is fixed or written down.
- The instructions for Pumi's own builds describe the new way.
- The time runs waited for the person is compared with the runner fix epic's.
