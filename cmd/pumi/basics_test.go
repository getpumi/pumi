// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Pumi Authors

package main

import (
	"fmt"
	"slices"
	"testing"

	"google.golang.org/protobuf/proto"

	"getpumi.dev/pumi/api/events"
	cloudeventsv1 "getpumi.dev/pumi/api/gen/io/cloudevents/v1"
	controlplanev1alpha1 "getpumi.dev/pumi/api/gen/pumi/controlplane/v1alpha1"
	eventsv1alpha1 "getpumi.dev/pumi/api/gen/pumi/events/v1alpha1"
	factsv1alpha1 "getpumi.dev/pumi/api/gen/pumi/facts/v1alpha1"
	harnessv1alpha1 "getpumi.dev/pumi/api/gen/pumi/harness/v1alpha1"
	runnerv1alpha1 "getpumi.dev/pumi/api/gen/pumi/runner/v1alpha1"
	"getpumi.dev/pumi/internal/controlplane"
	"getpumi.dev/pumi/internal/controlplane/embeddedlog"
	"getpumi.dev/pumi/internal/controlplane/projections"
)

// publicDefaultLevel loads the level of a clone whose lock, on the trunk,
// chooses the public set's profile default.
func publicDefaultLevel(t *testing.T) controlplane.Config {
	t.Helper()
	version, digest := publicPin(t)
	c := newLevelClone(t)
	c.write("pumi.lock.txtpb", fmt.Sprintf("profile: \"default\"\nprofile_set: \"public\"\nsets { name: \"public\" version: %q digest: %q }\n", version, digest))
	c.commit()
	level, err := c.level()
	if err != nil {
		t.Fatal(err)
	}
	return level
}

