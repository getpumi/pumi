<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## Purpose

When Pumi merges a change, the commit it leaves behind reads like one a careful person wrote. Its first line says what the change does. Its description says what the merged code does, including the specs that changed with it. It names the people who approved the change the way they chose to be named in public, so a reviewer can stay anonymous on the forge while Pumi still knows who they are.

Agreed by 215039+WalkingDisaster@users.noreply.github.com on 2026-12-10.

## ADDED Requirements

### Requirement: [MSG-001] The planner writes the plan's title and plan review judges it
`pumi.workflow.v1alpha1.PlanningOutput` SHALL have a string field `title`: one line that says what the change does. The planning task of the first workflow SHALL tell the agent to write it, and not to start it like a trailer. The section on the planning output in plan review's task SHALL give the title, and plan review's task SHALL tell the judge to fail a plan whose title does not say in one line what the change does (decision 0590).

#### Scenario: The field
- **WHEN** a planning run's output holds `title` `Reviewed-by names the published identity`
- **THEN** it parses into `PlanningOutput` with that title

#### Scenario: The planning task
- **WHEN** the kernel writes the task of a planning run of the first workflow
- **THEN** the task tells the agent to report the title, one line that says what the change does, and not to start it like a trailer such as `Signed-off-by:`

#### Scenario: Plan review sees and judges the title
- **WHEN** the kernel writes the task of a plan review run after a planning output with the title `Adds X`
- **THEN** the section on the planning output gives the title `Adds X`, and the task tells the judge to fail a plan whose title does not say in one line what the change does

### Requirement: [MSG-002] The plan's title
The plan's title SHALL be the `title` of the plan's last planning output that asks for nothing, with each run of white space, line breaks included, as one space and none at either end. It SHALL be `Plan <plan>` when that is empty, when it starts like a git trailer (a word of letters, digits and hyphens, then `:` after any spaces, such as `Signed-off-by:`), or with no planning output. The kernel and `pumi branch` SHALL read the same title (MRG-001, MRG-011).

#### Scenario: The last planning output
- **WHEN** the plan `a1`'s first planning output has the title `Adds X` and its last, after plan review failed the first, has the title `Adds X and Y`
- **THEN** the plan's title is `Adds X and Y`

#### Scenario: A title on two lines
- **WHEN** the plan's last planning output has the title `Adds X\n  and Y `
- **THEN** the plan's title is `Adds X and Y`

#### Scenario: No title
- **WHEN** the plan `a1`'s last planning output has no title, or the plan has no planning output
- **THEN** the plan's title is `Plan a1`

#### Scenario: A title that is a trailer
- **WHEN** the plan `a1`'s last planning output has the title `Signed-off-by: Jane <jane@example.com>`, `reviewed-by : Jane <jane@example.com>` or `Co-authored-by: Jane <jane@example.com>`
- **THEN** the plan's title is `Plan a1`, so that no head commit or merge message carries a trailer that the planning output wrote

#### Scenario: A colon later in the title
- **WHEN** the plan's last planning output has the title `Reviewed-by names the published identity: name and address`
- **THEN** the plan's title is that text, since its first word is not followed by `:`

#### Scenario: An output that asks for commands
- **WHEN** a planning output with the title `Other` asks for commands after one with the title `Adds X`
- **THEN** the plan's title stays `Adds X`

### Requirement: [MSG-003] The implementer's summary is the body
The implement task of the first workflow SHALL tell the agent that its summary is the body of the pull request and of the merge commit: that it describes the change as it will merge, in the third person, and does not say that the living specs under `openspec/specs/` are unchanged, because the archive step changes them after the run and Pumi names them (decision 0591).

#### Scenario: The task
- **WHEN** the kernel writes the task of an implementing run of the first workflow
- **THEN** the task says that the summary is the body of the pull request and of the merge commit, asks for the change as it will merge in the third person, and tells the agent not to say that the living specs are unchanged

