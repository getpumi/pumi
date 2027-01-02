// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package kernel

import (
	"fmt"
	"slices"
	"strings"

	"google.golang.org/protobuf/proto"

	eventsv1alpha1 "form31.dev/form31/api/gen/form31/events/v1alpha1"
	"form31.dev/form31/internal/kernel/workflow"
	"form31.dev/form31/internal/shared"
)

// This file holds the kernel's part of a person's reversal of an arbitration's
// ruling at final approval (requirements RVS-001 to RVS-008, decision 0429): which
// ruling the plan's last reversal names and where its work is done, how the plan
// goes back there, and what the reversal leaves for the next tasks. The kernel
// keeps nothing of it that it cannot rebuild from the log.

// reverseAction is the Cedar action of the transition that sends the plan back
// after a person reversed a ruling (requirement RVS-004).
const reverseAction = "reverse"

// reversal is a person's reversal of a ruling of the plan: the ruling.reversed
// event, the ruling that it names, and the state where the ruling's work is done,
// to which the plan goes back (requirement RVS-005).
type reversal struct {
	id    string
	data  *eventsv1alpha1.RulingReversed
	ruled *eventsv1alpha1.ArbitrationRuled
	back  string
}

// followReversal records the ruling.reversed that the event id carries as the
// plan's last reversal, when it names a ruling of the plan, and as none
// otherwise, so that the kernel takes no reversal transition for it (requirement
// RVS-005). It reads only what the log gives, so a replay records the same.
func (r *planRun) followReversal(id string, a *eventsv1alpha1.RulingReversed) {
	r.reversing = nil
	ruled := r.k.rulingEvents[a.GetRuling()]
	if ruled == nil || ruled.GetPlan() != r.plan || a.GetPlan() != r.plan {
		return
	}
	r.reversing = &reversal{id: id, data: a, ruled: ruled, back: r.returnState(ruled)}
}

// returnState returns the state where the work of the ruling a is done, or ""
// when there is none: for the ruling of a request, the state that asked, and for
// a dispute, the target of the rework transition of the state that ruled, which
// is the state in which the arbitrator's run was requested (requirement
// RVS-005).
func (r *planRun) returnState(a *eventsv1alpha1.ArbitrationRuled) string {
	matter := a.GetMatter()
	if g, ok := r.k.grantRequests[matter]; ok {
		return g.GetState()
	}
	if x, ok := r.k.exceptionRequests[matter]; ok {
		return x.GetState()
	}
	ruledIn := r.k.ruledIn[a.GetRulingInvocation()]
	for _, t := range r.wf.Transitions() {
		if t.State == ruledIn && t.Action == reworkAction && t.Holds(r.k.cfg.Project.ArchiveStep) {
			return t.Target
		}
	}
	return ""
}

// skipsReversal reports whether the kernel skips the transition t: one for a
// reversal only whose target is not the return state of the ruling that the
// plan's last reversal names (requirement RVS-005). With no return state, it
// skips every such transition, and fire, in run.go, names why with
// noReturnState, so that the state's escalate fires with the reason.
func (r *planRun) skipsReversal(t workflow.Transition) bool {
	return t.Reversal && (r.reversing == nil || r.reversing.back == "" || t.Target != r.reversing.back)
}

// noReturnState returns why the plan's last reversal goes back nowhere, naming
// the reversed ruling's matter, or "" when it has a return state or no reversal
// waits.
func (r *planRun) noReturnState() string {
	v := r.reversing
	if v == nil || v.back != "" {
		return ""
	}
	return "reverse not tried, as the ruling on " + r.matterWords(v.ruled.GetMatter()) + " has no state to go back to"
}

// openReversal applies the plan's last reversal, which the transition on reverse
// caused by the event id fires on: the next tasks of the plan carry it until an
// agent run reports an output (requirement RVS-006), and what the ruling did to
// the plan's exceptions and commands is undone (requirements RVS-007 and
// RVS-008). A reversal that grants an exception with entries also moves the
// plan's head to the reversal's entries tree and adds its paths to the person's
// changes. useAnswer, in project.go, clears the reversal from the tasks when an
// agent run reports an output. The kernel calls it as it fires the transition
// and again as it reads it from the log, and applies a reversal once.
func (r *planRun) openReversal(id string) {
	v := r.reversing
	if v == nil || v.id != id || r.k.appliedReversals[id] {
		return
	}
	r.k.appliedReversals[id] = true
	r.reversed = v
	matter := v.ruled.GetMatter()
	if g, ok := r.k.grantRequests[matter]; ok && g.GetPlan() == r.plan && g.GetModelRole() != "" {
		r.reverseCommands(v, g)
		return
	}
	if x, ok := r.k.exceptionRequests[matter]; ok && x.GetPlan() == r.plan {
		r.reverseException(v, x)
	}
}

