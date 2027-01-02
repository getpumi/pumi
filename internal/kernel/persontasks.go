// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package kernel

import (
	"slices"
	"strings"

	eventsv1alpha1 "form31.dev/form31/api/gen/form31/events/v1alpha1"
	harnessv1alpha1 "form31.dev/form31/api/gen/form31/harness/v1alpha1"
)

// This file holds the kernel's part of the tasks for a person (decision 0470):
// the tasks of a plan's last planning output that change protected paths or
// paths that no agent may write. After implementing, the plan waits for a
// person to do them, once, and the tree that the person's answer gives becomes
// the plan's head. The kernel keeps nothing of it that it cannot rebuild from
// the log.

// waitsForPerson reports whether the state name is a wait for the plan's tasks
// for a person.
func (r *planRun) waitsForPerson(name string) bool {
	return r.states[name].GetWait().GetTasksForAPerson()
}

// skipsPersonWait reports whether the kernel skips a transition into the state
// target: a wait for the tasks for a person, when the plan's last planning
// output lists none or the plan already waited for them, unless the plan
// waits there now, as when a denied resume keeps it there (requirement
// PRS-002). It reads only what the log gives, so a replay skips the same
// transitions.
func (r *planRun) skipsPersonWait(target string) bool {
	return r.waitsForPerson(target) && !r.waitingForPerson && (len(r.tasksForAPerson) == 0 || r.personAsked)
}

// followPersonWait records a transition of the plan into the state to: whether
// the plan now waits for its tasks for a person, and that it has waited for
// them once.
func (r *planRun) followPersonWait(to string) {
	r.waitingForPerson = r.waitsForPerson(to)
	if r.waitingForPerson {
		r.personAsked = true
	}
}

// followPersonAnswer takes the tree of the person's answer a, given while the
// plan waits for its tasks for a person, as the plan's head, and keeps the
// paths it changed for the checks (requirements PRS-003 and PRS-004). The
// wait's own escalation is the only one open while the plan is in the wait,
// so an answer given while the plan is elsewhere is to another escalation;
// such an answer, or one with no tree, changes neither. A second answer, after
// a denied resume kept the plan in the wait, is compared with the first
// answer's tree, so its changes are added to the first's, a path that both
// changed keeping the later object.
func (r *planRun) followPersonAnswer(a *eventsv1alpha1.EscalationResolved) {
	if !r.waitingForPerson || a.GetTree() == "" {
		return
	}
	r.takeTree(a)
}

// takeTree takes the tree of the person's answer a as the plan's head and
// keeps the paths that it changed for the checks. It is the answer to the
// tasks for a person (requirements PRS-003 and PRS-004) and a yes to an exception
// with entries (requirement EXC-011).
func (r *planRun) takeTree(a *eventsv1alpha1.EscalationResolved) {
	r.takeChanges(a.GetTree(), a.GetTreeChanges())
}

// takeChanges takes tree as the plan's head and keeps the paths of changes, each
// with its object in tree, for the checks. It is the same for a person's answer
// and for a person's reversal of a ruling against an exception with entries
// (requirement RVS-007).
func (r *planRun) takeChanges(tree string, changes []*harnessv1alpha1.PersonChange) {
	r.head, r.stopped = tree, nil
	later := map[string]bool{}
	for _, c := range changes {
		later[c.GetPath()] = true
	}
	r.personChanges = append(slices.DeleteFunc(slices.Clone(r.personChanges),
		func(c *harnessv1alpha1.PersonChange) bool { return later[c.GetPath()] }), changes...)
}

// personQuestion returns the question of the wait for the plan's tasks for a
// person: each task, and how to answer with the tree (requirement PRS-002).
func (r *planRun) personQuestion() string {
	var b strings.Builder
	b.WriteString("The plan waits for a person to do its tasks for a person, which change protected paths or paths that no agent may write (decision 0470): ")
	tasks := make([]string, 0, len(r.tasksForAPerson))
	for _, task := range r.tasksForAPerson {
		tasks = append(tasks, task.GetTask()+": "+strings.TrimSuffix(oneLine(task.GetText()), "."))
	}
	b.WriteString(strings.Join(tasks, "; ") + ".")
	// The plan's tree is its head, or its base tree before any invocation
	// changed it, as its invocations start.
	tree := r.head
	if tree == "" {
		tree = r.tree
	}
	b.WriteString(" Write the plan's tree " + tree + " on a branch of the clone with `f31 branch " + r.plan +
		" <branch>`, do them there, commit the result, and answer with `f31 answer --tree <commit> " + r.plan +
		" <answer>`. An answer with no tree goes on with the plan's tree as it is.")
	return b.String()
}