### Requirement: [MSG-004] Pumi names the living specs that the archive step changed
When the tree of a push or a merge changes files under `openspec/specs/` against the plan's base tree, which only the archive step does, the kernel SHALL add the line `Living specs changed by the archive step: ` and those paths, sorted and joined by `, `, after a blank line after the summary, to the push's body and to the merge message. A tree that changes none SHALL get no such line. The wiring SHALL give the kernel the paths that differ between two trees.

#### Scenario: After the archive step
- **WHEN** the plan `a1`'s archived tree changes `openspec/specs/review-comments/spec.md` and adds `openspec/specs/merge-message/spec.md` against its base tree, and its last implementation output has the summary `Adds X.`, and the plan enters `archived-pushing` and later `merging`
- **THEN** the push's body and the merge message each hold `Adds X.`, a blank line and `Living specs changed by the archive step: openspec/specs/merge-message/spec.md, openspec/specs/review-comments/spec.md`

#### Scenario: Before the archive step
- **WHEN** the plan enters `pushing` with the tree the implementer left, which changes nothing under `openspec/specs/`
- **THEN** neither the push's body nor the merge message shown in it holds a line on the living specs

#### Scenario: Only living specs are named
- **WHEN** the wiring reports that the tree changes `internal/x.go`, `openspec/changes/archive/2026-12-10-a1/proposal.md` and `openspec/specs/a/spec.md` against the base tree
- **THEN** the line names only `openspec/specs/a/spec.md`

#### Scenario: The paths that differ
- **WHEN** the wiring of `pumi run` is given two trees of a clone that differ in `openspec/specs/a/spec.md`, which the second changes, and `openspec/specs/b/spec.md`, which it adds
- **THEN** it reports both paths

### Requirement: [MSG-005] The forge section gives the identities Pumi publishes
The `forge` section SHALL have `identities`, a map from a login of `reviewers` to the name and address that Pumi publishes for the login's person, in `Name <email>` form (decision 0589). pumi SHALL refuse, naming `forge.identities`, an identity for a login that `reviewers` does not map, a value not in `Name <email>` form, and two logins of one person with different identities.

#### Scenario: An identity
- **WHEN** the `forge` section maps the reviewer `octo` to `octo@example.com` and has `identities { key: "octo" value: "Octo Cat <octo@users.noreply.example.com>" }`
- **THEN** pumi reads the configuration, and the kernel it configures publishes `Octo Cat <octo@users.noreply.example.com>` for `octo@example.com`

#### Scenario: A login with no reviewer
- **WHEN** `identities` gives an identity for the login `ghost`, which `reviewers` does not map
- **THEN** pumi refuses the configuration, naming `forge.identities` and `ghost`

#### Scenario: Not an identity
- **WHEN** `identities` maps `octo` to `octo@users.noreply.example.com`, with no name, or to `Octo Cat`, with no address
- **THEN** pumi refuses the configuration, naming `forge.identities` and `octo`

#### Scenario: One person, two identities
- **WHEN** `reviewers` maps `octo` and `octo2` to `octo@example.com`, and `identities` gives them different identities
- **THEN** pumi refuses the configuration, naming `forge.identities`

### Requirement: [MSG-006] Reviewed-by names the published identity
Each `Reviewed-by` trailer of a merge message SHALL give, for a person who approved the tree, the identity that `forge.identities` gives for a login that `forge.reviewers` maps to that person, and otherwise the person as the `approval.recorded` names them. The trailers SHALL keep the order of the people as Pumi knows them (decision 0589).

#### Scenario: A published identity
- **WHEN** `jane@example.com` approved the tree, and the configuration maps a login to `jane@example.com` with the identity `Jane Doe <jane@users.noreply.example.com>`
- **THEN** the merge message has `Reviewed-by: Jane Doe <jane@users.noreply.example.com>`, and no trailer names `jane@example.com` alone

#### Scenario: No published identity
- **WHEN** `ann@example.com` approved the tree, and the configuration gives no identity for that person
- **THEN** the merge message has `Reviewed-by: ann@example.com`

#### Scenario: Before the approval
- **WHEN** the plan enters `pushing`
- **THEN** the merge message that the push's body shows has `Reviewed-by: <set at merge>` (approved-merge AMG-005)
