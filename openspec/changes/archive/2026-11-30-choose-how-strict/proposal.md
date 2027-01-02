<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## Narrative

A project picks a level of strictness from a pinned set of rules instead of a hand-written file, and the rules a change is judged by are the ones already on trunk.

Agreed by 215039+WalkingDisaster@users.noreply.github.com on 2026-11-30.

## Epic narrative

Pumi is meant to hold coding agents to a standard: their work is checked before it lands, and a project decides how strict those checks are. Today only the first few checks are in place. The rest stop the work every time, and how strict a run is comes from one hand-written file.

After this epic, every check that Pumi promises takes part in the run. A project chooses how strict to be. Each check can stop the work, or let it go on and leave a warning for a person to review later. When warnings pile up unreviewed, the checks stop letting work through until a person catches up. The project's rules are pinned, so a change cannot loosen the checks that judge it.

Pumi measures the code itself, not only whether the tests pass, so a project can say how large and tangled its code may grow. When a model judges another model's work, a project can ask for a judge from a different company, so that two models trained the same way do not wave each other's mistakes through.

Pumi ships with a default level of strictness, and Pumi's own repository runs under a stricter one of its own. Both are first guesses that later data will tune. The epic is done when every check works at both levels.

## Why

Today the settings of a run come from a hand-written section of the configuration file, and the gate policies are added by the control plane itself. A project cannot choose a pinned level of strictness, and nothing stops a change from loosening the rules that judge it (decisions 0011, 0037, 0038 and 0012).

## What Changes

- The public policy set, with the gate policies and the profile `default`, is bundled in each release.
- The configuration file names a lock that pins the sets and chooses a profile; pumi refuses a set that does not match its pin.
- A run takes its settings from the chosen profile, and reads the lock and the project's sets from trunk, so a change is judged by the level already on trunk.
- A configuration file with no lock keeps its settings section until Pumi's own runs get a lock (decision 0347).
