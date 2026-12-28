<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Pumi Authors
-->
## Narrative

A person opens Pumi in a browser and sees the tracks, the plans in each, what is running and what waits. They open a plan and follow what happened and why, read a run's log as it is written, and see what the work has cost against its limits.

Agreed by 215039+WalkingDisaster@users.noreply.github.com on 2026-12-30.

## Epic narrative

Pumi runs coding agents on a project, checks their work and merges what a person approves. Today a person starts Pumi by hand in a copy of the project, keeps a terminal open while it works, and types a command for every answer and approval. When Pumi needs the person, nothing tells them. When the terminal closes, the work stops, and when the copy of the project is deleted, the record of the work goes with it.

After this epic, Pumi runs in the background on the person's own computer and comes back by itself after a restart. The person opens a website that Pumi serves on that computer. It shows every piece of work, where it is, what it has done and what it has cost. When Pumi needs a decision, the person gets a notification on the computer or the phone, opens it, sees what is being asked and the evidence for it, and answers there. New work starts there too: the person hands over an epic, checks the plans Pumi wrote from it, and confirms them. The commands still work for scripts and for people who prefer a terminal, and they do the same things in the same way.

Each project's record is kept by Pumi, apart from any copy of the project, until a person removes it. Pumi runs only on the person's own computer for now, and is built so that running it on another computer later changes little.

The epic is done when one of Pumi's own epics is handed over in the website and the first of its plans is followed, answered, approved and merged there, with no terminal and no Claude Remote Control between the hand-over and the merge.

## Why

Today a person follows Pumi's work only by typing `pumi status`, `pumi log` and `pumi report` in a terminal. This plan builds the website that the service serves, and its first screens, so that a person sees in a browser the tracks, the plans in each, what is running and what waits, follows a plan's history and a run's log as it is written, and sees what the work has cost against its limits.

## What Changes

- A website in TypeScript, React and React Aria Components, with the Connect client generated from the same schema, is embedded in the pumi binary and served by the service; it uses only the API.
- The tokens of brand/ui.md become CSS custom properties; Node joins the devcontainer image, and the license check (0076), the SPDX check, the metrics and CI cover the new code.
- The website shows what `pumi status`, `pumi log` and `pumi report` show, for running and finished work: the tracks, the plans in each, what runs and what waits, a plan's history, a run's log as it is written, and costs against limits.
- The website updates without a reload.
- It can be used with only a keyboard and meets the accessibility rules of the design system.
