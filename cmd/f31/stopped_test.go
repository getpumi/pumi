// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	eventsv1alpha1 "form31.dev/form31/api/gen/form31/events/v1alpha1"
	"form31.dev/form31/internal/kernel/workflow"
)

// earlierWork is the heading of the section that tells an agent that it
// continues a stopped invocation's work (decision 0348).
const earlierWork = "## Earlier work"

// stoppedForm31 starts Form 31 on the workflow in the directory dir of the
// kernel's test data, with the trunk's tree trunk-1, and adds the plan a1.
func stoppedForm31(t *testing.T, dir string) *form31 {
	t.Helper()
	wf, err := workflow.Load(os.DirFS(filepath.Join(workflowsDir, dir)), "workflow.txtpb")
	if err != nil {
		t.Fatal(err)
	}
	trunk := &movingTrunk{tree: "trunk-1"}
	p := newForm31(t, wf, caseSettings{Parallelism: 1, MaxAttempts: map[string]int64{"in-doubt": 3}}, nil, 0)
	p.trunk = trunk.read
	p.startPlane()
	p.startKernel()
	addStep("a1", "a")(p)
	p.waitIdle()
	p.claim()
	return p
}

// endWith reports the claimed invocation with the outcome and the tree, which
// may be empty.
func (p *form31) endWith(invocation, tree string, outcome eventsv1alpha1.InvocationFinished_Outcome) {
	p.t.Helper()
	p.report(&eventsv1alpha1.InvocationResult{Invocation: invocation, Usage: underCaps, Tree: tree}, outcome, p.claims[invocation].GetLeaseNumber())
	p.waitIdle()
}

// succeed reports the claimed invocation as succeeded with the tree, which
// may be empty.
func (p *form31) succeed(invocation, tree string) {
	p.t.Helper()
	p.report(&eventsv1alpha1.InvocationResult{Invocation: invocation, Usage: underCaps, Tree: tree, Output: `{"summary":"Implemented the plan."}`},
		eventsv1alpha1.InvocationFinished_OUTCOME_SUCCEEDED, p.claims[invocation].GetLeaseNumber())
	p.waitIdle()
}

// taskOf returns the task of the claimed invocation.
func (p *form31) taskOf(invocation string) string {
	p.t.Helper()
	c, ok := p.claims[invocation]
	if !ok {
		p.t.Fatalf("the runner did not claim %s", invocation)
	}
	return c.GetInvocation().GetInput().GetTask()
}

// wantStart fails the test unless the claimed invocation starts from want,
// with the trunk's tree trunk-1 as its base tree.
func (p *form31) wantStart(invocation, want string) {
	p.t.Helper()
	if got := p.treeOf(invocation); got != want {
		p.t.Errorf("%s starts from %q, want %s", invocation, got, want)
	}
	if got := p.claims[invocation].GetInvocation().GetInput().GetBaseTree(); got != "trunk-1" {
		p.t.Errorf("%s has the base tree %q, want trunk-1", invocation, got)
	}
}

// TestAResumeAfterTheBudgetStopStartsFromItsTree: after an invocation
// reached a cap with a tree and a person resolved the escalation, the
// state runs again from that tree, also when f31 restarted in between
// (decision 0348).
//
// Verifies: SRW-002
func TestAResumeAfterTheBudgetStopStartsFromItsTree(t *testing.T) {
	t.Parallel()
	for _, restart := range []bool{false, true} {
		t.Run(map[bool]string{false: "no restart", true: "restart"}[restart], func(t *testing.T) {
			t.Parallel()
			p := stoppedForm31(t, "tracks")
			p.endWith("a1/1", "tree-capped", eventsv1alpha1.InvocationFinished_OUTCOME_CAP_REACHED)
			if restart {
				p.restart()
				p.waitIdle()
			}
			answerPlanStep("a1", "Go on.")(p)
			p.waitIdle()
			p.claim()
			p.wantStart("a1/2", "tree-capped")
		})
	}
}

