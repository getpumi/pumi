<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
# agent-asks-allowed

The planning run succeeds with an output that asks for a command that the project's ceiling does not hold. The kernel appends a `grant.requested` that holds the run's model role and state, fires `asked` in place of `result`, and the plan waits in `planning-asking`. A person's `f31 grant plan-a yes` appends a `grant.allowed`, the plan goes back to planning by resume, and the new planning run's document holds the command (decision 0357).

Requirements ASK-002 to ASK-008 of the change agent-asks-for-commands.
