// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Pumi Authors

package kernel

import (
	"slices"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"

	eventsv1alpha1 "getpumi.dev/pumi/api/gen/pumi/events/v1alpha1"
	harnessv1alpha1 "getpumi.dev/pumi/api/gen/pumi/harness/v1alpha1"
	runnerv1alpha1 "getpumi.dev/pumi/api/gen/pumi/runner/v1alpha1"
	"getpumi.dev/pumi/internal/kernel/workflow"
)

// What an agent run's request for commands does to a plan: the request that
// the kernel follows from the run's output, the commands that a person allows
// or refuses to the run's model role, and the grant that follows (decision
// 0357).

// followAsk records the request of res, the result of the invocation whose
// document is doc, and reports true when the output of an agent run asks for
// commands. Such an output is a request, and the rest of it is only as far as
// the work got, so the plan keeps none of it (decision 0357, requirement
// ASK-004).
func (k *kernel) followAsk(res *eventsv1alpha1.InvocationResult, doc *runnerv1alpha1.Invocation) bool {
	if doc.GetComponent().GetKind() != harnessv1alpha1.Component_KIND_AGENT_RUN {
		return false
	}
	asked := commandRequestsOf(doc.GetOutputMessage(), res.GetOutput())
	if len(asked) == 0 {
		return false
	}
	k.asks[res.GetInvocation()] = &ask{commands: asked}
	return true
}

// ask is the request of an agent run whose output asks for commands: the
// commands it lists, the model role and state of the run, and the commands that
// cannot be granted, with the reasons (decision 0357).
type ask struct {
	commands []*harnessv1alpha1.CommandRequest
	role     string
	state    string
	refused  []refusedCommand
}

// commandRequestsField returns the message type named message and its field
// command_requests, which every agent output message has (requirement
// ASK-001), or no field when it has none.
func commandRequestsField(message string) (protoreflect.MessageType, protoreflect.FieldDescriptor) {
	mt, err := protoregistry.GlobalTypes.FindMessageByName(protoreflect.FullName(message))
	if err != nil {
		return nil, nil
	}
	return mt, mt.Descriptor().Fields().ByName("command_requests")
}

// commandRequestsOf returns the command requests that the output out, of the
// message named message, lists, or none when the message has none or the output
// does not parse, which the kernel's other readers report where they need it.
func commandRequestsOf(message, out string) []*harnessv1alpha1.CommandRequest {
	mt, fd := commandRequestsField(message)
	if fd == nil {
		return nil
	}
	m := mt.New().Interface()
	if err := (protojson.UnmarshalOptions{DiscardUnknown: true}).Unmarshal([]byte(out), m); err != nil {
		return nil
	}
	list := m.ProtoReflect().Get(fd).List()
	requests := make([]*harnessv1alpha1.CommandRequest, 0, list.Len())
	for i := range list.Len() {
		if c, ok := list.Get(i).Message().Interface().(*harnessv1alpha1.CommandRequest); ok {
			requests = append(requests, c)
		}
	}
	return requests
}

// canAskIn reports whether an output message has the field command_requests.
func canAskIn(message string) bool {
	_, fd := commandRequestsField(message)
	return fd != nil
}

// canAsk reports whether the workflow has a transition on asked that holds
// under the project's archive step, declared by state or by one of its
// superstates (requirements ASK-003 and ASK-010).
func (r *planRun) canAsk(state string) bool {
	for _, t := range r.wf.Transitions() {
		if t.Trigger != workflow.Asked || !t.Holds(r.k.cfg.Project.ArchiveStep) {
			continue
		}
		for at := state; at != ""; at = r.states[at].GetParent() {
			if at == t.State {
				return true
			}
		}
	}
	return false
}

// refuseRole records that the command f was refused to the runs of the model
// role, unless it is already recorded with the same reason, and takes the
// command from the commands that a person allowed to the role, so that a
// later no wins over an earlier yes (requirement ASK-009).
func (r *planRun) refuseRole(role string, f refusedCommand) {
	r.roleAllowed[role] = slices.DeleteFunc(r.roleAllowed[role], func(c string) bool { return c == f.command })
	if !slices.Contains(r.roleRefused[role], f) {
		r.roleRefused[role] = append(r.roleRefused[role], f)
	}
}

// allowRole records that a person allowed the commands to the runs of the
// model role for the rest of the plan, each exactly as written, and drops them
// from the commands refused to the role.
func (r *planRun) allowRole(role string, commands []*eventsv1alpha1.GrantRequested_Command) {
	for _, c := range commands {
		if !slices.Contains(r.roleAllowed[role], c.GetCommand()) {
			r.roleAllowed[role] = append(r.roleAllowed[role], c.GetCommand())
		}
		r.roleRefused[role] = slices.DeleteFunc(r.roleRefused[role], func(f refusedCommand) bool { return f.command == c.GetCommand() })
	}
}

// grantRole gives the document of an agent run of the model role the commands
// that a person allowed to the role's runs, after the commands it already has,
// without repeats, and the tool for running commands when it lacks it
// (requirement ASK-007). The write paths, other tools and network stay.
func (r *planRun) grantRole(doc *runnerv1alpha1.Invocation, role string) {
	allowed := r.roleAllowed[role]
	if len(allowed) == 0 {
		return
	}
	caps := proto.CloneOf(doc.GetCapabilities())
	if caps == nil {
		caps = &harnessv1alpha1.Capabilities{}
	}
	for _, c := range allowed {
		if !slices.Contains(caps.Commands, c) {
			caps.Commands = append(caps.Commands, c)
		}
	}
	if !slices.Contains(caps.Tools, harnessv1alpha1.Capabilities_TOOL_KIND_RUN_COMMANDS) {
		caps.Tools = append(caps.Tools, harnessv1alpha1.Capabilities_TOOL_KIND_RUN_COMMANDS)
	}
	doc.Capabilities = caps
}

// unaskable returns the commands of the request a that cannot be granted, each
// with its reason: all of them when the state of the run has no transition on
// asked, and otherwise each that is not one simple command (requirement
// ASK-010).
func (r *planRun) unaskable(a *ask, state string) []refusedCommand {
	var out []refusedCommand
	seen := map[string]bool{}
	for _, c := range a.commands {
		name := c.GetCommand()
		if seen[name] {
			continue
		}
		seen[name] = true
		switch {
		case !r.canAsk(state):
			out = append(out, refusedCommand{command: name, reason: "the state " + state + " cannot stop to ask for commands: it has no transition on asked"})
		case !SimpleCommand(name):
			out = append(out, refusedCommand{command: name, reason: notSimpleRequestReason})
		}
	}
	return out
}
