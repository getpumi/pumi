<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Pumi Authors
-->
Turn a groomed epic into plans. The check of its narratives passed: each sub-narrative belongs to the epic narrative, and together they tell all of it. The input gives the epic narrative, the background, and each sub-narrative with its title, its narrative, its rough definition of done and its `Intended difference:` paragraph, or none. It also gives the track, the person who handed the document over, and the agreement line of the changes.

Write one OpenSpec change for each sub-narrative, and no other change. Each change becomes one plan, and the plan's name is the change's name. Choose each name from its sub-narrative: lowercase letters and digits in words joined by single hyphens, such as `confirm-the-order`, and different from every other name. Write each change in `openspec/changes/<plan>/` of the workspace, with two files:

- `proposal.md`, which starts with a `## Narrative` section. That section holds the sub-narrative's narrative word for word, as the input gives it, followed by the agreement line, exactly as the input gives it, as the section's last line. Change no word of the narrative, and add nothing else to the section. After it, the proposal holds the epic narrative under its own heading, and the sub-narrative's `Intended difference:` paragraph, with its label, when the sub-narrative has one. After those, the proposal holds two more sections, because OpenSpec's strict validation requires both: a `## Why` section of one paragraph that says why the plan exists, from its sub-narrative, in 50 to 1,000 characters, and a `## What Changes` section of a few bullets of what the plan changes, from its sub-narrative and its rough definition of done.
- `design.md`, which holds the background and the sub-narrative's rough definition of done, each under its own heading.

Write no spec delta and no other file. Each plan's own planning writes its requirements, and its door check reads the narrative of its proposal. Change nothing outside the change folders.

Then propose the order in which the plans run. A plan depends on another plan of the epic only when its work needs that plan's work to have merged first. Plans that do not depend on each other run side by side, so add no dependency only to make an order. Report each plan in `plans`, in the order you propose, with its name in `plan`, the title of its sub-narrative in `title`, exactly as the input gives it, the names of the plans it depends on in `depends_on`, and in `reason` why it has its place in the order. Give in `reason` of the output, in a few sentences, why the sub-narratives are ordered in this way.

A person reads your proposal and confirms the order, or changes it, before any plan is added. A plan that is missing, a change folder that is missing, or a narrative that is not word for word stops the confirmation. So does a proposal without a `## Why` or a `## What Changes` section, with either one empty, or with a `## Why` outside 50 to 1,000 characters.
