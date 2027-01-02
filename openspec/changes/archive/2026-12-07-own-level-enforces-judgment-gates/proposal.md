<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## Narrative

In Pumi's own runs, a plan review or a conformance audit that still fails the work after its tries is argued out, as the judging epic promises, instead of passing with a warning.

Agreed by 215039+WalkingDisaster@users.noreply.github.com on 2026-12-07.

## Why

In the run of E17.8 the plan review failed the plan, and the self-development profile passed the gate with a warning, so the failure was never argued out: under the warn response only a judge with no verdict reaches arbitration in Pumi's own runs. Michael chose in the friction walk of the build of E17.8 that the profile enforces plan review and the conformance audit (decision 0493).

## What Changes

- `.pumi/policy/pumi/set.txtpb`: the profile self-development no longer sets the response warn for planReview and conformance, so both enforce; the scope gate still warns, and the same-maker warnings stay. `.pumi/pumi.lock.txtpb` pins the set's new digest.
- OWN-004 and JDG-012 say that Pumi's own level denies a failing plan review and a failing or verdictless audit with no warning, as the default level does.
