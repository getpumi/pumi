<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## Narrative

When a level of strictness tells a check to respond in a way that this release of Pumi does not know, such as a response that a later release adds, Pumi refuses to load the level and says which check and which value, instead of quietly treating the check as one that stops the work.

Agreed by 215039+WalkingDisaster@users.noreply.github.com on 2026-12-04.

## Why

A profile's `response` setting is read as enforce when its value is one this release does not know, so a set written for a later release loads with a changed meaning and no message. The `other_maker` setting already refuses an unknown value (judge-from-another-maker); `response` should behave the same way, so a person learns that the level and the release do not match.

## What Changes

- Loading a level refuses a gate whose `response` value is none of the values this release knows, and the error names the gate, the value and the values it knows.
- A level whose responses are all known loads as before.
