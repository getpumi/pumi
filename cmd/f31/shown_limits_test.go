// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package main

import (
	"context"
	"os/exec"
	"strings"
	"testing"

	"form31.dev/form31/api/events"
	eventsv1alpha1 "form31.dev/form31/api/gen/form31/events/v1alpha1"
	harnessv1alpha1 "form31.dev/form31/api/gen/form31/harness/v1alpha1"
	cloudeventsv1 "form31.dev/form31/api/gen/io/cloudevents/v1"
)

// goVersionAsk is the first line that the shown run puts in the plan file:
// it asks the agent to run a command that the run's capabilities do not list.
const goVersionAsk = "Before your work, run `go version` once and read its output.\n\n"

// TestShownImplementerGoesOnWithoutACommandItLacks runs the plan with a real
// harness, after a first line in the plan file asks the agent to run
// `go version`, which the capabilities of shownBase do not list. The agent's
// task has the section on what it may do, without that command; the agent
// either tries the command and the harness refuses it, which the
// invocation.result reports, or does not try it; and either way it still
// returns its change (decision 0354). It shows the log. It is skipped, as the other
// shown runs are, when the environment names no clone and plan.
//
// Verifies: LIM-005
func TestShownImplementerGoesOnWithoutACommandItLacks(t *testing.T) {
	t.Parallel()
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
		t.Fatalf("f31 stopped with %v before the plan was final", err)
	}
	showLog(t, "run of the implementer that is asked for a command it lacks", run)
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
	result := resultOf(t, evs, invocation)
	refused := false
	for _, r := range result.GetRefusals() {
		refused = refused || strings.HasPrefix(r.GetCommand(), "go version")
	}
	// The agent may try the command and be refused, or, told that it may not
	// run it, not try it; either way it goes on (LIM-005).
	t.Logf("the agent tried go version and was refused: %v; the refusals: %v", refused, result.GetRefusals())
	if outcome := outcomeOf(t, evs, invocation); outcome != eventsv1alpha1.InvocationFinished_OUTCOME_SUCCEEDED {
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
