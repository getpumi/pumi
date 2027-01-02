// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package main

import (
	"fmt"
	"slices"
	"testing"

	"google.golang.org/protobuf/encoding/protojson"

	"form31.dev/form31/api/events"
	controlplanev1alpha1 "form31.dev/form31/api/gen/form31/controlplane/v1alpha1"
	eventsv1alpha1 "form31.dev/form31/api/gen/form31/events/v1alpha1"
	factsv1alpha1 "form31.dev/form31/api/gen/form31/facts/v1alpha1"
	harnessv1alpha1 "form31.dev/form31/api/gen/form31/harness/v1alpha1"
	runnerv1alpha1 "form31.dev/form31/api/gen/form31/runner/v1alpha1"
	cloudeventsv1 "form31.dev/form31/api/gen/io/cloudevents/v1"
	"form31.dev/form31/internal/controlplane"
	"form31.dev/form31/internal/controlplane/embeddedlog"
)

// publicDefaultLevel loads the level of a clone whose lock, on the trunk,
// chooses the public set's profile default.
func publicDefaultLevel(t *testing.T) controlplane.Config {
	t.Helper()
	version, digest := publicPin(t)
	c := newLevelClone(t)
	c.write("form31.lock.txtpb", fmt.Sprintf("profile: \"default\"\nprofile_set: \"public\"\nsets { name: \"public\" version: %q digest: %q }\n", version, digest))
	c.commit()
	level, err := c.level()
	if err != nil {
		t.Fatal(err)
	}
	return level
}

// checkingRequest appends the request of a check of plan-a, plan-a/1, whose
// input has the tree tree-1 and the base tree tree-0, as the kernel does.
func (p *form31) checkingRequest() {
	p.t.Helper()
	data, err := events.InvocationRequested(casePlan, &runnerv1alpha1.Invocation{
		Invocation: casePlan + "/1", IdempotencyKey: casePlan + "/1", Role: harnessv1alpha1.Role_ROLE_GATE,
		Component:     &harnessv1alpha1.Component{Kind: harnessv1alpha1.Component_KIND_CHECK, Name: "checks", Version: "1"},
		Input:         &harnessv1alpha1.Input{Repo: "case", Tree: "tree-1", BaseTree: "tree-0", Task: "run-checks"},
		OutputMessage: "form31.workflow.v1alpha1.CheckingOutput",
	})
	if err != nil {
		p.t.Fatal(err)
	}
	e, err := events.New(data, events.Attributes{ID: "request-1", Source: "/kernel", Subject: casePlan, Tenant: embeddedlog.Tenant})
	if err != nil {
		p.t.Fatal(err)
	}
	if _, err := p.kernelClient.Append(p.t.Context(), &controlplanev1alpha1.AppendRequest{Events: []*cloudeventsv1.CloudEvent{e}}); err != nil {
		p.t.Fatal(err)
	}
}

// decide returns the kernel's decision of action for plan-a with the keys of
// its check's tree.
func (p *form31) decide(action string) *controlplanev1alpha1.DecideResponse {
	p.t.Helper()
	res, err := p.kernelClient.Decide(p.t.Context(), &controlplanev1alpha1.DecideRequest{
		Action: action, Plan: casePlan,
		Keys: &controlplanev1alpha1.FactKeys{BaseTree: "tree-0", HeadTree: "tree-1", HeadCommit: "commit-1", Invocation: casePlan + "/1"},
	})
	if err != nil {
		p.t.Fatalf("the decision of %s: %v", action, err)
	}
	return res
}

// checked adds plan-a and has a check of it, plan-a/1, claimed and reported
// as succeeded with the output and the usage.
func (p *form31) checked(output string, usage *eventsv1alpha1.InvocationResult_Usage) {
	p.t.Helper()
	addPlanA(p)
	p.checkingRequest()
	p.claim()
	p.report(&eventsv1alpha1.InvocationResult{Invocation: casePlan + "/1", Usage: usage, Output: output},
		eventsv1alpha1.InvocationFinished_OUTCOME_SUCCEEDED, p.claims[casePlan+"/1"].GetLeaseNumber())
}

