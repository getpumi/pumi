// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Pumi Authors

package kernel

import (
	"strings"
	"testing"

	"getpumi.dev/pumi/api/events"
	eventsv1alpha1 "getpumi.dev/pumi/api/gen/pumi/events/v1alpha1"
	harnessv1alpha1 "getpumi.dev/pumi/api/gen/pumi/harness/v1alpha1"
	runnerv1alpha1 "getpumi.dev/pumi/api/gen/pumi/runner/v1alpha1"
	"getpumi.dev/pumi/internal/kernel/firstworkflow"
	"getpumi.dev/pumi/internal/kernel/refinement"
)

// extraSection is the text of a section of a handoff document that the check
// must not get.
const extraSection = "Notes of the people who groomed it, which the check does not read."

// refinementKernel returns a kernel of the first workflow and the refinement
// workflow, with the refinement plan refine-e added and started, for a
// handoff document that has an extra section.
func refinementKernel(t *testing.T) (*kernel, *planRun) {
	t.Helper()
	wf, err := firstworkflow.Load()
	if err != nil {
		t.Fatal(err)
	}
	rwf, err := refinement.Load()
	if err != nil {
		t.Fatal(err)
	}
	k, err := newKernel(Config{
		Client: fakeClient{}, Workflow: wf, Refinement: rwf,
		Base: &runnerv1alpha1.Invocation{
			Component: &harnessv1alpha1.Component{Name: "scripted", Version: "1"},
			Input:     &harnessv1alpha1.Input{Repo: "case", Tree: inputTree},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	follow(t, k, &eventsv1alpha1.PlanAdded{Plan: "refine-e", Track: "e", Handoff: &eventsv1alpha1.PlanAdded_Handoff{
		Document:      "# Epic\n\n## Epic narrative\n\nA person confirms the order.\n\n## Notes\n\n" + extraSection + "\n",
		EpicNarrative: "A person confirms the order\nbefore any plan starts.",
		Background:    "Grooming happens outside Pumi.",
		SubNarratives: []*eventsv1alpha1.PlanAdded_SubNarrative{
			{Title: "Start  plans", Narrative: "Plans start at once.", DoneWhen: "A plan starts.", IntendedDifference: "Starting is quick."},
			{Title: "Order plans", Narrative: "Plans run in order.", DoneWhen: "The order is kept."},
		},
	}}, "add-refine-e")
	r := k.plans["refine-e"]
	r.started = true
	return k, r
}

// Verifies: NCK-006
func TestTheChecksTaskHoldsThePartsOfTheHandoffDocumentAndNothingElse(t *testing.T) {
	k, r := refinementKernel(t)
	if !r.refinement {
		t.Fatal("the plan is not a refinement plan")
	}
	req, err := r.request(t.Context(), "check", k.refinementStates["check"].GetInvoke(), "cause")
	if err != nil {
		t.Fatal(err)
	}
	task := taskOf(t, req)
	want, _ := k.cfg.Refinement.Task("check-epic")
	if !strings.HasPrefix(task, want) {
		t.Errorf("the check's task does not start with the text of check-epic:\n%s", task)
	}
	for _, part := range []string{
		"\n## The handoff document\n",
		"\nThe epic narrative:\n\n> A person confirms the order\n> before any plan starts.\n",
		"\nThe background:\n\n> Grooming happens outside Pumi.\n",
		"\n### Sub-narrative: Start plans\n",
		"\nIts narrative:\n\n> Plans start at once.\n",
		"\nIts rough definition of done (its `Done when:` paragraph):\n\n> A plan starts.\n",
		"\nIts `Intended difference:` paragraph, or none:\n\n> Starting is quick.\n",
		"\n### Sub-narrative: Order plans\n",
		"\nIts narrative:\n\n> Plans run in order.\n",
		"\nIts rough definition of done (its `Done when:` paragraph):\n\n> The order is kept.\n",
		// The sub-narrative with no Intended difference: paragraph says none.
		"\nIts `Intended difference:` paragraph, or none:\n\n> none\n",
		"## The project\n",
	} {
		if !strings.Contains(task, part) {
			t.Errorf("the check's task does not hold %q:\n%s", part, task)
		}
	}
	if strings.Contains(task, extraSection) || strings.Contains(task, "Notes of the people") {
		t.Errorf("the check's task holds the extra section of the document:\n%s", task)
	}
	var data eventsv1alpha1.InvocationRequested
	if err := unpack(req, &data); err != nil {
		t.Fatal(err)
	}
	if data.GetPlan() != "refine-e" {
		t.Errorf("the invocation is for the plan %q, want refine-e", data.GetPlan())
	}
}

// Verifies: NCK-006
func TestTheChecksInvocationAsksForTheGateRoleAndTheModelRoleOfTheCheck(t *testing.T) {
	k, r := refinementKernel(t)
	doc := documentOfRefinementCheck(t, k, r)
	if doc.GetRole() != harnessv1alpha1.Role_ROLE_GATE || doc.GetModelRole() != "refinement-checker" ||
		doc.GetComponent().GetKind() != harnessv1alpha1.Component_KIND_AGENT_RUN ||
		doc.GetOutputMessage() != "pumi.workflow.v1alpha1.RefinementCheckOutput" {
		t.Errorf("the check's invocation is %v, want the gate role, the model role refinement-checker, an agent run and the output message RefinementCheckOutput", doc)
	}
	if doc.GetInvocation() != "refine-e/1" {
		t.Errorf("the invocation is %q, want refine-e/1", doc.GetInvocation())
	}
	if len(doc.GetFixedPaths()) != 0 {
		t.Errorf("the check's fixed paths = %q, want none", doc.GetFixedPaths())
	}
}

// documentOfRefinementCheck returns the invocation document of the next
// invocation of the refinement workflow's check.
func documentOfRefinementCheck(t *testing.T, k *kernel, r *planRun) *runnerv1alpha1.Invocation {
	t.Helper()
	req, err := r.request(t.Context(), "check", k.refinementStates["check"].GetInvoke(), "cause")
	if err != nil {
		t.Fatal(err)
	}
	var data eventsv1alpha1.InvocationRequested
	if err := unpack(req, &data); err != nil {
		t.Fatal(err)
	}
	doc, err := events.Document(&data)
	if err != nil {
		t.Fatal(err)
	}
	return doc
}

// Verifies: NCK-006
func TestNoTaskOfTheFirstWorkflowGetsTheHandoffDocument(t *testing.T) {
	k, r := firstWorkflowKernel(t, Project{}, treeFiles{})
	for name, inv := range agentStates(t, k.cfg.Workflow) {
		if inv.GetHandoff() {
			t.Errorf("the state %s of the first workflow asks for the handoff document", name)
		}
		if got := taskOfState(t, k, r, name); strings.Contains(got, "## The handoff document") {
			t.Errorf("the task of %s holds the handoff document:\n%s", name, got)
		}
	}
}

// TestAStateThatAsksForTheHandoffDocumentOfAPlanWithNoneSaysSo: a state that
// asks for the handoff document, run for a plan that has none, still starts, and
// its task says that the plan has none, as the other sections say when they
// have nothing.
func TestAStateThatAsksForTheHandoffDocumentOfAPlanWithNoneSaysSo(t *testing.T) {
	_, r := firstWorkflowKernel(t, Project{}, treeFiles{})
	if got := r.handoffSection(); !strings.Contains(got, "- none yet: the plan has no handoff document\n") {
		t.Errorf("the handoff section of a plan with no handoff document is\n%s", got)
	}
}
