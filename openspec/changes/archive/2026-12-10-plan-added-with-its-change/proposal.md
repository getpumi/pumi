<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## Narrative

A person who adds a plan by hand can give it its change from a commit of their clone, and the plan starts from the forge's trunk with that change on top, as a plan that refinement added does. Pumi's own changes are added this way, so Pumi can push and merge them.

Agreed by 215039+WalkingDisaster@users.noreply.github.com on 2026-12-10.

## Why

The E11.8 run could not let Pumi merge its own change (getpumi/pumi#268). Its trunk was a local `main` with the change's commit on top of GitHub's `main`, as decision 0325 set out for Pumi's own runs, and the forge adapter fetches only the forge's trunk, so the push failed with "Could not read d091417". A plan reaches `merged` only when its base commit is on the forge's trunk. The kernel already starts a plan with its change folder on the trunk's tree when `pumi confirm` adds it with a change tree (PLN-003, PLN-004), but `pumi add` cannot give one. Michael chose to add that (getpumi/pumi#287, decision 0577).

## What Changes

- `pumi add --change <commit>` records in `plan.added` the tree that holds only `openspec/changes/<plan>/` of that commit, the commit being any commit of the clone, pushed or not.
- It refuses, and appends nothing, when the commit has no such folder or is not a commit of the clone.
- Without `--change`, `pumi add` is unchanged.
- AGENTS.md says that Pumi's own plans are added with `--change` and run with the trunk `main`.
