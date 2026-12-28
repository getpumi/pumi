<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Pumi Authors
-->
## Narrative

Pumi keeps the record of each project's work in its own place and gets the project's code from its repository, so no copy of the project has to stay on the computer. Only a person can remove a project, and a copy of its record is kept when they do.

Agreed by 215039+WalkingDisaster@users.noreply.github.com on 2026-12-30.

## Epic narrative

Pumi runs coding agents on a project, checks their work and merges what a person approves. Today a person starts Pumi by hand in a copy of the project, keeps a terminal open while it works, and types a command for every answer and approval. When Pumi needs the person, nothing tells them. When the terminal closes, the work stops, and when the copy of the project is deleted, the record of the work goes with it.

After this epic, Pumi runs in the background on the person's own computer and comes back by itself after a restart. The person opens a website that Pumi serves on that computer. It shows every piece of work, where it is, what it has done and what it has cost. When Pumi needs a decision, the person gets a notification on the computer or the phone, opens it, sees what is being asked and the evidence for it, and answers there. New work starts there too: the person hands over an epic, checks the plans Pumi wrote from it, and confirms them. The commands still work for scripts and for people who prefer a terminal, and they do the same things in the same way.

Each project's record is kept by Pumi, apart from any copy of the project, until a person removes it. Pumi runs only on the person's own computer for now, and is built so that running it on another computer later changes little.

The epic is done when one of Pumi's own epics is handed over in the website and the first of its plans is followed, answered, approved and merged there, with no terminal and no Claude Remote Control between the hand-over and the merge.

## Why

Today a project's record lives in the copy of the project that Pumi was started in, so deleting that copy deletes the record of the work. This plan gives the service its own storage for each project's record and has it fetch the project's code from its repository on the forge, so no copy of the project has to stay on the computer, several projects share one service, and a record goes away only when a person removes the project, with a copy kept.

## What Changes

- The service keeps each project's record in its own storage (0710 to 0713), apart from any copy of the project, and starts one new log per project; old logs are not moved and stay readable with `pumi report --log`.
- A project is registered once, and the service fetches its trunk from the project's repository on the forge into the service's own git repository; only the forge adapter gets the forge's token (0513).
- The service finds each adapter program on the computer by the digest the configuration pins, and says which of the project's own tools it cannot find.
- A plan runs from start to merge with no clone made by the person, deleting every clone loses nothing, and two projects run in one service.
- Only a person can remove a project, and removing it leaves an export of its record.
- The storage has a conformance suite that a later database must pass, and the storage passes it.