// reverseCommands refuses the commands of the request g to the model role that
// asked when the reversed ruling granted them, and allows them to it when the
// ruling refused them, with the person's reason, as a person's no and yes do
// (requirement RVS-008, requirements ASK-007 and ASK-009).
func (r *planRun) reverseCommands(v *reversal, g *eventsv1alpha1.GrantRequested) {
	reason := oneLine(v.data.GetReason())
	role := g.GetModelRole()
	if !v.ruled.GetForWork() {
		r.allowRole(role, g.GetCommands())
	}
	for _, c := range g.GetCommands() {
		// A reversed ruling still counts, so the command is not argued again
		// (requirement RVS-003); noRequestArbitration reads rulingReversed
		// before rulingRefused.
		r.rulingReversed[c.GetCommand()] = true
		if v.ruled.GetForWork() {
			r.refuseRole(role, refusedCommand{command: c.GetCommand(), reason: reason})
		}
	}
}

// reverseException refuses the exception request x when the reversed ruling
// granted it, and grants it when the ruling refused it, with the person's
// reason. A refused exception with entries is granted with the tree that the
// reversal carries, which is the plan's head, and its paths are a person's
// changes (requirement RVS-007). The agent cannot ask again for an exception
// whose ruling a person reversed (requirement RVS-003).
func (r *planRun) reverseException(v *reversal, x *eventsv1alpha1.ExceptionRequested) {
	req, role, reason := x.GetRequest(), x.GetModelRole(), oneLine(v.data.GetReason())
	if v.ruled.GetForWork() {
		r.granted = slices.DeleteFunc(slices.Clone(r.granted), func(g grantedException) bool { return proto.Equal(g.request, req) })
		r.refuseException(role, refusedException{request: req, reason: reason, refused: true})
		return
	}
	r.excRefused[role] = slices.DeleteFunc(slices.Clone(r.excRefused[role]), func(f refusedException) bool { return f.refused && proto.Equal(f.request, req) })
	r.granted = append(r.granted, grantedException{request: req, reason: reason})
	r.reversedExc = append(r.reversedExc, grantedException{request: req, reason: reason})
	if v.data.GetEntriesTree() != "" {
		r.takeChanges(v.data.GetEntriesTree(), v.data.GetTreeChanges())
	}
}

// reversalSection returns the section of an agent task after a person reversed a
// ruling, after a blank line: the ruling's matter, whether it was for or against
// the work, its reason and points, the person's reason, and that the reversal
// stands in place of the ruling and cannot be appealed. It returns nothing
// when no reversal waits (requirement RVS-006).
func (r *planRun) reversalSection() string {
	v := r.reversed
	if v == nil {
		return ""
	}
	side := "against the work"
	if v.ruled.GetForWork() {
		side = "for the work"
	}
	var b strings.Builder
	b.WriteString("\n## A person's reversal of a ruling\n\n")
	fmt.Fprintf(&b, "A person reversed an arbitration's ruling on %s. The ruling was %s: %s\n",
		r.matterWords(v.ruled.GetMatter()), side, reasonWords(v.ruled.GetReason(), v.ruled.GetPoints()))
	fmt.Fprintf(&b, "\nThe person's reason: %s\n", oneLine(v.data.GetReason()))
	b.WriteString("\nThe person's reversal stands in place of the ruling, and cannot be appealed. Do the work as the reversal says.\n")
	return b.String()
}

// matterWords returns the matter of a ruling in words: the disputed gate, or the
// request that the id names, with what it asked for and not its id, which differs
// on every run.
func (r *planRun) matterWords(matter string) string {
	if g, ok := r.k.grantRequests[matter]; ok {
		names := make([]string, 0, len(g.GetCommands()))
		for _, c := range g.GetCommands() {
			names = append(names, c.GetCommand())
		}
		return shared.CommandRequestWords(names)
	}
	if x, ok := r.k.exceptionRequests[matter]; ok {
		return shared.ExceptionRequestWords(x.GetRequest())
	}
	return shared.GateWords(matter)
}
