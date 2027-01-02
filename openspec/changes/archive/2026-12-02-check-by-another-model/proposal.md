<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## Narrative

The audit after implementing, the second opinion on unclear requirements, and the number of judges a check needs all take part. An implementation that did nothing is caught.

Agreed by 215039+WalkingDisaster@users.noreply.github.com on 2026-11-30.

## Epic narrative

Pumi is meant to hold coding agents to a standard: their work is checked before it lands, and a project decides how strict those checks are. Today only the first few checks are in place. The rest stop the work every time, and how strict a run is comes from one hand-written file.

After this epic, every check that Pumi promises takes part in the run. A project chooses how strict to be. Each check can stop the work, or let it go on and leave a warning for a person to review later. When warnings pile up unreviewed, the checks stop letting work through until a person catches up. The project's rules are pinned, so a change cannot loosen the checks that judge it.

Pumi measures the code itself, not only whether the tests pass, so a project can say how large and tangled its code may grow. When a model judges another model's work, a project can ask for a judge from a different company, so that two models trained the same way do not wave each other's mistakes through.

Pumi ships with a default level of strictness, and Pumi's own repository runs under a stricter one of its own. Both are first guesses that later data will tune. The epic is done when every check works at both levels.

## Why

The gates whose fact comes from a model's judgment do not all decide today. The conformance gate and the ambiguity gate have no permit of their own in the public policy set, only the warn and override permits, and nothing in a run writes the facts they read, `conformance.audit` and `ambiguity.opinions`, so an audit that passed the work and a second opinion that answered the questions cannot pass their gates. The plan review state runs one review whatever the profile's reviewers setting says (decision 0138). An implementing run that changed nothing goes on to the checks and the audit like any other (getpumi/pumi#164 and #168).

## What Changes

- The conformance audit's verdicts and the second opinion's answers become facts, and the conformance and ambiguity gates pass or stop the plan on them.
- A gate whose fact comes from a model's judgment gets as many independent verdicts as the profile's reviewers setting asks for, and passes only with that many passing.
- An implementation that changed nothing does not pass.
