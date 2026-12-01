// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Pumi Authors

package main

import (
	"context"
	"os/exec"
	"strings"
	"testing"

	"getpumi.dev/pumi/api/events"
	cloudeventsv1 "getpumi.dev/pumi/api/gen/io/cloudevents/v1"
	eventsv1alpha1 "getpumi.dev/pumi/api/gen/pumi/events/v1alpha1"
	harnessv1alpha1 "getpumi.dev/pumi/api/gen/pumi/harness/v1alpha1"
)

// goVersionAsk is the first line that the shown run puts in the plan file:
// it asks the agent to run a command that the run's capabilities do not list.
const goVersionAsk = "Before your work, run `go version` once and read its output.\n\n"

// TestShownImplementerGoesOnAfterARefusal runs the plan with a real harness,
// after a first line in the plan file asks the agent to run `go version`,
// which the capabilities of shownBase do not list. The agent's task has the
// section on what it may do, without that command; the harness refuses the
// command, which the invocation.result reports; and the agent still returns
// its change (decision 0354). It shows the log. It is skipped, as the other
// shown runs are, when the environment names no clone and plan.
//
// Verifies: LIM-005
func TestShownImplementerGoesOnAfterARefusal(t *testing.T) {
	clone, plan, adapter := shownSetup(t)
	run := prepare(t, clone, plan, adapter)
	ctx := t.Context()
	writeFile(t, run.Repository, planFile, goVersionAsk+string(plan.Text))
	git(t, run.Repository, exec.CommandContext(ctx, "git", "add", "--force", "--", planFile))
	run.Tree = gitOutput(t, run.Repository, exec.CommandContext(ctx, "git", "write-tree"))
	ctx, cancel := context.WithTimeout(ctx, runTimeout)
	defer cancel()
	// The idle function shows each position at which the kernel waits.
	if err := embedded(ctx, run, func(head uint64) { t.Logf("the kernel waits at log position %d", head) }); err != nil {
		t.Fatalf("pumi stopped with %v before the plan was final", err)
	}
	showLog(t, "run of the implementer that is refused a command", run)
	evs := readLog(t, run)

	task, invocation := agentRunOf(t, evs)
	_, section, ok := strings.Cut(task, "\n## What this run may do\n")
	if !ok {
		t.Fatalf("the agent run's task has no section on what it may do:\n%s", task)
	}
	// The section runs to the next heading, if any.
	section, _, _ = strings.Cut(section, "\n## ")
	if strings.Contains(section, "go version") {
		t.Errorf("the section lists go version:\n%s", section)
	}
	result := limitsResultOf(t, evs, invocation)
	refused := false
	for _, r := range result.GetRefusals() {
		refused = refused || strings.HasPrefix(r.GetCommand(), "go version")
	}
	if !refused {
		t.Errorf("the result of %s has the refusals %v, want one of a command that begins with go version", invocation, result.GetRefusals())
	}
	var outcome eventsv1alpha1.InvocationFinished_Outcome
	for _, e := range ofType(evs, events.TypeInvocationFinished) {
		if data := dataOf(t, e, &eventsv1alpha1.InvocationFinished{}); data.GetInvocation() == invocation {
			outcome = data.GetOutcome()
		}
	}
	if outcome != eventsv1alpha1.InvocationFinished_OUTCOME_SUCCEEDED {
		t.Errorf("the outcome of %s is %v, want success", invocation, outcome)
	}
	if result.GetTree() == "" || result.GetTree() == run.Tree {
		t.Errorf("the result tree of %s is %q, want a tree that differs from the input tree %s", invocation, result.GetTree(), run.Tree)
	}
}

// agentRunOf returns the task and the invocation of the first agent run that
// the log requests.
func agentRunOf(t *testing.T, evs []*cloudeventsv1.CloudEvent) (string, string) {
	t.Helper()
	for _, e := range ofType(evs, events.TypeInvocationRequested) {
		data := dataOf(t, e, &eventsv1alpha1.InvocationRequested{})
		doc, err := events.Document(data)
		if err != nil {
			t.Fatal(err)
		}
		if doc.GetComponent().GetKind() == harnessv1alpha1.Component_KIND_AGENT_RUN {
			return doc.GetInput().GetTask(), data.GetInvocation()
		}
	}
	t.Fatal("the log has no invocation.requested of an agent run")
	return "", ""
}

// limitsResultOf returns the invocation.result of invocation.
func limitsResultOf(t *testing.T, evs []*cloudeventsv1.CloudEvent, invocation string) *eventsv1alpha1.InvocationResult {
	t.Helper()
	for _, e := range ofType(evs, events.TypeInvocationResult) {
		if data := dataOf(t, e, &eventsv1alpha1.InvocationResult{}); data.GetInvocation() == invocation {
			return data
		}
	}
	t.Fatalf("the log has no invocation.result of %s", invocation)
	return nil
}
