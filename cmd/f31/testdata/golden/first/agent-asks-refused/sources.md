<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
# agent-asks-refused

The planning run succeeds with an output that asks for a command, and the plan waits in `planning-asking`. A person's `f31 grant plan-a no <reason>` appends a `grant.refused`, the plan goes back to planning by resume, and the new planning task holds the section `## Refused commands` with the command and the person's reason (decision 0357).

Requirements ASK-004 and ASK-009 of the change agent-asks-for-commands.