// TestAnInDoubtRetryStartsFromTheStoppedTree: a retry that started from a
// stopped tree and is in doubt runs again from the same tree (decision
// 0348).
//
// Verifies: SRW-002
func TestAnInDoubtRetryStartsFromTheStoppedTree(t *testing.T) {
	t.Parallel()
	p := stoppedForm31(t, "tracks")
	p.endWith("a1/1", "tree-failed", eventsv1alpha1.InvocationFinished_OUTCOME_FAILED)
	p.claim()
	p.expire()
	p.waitIdle()
	p.claim()
	p.wantStart("a1/3", "tree-failed")
}

// TestAStopWithNoTreeRunsAgainFromItsInputTree: the retry of an invocation
// that failed with no tree starts from the tree that it started from
// (decision 0348).
//
// Verifies: SRW-002
func TestAStopWithNoTreeRunsAgainFromItsInputTree(t *testing.T) {
	t.Parallel()
	p := stoppedForm31(t, "tracks")
	p.endWith("a1/1", "", eventsv1alpha1.InvocationFinished_OUTCOME_FAILED)
	p.claim()
	p.wantStart("a1/2", "trunk-1")
}

// TestAnotherStateStartsFromThePlansTree: after implementing failed with a
// tree, reviewing starts from the plan's tree, and its task has no section
// on earlier work (decision 0348).
//
// Verifies: SRW-002, SRW-004
func TestAnotherStateStartsFromThePlansTree(t *testing.T) {
	t.Parallel()
	p := stoppedForm31(t, "stopped")
	p.endWith("a1/1", "tree-stopped", eventsv1alpha1.InvocationFinished_OUTCOME_FAILED)
	p.claim()
	p.wantStart("a1/2", "trunk-1")
	if task := p.taskOf("a1/2"); strings.Contains(task, earlierWork) {
		t.Errorf("the task of a1/2, of another state, has the section %q:\n%s", earlierWork, task)
	}
}

// TestAStopOfAnotherStateKeepsTheStoppedTree: when another state fails with
// no tree between a stop and its retry, the stopped state runs again from
// its stopped tree and is told so (decision 0348).
//
// Verifies: SRW-002, SRW-004
func TestAStopOfAnotherStateKeepsTheStoppedTree(t *testing.T) {
	t.Parallel()
	p := stoppedForm31(t, "stopped")
	p.endWith("a1/1", "tree-stopped", eventsv1alpha1.InvocationFinished_OUTCOME_FAILED)
	p.claim()
	p.endWith("a1/2", "", eventsv1alpha1.InvocationFinished_OUTCOME_FAILED)
	p.claim()
	p.wantStart("a1/3", "tree-stopped")
	if task := p.taskOf("a1/3"); !strings.Contains(task, earlierWork) || !strings.Contains(task, "a1/1") {
		t.Errorf("the task of a1/3 does not name a1/1 in the section %q:\n%s", earlierWork, task)
	}
}

// TestASuccessOfAnotherStateEndsTheStoppedWork: when another state that
// started from the plan's tree succeeds with no tree, the plan's tree stays,
// and the stopped state runs again from it with no section on earlier work
// (decision 0348).
//
// Verifies: SRW-002, SRW-003, SRW-004
func TestASuccessOfAnotherStateEndsTheStoppedWork(t *testing.T) {
	t.Parallel()
	p := stoppedForm31(t, "stopped")
	p.endWith("a1/1", "tree-stopped", eventsv1alpha1.InvocationFinished_OUTCOME_FAILED)
	p.claim()
	p.succeed("a1/2", "")
	p.claim()
	p.wantStart("a1/3", "trunk-1")
	if task := p.taskOf("a1/3"); strings.Contains(task, earlierWork) {
		t.Errorf("the task of a1/3 has the section %q after a success:\n%s", earlierWork, task)
	}
}