// expectChecks fails the test unless the checks gate is allowed when allow is
// true, and denied otherwise, with the policy by among those that decided it,
// and the merge is allowed when mergeBy is core.merge and denied otherwise, by
// mergeBy among the policies when it is not empty, and not by
// invariant.approved-head when headDenies is false.
func (p *form31) expectChecks(allow bool, by, mergeBy string, headDenies bool) {
	p.t.Helper()
	checks := p.decide("checks")
	if allowed := checks.GetOutcome() == eventsv1alpha1.DecisionMade_OUTCOME_ALLOW; allowed != allow {
		p.t.Errorf("checks: outcome %v by %q, want allow %v", checks.GetOutcome(), checks.GetDeterminingPolicies(), allow)
	}
	if !slices.Contains(checks.GetDeterminingPolicies(), by) {
		p.t.Errorf("checks decided by %q, want %s among them", checks.GetDeterminingPolicies(), by)
	}
	merge := p.decide("merge")
	if allowed := merge.GetOutcome() == eventsv1alpha1.DecisionMade_OUTCOME_ALLOW; allowed != (mergeBy == "core.merge") {
		p.t.Errorf("merge: outcome %v by %q, want allow %v", merge.GetOutcome(), merge.GetDeterminingPolicies(), mergeBy == "core.merge")
	}
	if mergeBy != "" && !slices.Contains(merge.GetDeterminingPolicies(), mergeBy) {
		p.t.Errorf("merge decided by %q, want %s among them", merge.GetDeterminingPolicies(), mergeBy)
	}
	if denied := slices.Contains(merge.GetDeterminingPolicies(), "invariant.approved-head"); denied != headDenies {
		p.t.Errorf("merge decided by %q, want invariant.approved-head among them %v", merge.GetDeterminingPolicies(), headDenies)
	}
}

// headAt is what a read of the head state reports: the head's tree, and whether
// it is up to date.
type headAt struct {
	tree     string
	upToDate bool
}

// readHead writes a read of the head state of the commit commit-1 of plan-a,
// plan-a/2, which reports head, after the check plan-a/1: its request as the
// kernel's, and its claim and report as the runner's.
func (p *form31) readHead(head headAt) {
	p.t.Helper()
	data, err := events.InvocationRequested(casePlan, &runnerv1alpha1.Invocation{
		Invocation: casePlan + "/2", IdempotencyKey: casePlan + "/2", Role: harnessv1alpha1.Role_ROLE_AGENT,
		Component:     &harnessv1alpha1.Component{Kind: harnessv1alpha1.Component_KIND_EXTERNAL_ACTION, Name: "forge", Version: "1"},
		Input:         &harnessv1alpha1.Input{Repo: "case", Tree: "tree-1", Task: "read-head"},
		OutputMessage: "form31.facts.v1alpha1.HeadState",
		ForgeAction: &harnessv1alpha1.ForgeAction{
			Kind: harnessv1alpha1.ForgeAction_KIND_HEAD_STATE, HeadCommit: &harnessv1alpha1.Commit{Name: "commit-1"}, Trunk: "main",
		},
	})
	if err != nil {
		p.t.Fatal(err)
	}
	e, err := events.New(data, events.Attributes{ID: "request-2", Source: "/kernel", Subject: casePlan, Tenant: embeddedlog.Tenant})
	if err != nil {
		p.t.Fatal(err)
	}
	if _, err := p.kernelClient.Append(p.t.Context(), &controlplanev1alpha1.AppendRequest{Events: []*cloudeventsv1.CloudEvent{e}}); err != nil {
		p.t.Fatal(err)
	}
	p.claim()
	out, err := protojson.Marshal(&factsv1alpha1.HeadState{Change: "1", Value: &factsv1alpha1.HeadState_State{Commit: "commit-1", Tree: head.tree, UpToDate: head.upToDate}})
	if err != nil {
		p.t.Fatal(err)
	}
	p.report(&eventsv1alpha1.InvocationResult{Invocation: casePlan + "/2", Output: string(out)},
		eventsv1alpha1.InvocationFinished_OUTCOME_SUCCEEDED, p.claims[casePlan+"/2"].GetLeaseNumber())
}

// TestTheScopeGateHoldsAtTheLevelsAProjectRuns: at the level that a lock gives,
// which chooses the public set's profile default, a check's request and result
// in the log with paths.outside empty decide the scope gate allowed by
// gate.scope, and with Makefile in it denied; at the level of the repository's
// own .form31/form31.txtpb, the self-development level, which warns the scope gate,
// Makefile outside the plan passes by gate.warn with one warning.raised
// (plan-scope SCP-007).
//
// Verifies: SCP-007
func TestTheScopeGateHoldsAtTheLevelsAProjectRuns(t *testing.T) {
	t.Parallel()
	levels := []struct {
		name       string
		load       func(*testing.T) controlplane.Config
		warnsScope bool
	}{
		{"the public default profile", publicDefaultLevel, false},
		{"the repository's own file", ownLevel, true},
	}
	for _, l := range levels {
		t.Run(l.name, func(t *testing.T) {
			t.Parallel()
			level := l.load(t)
			t.Run("no path outside the plan", func(t *testing.T) {
				t.Parallel()
				expectScope(t, level, checksGoodOutput, true, "gate.scope", 0)
			})
			t.Run("Makefile outside the plan", func(t *testing.T) {
				t.Parallel()
				if l.warnsScope {
					expectScope(t, level, checksOutsideOutput, true, "gate.warn", 1)
				} else {
					expectScope(t, level, checksOutsideOutput, false, "", 0)
				}
			})
		})
	}
}

