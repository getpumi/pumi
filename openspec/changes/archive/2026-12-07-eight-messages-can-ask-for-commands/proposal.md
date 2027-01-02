<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## Narrative

The living spec of agent requests names every agent output that can ask for commands, so that a planner who reads it counts them right.

Agreed by 215039+WalkingDisaster@users.noreply.github.com on 2026-12-07.

## Why

E17.5 gave the compare run's output, `AnswerComparison`, the field `command_requests` (BSO-005), but ASK-001 still lists seven messages without it. The planner of E17.6 copied the count of seven into EXC-001, and the thread fixed it by hand (friction walk of the build of E17.6, 2026-12-07).

## What Changes

- ASK-001 lists `AnswerComparison` among the agent outputs with `command_requests`, and its scenario of the output schemas says eight messages. The code and its tests already have all eight.
