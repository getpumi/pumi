// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package kernel

import (
	"slices"
	"strings"
	"testing"

	harnessv1alpha1 "form31.dev/form31/api/gen/form31/harness/v1alpha1"
)

// checkQuoteGrant fails the test unless the capabilities hold the commands of
// form31-quote and the tool to run commands.
func checkQuoteGrant(t *testing.T, what string, caps *harnessv1alpha1.Capabilities) {
	t.Helper()
	for _, c := range []string{"form31-quote index", "form31-quote show"} {
		if !slices.Contains(caps.GetCommands(), c) {
			t.Errorf("the commands of %s are %q, want %q among them", what, caps.GetCommands(), c)
		}
	}
	if !slices.Contains(caps.GetTools(), harnessv1alpha1.Capabilities_TOOL_KIND_RUN_COMMANDS) {
		t.Errorf("the tools of %s are %v, want the tool to run commands", what, caps.GetTools())
	}
}

// Verifies: QIX-005
func TestAPlanReviewWithNoCommandsMayRunForm31Quote(t *testing.T) {
	t.Parallel()
	k, r := firstWorkflowKernel(t, Project{}, treeFiles{})
	withGrants(k)
	inv := k.states["plan-review"].GetInvoke()
	k.cfg.Grants[inv.GetModelRole()] = &harnessv1alpha1.Capabilities{Tools: []harnessv1alpha1.Capabilities_ToolKind{toolRead}}
	checkQuoteGrant(t, "plan review", documentOf(t, mustRequest(t, r, "plan-review", inv)).GetCapabilities())
}

// Verifies: QIX-005
func TestEveryJudgeOfTheFirstWorkflowMayRunForm31Quote(t *testing.T) {
	t.Parallel()
	k, r := firstWorkflowKernel(t, Project{}, treeFiles{})
	for _, name := range []string{"plan-review", "second-opinion", "comparing", "conformance-audit"} {
		inv := k.states[name].GetInvoke()
		checkQuoteGrant(t, name, documentOf(t, mustRequest(t, r, name, inv)).GetCapabilities())
	}
}

// Verifies: QIX-005
func TestTheSidesOfAnArbitrationMayRunForm31Quote(t *testing.T) {
	t.Parallel()
	d := newDispute(t, modelsOf(map[string]string{"z-other": sol}))
	d.disputeReview()
	outputs := map[string]string{"plan-review-advocating": caseText, "plan-review-challenging": challengeText}
	makers := map[string]string{"plan-review-advocating": opus, "plan-review-challenging": sol}
	for _, state := range []string{"plan-review-advocating", "plan-review-challenging", "plan-review-ruling"} {
		_, commands, _, _ := d.documentIn(state)
		if !slices.Contains(commands, "form31-quote index") || !slices.Contains(commands, "form31-quote show") {
			t.Errorf("the commands of %s are %q, want the commands of form31-quote among them", state, commands)
		}
		if out, ok := outputs[state]; ok {
			d.c.policies = nil
			d.fire(d.finish(proved(out, makers[state])))
		}
	}
}

// Verifies: QIX-005
func TestARunThatIsNotAJudgeIsNotGrantedForm31Quote(t *testing.T) {
	t.Parallel()
	k, r := firstWorkflowKernel(t, Project{}, treeFiles{})
	withGrants(k)
	commands := documentOf(t, mustRequest(t, r, "planning", k.states["planning"].GetInvoke())).GetCapabilities().GetCommands()
	if slices.ContainsFunc(commands, func(c string) bool { return strings.HasPrefix(c, "form31-quote") }) {
		t.Errorf("the planning run's commands %q hold form31-quote", commands)
	}
}
