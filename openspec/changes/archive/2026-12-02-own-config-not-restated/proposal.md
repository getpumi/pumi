<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## Narrative

The values of Pumi's own configuration, such as the commands each agent role may run, are written down once, in the decision records and in the configuration file. The living specs say how Pumi treats any project's configuration, not what Pumi's own configuration holds, so a person who changes it changes one file and records the decision.

Agreed by 215039+WalkingDisaster@users.noreply.github.com on 2026-12-02.

## Why

In epic E16 each value of Pumi's own configuration was written four times: in a decision record, in `.pumi/pumi.txtpb`, in a living requirement and in a test that compared the two. The file is a protected path that only a person changes, so the requirement and its test caught only a person's deliberate edit. Decision 0373 removes the requirements that restate the file's values, and decision 0372 removes the implementer's command list that GRT-012 required.

## What Changes

- The requirements GRT-006, GRT-010, GRT-011 and GRT-012 of `role-grants` are removed, with their tests in `cmd/pumi/own_config_test.go`.
- The implementer's grant in `.pumi/pumi.txtpb` lists no commands.
