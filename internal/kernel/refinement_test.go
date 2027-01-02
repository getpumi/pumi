// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package kernel

import (
	"context"
	"strings"
	"testing"

	"google.golang.org/protobuf/proto"

	"form31.dev/form31/api/events"
	eventsv1alpha1 "form31.dev/form31/api/gen/form31/events/v1alpha1"
	harnessv1alpha1 "form31.dev/form31/api/gen/form31/harness/v1alpha1"
	runnerv1alpha1 "form31.dev/form31/api/gen/form31/runner/v1alpha1"
	workflowv1alpha1 "form31.dev/form31/api/gen/form31/workflow/v1alpha1"
	cloudeventsv1 "form31.dev/form31/api/gen/io/cloudevents/v1"
	"form31.dev/form31/internal/kernel/firstworkflow"
	"form31.dev/form31/internal/kernel/refinement"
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
		Background:    "Grooming happens outside Form 31.",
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
	t.Parallel()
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
		"\nThe background:\n\n> Grooming happens outside Form 31.\n",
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
	t.Parallel()
	k, r := refinementKernel(t)
	doc := documentOfRefinementCheck(t, k, r)
	if doc.GetRole() != harnessv1alpha1.Role_ROLE_GATE || doc.GetModelRole() != "refinement-checker" ||
		doc.GetComponent().GetKind() != harnessv1alpha1.Component_KIND_AGENT_RUN ||
		doc.GetOutputMessage() != "form31.workflow.v1alpha1.RefinementCheckOutput" {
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
	t.Parallel()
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
	t.Parallel()
	_, r := firstWorkflowKernel(t, Project{}, treeFiles{})
	if got := r.handoffSection(); !strings.Contains(got, "- none yet: the plan has no handoff document\n") {
		t.Errorf("the handoff section of a plan with no handoff document is\n%s", got)
	}
}

// followFrom lets the kernel follow an event with data from source.
func followFrom(t *testing.T, k *kernel, data proto.Message, id, source string) {
	t.Helper()
	e, err := events.New(data, events.Attributes{ID: id, Source: source, Subject: "p1", Tenant: "kernel"})
	if err != nil {
		t.Fatal(err)
	}
	if err := k.follow(e); err != nil {
		t.Fatal(err)
	}
}

// handedOver returns the plan.added of the refinement plan refine-e, handed
// over on 2026-11-30.
func handedOver() *eventsv1alpha1.PlanAdded {
	return &eventsv1alpha1.PlanAdded{Plan: "refine-e", Track: "e", Handoff: &eventsv1alpha1.PlanAdded_Handoff{
		Document: "# Epic\n", EpicNarrative: "A person confirms the order.", Background: "Grooming happens outside Form 31.",
		SubNarratives: []*eventsv1alpha1.PlanAdded_SubNarrative{
			{Title: "Start plans", Narrative: "Plans start at once.", DoneWhen: "A plan starts."},
			{Title: "Order plans", Narrative: "Plans run in order.", DoneWhen: "The order is kept.", IntendedDifference: "Order is loose."},
		},
		HandedOverOn: "2026-11-30",
	}}
}

// Verifies: PLN-001, PLN-009, PLN-013
func TestTheWritingsTaskHoldsTheHandoffDocumentTheTrackThePersonAndTheAgreementLine(t *testing.T) {
	t.Parallel()
	k, _ := refinementKernel(t)
	delete(k.plans, "refine-e")
	k.order = nil
	followFrom(t, k, handedOver(), "add-refine-e2", "/person/person@example.com")
	r := k.plans["refine-e"]
	r.started = true
	req, err := r.request(t.Context(), "refining", k.refinementStates["refining"].GetInvoke(), "cause")
	if err != nil {
		t.Fatal(err)
	}
	task := taskOf(t, req)
	want, _ := k.cfg.Refinement.Task("write-changes")
	if !strings.HasPrefix(task, want) {
		t.Errorf("the writing's task does not start with the text of write-changes:\n%s", task)
	}
	for _, part := range []string{
		"\n## The handoff document\n",
		"\nThe epic narrative:\n\n> A person confirms the order.\n",
		"\nThe background:\n\n> Grooming happens outside Form 31.\n",
		"\n### Sub-narrative: Start plans\n",
		"\n### Sub-narrative: Order plans\n",
		"\nIts `Intended difference:` paragraph, or none:\n\n> Order is loose.\n",
		"\n## The plans to write\n",
		"\nThe track: `e`\n",
		"\nThe person who handed the document over: person@example.com\n",
		"\nThe agreement line, the last line of each change's `## Narrative`:\n\n> Agreed by person@example.com on 2026-11-30.\n",
	} {
		if !strings.Contains(task, part) {
			t.Errorf("the writing's task does not hold %q:\n%s", part, task)
		}
	}
	var data eventsv1alpha1.InvocationRequested
	if err := unpack(req, &data); err != nil {
		t.Fatal(err)
	}
	doc, err := events.Document(&data)
	if err != nil {
		t.Fatal(err)
	}
	if doc.GetRole() != harnessv1alpha1.Role_ROLE_AGENT || doc.GetModelRole() != "planner" ||
		doc.GetOutputMessage() != "form31.workflow.v1alpha1.RefiningOutput" {
		t.Errorf("the writing's invocation is %v, want the agent role, the model role planner and the output message RefiningOutput", doc)
	}
}

// Verifies: LIM-001
func TestTheWritingOfARefinementPlansChangesGetsTheLimitsSection(t *testing.T) {
	t.Parallel()
	k, _ := refinementKernel(t)
	delete(k.plans, "refine-e")
	k.order = nil
	followFrom(t, k, handedOver(), "add-refine-e2", "/person/person@example.com")
	r := k.plans["refine-e"]
	r.started = true
	k.cfg.Base.Capabilities = testCapabilities()
	task := taskOf(t, mustRequest(t, r, "refining", k.refinementStates["refining"].GetInvoke()))
	section, ok := limitsOf(task)
	if !ok || !strings.Contains(section, "- `make test`\n") {
		t.Errorf("the writing's task has no section on what the run may do with the configured commands:\n%s", task)
	}
	if p := strings.Index(task, "## The project\n"); p < 0 || p > strings.Index(task, limitsHeading) {
		t.Errorf("the section is not after the project section:\n%s", task)
	}
}

// Verifies: PLN-013
func TestNoOtherTaskGetsTheAgreementLine(t *testing.T) {
	t.Parallel()
	k, r := refinementKernel(t)
	if task := taskOf(t, mustRequest(t, r, "check", k.refinementStates["check"].GetInvoke())); strings.Contains(task, "## The plans to write") {
		t.Errorf("the check's task holds the section of the writing:\n%s", task)
	}
}

// mustRequest returns the invocation.requested of r's state with inv.
func mustRequest(t *testing.T, r *planRun, state string, inv *workflowv1alpha1.Invoke) *cloudeventsv1.CloudEvent {
	t.Helper()
	req, err := r.request(t.Context(), state, inv, "cause")
	if err != nil {
		t.Fatal(err)
	}
	return req
}

// changeKernel returns a kernel of the first workflow whose trunk is at
// trunk and whose AddChange, when add is true, names the tree of a trunk
// tree with a change tree added.
func changeKernel(t *testing.T, trunk TrunkHead, add bool) *kernel {
	t.Helper()
	wf, err := firstworkflow.Load()
	if err != nil {
		t.Fatal(err)
	}
	cfg := Config{
		Client: fakeClient{}, Workflow: wf,
		Base:  &runnerv1alpha1.Invocation{Input: &harnessv1alpha1.Input{Repo: "case", Tree: inputTree}},
		Trunk: func(context.Context) (TrunkHead, error) { return trunk, nil },
	}
	if add {
		cfg.AddChange = func(_ context.Context, tree, change string) (string, error) { return tree + "+" + change, nil }
	}
	k, err := newKernel(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return k
}

// Verifies: PLN-004
func TestAPlanWithAChangeTreeStartsFromTheTrunkWithItsChange(t *testing.T) {
	t.Parallel()
	k := changeKernel(t, TrunkHead{Tree: "trunk-2", Commit: "commit-2"}, true)
	follow(t, k, &eventsv1alpha1.PlanAdded{Plan: "start-plans", Track: "e", ChangeTree: "change-1"}, "add-start-plans")
	follow(t, k, &eventsv1alpha1.PlanAdded{Plan: "other", Track: "f"}, "add-other")
	r := k.plans["start-plans"]
	if err := r.readTrunk(t.Context()); err != nil {
		t.Fatal(err)
	}
	if r.tree != "trunk-2+change-1" || r.commit != "commit-2" {
		t.Errorf("the plan's base tree and commit are %q and %q, want the trunk's tree with the change, trunk-2+change-1, and the trunk's commit, commit-2", r.tree, r.commit)
	}
	o := k.plans["other"]
	if err := o.readTrunk(t.Context()); err != nil {
		t.Fatal(err)
	}
	if o.tree != "trunk-2" {
		t.Errorf("a plan with no change tree has the base tree %q, want the trunk's, trunk-2", o.tree)
	}
}

// Verifies: PLN-004
func TestAPlanWithAChangeTreeKeepsItsBaseAfterARestart(t *testing.T) {
	t.Parallel()
	k := changeKernel(t, TrunkHead{Tree: "trunk-3", Commit: "commit-3"}, true)
	follow(t, k, &eventsv1alpha1.PlanAdded{Plan: "start-plans", Track: "e", ChangeTree: "change-1"}, "add-start-plans")
	k.bases["start-plans"] = TrunkHead{Tree: "trunk-2+change-1", Commit: "commit-2"}
	r := k.plans["start-plans"]
	if err := r.readTrunk(t.Context()); err != nil {
		t.Fatal(err)
	}
	if r.tree != "trunk-2+change-1" || r.commit != "commit-2" {
		t.Errorf("after a restart the plan's base is %q and %q, want that of its first invocation", r.tree, r.commit)
	}
}

func TestAPlanWithAChangeTreeNeedsAddChange(t *testing.T) {
	t.Parallel()
	k := changeKernel(t, TrunkHead{Tree: "trunk-2", Commit: "commit-2"}, false)
	follow(t, k, &eventsv1alpha1.PlanAdded{Plan: "start-plans", Track: "e", ChangeTree: "change-1"}, "add-start-plans")
	if err := k.plans["start-plans"].readTrunk(t.Context()); err == nil {
		t.Error("readTrunk() = nil, want an error: the wiring gives no AddChange")
	}
}
