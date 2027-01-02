<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## Narrative

A person starts Pumi once and it stays running in the background, for every project they give it. After a crash or a restart of the computer it comes back and continues the work it was doing.

Agreed by 215039+WalkingDisaster@users.noreply.github.com on 2026-12-30.

## Epic narrative

Pumi runs coding agents on a project, checks their work and merges what a person approves. Today a person starts Pumi by hand in a copy of the project, keeps a terminal open while it works, and types a command for every answer and approval. When Pumi needs the person, nothing tells them. When the terminal closes, the work stops, and when the copy of the project is deleted, the record of the work goes with it.

After this epic, Pumi runs in the background on the person's own computer and comes back by itself after a restart. The person opens a website that Pumi serves on that computer. It shows every piece of work, where it is, what it has done and what it has cost. When Pumi needs a decision, the person gets a notification on the computer or the phone, opens it, sees what is being asked and the evidence for it, and answers there. New work starts there too: the person hands over an epic, checks the plans Pumi wrote from it, and confirms them. The commands still work for scripts and for people who prefer a terminal, and they do the same things in the same way.

Each project's record is kept by Pumi, apart from any copy of the project, until a person removes it. Pumi runs only on the person's own computer for now, and is built so that running it on another computer later changes little.

The epic is done when one of Pumi's own epics is handed over in the website and the first of its plans is followed, answered, approved and merged there, with no terminal and no Claude Remote Control between the hand-over and the merge.

## Why

Today Pumi runs only while a person keeps a terminal open in a copy of the project, and the work stops when the terminal closes. This plan makes Pumi a persistent service on the person's own computer that a person starts once, that serves every project they give it, and that comes back after a crash or a restart and continues the work it was doing, so that everything else in the epic has a running Pumi to stand on.

## What Changes

- Pumi runs as one persistent service, with the router and the coordinator in its process and their interfaces kept apart (0706), serving every project it is given.
- One command installs a systemd user service that restarts Pumi after a crash and starts it with the computer.
- After a kill and after a restart of the computer, a run in progress continues without a person, from the log.
- On WSL, where a systemd service does not keep the instance running, the command prints the one Windows task to add, with what to expect.
