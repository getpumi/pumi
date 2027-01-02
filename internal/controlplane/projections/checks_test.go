// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package projections_test

import (
	"fmt"
	"strings"
	"testing"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/anypb"

	"form31.dev/form31/api/events"
	eventsv1alpha1 "form31.dev/form31/api/gen/form31/events/v1alpha1"
	factsv1alpha1 "form31.dev/form31/api/gen/form31/facts/v1alpha1"
	harnessv1alpha1 "form31.dev/form31/api/gen/form31/harness/v1alpha1"
	runnerv1alpha1 "form31.dev/form31/api/gen/form31/runner/v1alpha1"
	workflowv1alpha1 "form31.dev/form31/api/gen/form31/workflow/v1alpha1"
	cloudeventsv1 "form31.dev/form31/api/gen/io/cloudevents/v1"
	"form31.dev/form31/internal/controlplane/projections"
)

// checkingMessage is the output message of the checking states.
const checkingMessage = "form31.workflow.v1alpha1.CheckingOutput"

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
	t.Parallel()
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
	t.Parallel()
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
	t.Parallel()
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
	t.Parallel()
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

// Verifies: BAS-005, BAS-008
func TestBothFactsComeFromThePlansLastCheckOfTheTree(t *testing.T) {
	t.Parallel()
	verify, paths := byFact(t, "verify.passed"), byFact(t, "paths.protected")
	noVersion := checkingOutput("tree-3", "base", true, "AGENTS.md")
	noVersion.VerifyPassed.GateVersion = ""
	log := []*cloudeventsv1.CloudEvent{added(t, 1, "plan-a")}
	for i := range 6 {
		log = append(log, checkingRequested(t, 2+i, "plan-a", fmt.Sprintf("inv-%d", i+1), "base"))
	}
	log = append(log,
		// tree-1: the last check gives verify.passed and no paths.protected.
		result(t, 10, "inv-1", nil, checkingOutput("tree-1", "base", true, "AGENTS.md")),
		result(t, 11, "inv-2", nil, &workflowv1alpha1.CheckingOutput{VerifyPassed: &factsv1alpha1.VerifyPassed{Tree: "tree-1", GateVersion: "v1"}}),
		// tree-2: the last check's paths.protected is for another base tree.
		result(t, 12, "inv-3", nil, checkingOutput("tree-2", "base", true)),
		result(t, 13, "inv-4", nil, checkingOutput("tree-2", "other-base", true)),
		// tree-3: a later result with no gate version is no check of the
		// tree, so both facts come from the check before it.
		result(t, 14, "inv-5", nil, checkingOutput("tree-3", "base", true)),
		result(t, 15, "inv-6", nil, noVersion),
	)
	keys := func(tree string) projections.Keys { return projections.Keys{Plan: "plan-a", HeadTree: tree} }
	if got, want := project(t, verify, keys("tree-1"), log), (&factsv1alpha1.VerifyPassed{Tree: "tree-1", GateVersion: "v1"}); !proto.Equal(got, want) {
		t.Errorf("verify.passed of tree-1 = %v, want %v", got, want)
	}
	if got := project(t, paths, keys("tree-1"), log); got != nil {
		t.Errorf("paths.protected of tree-1 = %v, want no fact: the last check of the tree gave none", got)
	}
	if got := project(t, paths, keys("tree-2"), log); got != nil {
		t.Errorf("paths.protected of tree-2 = %v, want no fact: the last check of the tree gave one for another base tree", got)
	}
	if got, want := project(t, verify, keys("tree-3"), log), (&factsv1alpha1.VerifyPassed{Tree: "tree-3", GateVersion: "v1", Value: true}); !proto.Equal(got, want) {
		t.Errorf("verify.passed of tree-3 = %v, want %v", got, want)
	}
	if got, want := project(t, paths, keys("tree-3"), log), (&factsv1alpha1.PathsProtected{BaseTree: "base", HeadTree: "tree-3"}); !proto.Equal(got, want) {
		t.Errorf("paths.protected of tree-3 = %v, want %v, from the same check as verify.passed", got, want)
	}
}

