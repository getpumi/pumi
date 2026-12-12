// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Pumi Authors

package api_test

import (
	"testing"

	"google.golang.org/protobuf/encoding/protojson"

	eventsv1alpha1 "getpumi.dev/pumi/api/gen/pumi/events/v1alpha1"
	workflowv1alpha1 "getpumi.dev/pumi/api/gen/pumi/workflow/v1alpha1"
)

// TestAnImplementationOutputThatStops: an implementing run's output with a stop
// parses strictly into ImplementationOutput, with the stop's question or what
// is left (decision 0631).
func TestAnImplementationOutputThatStops(t *testing.T) {
	t.Parallel()
	for out, want := range map[string]*workflowv1alpha1.Stop{
		`{"summary":"s","stop":{"question":"May it change internal/shared?"}}`: {Question: "May it change internal/shared?"},
		`{"stop":{"left":"TestX fails."}}`:                                     {Left: "TestX fails."},
	} {
		var got workflowv1alpha1.ImplementationOutput
		if err := protojson.Unmarshal([]byte(out), &got); err != nil {
			t.Fatalf("%s does not parse into ImplementationOutput: %v", out, err)
		}
		if got.GetStop().GetQuestion() != want.GetQuestion() || got.GetStop().GetLeft() != want.GetLeft() {
			t.Errorf("%s has the stop %v, want %v", out, got.GetStop(), want)
		}
	}
}

// TestAnAnswerCanSendThePlanBackToPlanning: escalation.resolved carries
// replan, which pumi answer --replan sets (decision 0632).
func TestAnAnswerCanSendThePlanBackToPlanning(t *testing.T) {
	t.Parallel()
	var got eventsv1alpha1.EscalationResolved
	if err := protojson.Unmarshal([]byte(`{"escalation":"e","answer":"Yes.","replan":true}`), &got); err != nil || !got.GetReplan() {
		t.Errorf("an answer with replan parses to %v, %v; want replan set", &got, err)
	}
}
