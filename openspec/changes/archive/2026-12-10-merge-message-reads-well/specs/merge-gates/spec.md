<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## MODIFIED Requirements

### Requirement: [MRG-001] The plan's head commit
For a tree of a plan with a base commit, the plan's head commit SHALL be the commit with that tree, the base commit as its only parent, the author and committer `Pumi <pumi@pumi.invalid>` at the base commit's committer date, and the message: the plan's title (MSG-002), a blank line, the lines `Plan: <plan>` and `Track: <track>`, then, when the plan has a sign-off, a blank line and `Signed-off-by: <sign-off>`. The same plan, tree, title and sign-off SHALL give the same commit.

#### Scenario: A plan with a sign-off
- **WHEN** the plan `p` of the track `t`, with the title `Adds X` and signed off by `Ann <ann@example.com>`, has the base commit `c0` and the tree `t1`
- **THEN** its head commit for `t1` has the tree `t1`, the one parent `c0`, the author and committer `Pumi <pumi@pumi.invalid>` at the committer date of `c0`, and the message `Adds X`, a blank line, `Plan: p` and `Track: t` on two lines, a blank line and `Signed-off-by: Ann <ann@example.com>`

#### Scenario: A plan with no sign-off
- **WHEN** the plan `p` with the title `Adds X` has no sign-off
- **THEN** its head commit's message is `Adds X`, a blank line, `Plan: p` and `Track: t`, with no Signed-off-by line

#### Scenario: A plan with no title
- **WHEN** the plan `p`'s planning output gave no title
- **THEN** its head commit's message starts with `Plan p`, a blank line and `Plan: p`

#### Scenario: A title that is a sign-off
- **WHEN** the plan `p`, added with no sign-off, has a planning output whose title is `Signed-off-by: Jane <jane@example.com>`
- **THEN** its head commit's message starts with `Plan p`, and the message has no `Signed-off-by` line, so the DCO checks find no sign-off in it

#### Scenario: The same commit again
- **WHEN** the head commit of the same plan, tree, title and sign-off is written twice, in two processes
- **THEN** both give the same commit name

#### Scenario: Another title
- **WHEN** the head commit of the same plan, tree and sign-off is written with the titles `Adds X` and `Adds Y`
- **THEN** the two commits differ, and the kernel gives each tree the commit of the plan's title at the time

### Requirement: [MRG-011] pumi branch writes the plan's head commit
`pumi branch <plan> <branch>` SHALL write the plan's head commit of its last tree, as MRG-001 gives it, with the plan's title as merge-message MSG-002 reads it from the log, and make the new branch point at it, and print it, so that the commit a person pushes is the one Pumi checked.

#### Scenario: The checked commit
- **WHEN** the kernel named the commit `h` as the plan's head commit of its last tree, and a person runs `pumi branch p b`
- **THEN** the branch `b` points at `h`, and pumi prints `h`

#### Scenario: The title from the log
- **WHEN** the log holds a planning output of the plan `p` with the title `Adds X`, then one that asks for commands with the title `Other`
- **THEN** `pumi branch p b` writes the head commit whose first line is `Adds X`
