// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Pumi Authors

package projections_test

import (
	"testing"

	"google.golang.org/protobuf/proto"

	"getpumi.dev/pumi/api/events"
	cloudeventsv1 "getpumi.dev/pumi/api/gen/io/cloudevents/v1"
	factsv1alpha1 "getpumi.dev/pumi/api/gen/pumi/facts/v1alpha1"
	harnessv1alpha1 "getpumi.dev/pumi/api/gen/pumi/harness/v1alpha1"
	runnerv1alpha1 "getpumi.dev/pumi/api/gen/pumi/runner/v1alpha1"
	workflowv1alpha1 "getpumi.dev/pumi/api/gen/pumi/workflow/v1alpha1"
	"getpumi.dev/pumi/internal/controlplane/projections"
)

// checkingMessage is the output message of the checking states.
const checkingMessage = "pumi.workflow.v1alpha1.CheckingOutput"

// checkingRequested returns an invocation.requested event of a check of plan
// whose input has the base tree base.
func checkingRequested(t *testing.T, n int, plan, invocation, base string) *cloudeventsv1.CloudEvent {
	t.Helper()
	data, err := events.InvocationRequested(plan, &runnerv1alpha1.Invocation{
		Invocation: invocation, IdempotencyKey: "key-" + invocation, Role: harnessv1alpha1.Role_ROLE_GATE,
		Component:     &harnessv1alpha1.Component{Kind: harnessv1alpha1.Component_KIND_CHECK, Name: "checks", Version: "1"},
		Input:         &harnessv1alpha1.Input{Repo: "r", Tree: "tree-1", BaseTree: base, Task: "run-checks"},
		OutputMessage: checkingMessage,
	})
	if err != nil {
		t.Fatal(err)
	}
	return event(t, n, data)
}

// checkingOutput returns a checking output with verify.passed value and
// paths.protected paths, both for the head tree tree and, for the paths, the
// base tree base.
func checkingOutput(tree, base string, value bool, paths ...string) *workflowv1alpha1.CheckingOutput {
	return &workflowv1alpha1.CheckingOutput{
		VerifyPassed:   &factsv1alpha1.VerifyPassed{Tree: tree, GateVersion: "v1", Value: value},
		PathsProtected: &factsv1alpha1.PathsProtected{BaseTree: base, HeadTree: tree, Value: paths},
	}
}

// Verifies: BAS-005, BAS-008
func TestVerifyPassedIsTheLastCheckingResultForTheHeadTree(t *testing.T) {
	p := byFact(t, "verify.passed")
	log := []*cloudeventsv1.CloudEvent{
		added(t, 1, "plan-a"),
		added(t, 2, "plan-b"),
		checkingRequested(t, 3, "plan-a", "inv-1", "base"),
		checkingRequested(t, 4, "plan-a", "inv-2", "base"),
		checkingRequested(t, 5, "plan-a", "inv-3", "base"),
		checkingRequested(t, 6, "plan-b", "inv-4", "base"),
		requested(t, 7, "plan-a", "inv-5", planning),
		result(t, 8, "inv-1", nil, checkingOutput("tree-1", "base", false)),
		result(t, 9, "inv-2", nil, checkingOutput("tree-1", "base", true)),
		result(t, 10, "inv-3", nil, checkingOutput("tree-2", "base", false)),
		result(t, 11, "inv-4", nil, checkingOutput("tree-1", "base", false)),
		result(t, 12, "inv-5", nil, &workflowv1alpha1.PlanningOutput{Plan: "p"}),
	}
	// The last result for the head tree decides: inv-2 passed after inv-1
	// failed, and inv-3 is for another tree.
	want := &factsv1alpha1.VerifyPassed{Tree: "tree-1", GateVersion: "v1", Value: true}
	if got := project(t, p, projections.Keys{Plan: "plan-a", HeadTree: "tree-1"}, log); !proto.Equal(got, want) {
		t.Errorf("verify.passed = %v, want %v", got, want)
	}
	want = &factsv1alpha1.VerifyPassed{Tree: "tree-2", GateVersion: "v1", Value: false}
	if got := project(t, p, projections.Keys{Plan: "plan-a", HeadTree: "tree-2"}, log); !proto.Equal(got, want) {
		t.Errorf("verify.passed of tree-2 = %v, want %v", got, want)
	}
	for name, keys := range map[string]projections.Keys{
		"no head tree":                     {Plan: "plan-a"},
		"a tree no check was for":          {Plan: "plan-a", HeadTree: "tree-9"},
		"a plan that was never added":      {Plan: "plan-c", HeadTree: "tree-1"},
		"a plan whose checks have no fact": {Plan: "plan-d", HeadTree: "tree-1"},
	} {
		if got, _ := p.Project(keys, log); got != nil {
			t.Errorf("verify.passed with %s = %v, want no fact", name, got)
		}
	}
}

