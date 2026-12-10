// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Pumi Authors

package kernel

import (
	"strings"
	"testing"

	eventsv1alpha1 "getpumi.dev/pumi/api/gen/pumi/events/v1alpha1"
)

// TestAPersonsAnswerReachesTheNextAgentRun: after a person answers the plan's
// escalation, the task of the plan's next agent run gives the answer, also the
// retry of a run that stopped with no output, and once an agent run reports an
// output, the next does not; a check in between leaves the answer for the next
// agent run (decision 0170).
func TestAPersonsAnswerReachesTheNextAgentRun(t *testing.T) {
	t.Parallel()
	k, r := firstWorkflowKernel(t, Project{}, treeFiles{})
	if got := taskOfState(t, k, r, "planning"); strings.Contains(got, "## A person's answer") {
		t.Errorf("the first planning task holds an answer:\n%s", got)
	}
	follow(t, k, &eventsv1alpha1.EscalationResolved{Escalation: "escalation-1", Person: "michael",
		Answer: "Declare api/workflow_test.go.\nKeep JDG-010 to profiles."}, "answer-1")
	want := strings.Join([]string{
		"",
		"## A person's answer",
		"",
		"The plan stopped and waited for a person, who answered as follows. Follow the answer in this run:",
		"",
		"> Declare api/workflow_test.go.",
		"> Keep JDG-010 to profiles.",
		"",
	}, "\n")
	if got := taskOfState(t, k, r, "planning"); !strings.HasSuffix(got, want) {
		t.Errorf("the planning task after the answer =\n%s\nwant it to end with\n%s", got, want)
	}
	result(t, k, r, "spec", `{"specValid":{"tree":"`+inputTree+`","value":true}}`)
	if got := taskOfState(t, k, r, "planning"); !strings.HasSuffix(got, want) {
		t.Errorf("the planning task after a check that followed the answer =\n%s\nwant it to end with\n%s", got, want)
	}
	// A run that stops with no output, as at a cap, leaves the answer for its
	// retry, which continues its work.
	req, err := r.request(t.Context(), "planning", k.states["planning"].GetInvoke(), "cause")
	if err != nil {
		t.Fatal(err)
	}
	if err := k.follow(req); err != nil {
		t.Fatal(err)
	}
	follow(t, k, &eventsv1alpha1.InvocationResult{Invocation: r.invocation}, "capped-"+r.invocation)
	if got := taskOfState(t, k, r, "planning"); !strings.HasSuffix(got, want) {
		t.Errorf("the planning task after a run that stopped with no output =\n%s\nwant it to end with\n%s", got, want)
	}
	planned(t, k, r, `{"plan":"Build it."}`)
	if got := taskOfState(t, k, r, "planning"); strings.Contains(got, "## A person's answer") {
		t.Errorf("the task of the agent run after the one that got the answer holds it:\n%s", got)
	}
}
