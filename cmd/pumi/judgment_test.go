// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Pumi Authors

package main

import (
	"maps"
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
	"getpumi.dev/pumi/internal/controlplane/projections"
)

// judgedRun appends, as the kernel does, the transition of plan-a into the
// state of the gate, when the gate is not empty, and the request of the
// invocation inv, a run in the role role whose output message is message, on
// the input tree tree-1, then claims it and reports it succeeded with output.
func (p *pumi) judgedRun(gate, inv, message string, role harnessv1alpha1.Role, output string) {
	p.t.Helper()
	var evs []*cloudeventsv1.CloudEvent
	if gate != "" {
		tf, err := events.New(&eventsv1alpha1.TransitionFired{Plan: casePlan, FromState: "from", ToState: "to", Trigger: "result", Gate: gate},
			events.Attributes{ID: "entered-" + inv, Source: "/kernel", Subject: casePlan, Tenant: embeddedlog.Tenant})
		if err != nil {
			p.t.Fatal(err)
		}
		evs = append(evs, tf)
	}
	data, err := events.InvocationRequested(casePlan, &runnerv1alpha1.Invocation{
		Invocation: inv, IdempotencyKey: inv, Role: role,
		Component:     &harnessv1alpha1.Component{Kind: harnessv1alpha1.Component_KIND_AGENT_RUN, Name: "agent", Version: "1"},
		Input:         &harnessv1alpha1.Input{Repo: "case", Tree: "tree-1", BaseTree: "tree-0"},
		OutputMessage: message,
	})
	if err != nil {
		p.t.Fatal(err)
	}
	req, err := events.New(data, events.Attributes{ID: "request-" + inv, Source: "/kernel", Subject: casePlan, Tenant: embeddedlog.Tenant})
	if err != nil {
		p.t.Fatal(err)
	}
	evs = append(evs, req)
	if _, err := p.kernelClient.Append(p.t.Context(), &controlplanev1alpha1.AppendRequest{Events: evs}); err != nil {
		p.t.Fatal(err)
	}
	p.claim()
	p.report(&eventsv1alpha1.InvocationResult{Invocation: inv, Usage: underCaps, Output: output},
		eventsv1alpha1.InvocationFinished_OUTCOME_SUCCEEDED, p.claims[inv].GetLeaseNumber())
}

// ownJudgmentLevel loads the level of the repository's own configuration file,
// .pumi/pumi.txtpb, as it stands. A decision about a gate with no maxAttempts
// is denied (decision 0143), and the file gives none for the conformance and
// ambiguity gates, which its spec-only workflow never reaches, so the level
// gets one attempt for each of them unless the file gives them. A person adds
// them to the file, which no change of a plan may touch (task 10.2 of the
// change check-by-another-model).
func ownJudgmentLevel(t *testing.T) controlplane.Config {
	t.Helper()
	level := ownLevel(t)
	attempts := maps.Clone(level.Settings.MaxAttempts)
	for _, gate := range []string{"conformance", "ambiguity"} {
		if _, ok := attempts[gate]; !ok {
			attempts[gate] = 1
		}
	}
	level.Settings.MaxAttempts = attempts
	return level
}

// decideOn returns the kernel's decision of action for plan-a with the
// invocation inv as the plan's last, on the head tree tree-1.
func (p *pumi) decideOn(action, inv string) *controlplanev1alpha1.DecideResponse {
	p.t.Helper()
	res, err := p.kernelClient.Decide(p.t.Context(), &controlplanev1alpha1.DecideRequest{
		Action: action, Plan: casePlan,
		Keys: &controlplanev1alpha1.FactKeys{BaseTree: "tree-0", HeadTree: "tree-1", Invocation: inv},
	})
	if err != nil {
		p.t.Fatalf("the decision of %s: %v", action, err)
	}
	return res
}

// expectDecision fails the test unless the decision res is allow, and, when
// by is not empty, is determined by the policy by.
func expectDecision(t *testing.T, what string, res *controlplanev1alpha1.DecideResponse, allow bool, by string) {
	t.Helper()
	if allowed := res.GetOutcome() == eventsv1alpha1.DecisionMade_OUTCOME_ALLOW; allowed != allow {
		t.Errorf("%s: outcome %v by %q, want allow %v", what, res.GetOutcome(), res.GetDeterminingPolicies(), allow)
	}
	if by != "" && !slices.Contains(res.GetDeterminingPolicies(), by) {
		t.Errorf("%s decided by %q, want %s among them", what, res.GetDeterminingPolicies(), by)
	}
}

