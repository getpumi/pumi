<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## Narrative

A judge's quote of the work or of the handoff document counts when its words are there, whether or not it keeps the comma or semicolon that follows its last word.

Agreed by 215039+WalkingDisaster@users.noreply.github.com on 2026-12-08.

## Why

In the refinement of E11 (getpumi/pumi#11) the refinement check ran three times and none of its verdicts counted: the evidence check rejected 18 quotes that are in the handoff word for word, because each stops just before a comma, semicolon or colon, and the check compared words with their punctuation. Michael chose to fix it before E11 is refined again (getpumi/pumi#259, decision 0511).

## What Changes

- `shared.HoldsWords` reads a quote as held when, with each run of white space read as one space, it holds at least one word and is a part of the text that starts and ends at word edges. Punctuation beside the quote's first or last word may be left out or kept; a quote that cuts a word, or holds only punctuation, does not hold. The runner's checks of file quotes and handoff quotes and the projection all use it.
- EVD-002 says the rule in these words.
