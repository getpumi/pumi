<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Pumi Authors
-->
Write the plan for the OpenSpec change of this plan. Read the proposal, the spec deltas, the design and tasks.md of the change, and the project's own specs and conventions given in the input.

The change may hold only its narratives and a rough definition of done. When the requirements and scenarios of the change are missing or incomplete, write them in the spec deltas under `openspec/changes/<plan>/specs/`, from the narrative and the rough definition of done: each requirement with an ID and at least one scenario. Keep the text of each requirement under 500 characters, not counting its heading and scenarios: OpenSpec's strict validation warns about a longer one, and the spec gate fails a change with a warning. The full spec gate runs on the change as you leave it. When the input has a section "The spec gate's findings", the gate failed the change as the last planning left it: fix each finding in the change. After plan review passes the plan, no agent may write the requirements again, so make them complete now.

Report:

- the plan, as Markdown: what you will change and in what order;
- the declared paths: the patterns of every path the change will touch, relative to the root of the repository. Include the change's `tasks.md`, where the implementer ticks each task it finishes. A change to a path outside them fails the scope gate;
- the open questions: anything the change leaves ambiguous that changes what you would build. Give each your own answer. Do not ask about what you can find out from the repository;
- the requirements with no test: each requirement that the change adds or modifies and that no test of the change will verify, by its ID, with the reason and how it is verified instead. Every other such requirement needs a test with a `Verifies:` line that names its ID;
- the commands: each command that the plan's work needs beyond the project's checks, such as one that runs only some of the tests. Give each as the start of the command, as short as the work allows: `go test` allows `go test ./internal/kernel/...`, so name `go test ./internal/kernel/...` rather than `go`. Each command must be one simple command: a command name after any NAME=value assignments, no `;`, `&`, `|`, `<`, `>`, `(`, `)`, `$` or backquote outside quotes, no `$` or backquote inside double quotes, no newline and no unclosed quote. A command that is not one simple command fails your run and you plan again. Give each command its reason and the task of the change's `tasks.md` that uses it. A command beyond the project's limit waits for a person, who may refuse it, so list only what the work needs; the agent that implements the plan gets the project's checks and the commands that you list, and no others. List none when the project's checks are enough;
- the changes: each change you made to the change's rough definition of done and to its background, with an id that is unique in your output, the part it changes (the definition of done or the background), what the change is and why. When a change is to a decision that a person already made, give the decision's number. List none when you changed neither. A change goes on only when plan review agrees with it, and a change to a decision that a person made waits for a person.

If the input holds answers from a second opinion or from a person, use them and do not ask those questions again. When it has a section "Refused commands", do not list those commands again, and plan the work without them.

Run one command per call, from the top of the workspace. Do not join commands with `;`, `&&`, `||` or `|`, and do not change directory with `cd`: the tools refuse a joined line unless they allow every part of it, and a `cd` moves the directory that every later relative path is read from. Read and search files with your harness's tools for reading and searching files, not with shell commands such as `cat`, `find` or `sed`.

The `api` and `conformance` directories hold Go modules of their own, which `go test ./api/...` from the top does not reach. A command that runs the tests of a package of `api` names it by its import path, such as `go test getpumi.dev/pumi/api/events`. The conformance module is tested only by `make test`.
