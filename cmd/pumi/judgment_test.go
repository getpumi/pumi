// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Pumi Authors

package main

import (
	"fmt"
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
	"getpumi.dev/pumi/internal/kernel/firstworkflow"
)

// judgedRun appends, as the kernel does, the transition of plan-a into the
// state of the gate, when the gate is not empty, and the request of the
// invocation inv, a run in the role role whose output message is message, on
// the input tree tree-1, then claims it and reports it succeeded with output,
// as a run of a model of the maker, or of none when maker is empty.
func (p *pumi) judgedRun(gate, inv, message string, role harnessv1alpha1.Role, maker, output string) {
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
	p.report(&eventsv1alpha1.InvocationResult{Invocation: inv, Usage: underCaps, Output: output, Maker: maker, EvidenceCheck: &eventsv1alpha1.InvocationResult_EvidenceCheck{}},
		eventsv1alpha1.InvocationFinished_OUTCOME_SUCCEEDED, p.claims[inv].GetLeaseNumber())
}

// decideOn returns the kernel's decision of action for plan-a with its second
// invocation, plan-a/2, as the plan's last, on the head tree tree-1.
func (p *pumi) decideOn(action string) *controlplanev1alpha1.DecideResponse {
	p.t.Helper()
	return p.decideOnInvocation(action, casePlan+"/2")
}

