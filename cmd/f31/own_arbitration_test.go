// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package main

import (
	"fmt"
	"slices"
	"testing"

	"google.golang.org/protobuf/proto"

	"form31.dev/form31/api/events"
	eventsv1alpha1 "form31.dev/form31/api/gen/form31/events/v1alpha1"
	runnerv1alpha1 "form31.dev/form31/api/gen/form31/runner/v1alpha1"
	workflowv1alpha1 "form31.dev/form31/api/gen/form31/workflow/v1alpha1"
	cloudeventsv1 "form31.dev/form31/api/gen/io/cloudevents/v1"
	"form31.dev/form31/internal/kernel"
	"form31.dev/form31/internal/kernel/firstworkflow"
)

// TestForm31sOwnArbitrationsAreOfOtherMakers: with the model roles of
// .form31/form31.txtpb at Form 31's own level, the challenger and the arbitrator of a
// dispute over plan review or the conformance audit, and of an agent's request,
// are of a maker other than Anthropic, whose models do all of the disputed work,
// and a ruling for the work passes the gate with no warning (own-judging
// OJD-002, decision 0428).
//
// Verifies: OJD-002
func TestForm31sOwnArbitrationsAreOfOtherMakers(t *testing.T) {
	t.Parallel()
	cfg, err := readConfig(ownConfig)
	if err != nil {
		t.Fatalf("readConfig = %v, want the file read", err)
	}
	level := ownLevel(t)
	settings := caseSettings{
		Models:  kernelModels(cfg),
		Ceiling: cfg.file.GetBase().GetCapabilities().GetCommands(), ProtectedPaths: cfg.file.GetProject().GetProtectedPaths(),
		ArchiveStep: "ARCHIVE_STEP_OFF", TrunkTree: "tree-0",
	}
	wf, err := firstworkflow.Load()
	if err != nil {
		t.Fatal(err)
	}
	play := func(t *testing.T, steps []step) []*cloudeventsv1.CloudEvent {
		t.Helper()
		p := newForm31(t, wf, settings, nil, 0)
		p.level = &level
		p.startPlane()
		p.startKernel()
		p.waitIdle()
		p.doSteps(steps...)
		return p.events()
	}

	t.Run("a plan review dispute", func(t *testing.T) {
		t.Parallel()
		evs := play(t, slices.Concat(disagreedReview(), argued(5, otherMaker),
			[]step{reportArguedOf(casePlan+"/7", rulingForOutput, otherMaker), claimStep}))
		checkOtherMakerArbiters(t, settings.Models, evs, "plan-review-advocating")
		checkRuledForByArbitration(t, evs, "planReview")
	})
	t.Run("a conformance dispute", func(t *testing.T) {
		t.Parallel()
		checkOtherMakerArbiters(t, settings.Models, play(t, auditWithNoVerdict(int(level.Settings.MaxAttempts["in-doubt"]), outsideChecksOf(level))),
			"conformance-audit-advocating")
	})
	t.Run("a request for a command", func(t *testing.T) {
		t.Parallel()
		checkOtherMakerArbiters(t, settings.Models, play(t, slices.Concat(askedFor(implementationAsksWithin), argued(6, otherMaker))),
			"request-advocating")
	})
}

// auditWithNoVerdict are the steps of the first workflow's plan at a level with
// metric thresholds, whose read of the check results reports every required
// check passed, ci and each of checks, and whose conformance audit, plan-a/12,
// gives no verdict on each of its tries, up to the claim of the arbitrator's
// run.
func auditWithNoVerdict(tries int, checks []string) []step {
	invocation := func(i int) string { return fmt.Sprintf("%s/%d", casePlan, i) }
	steps := slices.Concat(throughImplementing, []step{
		reportOutputOf(invocation(6), checksGoodOutput, ""), claimStep,
		reportOutputOf(invocation(7), metricsUnderOutput, ""), claimStep,
		reportOutputOf(invocation(8), dcoSignedOutput, ""), claimStep,
		reportOutputOf(invocation(9), pushedOutput, ""), claimStep,
		readPassed(invocation(10), checks...), claimStep,
		reportOutputOf(invocation(11), coverageEmptyOutput, ""), claimStep,
	})
	const audit = 12
	for i := range tries {
		if i > 0 {
			steps = append(steps, claimStep)
		}
		steps = append(steps, reportJudgeOf(invocation(audit+i), auditOKOutput, misquoted))
	}
	return append(steps, argued(audit+tries, otherMaker)...)
}

