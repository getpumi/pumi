<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Pumi Authors
-->
## Narrative

Every way of using Pumi asks for the same things through the same door and proves who the person is. The commands do what they did before. When two windows act on the same plan, an answer meant for an earlier state is refused with the reason, instead of landing in the wrong place.

Agreed by 215039+WalkingDisaster@users.noreply.github.com on 2026-12-30.

## Epic narrative

Pumi runs coding agents on a project, checks their work and merges what a person approves. Today a person starts Pumi by hand in a copy of the project, keeps a terminal open while it works, and types a command for every answer and approval. When Pumi needs the person, nothing tells them. When the terminal closes, the work stops, and when the copy of the project is deleted, the record of the work goes with it.

After this epic, Pumi runs in the background on the person's own computer and comes back by itself after a restart. The person opens a website that Pumi serves on that computer. It shows every piece of work, where it is, what it has done and what it has cost. When Pumi needs a decision, the person gets a notification on the computer or the phone, opens it, sees what is being asked and the evidence for it, and answers there. New work starts there too: the person hands over an epic, checks the plans Pumi wrote from it, and confirms them. The commands still work for scripts and for people who prefer a terminal, and they do the same things in the same way.

Each project's record is kept by Pumi, apart from any copy of the project, until a person removes it. Pumi runs only on the person's own computer for now, and is built so that running it on another computer later changes little.

The epic is done when one of Pumi's own epics is handed over in the website and the first of its plans is followed, answered, approved and merged there, with no terminal and no Claude Remote Control between the hand-over and the merge.

## Why

The website and the commands must do the same things in the same way, and they will act on one plan at the same time. This plan puts every action and read view (0704) behind one API of the service that proves who the person is with the person's token (0715), makes today's commands its clients with no change in what they do, and refuses an action meant for a state that a plan has left (getpumi/pumi#254), so that the website can be built on that API alone.

## What Changes

- The service serves the actions and read views (0704) as one API, and the person-facing logic of internal/cli moves behind it.
- Each command except those that need no running Pumi becomes a client of the API and does what it did before, also with no files shared with the service; a local change is sent as content, not as a path.
- Every call needs the person's token (0715); a call without it and a call from another web page are refused, and the service listens only on the computer itself.
- An action names the state of the plan it was meant for, and an action on a plan that has moved on is refused with the reason (getpumi/pumi#254).
- The log is read in pages through the API (getpumi/pumi#306).
- The main tests reach the service only over the network and share no files with it (0745).