// Verifies: BAS-005
func TestTheChecksOfAPlanThatWasNeverAddedGiveNoFact(t *testing.T) {
	t.Parallel()
	log := []*cloudeventsv1.CloudEvent{
		added(t, 1, "plan-a"),
		checkingRequested(t, 2, "plan-c", "inv-1", "base"),
		result(t, 3, "inv-1", nil, checkingOutput("tree-1", "base", true)),
	}
	for _, fact := range []string{"verify.passed", "paths.protected"} {
		if got := project(t, byFact(t, fact), projections.Keys{Plan: "plan-c", HeadTree: "tree-1"}, log); got != nil {
			t.Errorf("%s of a plan that was never added = %v, want no fact", fact, got)
		}
	}
}

func TestAnInvocationRequestWhoseDocumentCannotBeReadIsAnError(t *testing.T) {
	t.Parallel()
	// events.New refuses a request with no document, so the test puts one
	// in the data of a valid event, as a log written by other code could
	// hold it.
	bad := checkingRequested(t, 2, "plan-a", "inv-1", "base")
	data, err := anypb.New(&eventsv1alpha1.InvocationRequested{Plan: "plan-a", Invocation: "inv-1", IdempotencyKey: "key-inv-1"})
	if err != nil {
		t.Fatal(err)
	}
	bad.Data = &cloudeventsv1.CloudEvent_ProtoData{ProtoData: data}
	log := []*cloudeventsv1.CloudEvent{
		added(t, 1, "plan-a"),
		bad,
		checkingRequested(t, 3, "plan-a", "inv-2", "base"),
		result(t, 4, "inv-2", nil, checkingOutput("tree-1", "base", true)),
	}
	for _, fact := range []string{"verify.passed", "paths.protected"} {
		got, err := byFact(t, fact).Project(projections.Keys{Plan: "plan-a", HeadTree: "tree-1"}, log)
		if err == nil || !strings.Contains(err.Error(), "no document") {
			t.Errorf("%s with a request whose document cannot be read = %v, %v, want the error of reading the document", fact, got, err)
		}
	}
}

func TestTheFirstCheckingOutputThatDoesNotParseIsTheError(t *testing.T) {
	t.Parallel()
	log := []*cloudeventsv1.CloudEvent{
		added(t, 1, "plan-a"),
		checkingRequested(t, 2, "plan-a", "inv-1", "base"),
		checkingRequested(t, 3, "plan-a", "inv-2", "base"),
		event(t, 4, &eventsv1alpha1.InvocationResult{Invocation: "inv-1", Output: "{not json"}),
		event(t, 5, &eventsv1alpha1.InvocationResult{Invocation: "inv-2", Output: "{not json either"}),
	}
	for _, fact := range []string{"verify.passed", "paths.protected"} {
		_, err := byFact(t, fact).Project(projections.Keys{Plan: "plan-a", HeadTree: "tree-1"}, log)
		if err == nil || !strings.HasPrefix(err.Error(), "the invocation inv-1: the checking output does not parse") {
			t.Errorf("%s with two outputs that do not parse = %v, want the error of the first, inv-1", fact, err)
		}
	}
}

// outsideOutput returns a checking output for the head tree tree with
// verify.passed and paths.outside paths of the plan plan and the base tree base.
func outsideOutput(plan, tree, base string, paths ...string) *workflowv1alpha1.CheckingOutput {
	return &workflowv1alpha1.CheckingOutput{
		VerifyPassed: &factsv1alpha1.VerifyPassed{Tree: tree, GateVersion: "v1", Value: true},
		PathsOutside: &factsv1alpha1.PathsOutside{Plan: plan, BaseTree: base, HeadTree: tree, Value: paths},
	}
}

