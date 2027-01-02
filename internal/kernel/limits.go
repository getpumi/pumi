// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package kernel

import (
	"slices"
	"strings"

	harnessv1alpha1 "form31.dev/form31/api/gen/form31/harness/v1alpha1"
)

// limitsSection returns the section of the task of an agent run that says in
// plain words what the run may do (decision 0354): the commands, the paths
// it may write, the kinds of tool and the network access of c, which is the
// capability list of the invocation document that the runner gives the
// adapter, and the paths fixed by plan review. Each entry is written as it
// is in c and in its order, and nothing that c does not hold. When canAsk is
// true, the run can stop to ask for a command that the section does not list,
// and the section says how, before its closing words (decision 0357).
//
// When the run's state tries arbitrate on asked (ask.arbitrated), the section
// says that an arbitration answers a request for a command within the ceiling,
// and how to ask for an exception (requirements ASK-002 and EXC-002, decision
// 0434).
func limitsSection(c *harnessv1alpha1.Capabilities, fixed []string, ask askMode) string {
	canAsk, arbitrated := ask.can, ask.arbitrated
	runs := slices.Contains(c.GetTools(), harnessv1alpha1.Capabilities_TOOL_KIND_RUN_COMMANDS)
	var b strings.Builder
	b.WriteString("## What this run may do\n")

	// A command is useless without the tool that runs it, so the run is told
	// that it may run none, or, when it reads files, only commands that read,
	// and no command is listed.
	commands := c.GetCommands()
	if !runs {
		commands = nil
	}
	list(&b, "The commands you may run:", quoted(commands))
	switch {
	case !runs && slices.Contains(c.GetTools(), harnessv1alpha1.Capabilities_TOOL_KIND_READ):
		// Some harnesses, such as Codex, read files only through a shell,
		// which their adapter limits to commands that read (decision 0459).
		b.WriteString("\nYou have no tool for running commands. If you read files through a shell, run only commands that read, " +
			"such as `cat`, `sed -n`, `grep`, `ls`, `find`, `git show` and `git diff`, and no other command.\n")
	case !runs:
		b.WriteString("\nYou may run no commands, because you have no tool for running commands.\n")
	case len(commands) > 0:
		b.WriteString("\nA command is allowed when it begins with one of these entries. An entry that begins with NAME=value assignments allows a command only with exactly those assignments.\n")
	}

	list(&b, "The paths you may write:", quoted(c.GetWritePaths()))
	if len(fixed) > 0 {
		list(&b, "Plan review has fixed these paths, which you may not write, even where the paths above cover them:", quoted(fixed))
	}

	list(&b, "The tools you may use:", toolWords(c.GetTools()))
	list(&b, "Your network access:", networkWords(c.GetNetwork()))

	switch {
	case canAsk && arbitrated:
		b.WriteString("\nIf the work needs a command that the list above does not hold, stop and list each such command in `commandRequests` of your output, " +
			"with the reason you need it and the task of the change's `tasks.md` that it serves, each as one simple command. " +
			"An arbitration answers a command within the project's ceiling and a person any other. " +
			"After a yes you run again from the work you left, with the command for the rest of the plan; after a no you run again without it and with the reason.\n")
		b.WriteString("\nIf the work needs to be let off a rule, such as deferring part of it, adding a dependency the project does not yet allow, " +
			"accepting a license, adding an agent identity or loosening a check, stop and ask in `exceptionRequest` of your output, " +
			"with the kind, the rule, the reason, the task of the change's `tasks.md` that it serves and the proof as points with evidence, " +
			"the deferred work for a deferral, and for any other kind each entry as a path at a protected path with the file's whole new content. " +
			"An arbitration decides the request, and a granted entry at a protected path also waits for a person. " +
			"Ask for commands and for an exception in separate runs. " +
			"After a yes you run again from the work you left, with the exception granted for this plan only; after a no you run again without it and with the reason, and you do not ask for it again.\n")
	case canAsk:
		b.WriteString("\nIf the work needs a command that the list above does not hold, stop and list each such command in `commandRequests` of your output, " +
			"with the reason you need it and the task of the change's `tasks.md` that it serves, each as one simple command. A person answers your request. " +
			"After a yes you run again from the work you left, with the command for the rest of the plan; after a no you run again without it and with the person's reason.\n")
	}

	b.WriteString("\nA refused command or write stops only that command or write, not your run. Go on with what you may do: run one command at a time, with paths relative to the root of the repository. Do not give up your work because of a refusal.\n")
	return b.String()
}

// toolWords returns the kinds of tool in words, in their order, and, when the
// list is not empty, that the web is not used if it is not listed.
func toolWords(tools []harnessv1alpha1.Capabilities_ToolKind) []string {
	var out []string
	for _, tool := range tools {
		switch tool {
		case harnessv1alpha1.Capabilities_TOOL_KIND_READ:
			out = append(out, "reading files")
		case harnessv1alpha1.Capabilities_TOOL_KIND_EDIT:
			out = append(out, "editing files")
		case harnessv1alpha1.Capabilities_TOOL_KIND_RUN_COMMANDS:
			out = append(out, "running the commands above")
		case harnessv1alpha1.Capabilities_TOOL_KIND_WEB:
			out = append(out, "using the web")
		case harnessv1alpha1.Capabilities_TOOL_KIND_UNSPECIFIED:
			// An unspecified kind allows nothing.
		}
	}
	if len(out) > 0 && !slices.Contains(tools, harnessv1alpha1.Capabilities_TOOL_KIND_WEB) {
		out = append(out, "not using the web")
	}
	return out
}

// networkWords returns the network access in words. An unspecified access
// counts as none, as in the schema.
func networkWords(n *harnessv1alpha1.Capabilities_Network) []string {
	switch n.GetAccess() {
	case harnessv1alpha1.Capabilities_Network_ACCESS_GATEWAY:
		return []string{"you may reach only your models"}
	case harnessv1alpha1.Capabilities_Network_ACCESS_HOSTS:
		out := []string{"you may reach your models"}
		for _, h := range n.GetHosts() {
			out = append(out, "you may reach the host "+code(h))
		}
		return out
	case harnessv1alpha1.Capabilities_Network_ACCESS_NONE, harnessv1alpha1.Capabilities_Network_ACCESS_UNSPECIFIED:
	}
	return []string{"you may reach no network"}
}
