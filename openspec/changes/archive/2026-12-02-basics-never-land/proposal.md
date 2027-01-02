<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## Narrative

Failing tests, a change to a file the project protects, a stale head and spending over the hard limits stop the work at every level.

Agreed by 215039+WalkingDisaster@users.noreply.github.com on 2026-11-30.

## Epic narrative

Pumi is meant to hold coding agents to a standard: their work is checked before it lands, and a project decides how strict those checks are. Today only the first few checks are in place. The rest stop the work every time, and how strict a run is comes from one hand-written file.

After this epic, every check that Pumi promises takes part in the run. A project chooses how strict to be. Each check can stop the work, or let it go on and leave a warning for a person to review later. When warnings pile up unreviewed, the checks stop letting work through until a person catches up. The project's rules are pinned, so a change cannot loosen the checks that judge it.

Pumi measures the code itself, not only whether the tests pass, so a project can say how large and tangled its code may grow. When a model judges another model's work, a project can ask for a judge from a different company, so that two models trained the same way do not wave each other's mistakes through.

Pumi ships with a default level of strictness, and Pumi's own repository runs under a stricter one of its own. Both are first guesses that later data will tune. The epic is done when every check works at both levels.

## Why

The core invariants of decision 0142 are forbid policies that no profile can loosen: VERIFY passed, no protected path changed, the head is up to date and its tree is the plan's tree, and usage is under the hard caps. Today nothing in a run produces the facts that the first three read. The full workflow's checking state calls a check program that does not exist (decision 0293), so failing tests and a change to a protected file are never found during a run, and an archived living spec, which the archive step writes on purpose (decision 0278), would look like a change to a protected file once they are.

## What Changes

- A check program runs the project's check commands (VERIFY) and the protected-path check on the plan's tree, and reports their facts.
- Failing check commands, a change to a protected path, a head that is not up to date and usage over a hard cap stop a plan under every profile, the default one and Pumi's own.
- A change to the living specs that equals the archive of the plan's change, written from the plan's base tree, is not counted as a change to a protected path.