// checkOtherMakerArbiters fails the test unless the plan entered the state
// advocating, and the log requests a challenger's and an arbitrator's run, each
// of a model role of models whose maker is known and is not Anthropic.
func checkOtherMakerArbiters(t *testing.T, models map[string]kernel.Model, evs []*cloudeventsv1.CloudEvent, advocating string) {
	t.Helper()
	if !slices.ContainsFunc(firedIn(t, evs), func(f *eventsv1alpha1.TransitionFired) bool { return f.GetToState() == advocating }) {
		t.Errorf("the plan did not go to %s: %v", advocating, firedIn(t, evs))
	}
	want := []string{
		string((&workflowv1alpha1.ArbitrationChallenge{}).ProtoReflect().Descriptor().FullName()),
		string((&workflowv1alpha1.ArbitrationRuling{}).ProtoReflect().Descriptor().FullName()),
	}
	var requested []string
	for _, e := range evs {
		if e.GetType() != events.TypeInvocationRequested {
			continue
		}
		var doc runnerv1alpha1.Invocation
		if err := proto.Unmarshal(dataOf(t, e, &eventsv1alpha1.InvocationRequested{}).GetDocument(), &doc); err != nil {
			t.Fatal(err)
		}
		if !slices.Contains(want, doc.GetOutputMessage()) {
			continue
		}
		requested = append(requested, doc.GetOutputMessage())
		if m := models[doc.GetModelRole()]; m.Maker == "" || m.Maker == "Anthropic" {
			t.Errorf("the run %s of %s is of the model role %s, %v, want one of another maker than Anthropic",
				doc.GetInvocation(), doc.GetOutputMessage(), doc.GetModelRole(), m)
		}
	}
	if !slices.Equal(requested, want) {
		t.Errorf("the log requests the runs %q, want %q", requested, want)
	}
}

// checkRuledForByArbitration fails the test unless the log has one ruling, for
// the work and of other makers, a decision of gate that core.arbitration allows,
// and no warning.
func checkRuledForByArbitration(t *testing.T, evs []*cloudeventsv1.CloudEvent, gate string) {
	t.Helper()
	var rulings []*eventsv1alpha1.ArbitrationRuled
	allowed := false
	for _, e := range evs {
		switch e.GetType() {
		case events.TypeArbitrationRuled:
			rulings = append(rulings, dataOf(t, e, &eventsv1alpha1.ArbitrationRuled{}))
		case events.TypeDecisionMade:
			d := dataOf(t, e, &eventsv1alpha1.DecisionMade{})
			allowed = allowed || (d.GetAction() == gate && d.GetOutcome() == eventsv1alpha1.DecisionMade_OUTCOME_ALLOW &&
				slices.Contains(d.GetDeterminingPolicies(), "core.arbitration"))
		case events.TypeWarningRaised:
			t.Errorf("the log has the warning %v, want none", dataOf(t, e, &eventsv1alpha1.WarningRaised{}))
		}
	}
	if len(rulings) != 1 || !rulings[0].GetForWork() || !rulings[0].GetOtherMakers() {
		t.Errorf("the rulings are %v, want one for the work of other makers", rulings)
	}
	if !allowed {
		t.Errorf("no decision of %s is allowed by core.arbitration", gate)
	}
}
