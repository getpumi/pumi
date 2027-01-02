<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## Narrative

Pumi's own repository runs under a stricter level than the default: it measures every function with the first metrics adapter and refuses a tree in which a function is more tangled, or takes more parameters, than the most tangled one measured today.

## Why

Decision 0398 sets Pumi's own level to enforce the two metrics of getpumi/adapter-lizard at the values the adapter measures on Pumi's repository, set by a person in the pull request that pins the adapter. Until that pull request, MTR-010 said that the own level checks no metric. On 2026-12-03 Michael chose the highest measured values of the whole tree at 5dbed71: a cyclomatic complexity of 47 and 16 parameters.

## What Changes

- MTR-010 of `code-metrics` says that Pumi's own level enforces a threshold for each metric that the `metrics` program of `.pumi/pumi.txtpb` reports, and its scenario checks a pass at the thresholds and a denial one over them, reading the thresholds from the file rather than restating them (decision 0373).
- `.pumi/pumi.txtpb` pins getpumi/adapter-lizard as the program of `metrics` and sets the two thresholds.
