<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## Narrative

The record of an arbitration says plainly that a ruling for the work counts only when its points pass, so a reader of the requirement knows why such a ruling can be recorded as against the work.

Agreed by 215039+WalkingDisaster@users.noreply.github.com on 2026-12-06.

## Why

The kernel records a ruling for the work whose points fail, or hold a gaming point, as a ruling against the work, as the judging rules say of any verdict (decision 0425). ARB-008 said only that the ruling is recorded, so the code review of the E17.4 build read the behavior as a defect before it found the rule (E17.4 friction F5).

## What Changes

- A new requirement beside ARB-008, ARB-017, says that a ruling for the work counts as one only when every point passes, and is otherwise recorded as a ruling against the work, with two scenarios: a failing point and a gaming point. ARB-008 itself is not changed, because OpenSpec warns that its text, with the sentence added, is over 500 characters.
