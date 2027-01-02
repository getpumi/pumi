<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## Narrative

The runner starts exactly the program whose hash it checked, and no credential reaches a process that does not need it, including Pumi's own git commands.

Agreed by 215039+WalkingDisaster@users.noreply.github.com on 2026-12-14.

## Epic narrative

Pumi's runner is the part that does the work of a change: it sets up a copy of the code, starts each agent and check, watches the time and money they spend, and reports what came out. A review of the runner found that it does not always do what Pumi promises. A run can keep going and report after Pumi has given its work to someone else. Some ways a run ends are recorded as the wrong outcome. A judge's evidence can take longer than the judge was allowed. Two git commands can wait on each other forever. An adapter can be swapped between the moment Pumi checks it and the moment it starts. A person cannot see what a run has spent until it ends. And a third of the checks the runner makes could be removed without any test noticing.

After this epic, each of those promises holds and a test shows it. Where a fix touches code that is hard to follow, the fix leaves that code easier to read, without changing what it does.

The epic is done when every defect the review found in the runner is fixed or decided against by Michael, every guard in the code the epic touched has a test that fails without it, and the epic's first plan was built by Pumi with the update-to-main and follow-up steps tried on real GitHub.

## Why

The runner hashes an adapter and then starts it by path, and the wait between the two can last a whole check interval, so the program that runs need not be the one Pumi checked (#180). The follow-ups of #347 found that credentials are not kept to the processes that need them: the forge token and the credential variables are two implementations of one rule, pumi run's own git commands inherit its whole environment, and outputOf refuses an output that holds the forge token but not one that holds a provider key. This plan closes the gap between check and start and makes one rule keep every credential where it belongs.

## What Changes

- The runner starts the very program whose hash it checked, so swapping the file between check and start changes nothing that runs; a test swaps the file to show it.
- The forge token and the provider keys follow one rule, written once.
- pumi run's own git commands get no credential from its environment.
- An adapter output that holds a provider key is refused, as one that holds the forge token already is.
