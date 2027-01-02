// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package runner

import (
	"testing"

	eventsv1alpha1 "form31.dev/form31/api/gen/form31/events/v1alpha1"
)

// The makers of the models of the fixture's role and its fallback, as the
// tests give them to the runner in place of the price table.
const (
	roleMaker     = "Anthropic"
	fallbackMaker = "OpenAI"
)

// testMaker is the maker of the models of the tests, by model.
func testMaker(model string) string {
	return map[string]string{roleModel: roleMaker, fallbackModel: fallbackMaker}[model]
}

// TestTheResultRecordsTheMakerOfTheRolesModel: the result of an agent run
// records the maker of the model of its model role, which the runner takes
// from the configuration's Maker (decision 0261).
func TestTheResultRecordsTheMakerOfTheRolesModel(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "success")
	f.withFallback(t, false)
	f.cfg.Maker = testMaker
	if got := f.runOne(t).GetResult().GetMaker(); got != roleMaker {
		t.Errorf("the result's maker is %q, want %q, the maker of the role's model", got, roleMaker)
	}
}

// TestTheResultAfterAFallbackRecordsTheFallbacksMaker: after the limit
// switched the role to its fallback on another adapter, the result is the
// fallback run's, and records the maker of the fallback's model, which ran
// (decisions 0246 and 0260).
func TestTheResultAfterAFallbackRecordsTheFallbacksMaker(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "limited but the fallback")
	f.withFallback(t, false)
	f.cfg.Maker = testMaker
	if got := f.runOne(t).GetResult().GetMaker(); got != fallbackMaker {
		t.Errorf("the result's maker is %q, want %q, the maker of the fallback's model", got, fallbackMaker)
	}
}

// TestACheckRecordsNoMaker: a check runs no model, so its result names no
// maker, no model and no harness adapter, though its model role has a
// model and the configuration a maker; TestAnAgentRunsResultNamesItsModelAndHarness
// has the agent run's, which does.
//
// Verifies: GRD-001
func TestACheckRecordsNoMaker(t *testing.T) {
	t.Parallel()
	f, _ := newCheckFixture(t, "spec check")
	f.withFallback(t, false)
	// A maker for any model, even none, so that only the kind keeps it out.
	f.cfg.Maker = func(string) string { return roleMaker }
	report := f.runOne(t)
	if report.GetOutcome() != eventsv1alpha1.InvocationFinished_OUTCOME_SUCCEEDED {
		t.Fatalf("the outcome is %v, want succeeded; the log is\n%s", report.GetOutcome(), f.service.log())
	}
	res := report.GetResult()
	if res.GetMaker() != "" || res.GetModel() != "" || res.GetHarness() != "" {
		t.Errorf("the check's result names the maker %q, the model %q and the harness %q, want none", res.GetMaker(), res.GetModel(), res.GetHarness())
	}
}

// TestAnAgentRunsResultNamesItsModelAndHarness: the result of an agent run
// names its model and the harness adapter that ran it, which a check's does
// not.
//
// Verifies: GRD-001
func TestAnAgentRunsResultNamesItsModelAndHarness(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "success")
	f.withFallback(t, false)
	f.cfg.Maker = testMaker
	got := f.runOne(t).GetResult()
	if got.GetModel() != roleModel || got.GetHarness() != fakeAdapterName {
		t.Errorf("the agent run's result names the model %q and the harness %q, want %q and %q",
			got.GetModel(), got.GetHarness(), roleModel, fakeAdapterName)
	}
}