// Verifies: BAS-005
func TestVerifyPassedIsMissingWithoutAGateVersionOrAResult(t *testing.T) {
	p := byFact(t, "verify.passed")
	noVersion := &workflowv1alpha1.CheckingOutput{VerifyPassed: &factsv1alpha1.VerifyPassed{Tree: "tree-1", Value: true}}
	log := []*cloudeventsv1.CloudEvent{
		added(t, 1, "plan-a"),
		checkingRequested(t, 2, "plan-a", "inv-1", "base"),
		checkingRequested(t, 3, "plan-a", "inv-2", "base"),
		checkingRequested(t, 4, "plan-a", "inv-3", "base"),
		result(t, 5, "inv-1", nil, noVersion),
		result(t, 6, "inv-2", nil, &workflowv1alpha1.CheckingOutput{}),
	}
	if got, _ := p.Project(projections.Keys{Plan: "plan-a", HeadTree: "tree-1"}, log); got != nil {
		t.Errorf("verify.passed with no gate version, no fact and no result = %v, want no fact", got)
	}
}

// Verifies: BAS-005, BAS-008
func TestPathsProtectedIsTheLastCheckingResultForTheHeadTree(t *testing.T) {
	p := byFact(t, "paths.protected")
	log := []*cloudeventsv1.CloudEvent{
		added(t, 1, "plan-a"),
		checkingRequested(t, 2, "plan-a", "inv-1", "base"),
		checkingRequested(t, 3, "plan-a", "inv-2", "base"),
		checkingRequested(t, 4, "plan-a", "inv-3", "other-base"),
		result(t, 5, "inv-1", nil, checkingOutput("tree-1", "base", true, "AGENTS.md")),
		result(t, 6, "inv-2", nil, checkingOutput("tree-2", "base", true)),
		result(t, 7, "inv-3", nil, checkingOutput("tree-3", "base", true, "AGENTS.md")),
	}
	want := &factsv1alpha1.PathsProtected{BaseTree: "base", HeadTree: "tree-1", Value: []string{"AGENTS.md"}}
	if got := project(t, p, projections.Keys{Plan: "plan-a", HeadTree: "tree-1"}, log); !proto.Equal(got, want) {
		t.Errorf("paths.protected = %v, want %v", got, want)
	}
	want = &factsv1alpha1.PathsProtected{BaseTree: "base", HeadTree: "tree-2"}
	if got := project(t, p, projections.Keys{Plan: "plan-a", HeadTree: "tree-2"}, log); !proto.Equal(got, want) {
		t.Errorf("paths.protected of a tree with none = %v, want %v", got, want)
	}
	for name, keys := range map[string]projections.Keys{
		"no head tree":                              {Plan: "plan-a"},
		"a tree no check was for":                   {Plan: "plan-a", HeadTree: "tree-9"},
		"a fact whose base tree is not the input's": {Plan: "plan-a", HeadTree: "tree-3"},
		"a plan that was never added":               {Plan: "plan-c", HeadTree: "tree-1"},
	} {
		if got, _ := p.Project(keys, log); got != nil {
			t.Errorf("paths.protected with %s = %v, want no fact", name, got)
		}
	}
}

// Verifies: BAS-005
func TestPathsProtectedIsMissingWithNoBaseTreeInTheDocument(t *testing.T) {
	p := byFact(t, "paths.protected")
	log := []*cloudeventsv1.CloudEvent{
		added(t, 1, "plan-a"),
		checkingRequested(t, 2, "plan-a", "inv-1", ""),
		result(t, 3, "inv-1", nil, checkingOutput("tree-1", "", true)),
	}
	if got, _ := p.Project(projections.Keys{Plan: "plan-a", HeadTree: "tree-1"}, log); got != nil {
		t.Errorf("paths.protected with no base tree = %v, want no fact", got)
	}
}