// decideOnInvocation returns the kernel's decision of action for plan-a with the
// invocation inv as the plan's last, on the head tree tree-1.
func (p *pumi) decideOnInvocation(action, inv string) *controlplanev1alpha1.DecideResponse {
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
// that passes the tree; for one that fails it or gives no verdict it is denied
// at the default level, and passes by gate.warn with a warning at the
// self-development level, which warns the conformance gate; the retry after a
// failing audit is allowed and the retry after an audit with no verdict is
// denied at both; the ambiguity gate passes a second opinion that agrees and is
// denied for one that does not; and the checks gate is denied for the check
// result of an implementation that changes nothing (model-judgment JDG-012,
// with JDG-002, JDG-006 and JDG-011).
//
// Verifies: JDG-012
func TestTheJudgmentGatesHoldAtTheLevelsAProjectRuns(t *testing.T) {
	levels := []struct {
		name             string
		load             func(*testing.T) controlplane.Config
		warnsConformance bool
	}{
		{"the public default profile", publicDefaultLevel, false},
		{"the repository's own file", ownLevel, true},
	}
	for _, l := range levels {
		t.Run(l.name, func(t *testing.T) {
			level := l.load(t)
			audit := func(t *testing.T, output string) *pumi {
				t.Helper()
				p := newPumi(t, nil, caseSettings{}, nil, 0)
				p.level = &level
				p.startPlane()
				addPlanA(p)
				// The audit is from another maker than the implementing run, so the
				// default level, which warns on a verdict from the same maker, passes
				// it with no warning (judge-from-another-maker MKR-009).
				p.judgedRun("", casePlan+"/1", "pumi.workflow.v1alpha1.ImplementationOutput", harnessv1alpha1.Role_ROLE_AGENT, "Anthropic", `{"summary":"Done."}`)
				p.judgedRun("conformance", casePlan+"/2", "pumi.events.v1alpha1.VerdictRecorded", harnessv1alpha1.Role_ROLE_GATE, "OpenAI", output)
				return p
			}
			for _, c := range []struct {
				name   string
				output string
				gate   bool
				// retry is whether the retry is allowed, and retryBy a policy
				// that must be among those that decided it, when not empty.
				retry   bool
				retryBy string
			}{
				{name: "the audit passes the tree", output: auditOKOutput, gate: true},
				{name: "the audit fails the tree", output: auditFailOutput, retry: true},
				{name: "the audit gives no verdict", output: auditNoVerdict, retryBy: "gate.conformance.retry"},
			} {
				t.Run(c.name, func(t *testing.T) {
					p := audit(t, c.output)
					allow, by, warnings := c.gate, "", 0
					switch {
					case c.gate:
						by = "gate.conformance"
					case l.warnsConformance:
						allow, by, warnings = true, "gate.warn", 1
					}
					expectDecision(t, "the conformance gate", p.decideOn("conformance"), allow, by)
					if n := p.warnings(); n != warnings {
						t.Errorf("the log has %d warnings, want %d", n, warnings)
					}
					expectDecision(t, "the retry", p.decideOn("retry"), c.retry, c.retryBy)
				})
			}
			comparison := func(t *testing.T, answer, output string) *pumi {
				t.Helper()
				p := newPumi(t, nil, caseSettings{}, nil, 0)
				p.level = &level
				p.startPlane()
				addPlanA(p)
				p.judgedRun("", casePlan+"/1", "pumi.workflow.v1alpha1.PlanningOutput", harnessv1alpha1.Role_ROLE_AGENT, "Anthropic", planningOutputAQuestion)
				p.judgedRun("", casePlan+"/2", "pumi.workflow.v1alpha1.SecondOpinion", harnessv1alpha1.Role_ROLE_AGENT, "OpenAI", answer)
				p.judgedRun("ambiguity", casePlan+"/3", "pumi.workflow.v1alpha1.AnswerComparison", harnessv1alpha1.Role_ROLE_GATE, "OpenAI", output)
				return p
			}
			t.Run("the compare run reports that the answers agree", func(t *testing.T) {
				p := comparison(t, opinionSameAnswer, compareAgrees)
				expectDecision(t, "the ambiguity gate", p.decideOnInvocation("ambiguity", casePlan+"/3"), true, "gate.ambiguity")
			})
			t.Run("the compare run reports that the answers differ", func(t *testing.T) {
				p := comparison(t, opinionOtherAnswer, compareDiffers)
				expectDecision(t, "the ambiguity gate", p.decideOnInvocation("ambiguity", casePlan+"/3"), false, "")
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

// TestARoundOfJudgesAtTheLevelsAProjectRuns: at the level that a lock gives,
// which chooses the public set's profile default, and at the level of the
// repository's own .pumi/pumi.txtpb, the kernel requests one plan review and
// decides the planReview gate on its result, with the reviewers setting as the
// level gives it; and when the level's planReview gate has 2 reviewers, as a
// profile may give it, the kernel requests a second review on the same tree
// before it decides (model-judgment JDG-012, with JDG-008).
//
// Verifies: JDG-012, JDG-008
func TestARoundOfJudgesAtTheLevelsAProjectRuns(t *testing.T) {
	levels := map[string]func(*testing.T) controlplane.Config{
		"the public default profile": publicDefaultLevel,
		"the repository's own file":  ownLevel,
	}
	for name, load := range levels {
		t.Run(name+", the planReview reviewers as the level sets them", func(t *testing.T) {
			roundAtLevel(t, load(t))
		})
		t.Run(name+", 2 planReview reviewers", func(t *testing.T) {
			level := load(t)
			level.Settings.Reviewers = maps.Clone(level.Settings.Reviewers)
			if level.Settings.Reviewers == nil {
				level.Settings.Reviewers = map[string]int64{}
			}
			level.Settings.Reviewers["planReview"] = 2
			roundAtLevel(t, level)
		})
	}
}

// roundAtLevel runs plan-a on the first workflow at the level through
// planning and the spec gate, passes each plan review that the kernel
// requests, and fails the test unless the kernel requests as many reviews on
// tree-1 as the level's planReview reviewers, at least one, and then
// implementing.
func roundAtLevel(t *testing.T, level controlplane.Config) {
	t.Helper()
	wf, err := firstworkflow.Load()
	if err != nil {
		t.Fatal(err)
	}
	want := max(level.Settings.Reviewers["planReview"], 1)
	p := newPumi(t, wf, caseSettings{}, nil, 0)
	p.level = &level
	p.startPlane()
	p.startKernel()
	p.waitIdle()
	p.doSteps(throughPlanning(planningOutputAChange)...)
	p.doSteps(reportOutputOf(casePlan+"/3", plannedSpecValid, ""), claimStep)
	// The reviews of the round are plan-a/4 and on; the run after them is
	// implementing.
	for i := range want {
		inv := fmt.Sprintf("%s/%d", casePlan, 4+i)
		doc := p.claims[inv].GetInvocation()
		if doc.GetOutputMessage() != "pumi.workflow.v1alpha1.PlanReviewOutput" || doc.GetInput().GetTree() != "tree-1" {
			t.Fatalf("%s has the output message %q and the tree %q, want review %d of %d on tree-1",
				inv, doc.GetOutputMessage(), doc.GetInput().GetTree(), i+1, want)
		}
		p.doSteps(reportJudgeOf(inv, reviewAgrees), claimStep)
	}
	next := fmt.Sprintf("%s/%d", casePlan, 4+want)
	if got := p.claims[next].GetInvocation().GetModelRole(); got != "implementer" {
		t.Errorf("after %d reviews the kernel requested %s of the model role %q, want implementing", want, next, got)
	}
}
