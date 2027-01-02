<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## Narrative

A parser that never stops is still stopped, but a busy machine no longer throws out a judge's quotes. Pumi gives a parser a minute instead of ten seconds, which only a parser that loops ever needs.

Agreed by 215039+WalkingDisaster@users.noreply.github.com on 2026-12-11.

## Why

Under the load of CI, the race-built test binary of `cmd/pumi` indexed a handoff document in wazero's interpreter close to the 10-second limit of QIX-001: with ten processes sharing one CPU, one index took about 2.4 s, against about 20 ms in a release build. On getpumi/pumi#310, a refinement check in `TestAPersonConfirmsTheWrittenPlansThroughPumiRun` did not count for that reason. The limit exists only to stop a parser that loops. The maintainer chose a minute on 2026-12-11.

## What Changes

- QIX-001: a parser runs for at most a minute, not 10 seconds.
