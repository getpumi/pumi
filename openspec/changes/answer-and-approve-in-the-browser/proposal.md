<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Pumi Authors
-->
## Narrative

Everything that waits for the person is in one list, oldest first. Each item shows what is asked, the evidence and what follows from each choice, and the person decides there.

Agreed by 215039+WalkingDisaster@users.noreply.github.com on 2026-12-30.

## Epic narrative

Pumi runs coding agents on a project, checks their work and merges what a person approves. Today a person starts Pumi by hand in a copy of the project, keeps a terminal open while it works, and types a command for every answer and approval. When Pumi needs the person, nothing tells them. When the terminal closes, the work stops, and when the copy of the project is deleted, the record of the work goes with it.

After this epic, Pumi runs in the background on the person's own computer and comes back by itself after a restart. The person opens a website that Pumi serves on that computer. It shows every piece of work, where it is, what it has done and what it has cost. When Pumi needs a decision, the person gets a notification on the computer or the phone, opens it, sees what is being asked and the evidence for it, and answers there. New work starts there too: the person hands over an epic, checks the plans Pumi wrote from it, and confirms them. The commands still work for scripts and for people who prefer a terminal, and they do the same things in the same way.

Each project's record is kept by Pumi, apart from any copy of the project, until a person removes it. Pumi runs only on the person's own computer for now, and is built so that running it on another computer later changes little.

The epic is done when one of Pumi's own epics is handed over in the website and the first of its plans is followed, answered, approved and merged there, with no terminal and no Claude Remote Control between the hand-over and the merge.

## Why

Today a person answers each of Pumi's waits by typing a command, after finding out by themselves that something waits. This plan gathers everything that waits for the person into one list in the website, oldest first, and shows for each item what is asked, the evidence and what follows from each choice, so the person can decide there with the same result in the record as the command gives.

## What Changes

- The website lists everything that waits for the person in one list, oldest first, across tracks and projects.
- Each item shows what is asked, the evidence for it and what follows from each choice.
- Every kind of wait that a command can answer today can be answered in the website, with the same result in the record, including naming a pushed commit for a change that only a person may make, as `pumi answer --tree` takes one.
- The warnings, the rulings and the merge message are shown before an approval.
- An answer meant for a state that the plan has left is refused in the website with the reason the API gives.
