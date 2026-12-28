<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Pumi Authors
-->
## Narrative

When work waits for the person, or Pumi comes back after it was down, a notification reaches the computer and the phone. Tapping it opens the item, and the person can answer from the phone.

Agreed by 215039+WalkingDisaster@users.noreply.github.com on 2026-12-30.

## Epic narrative

Pumi runs coding agents on a project, checks their work and merges what a person approves. Today a person starts Pumi by hand in a copy of the project, keeps a terminal open while it works, and types a command for every answer and approval. When Pumi needs the person, nothing tells them. When the terminal closes, the work stops, and when the copy of the project is deleted, the record of the work goes with it.

After this epic, Pumi runs in the background on the person's own computer and comes back by itself after a restart. The person opens a website that Pumi serves on that computer. It shows every piece of work, where it is, what it has done and what it has cost. When Pumi needs a decision, the person gets a notification on the computer or the phone, opens it, sees what is being asked and the evidence for it, and answers there. New work starts there too: the person hands over an epic, checks the plans Pumi wrote from it, and confirms them. The commands still work for scripts and for people who prefer a terminal, and they do the same things in the same way.

Each project's record is kept by Pumi, apart from any copy of the project, until a person removes it. Pumi runs only on the person's own computer for now, and is built so that running it on another computer later changes little.

The epic is done when one of Pumi's own epics is handed over in the website and the first of its plans is followed, answered, approved and merged there, with no terminal and no Claude Remote Control between the hand-over and the merge.

## Why

Today nothing tells the person when Pumi needs them, so work waits until they happen to look. This plan sends a notification to the computer and the phone when work waits for the person or when Pumi comes back after it was down, opens the item when it is tapped, and makes the screens for watching and answering fit a phone, so the person can answer from wherever they are.

## What Changes

- The service sends Web Push notifications to the computer's browser and the phone's when work waits for the person and when Pumi comes back after it was down.
- A wait reaches an Android phone whose browser is closed and a computer whose browser is running; tapping the notification opens the item.
- The message says that a plan waits and names it, with nothing from the code or the logs.
- The screens for watching and answering fit a phone.
- The phone reaches the website through a private network that the person sets up, such as Tailscale Serve; the service accepts only addresses that the person allowed and still asks for the token.
- The setup is documented step by step.
