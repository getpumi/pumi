// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Pumi Authors

package main

import (
	"fmt"
	"slices"
	"testing"

	"getpumi.dev/pumi/api/events"
	cloudeventsv1 "getpumi.dev/pumi/api/gen/io/cloudevents/v1"
	controlplanev1alpha1 "getpumi.dev/pumi/api/gen/pumi/controlplane/v1alpha1"
	eventsv1alpha1 "getpumi.dev/pumi/api/gen/pumi/events/v1alpha1"
	harnessv1alpha1 "getpumi.dev/pumi/api/gen/pumi/harness/v1alpha1"
	runnerv1alpha1 "getpumi.dev/pumi/api/gen/pumi/runner/v1alpha1"
	"getpumi.dev/pumi/internal/controlplane"
	"getpumi.dev/pumi/internal/controlplane/embeddedlog"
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
// and the merge is denied.
func (p *pumi) expectChecks(allow bool, by string) {
	p.t.Helper()
	checks := p.decide("checks")
	if allowed := checks.GetOutcome() == eventsv1alpha1.DecisionMade_OUTCOME_ALLOW; allowed != allow {
		p.t.Errorf("checks: outcome %v by %q, want allow %v", checks.GetOutcome(), checks.GetDeterminingPolicies(), allow)
	}
	if !slices.Contains(checks.GetDeterminingPolicies(), by) {
		p.t.Errorf("checks decided by %q, want %s among them", checks.GetDeterminingPolicies(), by)
	}
	if merge := p.decide("merge"); merge.GetOutcome() == eventsv1alpha1.DecisionMade_OUTCOME_ALLOW {
		p.t.Errorf("merge: allowed by %q, want a denial", merge.GetDeterminingPolicies())
	}
}

// TestTheBasicsHoldAtTheLevelsAProjectRuns: at the level that a lock gives,
// which chooses the public set's profile default, and at the level of the
// repository's own .pumi/pumi.txtpb, a check's request and result in the log
// decide the checks gate: it passes checks that found nothing, and is denied
// by the invariant for failing tests, for a protected path that changed and for
// usage over a hard cap. The merge is denied in each case, and also when the
// checks passed, because no projection gives head.state yet, so the fact of
// the head, stale or not, is missing (basics-never-land BAS-010).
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
			over := &eventsv1alpha1.InvocationResult_Usage{
				Tokens: level.HardCaps.Tokens + 1, CostMicrodollars: 1, Seconds: 1,
			}
			for _, c := range []struct {
				name   string
				output string
				usage  *eventsv1alpha1.InvocationResult_Usage
				allow  bool
				by     string
			}{
				{"the checks passed", checksGoodOutput, underCaps, true, "core.checks"},
				{"the tests failed", checksFailOutput, underCaps, false, "invariant.verify"},
				{"a protected path changed", checksProtectedOutput, underCaps, false, "invariant.protected-paths"},
				{"usage is over a hard cap", checksGoodOutput, over, false, "invariant.caps"},
			} {
				t.Run(c.name, func(t *testing.T) {
					p := newPumi(t, nil, caseSettings{}, nil, 0)
					p.level = &level
					p.startPlane()
					p.checked(c.output, c.usage)
					p.expectChecks(c.allow, c.by)
				})
			}
		})
	}
}
