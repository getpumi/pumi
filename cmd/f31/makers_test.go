// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package main

import (
	"maps"
	"slices"
	"testing"

	configv1alpha1 "form31.dev/form31/api/gen/form31/config/v1alpha1"
	eventsv1alpha1 "form31.dev/form31/api/gen/form31/events/v1alpha1"
	harnessv1alpha1 "form31.dev/form31/api/gen/form31/harness/v1alpha1"
	"form31.dev/form31/internal/controlplane"
	"form31.dev/form31/internal/kernel"
)

// makerJudge is a gate that judges the work of an earlier run: the work's run,
// whose output message and output are given, and the judge's run.
type makerJudge struct {
	gate, policy              string
	workMessage, workOutput   string
	judgeMessage, judgeOutput string
	judgeRole                 harnessv1alpha1.Role
	// opinion is the output of the second opinion that the judge, the compare
	// run, follows, when the judged maker is the second opinion's; empty for a
	// judge that follows the work directly.
	opinion string
}

// makerJudges are the gates that the maker requirement holds for: plan review
// of a planning run, the conformance audit of an implementing run, and the
// ambiguity gate's second opinion on a planning run.
var makerJudges = []makerJudge{
	{
		gate: "planReview", policy: "gate.planReview",
		workMessage: "form31.workflow.v1alpha1.PlanningOutput", workOutput: planningOutputNoChange,
		judgeMessage: "form31.workflow.v1alpha1.PlanReviewOutput", judgeRole: harnessv1alpha1.Role_ROLE_GATE, judgeOutput: reviewNoAgreement,
	},
	{
		gate: "conformance", policy: "gate.conformance",
		workMessage: "form31.workflow.v1alpha1.ImplementationOutput", workOutput: `{"summary":"Done."}`,
		judgeMessage: "form31.events.v1alpha1.VerdictRecorded", judgeRole: harnessv1alpha1.Role_ROLE_GATE, judgeOutput: auditOKOutput,
	},
	{
		gate: "ambiguity", policy: "gate.ambiguity",
		workMessage: "form31.workflow.v1alpha1.PlanningOutput", workOutput: planningOutputAQuestion,
		judgeMessage: "form31.workflow.v1alpha1.AnswerComparison", judgeRole: harnessv1alpha1.Role_ROLE_GATE, judgeOutput: compareAgrees,
		opinion: opinionSameAnswer,
	},
}

// decidedBy runs the judge's work as a run of the maker Anthropic and the
// judge as a run of the maker judgeMaker at the level, decides the judge's gate
// and fails the test unless it is allowed by the gate's policy, or by its
// same-maker policy when warned, and the log has the warning when warned.
func (j makerJudge) decidedBy(t *testing.T, level controlplane.Config, judgeMaker string, warned bool) {
	t.Helper()
	p := newForm31(t, nil, caseSettings{}, nil, 0)
	p.level = &level
	p.startPlane()
	addPlanA(p)
	p.judgedRun("", casePlan+"/1", j.workMessage, harnessv1alpha1.Role_ROLE_AGENT, "Anthropic", j.workOutput)
	last := casePlan + "/2"
	if j.opinion != "" {
		// The second opinion is the run whose maker the gate compares with the
		// work's; the compare run after it decides the gate (blind-second-opinion
		// BSO-003).
		p.judgedRun("", last, "form31.workflow.v1alpha1.SecondOpinion", harnessv1alpha1.Role_ROLE_AGENT, judgeMaker, j.opinion)
		last = casePlan + "/3"
	}
	p.judgedRun(j.gate, last, j.judgeMessage, j.judgeRole, judgeMaker, j.judgeOutput)
	got := p.decideOnInvocation(j.gate, last)
	want, warnings := []string{j.policy}, 0
	if warned {
		want, warnings = []string{j.policy + ".sameMaker"}, 1
	}
	// A level that warns the gate has gate.warn among the policies that
	// allow, as it holds whatever the work is.
	if level.Settings.Responses[j.gate] == "warn" {
		want = append(want, "gate.warn")
	}
	slices.Sort(want)
	if got.GetOutcome() != eventsv1alpha1.DecisionMade_OUTCOME_ALLOW || !slices.Equal(got.GetDeterminingPolicies(), want) {
		t.Errorf("the %s gate: outcome %v by %q, want an allow by %q", j.gate, got.GetOutcome(), got.GetDeterminingPolicies(), want)
	}
	if n := p.warnings(); n != warnings {
		t.Errorf("the log has %d warnings, want %d", n, warnings)
	}
}