// TestAStopWithNoTreeKeepsTheEarlierStoppedTree: a failed invocation whose
// result carries no tree does not replace the stopped tree, so the retry
// after it still starts from the first stop's tree (decision 0348).
//
// Verifies: SRW-002
func TestAStopWithNoTreeKeepsTheEarlierStoppedTree(t *testing.T) {
	t.Parallel()
	p := stoppedForm31(t, "tracks")
	p.endWith("a1/1", "tree-failed", eventsv1alpha1.InvocationFinished_OUTCOME_FAILED)
	p.claim()
	p.endWith("a1/2", "", eventsv1alpha1.InvocationFinished_OUTCOME_FAILED)
	p.claim()
	p.wantStart("a1/3", "tree-failed")
}

// TestAFailedCheckLeavesNoStoppedWork: a check that returns a tree, such as
// the archive step, and fails with a tree is not stopped work: its retry
// starts from the plan's tree (decision 0351).
//
// Verifies: SRW-002
func TestAFailedCheckLeavesNoStoppedWork(t *testing.T) {
	t.Parallel()
	p := stoppedForm31(t, "archive")
	p.succeed("a1/1", "tree-implemented")
	p.claim()
	p.endWith("a1/2", "tree-archive-failed", eventsv1alpha1.InvocationFinished_OUTCOME_FAILED)
	p.claim()
	p.wantStart("a1/3", "tree-implemented")
}

// TestASuccessMovesThePlansTree: after a stop, the plan's tree that the
// next state starts from is the retry's tree when its result has one, and
// otherwise the stopped tree that the retry started from (decision 0348).
//
// Verifies: SRW-003
func TestASuccessMovesThePlansTree(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct{ name, retryTree, want string }{
		{"the retry adds to the stopped work", "tree-retry", "tree-retry"},
		{"the retry changes nothing more", "", "tree-capped"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			p := stoppedForm31(t, "archive")
			p.endWith("a1/1", "tree-capped", eventsv1alpha1.InvocationFinished_OUTCOME_CAP_REACHED)
			answerPlanStep("a1", "Go on.")(p)
			p.waitIdle()
			p.claim()
			p.succeed("a1/2", tt.retryTree)
			p.claim()
			p.wantStart("a1/3", tt.want)
		})
	}
}

// TestTheRetryIsToldItContinuesEarlierWork: the task of a retry that starts
// from a stopped tree ends with a section that names the stopped invocation,
// says how it ended and tells the agent to continue; a first run's task has
// no such section (decision 0348).
//
// Verifies: SRW-004
func TestTheRetryIsToldItContinuesEarlierWork(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name    string
		outcome eventsv1alpha1.InvocationFinished_Outcome
		how     string
	}{
		{"cap reached", eventsv1alpha1.InvocationFinished_OUTCOME_CAP_REACHED, "reached a cap of its budget"},
		{"failed", eventsv1alpha1.InvocationFinished_OUTCOME_FAILED, "failed"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			p := stoppedForm31(t, "tracks")
			if task := p.taskOf("a1/1"); strings.Contains(task, earlierWork) {
				t.Errorf("the task of a1/1, the first run, has the section %q:\n%s", earlierWork, task)
			}
			p.endWith("a1/1", "tree-stopped", tt.outcome)
			if tt.outcome == eventsv1alpha1.InvocationFinished_OUTCOME_CAP_REACHED {
				answerPlanStep("a1", "Go on.")(p)
				p.waitIdle()
			}
			p.claim()
			section := lastSection(t, p.taskOf("a1/2"), earlierWork)
			for _, want := range []string{"a1/1", tt.how, "Continue"} {
				if !strings.Contains(section, want) {
					t.Errorf("the section %q does not say %q:\n%s", earlierWork, want, section)
				}
			}
		})
	}
}

// lastSection returns the section of task that starts with heading, and
// fails the test unless task has it as its last section.
func lastSection(t *testing.T, task, heading string) string {
	t.Helper()
	i := strings.Index(task, heading)
	if i < 0 {
		t.Fatalf("the task has no section %q:\n%s", heading, task)
	}
	section := task[i:]
	if strings.Contains(section[len(heading):], "\n## ") {
		t.Errorf("the section %q is not the last of the task:\n%s", heading, task)
	}
	return section
}