// expectScope fails the test unless the scope gate of plan-a, whose check
// reported output, is allowed when allow is true, and denied otherwise, at the
// level, by the policy by among those that decided it when it is not empty,
// with as many warnings in the log as warnings.
func expectScope(t *testing.T, level controlplane.Config, output string, allow bool, by string, warnings int) {
	t.Helper()
	p := newForm31(t, nil, caseSettings{}, nil, 0)
	p.level = &level
	p.startPlane()
	p.checked(output, underCaps)
	got := p.decide("scope")
	if allowed := got.GetOutcome() == eventsv1alpha1.DecisionMade_OUTCOME_ALLOW; allowed != allow {
		t.Fatalf("scope: outcome %v by %q, want allow %v", got.GetOutcome(), got.GetDeterminingPolicies(), allow)
	}
	if by != "" && !slices.Contains(got.GetDeterminingPolicies(), by) {
		t.Errorf("scope decided by %q, want %s among them", got.GetDeterminingPolicies(), by)
	}
	if n := p.warnings(); n != warnings {
		t.Errorf("the log has %d warnings, want %d", n, warnings)
	}
}

// TestTheBasicsHoldAtTheLevelsAProjectRuns: at the level that a lock gives,
// which chooses the public set's profile default, and at the level of the
// repository's own .form31/form31.txtpb, a check's request and result in the log
// decide the checks gate: it passes checks that found nothing, and is denied
// by the invariant for failing tests, for a protected path that changed and for
// usage over a hard cap. The merge is denied by the same invariant when the
// head is up to date at the plan's tree, and also when the checks passed and no
// read gave head.state. invariant.approved-head denies the merge of a stale head
// and of a head at another tree, and the core policy core.merge permits the
// merge of a head that is up to date at the plan's tree (basics-never-land
// BAS-010, approved-merge AMG-002).
//
// Verifies: BAS-010, AMG-002
func TestTheBasicsHoldAtTheLevelsAProjectRuns(t *testing.T) {
	t.Parallel()
	levels := map[string]func(*testing.T) controlplane.Config{
		"the public default profile": publicDefaultLevel,
		"the repository's own file":  ownLevel,
	}
	for name, load := range levels {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			level := load(t)
			upToDate := &headAt{"tree-1", true}
			over := &eventsv1alpha1.InvocationResult_Usage{
				Tokens: level.HardCaps.Tokens + 1, CostMicrodollars: 1, Seconds: 1,
			}
			for _, c := range []struct {
				name       string
				output     string
				usage      *eventsv1alpha1.InvocationResult_Usage
				head       *headAt
				allow      bool
				by         string
				mergeBy    string
				headDenies bool
			}{
				{"the checks passed, with no head.state", checksGoodOutput, underCaps, nil, true, "core.checks", "", false},
				{"the tests failed", checksFailOutput, underCaps, upToDate, false, "invariant.verify", "invariant.verify", false},
				{"a protected path changed", checksProtectedOutput, underCaps, upToDate, false, "invariant.protected-paths", "invariant.protected-paths", false},
				{"usage is over a hard cap", checksGoodOutput, over, upToDate, false, "invariant.caps", "invariant.caps", false},
				{"the head is stale", checksGoodOutput, underCaps, &headAt{"tree-1", false},
					true, "core.checks", "invariant.approved-head", true},
				{"the head is at another tree", checksGoodOutput, underCaps, &headAt{"tree-2", true},
					true, "core.checks", "invariant.approved-head", true},
				{"the head is up to date at the plan's tree", checksGoodOutput, underCaps, upToDate, true, "core.checks", "core.merge", false},
			} {
				t.Run(c.name, func(t *testing.T) {
					t.Parallel()
					p := newForm31(t, nil, caseSettings{}, nil, 0)
					p.level = &level
					p.startPlane()
					p.checked(c.output, c.usage)
					if c.head != nil {
						p.readHead(*c.head)
					}
					p.expectChecks(c.allow, c.by, c.mergeBy, c.headDenies)
				})
			}
		})
	}
}