// Verifies: SCP-004
func TestPathsOutsideIsTheLastCheckingResultForTheHeadTree(t *testing.T) {
	t.Parallel()
	p := byFact(t, "paths.outside")
	log := []*cloudeventsv1.CloudEvent{
		added(t, 1, "plan-a"),
		checkingRequested(t, 2, "plan-a", "inv-1", "base"),
		checkingRequested(t, 3, "plan-a", "inv-2", "base"),
		checkingRequested(t, 4, "plan-a", "inv-3", "base"),
		result(t, 5, "inv-1", nil, outsideOutput("plan-a", "tree-1", "base", "Makefile")),
		result(t, 6, "inv-2", nil, outsideOutput("plan-a", "tree-1", "base")),
		result(t, 7, "inv-3", nil, outsideOutput("plan-a", "tree-2", "base", "Makefile")),
	}
	// inv-2 is the plan's last check of tree-1 and gives no path outside.
	want := &factsv1alpha1.PathsOutside{Plan: "plan-a", BaseTree: "base", HeadTree: "tree-1"}
	if got := project(t, p, projections.Keys{Plan: "plan-a", HeadTree: "tree-1"}, log); !proto.Equal(got, want) {
		t.Errorf("paths.outside of tree-1 = %v, want %v", got, want)
	}
	want = &factsv1alpha1.PathsOutside{Plan: "plan-a", BaseTree: "base", HeadTree: "tree-2", Value: []string{"Makefile"}}
	if got := project(t, p, projections.Keys{Plan: "plan-a", HeadTree: "tree-2"}, log); !proto.Equal(got, want) {
		t.Errorf("paths.outside of tree-2 = %v, want %v", got, want)
	}
	for name, keys := range map[string]projections.Keys{
		"no head tree":                {Plan: "plan-a"},
		"a tree no check was for":     {Plan: "plan-a", HeadTree: "tree-9"},
		"a plan that was never added": {Plan: "plan-c", HeadTree: "tree-1"},
	} {
		if got, _ := p.Project(keys, log); got != nil {
			t.Errorf("paths.outside with %s = %v, want no fact", name, got)
		}
	}
}

// Verifies: SCP-004
func TestPathsOutsideIsMissingWhenTheLastCheckGivesNoneOrOneForAnother(t *testing.T) {
	t.Parallel()
	p := byFact(t, "paths.outside")
	noFact := &workflowv1alpha1.CheckingOutput{VerifyPassed: &factsv1alpha1.VerifyPassed{Tree: "tree-1", GateVersion: "v1", Value: true}}
	log := []*cloudeventsv1.CloudEvent{added(t, 1, "plan-a")}
	for i := range 5 {
		log = append(log, checkingRequested(t, 2+i, "plan-a", fmt.Sprintf("inv-%d", i+1), "base"))
	}
	log = append(log,
		// tree-1: an earlier check gave a fact and the last gives none.
		result(t, 10, "inv-1", nil, outsideOutput("plan-a", "tree-1", "base", "Makefile")),
		result(t, 11, "inv-2", nil, noFact),
		// tree-2: the fact is for another plan.
		result(t, 12, "inv-3", nil, outsideOutput("plan-b", "tree-2", "base")),
		// tree-3: the fact is for another base tree.
		result(t, 13, "inv-4", nil, outsideOutput("plan-a", "tree-3", "other-base")),
		// tree-4: the fact is for another head tree.
		result(t, 14, "inv-5", nil, &workflowv1alpha1.CheckingOutput{
			VerifyPassed: &factsv1alpha1.VerifyPassed{Tree: "tree-4", GateVersion: "v1", Value: true},
			PathsOutside: &factsv1alpha1.PathsOutside{Plan: "plan-a", BaseTree: "base", HeadTree: "tree-1"},
		}),
	)
	for _, tree := range []string{"tree-1", "tree-2", "tree-3", "tree-4"} {
		if got := project(t, p, projections.Keys{Plan: "plan-a", HeadTree: tree}, log); got != nil {
			t.Errorf("paths.outside of %s = %v, want no fact", tree, got)
		}
	}
}

// Verifies: SCP-004
func TestPathsOutsideIsMissingWithNoBaseTreeInTheDocument(t *testing.T) {
	t.Parallel()
	log := []*cloudeventsv1.CloudEvent{
		added(t, 1, "plan-a"),
		checkingRequested(t, 2, "plan-a", "inv-1", ""),
		result(t, 3, "inv-1", nil, outsideOutput("plan-a", "tree-1", "")),
	}
	if got, _ := byFact(t, "paths.outside").Project(projections.Keys{Plan: "plan-a", HeadTree: "tree-1"}, log); got != nil {
		t.Errorf("paths.outside with no base tree = %v, want no fact", got)
	}
}