// ownLevel loads the level of the repository's own configuration file,
// .pumi/pumi.txtpb.
func ownLevel(t *testing.T) controlplane.Config {
	t.Helper()
	cfg, err := readConfig(ownConfig)
	if err != nil {
		t.Fatal(err)
	}
	level, err := cfg.plane(t.Context(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return level
}

// checkingRequest appends the request of a check of plan-a, plan-a/1, whose
// input has the tree tree-1 and the base tree tree-0, as the kernel does.
func (p *pumi) checkingRequest() {
	p.t.Helper()
	data, err := events.InvocationRequested(casePlan, &runnerv1alpha1.Invocation{
		Invocation: casePlan + "/1", IdempotencyKey: casePlan + "/1", Role: harnessv1alpha1.Role_ROLE_GATE,
		Component:     &harnessv1alpha1.Component{Kind: harnessv1alpha1.Component_KIND_CHECK, Name: "checks", Version: "1"},
		Input:         &harnessv1alpha1.Input{Repo: "case", Tree: "tree-1", BaseTree: "tree-0", Task: "run-checks"},
		OutputMessage: "pumi.workflow.v1alpha1.CheckingOutput",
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
func (p *pumi) decide(action string) *controlplanev1alpha1.DecideResponse {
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
func (p *pumi) checked(output string, usage *eventsv1alpha1.InvocationResult_Usage) {
	p.t.Helper()
	addPlanA(p)
	p.checkingRequest()
	p.claim()
	p.report(&eventsv1alpha1.InvocationResult{Invocation: casePlan + "/1", Usage: usage, Output: output},
		eventsv1alpha1.InvocationFinished_OUTCOME_SUCCEEDED, p.claims[casePlan+"/1"].GetLeaseNumber())
}

// expectChecks fails the test unless the checks gate is allowed when allow is
// true, and denied otherwise, with the policy by among those that decided it,
// and the merge is denied, by mergeBy among the policies when it is not
// empty, and not by invariant.approved-head when headDenies is false.
func (p *pumi) expectChecks(allow bool, by, mergeBy string, headDenies bool) {
	p.t.Helper()
	checks := p.decide("checks")
	if allowed := checks.GetOutcome() == eventsv1alpha1.DecisionMade_OUTCOME_ALLOW; allowed != allow {
		p.t.Errorf("checks: outcome %v by %q, want allow %v", checks.GetOutcome(), checks.GetDeterminingPolicies(), allow)
	}
	if !slices.Contains(checks.GetDeterminingPolicies(), by) {
		p.t.Errorf("checks decided by %q, want %s among them", checks.GetDeterminingPolicies(), by)
	}
	merge := p.decide("merge")
	if merge.GetOutcome() == eventsv1alpha1.DecisionMade_OUTCOME_ALLOW {
		p.t.Errorf("merge: allowed by %q, want a denial", merge.GetDeterminingPolicies())
	}
	if mergeBy != "" && !slices.Contains(merge.GetDeterminingPolicies(), mergeBy) {
		p.t.Errorf("merge decided by %q, want %s among them", merge.GetDeterminingPolicies(), mergeBy)
	}
	if denied := slices.Contains(merge.GetDeterminingPolicies(), "invariant.approved-head"); denied != headDenies {
		p.t.Errorf("merge decided by %q, want invariant.approved-head among them %v", merge.GetDeterminingPolicies(), headDenies)
	}
}

// headStateOf returns a projection that gives head.state as the head at the
// commit commit-1 with the tree tree, up to date or not, for a plan that the
// log holds, as E11's forge adapter will (decision 0379).
func headStateOf(tree string, upToDate bool) projections.Projection {
	head := &factsv1alpha1.HeadState{Change: "1", Value: &factsv1alpha1.HeadState_State{Commit: "commit-1", Tree: tree, UpToDate: upToDate}}
	return projections.Projection{
		Fact:  "head.state",
		Types: []string{events.TypePlanAdded},
		Project: func(_ projections.Keys, evs []*cloudeventsv1.CloudEvent) (proto.Message, error) {
			if len(evs) == 0 {
				return nil, nil
			}
			return head, nil
		},
	}
}

// TestTheScopeGateHoldsAtTheLevelsAProjectRuns: at the level that a lock gives,
// which chooses the public set's profile default, and at the level of the
// repository's own .pumi/pumi.txtpb, a check's request and result in the log
// with paths.outside empty decide the scope gate allowed by gate.scope, and
// with Makefile in it denied (plan-scope SCP-007).
//
// Verifies: SCP-007
func TestTheScopeGateHoldsAtTheLevelsAProjectRuns(t *testing.T) {
	levels := map[string]func(*testing.T) controlplane.Config{
		"the public default profile": publicDefaultLevel,
		"the repository's own file":  ownLevel,
	}
	for name, load := range levels {
		t.Run(name, func(t *testing.T) {
			level := load(t)
			if _, ok := level.Settings.MaxAttempts["scope"]; !ok {
				// A decision about a gate with no max_attempts denies, also for a
				// tree with no path outside (decision 0143), and .pumi/pumi.txtpb,
				// which only a person changes, gives the scope gate none.
				t.Skip("the level gives the scope gate no max_attempts, so every scope decision is denied")
			}
			for _, c := range []struct {
				name   string
				output string
				allow  bool
			}{
				{"no path outside the plan", checksGoodOutput, true},
				{"Makefile outside the plan", checksOutsideOutput, false},
			} {
				t.Run(c.name, func(t *testing.T) { expectScope(t, level, c.output, c.allow) })
			}
		})
	}
}

// expectScope fails the test unless the scope gate of plan-a, whose check
// reported output, is allowed, by gate.scope, when allow is true, and denied
// otherwise, at the level.
func expectScope(t *testing.T, level controlplane.Config, output string, allow bool) {
	t.Helper()
	p := newPumi(t, nil, caseSettings{}, nil, 0)
	p.level = &level
	p.startPlane()
	p.checked(output, underCaps)
	got := p.decide("scope")
	if allowed := got.GetOutcome() == eventsv1alpha1.DecisionMade_OUTCOME_ALLOW; allowed != allow {
		t.Fatalf("scope: outcome %v by %q, want allow %v", got.GetOutcome(), got.GetDeterminingPolicies(), allow)
	}
	if allow && !slices.Contains(got.GetDeterminingPolicies(), "gate.scope") {
		t.Errorf("scope decided by %q, want gate.scope among them", got.GetDeterminingPolicies())
	}
}

// TestTheBasicsHoldAtTheLevelsAProjectRuns: at the level that a lock gives,
// which chooses the public set's profile default, and at the level of the
// repository's own .pumi/pumi.txtpb, a check's request and result in the log
// decide the checks gate: it passes checks that found nothing, and is denied
// by the invariant for failing tests, for a protected path that changed and for
// usage over a hard cap. The merge is denied in each case, by the same
// invariant when head.state is up to date at the plan's tree, and also when the
// checks passed, because no projection gives head.state yet, so the fact of
// the head, stale or not, is missing. Given head.state, as E11's forge adapter
// will give it, invariant.approved-head denies the merge of a stale head and of
// a head at another tree, and does not deny a head that is up to date at the
// plan's tree (basics-never-land BAS-010, decision 0379).
//
// Verifies: BAS-010
func TestTheBasicsHoldAtTheLevelsAProjectRuns(t *testing.T) {
	levels := map[string]func(*testing.T) controlplane.Config{
		"the public default profile": publicDefaultLevel,
		"the repository's own file":  ownLevel,
	}
	for name, load := range levels {
		t.Run(name, func(t *testing.T) {
			level := load(t)
			upToDate := []projections.Projection{headStateOf("tree-1", true)}
			over := &eventsv1alpha1.InvocationResult_Usage{
				Tokens: level.HardCaps.Tokens + 1, CostMicrodollars: 1, Seconds: 1,
			}
			for _, c := range []struct {
				name       string
				output     string
				usage      *eventsv1alpha1.InvocationResult_Usage
				head       []projections.Projection
				allow      bool
				by         string
				mergeBy    string
				headDenies bool
			}{
				{"the checks passed, with no head.state", checksGoodOutput, underCaps, nil, true, "core.checks", "", false},
				{"the tests failed", checksFailOutput, underCaps, upToDate, false, "invariant.verify", "invariant.verify", false},
				{"a protected path changed", checksProtectedOutput, underCaps, upToDate, false, "invariant.protected-paths", "invariant.protected-paths", false},
				{"usage is over a hard cap", checksGoodOutput, over, upToDate, false, "invariant.caps", "invariant.caps", false},
				{"the head is stale", checksGoodOutput, underCaps, []projections.Projection{headStateOf("tree-1", false)},
					true, "core.checks", "invariant.approved-head", true},
				{"the head is at another tree", checksGoodOutput, underCaps, []projections.Projection{headStateOf("tree-2", true)},
					true, "core.checks", "invariant.approved-head", true},
				{"the head is up to date at the plan's tree", checksGoodOutput, underCaps, upToDate, true, "core.checks", "", false},
			} {
				t.Run(c.name, func(t *testing.T) {
					p := newPumi(t, nil, caseSettings{}, nil, 0)
					withHead := level
					withHead.ExtraProjections = c.head
					p.level = &withHead
					p.startPlane()
					p.checked(c.output, c.usage)
					p.expectChecks(c.allow, c.by, c.mergeBy, c.headDenies)
				})
			}
		})
	}
}
