// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package workflow

import (
	"context"
	"fmt"
	"strings"

	"form31.dev/form31/api/events"

	configv1alpha1 "form31.dev/form31/api/gen/form31/config/v1alpha1"
	workflowv1alpha1 "form31.dev/form31/api/gen/form31/workflow/v1alpha1"
	"github.com/qmuntal/stateless"
)

// Machine is the state machine of one plan. The plan's state is kept
// outside the machine: the kernel projects it from the log, and the
// machine reads it with load and writes it with store (decision 0018).
type Machine struct {
	w  *Workflow
	sm *stateless.StateMachine
	// step is the project's archive step, under which the machine skips
	// the transitions that do not hold (decision 0296).
	step configv1alpha1.Project_ArchiveStep
	// load reads the plan's state.
	load func(context.Context) (string, error)
}

// firing is the internal trigger of one transition in the stateless
// machine: the transition's index, which makes it unique, and a label for
// the graph.
type firing struct {
	index int
	label string
}

// String returns the label, which the graph shows on the transition.
func (f firing) String() string { return f.label }

// firingOf returns the internal trigger of tr. Its label is the trigger,
// with an event type shortened by its dev.form31. prefix, and the Cedar
// action, such as "result / advance", followed by the archive steps it
// holds under when it lists any, such as "[after_implementing]".
func firingOf(tr Transition) firing {
	label := strings.TrimPrefix(string(tr.Trigger), events.TypePrefix) + " / " + tr.Action
	if len(tr.ArchiveSteps) > 0 {
		names := make([]string, len(tr.ArchiveSteps))
		for i, step := range tr.ArchiveSteps {
			names[i] = strings.ToLower(strings.TrimPrefix(step.String(), "ARCHIVE_STEP_"))
		}
		label += " [" + strings.Join(names, ", ") + "]"
	}
	// A transition for the requester only names the state it goes back to, which
	// also keeps its label apart from those of the other states' transitions on
	// the same trigger, so that the graph lists them in a fixed order
	// (requirement EXC-007).
	if tr.Requester {
		label += " [requester " + tr.Target + "]"
	}
	// A reversal's transition names the state it goes back to in the same
	// way (requirement RVS-005).
	if tr.Reversal {
		label += " [reversal " + tr.Target + "]"
	}
	// A transition for pending checks says so (ci-results CIR-004).
	if tr.ChecksPending {
		label += " [checks pending]"
	}
	// A transition for a head that is behind, or for a conflict, says so
	// (trunk-update UPD-001, UPD-006).
	if tr.Behind {
		label += " [behind]"
	}
	if tr.Conflict {
		label += " [conflict]"
	}
	// A transition for comments to triage says so (review-comments RVW-009).
	if tr.Triage {
		label += " [triage]"
	}
	// A transition for an answer that sends the plan back to planning says so
	// (decision 0632).
	if tr.Replan {
		label += " [replan]"
	}
	return firing{index: tr.Index, label: label}
}

// NewMachine returns a machine for one plan on the workflow, under the
// project's archive step step, whose state load reads and store writes.
// The machine lists and fires only the transitions that hold under step,
// where the unspecified step is after implementing (decision 0296). The stateless machine has each superstate
// as a superstate of its substates, one internal trigger for each
// transition, which is unique by the transition's index, and no guards, so
// that it never sees two allowed transitions at once (decision 0169).
func (w *Workflow) NewMachine(step configv1alpha1.Project_ArchiveStep, load func(context.Context) (string, error), store func(context.Context, string) error) *Machine {
	sm := stateless.NewStateMachineWithExternalStorage(
		func(ctx context.Context) (stateless.State, error) { return load(ctx) },
		func(ctx context.Context, s stateless.State) error {
			name, ok := s.(string)
			if !ok {
				return fmt.Errorf("the state %v is not a state name", s)
			}
			return store(ctx, name)
		},
		stateless.FiringImmediate,
	)
	for _, s := range w.def.GetStates() {
		cfg := sm.Configure(s.GetName())
		if p := s.GetParent(); p != "" {
			cfg.SubstateOf(p)
		}
		for _, i := range w.own[s.GetName()] {
			tr := w.transitions[i]
			if tr.Target == s.GetName() {
				cfg.PermitReentry(firingOf(tr))
			} else {
				cfg.Permit(firingOf(tr), tr.Target)
			}
		}
	}
	return &Machine{w: w, sm: sm, step: stepOf(step), load: load}
}