// TestTheJudgmentGatesHoldAtTheLevelsAProjectRuns: at the level that a lock
// gives, which chooses the public set's profile default, and at the level of
// the repository's own .pumi/pumi.txtpb, the conformance gate passes an audit
// that passes the tree and is denied for one that fails it or gives no
// verdict; the retry after a failing audit is allowed at the default level,
// whose conformance gate has 2 attempts, and denied at the own level, whose
// settings give the gate none; the retry after an audit with no verdict is
// denied at both; the ambiguity gate passes a second opinion that agrees and is
// denied for one that does not; and the checks gate is denied for the check
// result of an implementation that changes nothing (model-judgment JDG-012,
// with JDG-002, JDG-006 and JDG-011).
//
// Verifies: JDG-012
func TestTheJudgmentGatesHoldAtTheLevelsAProjectRuns(t *testing.T) {
	levels := map[string]struct {
		load       func(*testing.T) controlplane.Config
		retryAfter bool
	}{
		"the public default profile": {publicDefaultLevel, true},
		"the repository's own file":  {ownJudgmentLevel, false},
	}
	for name, l := range levels {
		t.Run(name, func(t *testing.T) {
			level := l.load(t)
			audit := func(t *testing.T, output string) *pumi {
				t.Helper()
				p := newPumi(t, nil, caseSettings{}, nil, 0)
				p.level = &level
				p.startPlane()
				addPlanA(p)
				p.judgedRun("conformance", casePlan+"/1", "pumi.events.v1alpha1.VerdictRecorded", harnessv1alpha1.Role_ROLE_GATE, output)
				return p
			}
			for _, c := range []struct {
				name       string
				output     string
				gate       bool
				retryLevel bool
			}{
				{"the audit passes the tree", auditOKOutput, true, false},
				{"the audit fails the tree", auditFailOutput, false, l.retryAfter},
				{"the audit gives no verdict", auditNoVerdict, false, false},
			} {
				t.Run(c.name, func(t *testing.T) {
					p := audit(t, c.output)
					by := ""
					if c.gate {
						by = "gate.conformance"
					}
					expectDecision(t, "the conformance gate", p.decideOn("conformance", casePlan+"/1"), c.gate, by)
					retry := p.decideOn("retry", casePlan+"/1")
					expectDecision(t, "the retry", retry, c.retryLevel, "")
					if c.name == "the audit gives no verdict" && !slices.Contains(retry.GetDeterminingPolicies(), "gate.conformance.retry") {
						t.Errorf("the retry decided by %q, want gate.conformance.retry among them", retry.GetDeterminingPolicies())
					}
				})
			}
			opinion := func(t *testing.T, output string) *pumi {
				t.Helper()
				p := newPumi(t, nil, caseSettings{}, nil, 0)
				p.level = &level
				p.startPlane()
				addPlanA(p)
				p.judgedRun("", casePlan+"/1", "pumi.workflow.v1alpha1.PlanningOutput", harnessv1alpha1.Role_ROLE_AGENT, planningOutputAQuestion)
				p.judgedRun("ambiguity", casePlan+"/2", "pumi.workflow.v1alpha1.SecondOpinion", harnessv1alpha1.Role_ROLE_AGENT, output)
				return p
			}
			t.Run("the second opinion agrees", func(t *testing.T) {
				p := opinion(t, opinionAgrees)
				expectDecision(t, "the ambiguity gate", p.decideOn("ambiguity", casePlan+"/2"), true, "gate.ambiguity")
			})
			t.Run("the second opinion disagrees", func(t *testing.T) {
				p := opinion(t, opinionDisagrees)
				expectDecision(t, "the ambiguity gate", p.decideOn("ambiguity", casePlan+"/2"), false, "")
			})
			t.Run("the implementation changes nothing", func(t *testing.T) {
				p := newPumi(t, nil, caseSettings{}, nil, 0)
				withHead := level
				withHead.ExtraProjections = []projections.Projection{headStateOf("tree-1", true)}
				p.level = &withHead
				p.startPlane()
				p.checked(checksNothingOutput, underCaps)
				p.expectChecks(false, "invariant.verify", "invariant.verify", false)
			})
		})
	}
}
