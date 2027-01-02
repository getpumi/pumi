// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package runner

import (
	"slices"
	"strings"
	"testing"

	eventsv1alpha1 "form31.dev/form31/api/gen/form31/events/v1alpha1"
)

// TestAnAgentRunThatWritesAFixedPathFails: once plan review has passed a
// plan, an agent run that writes under the invocation's fixed paths fails,
// as one that writes outside the allowed paths does, and the log names the
// path and decision 0328.
//
// Verifies: PRQ-003
func TestAnAgentRunThatWritesAFixedPathFails(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "success")
	f.service.claim.Invocation.FixedPaths = []string{"internal/runner/b.go"}
	report := f.runOne(t)
	if report.GetOutcome() != eventsv1alpha1.InvocationFinished_OUTCOME_FAILED || report.GetResult().GetTree() != "" {
		t.Errorf("the outcome is %v with the tree %q, want failed with none; the log is\n%s",
			report.GetOutcome(), report.GetResult().GetTree(), f.service.log())
	}
	if log := f.service.log(); !strings.Contains(log, "internal/runner/b.go") || !strings.Contains(log, "0328") {
		t.Errorf("the log does not name the write to a fixed path; it is\n%s", log)
	}
}

// TestAnAgentRunThatWritesElsewhereSucceeds: fixed paths that the run does
// not write change nothing (decision 0328).
//
// Verifies: PRQ-003
func TestAnAgentRunThatWritesElsewhereSucceeds(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "success")
	f.service.claim.Invocation.FixedPaths = []string{"internal/runner/specs/**"}
	report := f.runOne(t)
	if report.GetOutcome() != eventsv1alpha1.InvocationFinished_OUTCOME_SUCCEEDED {
		t.Fatalf("the outcome is %v, want succeeded; the log is\n%s", report.GetOutcome(), f.service.log())
	}
	if got := f.changed(t, report.GetResult().GetTree()); !slices.Equal(got, []string{"internal/runner/b.go"}) {
		t.Errorf("the resulting tree changes %q, want internal/runner/b.go", got)
	}
}

// TestACheckIsNotBoundByTheFixedPaths: a check, such as the archive step,
// writes the requirements when it archives the change, so the fixed paths
// do not bind it (decision 0328).
func TestACheckIsNotBoundByTheFixedPaths(t *testing.T) {
	t.Parallel()
	f, _ := newCheckFixture(t, "archive")
	f.service.claim.Invocation.ReturnsTree = true
	f.service.claim.Invocation.FixedPaths = []string{"internal/runner/specs/**"}
	report := f.runOne(t)
	if report.GetOutcome() != eventsv1alpha1.InvocationFinished_OUTCOME_SUCCEEDED {
		t.Fatalf("the outcome is %v, want succeeded; the log is\n%s", report.GetOutcome(), f.service.log())
	}
	if got := f.changed(t, report.GetResult().GetTree()); !slices.Equal(got, []string{"internal/runner/specs/spec.md"}) {
		t.Errorf("the resulting tree changes %q, want internal/runner/specs/spec.md", got)
	}
}