// state reads the plan's state and checks that the workflow has it.
func (m *Machine) state(ctx context.Context) (*workflowv1alpha1.State, error) {
	name, err := m.load(ctx)
	if err != nil {
		return nil, fmt.Errorf("cannot read the plan's state: %w", err)
	}
	s, ok := m.w.states[name]
	if !ok {
		return nil, fmt.Errorf("the plan is in the state %q, which the workflow %s %s does not have", name, m.w.def.GetName(), m.w.def.GetVersion())
	}
	return s, nil
}

// available returns the transitions that apply in s, in the order the
// kernel decides them: the state's own, then those of each superstate
// outward, each in file order. A final state has none.
func (m *Machine) available(s *workflowv1alpha1.State) []Transition {
	if _, final := s.GetEntry().(*workflowv1alpha1.State_Final); final {
		return nil
	}
	out := []Transition{}
	for at := s.GetName(); at != ""; at = m.w.states[at].GetParent() {
		for _, i := range m.w.own[at] {
			if tr := m.w.transitions[i]; tr.Holds(m.step) {
				out = append(out, tr)
			}
		}
	}
	return out
}

// Transitions returns the transitions for trigger in the plan's state, in
// the order the kernel decides them (decision 0169): the state's own, then
// those of each superstate outward, each in file order. A final state has
// none.
func (m *Machine) Transitions(ctx context.Context, trigger Trigger) ([]Transition, error) {
	s, err := m.state(ctx)
	if err != nil {
		return nil, err
	}
	out := []Transition{}
	for _, tr := range m.available(s) {
		if tr.Trigger == trigger {
			out = append(out, tr)
		}
	}
	return out, nil
}

// Fire fires the transition with the index, which must apply in the
// plan's state, and stores the target state. The kernel calls it only for
// the transition that the control plane allowed (decision 0169).
func (m *Machine) Fire(ctx context.Context, index int) error {
	if index < 0 || index >= len(m.w.transitions) {
		return fmt.Errorf("the workflow has no transition %d", index)
	}
	s, err := m.state(ctx)
	if err != nil {
		return err
	}
	if _, final := s.GetEntry().(*workflowv1alpha1.State_Final); final {
		return fmt.Errorf("the plan is in the final state %q, from which no transition fires", s.GetName())
	}
	tr := m.w.transitions[index]
	found := false
	for _, a := range m.available(s) {
		found = found || a.Index == index
	}
	if !found && !tr.Holds(m.step) {
		return fmt.Errorf("transition %d, of state %q, does not hold under the archive step %s", index, tr.State, m.step)
	}
	if !found {
		return fmt.Errorf("transition %d, of state %q, does not apply in the state %q", index, tr.State, s.GetName())
	}
	if err := m.sm.FireCtx(ctx, firingOf(tr)); err != nil {
		return fmt.Errorf("cannot fire transition %d of state %q to %q: %w", index, tr.State, tr.Target, err)
	}
	return nil
}

// Graph returns the workflow's state machine in the DOT language of
// Graphviz, as stateless writes it, with the initial state marked. Each
// transition is labeled with its trigger and the Cedar action that guards
// it, and with the archive steps it holds under when it lists any, so that
// a change to the workflow shows up as a diff of the graph. The graph has
// the transitions of every archive step.
func (w *Workflow) Graph() string {
	initial := w.def.GetInitial()
	m := w.NewMachine(configv1alpha1.Project_ARCHIVE_STEP_UNSPECIFIED,
		func(context.Context) (string, error) { return initial, nil },
		func(context.Context, string) error { return nil },
	)
	return m.sm.ToGraph()
}
