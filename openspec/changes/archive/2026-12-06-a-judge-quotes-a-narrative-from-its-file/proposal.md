<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## Narrative

A judge is told that the narratives it is given are in files of the tree and are quoted from there, so it does not quote them as parts of a handoff document that it does not have.

Agreed by 215039+WalkingDisaster@users.noreply.github.com on 2026-12-06.

## Why

In both runs of the E17.4 build, the second opinion quoted the change's narrative, which its task gives under "## The narratives", as the part `PART_EPIC_NARRATIVE` of a handoff document. The second opinion is given no handoff document, so Pumi could not check the quote, and the verdict was no verdict each time (E17.4 friction F2). The judging rules allow a quote of a handoff part only "when the task gives you a handoff document"; the narratives section did not say where its quotations come from.

## What Changes

- The narratives section tells the judge that the change's narrative is in the change's `proposal.md` and a capability's in its `spec.md` under `openspec/specs/`, to quote a narrative from that file as a quote of a file of the judged tree, and that it is not a part of a handoff document.