// TestTheMakerRequirementHoldsAtTheLevelsAProjectRuns: at the level that a
// lock gives, which chooses the public set's profile default, and at the level
// of the repository's own .form31/form31.txtpb, the self-development level, which
// warns on a judge of the work's maker as the default level does, a plan
// review, an audit and a second opinion from the same maker as the work pass
// their gates with a warning, and one from another maker with none
// (judge-from-another-maker MKR-009, with MKR-008).
//
// Verifies: MKR-009
func TestTheMakerRequirementHoldsAtTheLevelsAProjectRuns(t *testing.T) {
	t.Parallel()
	levels := []struct {
		name  string
		load  func(*testing.T) controlplane.Config
		warns bool
	}{
		{"the public default profile", publicDefaultLevel, true},
		{"the repository's own file", ownLevel, true},
	}
	for _, l := range levels {
		for _, j := range makerJudges {
			t.Run(l.name+", the "+j.gate+" gate, a judge of the work's maker", func(t *testing.T) {
				t.Parallel()
				j.decidedBy(t, l.load(t), "Anthropic", l.warns)
			})
			t.Run(l.name+", the "+j.gate+" gate, a judge of another maker", func(t *testing.T) {
				t.Parallel()
				j.decidedBy(t, l.load(t), "OpenAI", false)
			})
		}
	}
}

// TestTheKernelGetsTheModelAndMakerOfEachRole: f31 run gives the kernel the
// model of each model role of the configuration and its maker, from which it
// chooses the challenger's and the arbitrator's model roles.
//
// Verifies: ARB-006
func TestTheKernelGetsTheModelAndMakerOfEachRole(t *testing.T) {
	t.Parallel()
	cfg := &config{file: &configv1alpha1.Config{Models: &configv1alpha1.Models{Roles: map[string]*configv1alpha1.Role{
		"arbitrator": {Adapter: "claude-code", Model: "claude-opus-5-5"},
		"z-other":    {Adapter: "codex", Model: "gpt-6.2-sol"},
	}}}}
	want := map[string]kernel.Model{
		"arbitrator": {Model: "claude-opus-5-5", Maker: "Anthropic"},
		"z-other":    {Model: "gpt-6.2-sol", Maker: "OpenAI"},
	}
	if got := kernelModels(cfg); !maps.Equal(got, want) {
		t.Errorf("kernelModels = %v, want %v", got, want)
	}
}

// TestTheKernelGetsTheLevelsSettings: f31 run gives the kernel the settings of
// the level that the control plane read, among them whether the second
// opinion's task shows the planning agent's answers.
//
// Verifies: BSO-002, BSO-007
func TestTheKernelGetsTheLevelsSettings(t *testing.T) {
	t.Parallel()
	cfg := &config{file: &configv1alpha1.Config{}}
	for _, shown := range []bool{true, false} {
		plane := controlplane.Config{Settings: controlplane.Settings{AnswersShown: shown, Parallelism: 3}}
		got := kernelConfig(cfg, plane)
		if got.AnswersShown != shown {
			t.Errorf("with a level whose AnswersShown is %v, the kernel's AnswersShown is %v", shown, got.AnswersShown)
		}
		if got.Parallelism != 3 {
			t.Errorf("the kernel's Parallelism is %d, want 3", got.Parallelism)
		}
	}
}
