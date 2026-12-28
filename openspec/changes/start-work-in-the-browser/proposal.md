<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Pumi Authors
-->
## Narrative

A person hands over an epic in the website, follows Pumi's check of it, reads the plans it wrote, changes their order if needed and confirms them. They can also add one plan or cancel one.

Agreed by 215039+WalkingDisaster@users.noreply.github.com on 2026-12-30.

## Epic narrative

Pumi runs coding agents on a project, checks their work and merges what a person approves. Today a person starts Pumi by hand in a copy of the project, keeps a terminal open while it works, and types a command for every answer and approval. When Pumi needs the person, nothing tells them. When the terminal closes, the work stops, and when the copy of the project is deleted, the record of the work goes with it.

After this epic, Pumi runs in the background on the person's own computer and comes back by itself after a restart. The person opens a website that Pumi serves on that computer. It shows every piece of work, where it is, what it has done and what it has cost. When Pumi needs a decision, the person gets a notification on the computer or the phone, opens it, sees what is being asked and the evidence for it, and answers there. New work starts there too: the person hands over an epic, checks the plans Pumi wrote from it, and confirms them. The commands still work for scripts and for people who prefer a terminal, and they do the same things in the same way.

Each project's record is kept by Pumi, apart from any copy of the project, until a person removes it. Pumi runs only on the person's own computer for now, and is built so that running it on another computer later changes little.

The epic is done when one of Pumi's own epics is handed over in the website and the first of its plans is followed, answered, approved and merged there, with no terminal and no Claude Remote Control between the hand-over and the merge.

## Why

Today new work starts only from a terminal: a person hands over an epic, reads the plans and confirms their order with commands. This plan lets a person start work in the website instead: hand over an epic, follow Pumi's check of it, read the plans it wrote, change their order if needed and confirm them, and add one plan or cancel one, so that work goes from a written document to running plans without a terminal.

## What Changes

- A person hands over an epic's document in the website, and a document with a missing part is refused with the part named.
- The website shows Pumi's check of the epic as it goes and the plans it wrote, each with its change.
- The person changes the order of the plans and their dependencies if needed, and confirms them in the website, with the same result in the record as `pumi confirm`.
- The person can add one plan or cancel one in the website.
- An epic goes from a written document to running plans in the website.
