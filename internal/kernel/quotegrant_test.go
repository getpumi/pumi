// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Pumi Authors

package kernel

import (
	"slices"
	"strings"
	"testing"

	harnessv1alpha1 "getpumi.dev/pumi/api/gen/pumi/harness/v1alpha1"
)

// checkQuoteGrant fails the test unless the capabilities hold the commands of
// pumi-quote and the tool to run commands.
func checkQuoteGrant(t *testing.T, what string, caps *harnessv1alpha1.Capabilities) {
	t.Helper()
	for _, c := range []string{"pumi-quote index", "pumi-quote show"} {
		if !slices.Contains(caps.GetCommands(), c) {
			t.Errorf("the commands of %s are %q, want %q among them", what, caps.GetCommands(), c)
		}
	}
	if !slices.Contains(caps.GetTools(), harnessv1alpha1.Capabilities_TOOL_KIND_RUN_COMMANDS) {
		t.Errorf("the tools of %s are %v, want the tool to run commands", what, caps.GetTools())
	}
}

// Verifies: QIX-005
func TestAPlanReviewWithNoCommandsMayRunPumiQuote(t *testing.T) {
	t.Parallel()
	k, r := firstWorkflowKernel(t, Project{}, treeFiles{})
	withGrants(k)
	inv := k.states["plan-review"].GetInvoke()
	k.cfg.Grants[inv.GetModelRole()] = &harnessv1alpha1.Capabilities{Tools: []harnessv1alpha1.Capabilities_ToolKind{toolRead}}
	checkQuoteGrant(t, "plan review", documentOf(t, mustRequest(t, r, "plan-review", inv)).GetCapabilities())
}

// Verifies: QIX-005
func TestEveryJudgeOfTheFirstWorkflowMayRunPumiQuote(t *testing.T) {
	t.Parallel()
	k, r := firstWorkflowKernel(t, Project{}, treeFiles{})
	for _, name := range []string{"plan-review", "second-opinion", "comparing", "conformance-audit"} {
		inv := k.states[name].GetInvoke()
		checkQuoteGrant(t, name, documentOf(t, mustRequest(t, r, name, inv)).GetCapabilities())
	}
}

// Verifies: QIX-005
func TestTheSidesOfAnArbitrationMayRunPumiQuote(t *testing.T) {
	t.Parallel()
	d := newDispute(t, modelsOf(map[string]string{"z-other": sol}))
	d.disputeReview()
	outputs := map[string]string{"plan-review-advocating": caseText, "plan-review-challenging": challengeText}
	makers := map[string]string{"plan-review-advocating": opus, "plan-review-challenging": sol}
	for _, state := range []string{"plan-review-advocating", "plan-review-challenging", "plan-review-ruling"} {
		_, commands, _, _ := d.documentIn(state)
		if !slices.Contains(commands, "pumi-quote index") || !slices.Contains(commands, "pumi-quote show") {
			t.Errorf("the commands of %s are %q, want the commands of pumi-quote among them", state, commands)
		}
		if out, ok := outputs[state]; ok {
			d.c.policies = nil
			d.fire(d.finish(proved(out, makers[state])))
		}
	}
}

// Verifies: QIX-005
func TestARunThatIsNotAJudgeIsNotGrantedPumiQuote(t *testing.T) {
	t.Parallel()
	k, r := firstWorkflowKernel(t, Project{}, treeFiles{})
	withGrants(k)
	commands := documentOf(t, mustRequest(t, r, "planning", k.states["planning"].GetInvoke())).GetCapabilities().GetCommands()
	if slices.ContainsFunc(commands, func(c string) bool { return strings.HasPrefix(c, "pumi-quote") }) {
		t.Errorf("the planning run's commands %q hold pumi-quote", commands)
	}
}
