// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package projections_test

import (
	"strings"
	"testing"

	"google.golang.org/protobuf/proto"

	"form31.dev/form31/api/events"
	eventsv1alpha1 "form31.dev/form31/api/gen/form31/events/v1alpha1"
	factsv1alpha1 "form31.dev/form31/api/gen/form31/facts/v1alpha1"
	harnessv1alpha1 "form31.dev/form31/api/gen/form31/harness/v1alpha1"
	metricsv1alpha1 "form31.dev/form31/api/gen/form31/metrics/v1alpha1"
	runnerv1alpha1 "form31.dev/form31/api/gen/form31/runner/v1alpha1"
	cloudeventsv1 "form31.dev/form31/api/gen/io/cloudevents/v1"
	"form31.dev/form31/internal/controlplane/projections"
)

// metricsMessage is the output message of a measurement by a metrics adapter.
const metricsMessage = "form31.metrics.v1alpha1.Report"

const (
	complexity = "function.cyclomatic_complexity"
	parameters = "function.parameters"
)

// bothThresholds are the thresholds of the public set's profile default.
var bothThresholds = map[string]int64{complexity: 15, parameters: 7}

// measurementRequested returns an invocation.requested event of a measurement
// of plan by a metrics adapter, a check on the tree in whose document the
// level's thresholds are.
func measurementRequested(t *testing.T, n int, plan, invocation, tree string, thresholds map[string]int64) *cloudeventsv1.CloudEvent {
	t.Helper()
	data, err := events.InvocationRequested(plan, &runnerv1alpha1.Invocation{
		Invocation: invocation, IdempotencyKey: "key-" + invocation, Role: harnessv1alpha1.Role_ROLE_GATE,
		Component:        &harnessv1alpha1.Component{Kind: harnessv1alpha1.Component_KIND_CHECK, Name: "metrics", Version: "1"},
		Input:            &harnessv1alpha1.Input{Repo: "r", Tree: tree, Task: "measure"},
		OutputMessage:    metricsMessage,
		MetricThresholds: thresholds,
	})
	if err != nil {
		t.Fatal(err)
	}
	return event(t, n, data)
}

// unitOf returns a unit of the report with the values of both metrics.
func unitOf(file string, line int64, name string, cyclomatic, params int64) *metricsv1alpha1.Unit {
	return &metricsv1alpha1.Unit{File: file, Line: line, Name: name, Values: map[string]int64{complexity: cyclomatic, parameters: params}}
}

// reportFor returns a report of tree by the adapter version version.
func reportFor(tree, version string, units ...*metricsv1alpha1.Unit) *metricsv1alpha1.Report {
	return &metricsv1alpha1.Report{Tree: tree, Adapter: "lizard", AdapterVersion: version, Files: []string{"a.go", "b.go"}, Units: units}
}

// breachedOf returns what the projection of budgets.breached gives for the
// plan's head tree tree-1 from the events.
func breachedOf(t *testing.T, log []*cloudeventsv1.CloudEvent) proto.Message {
	t.Helper()
	return project(t, byFact(t, "budgets.breached"), projections.Keys{Plan: "plan-a", HeadTree: "tree-1"}, log)
}

// measured returns the log of plan-a with one measurement of tree-1 whose
// report is report, under the thresholds.
func measured(t *testing.T, thresholds map[string]int64, report *metricsv1alpha1.Report) []*cloudeventsv1.CloudEvent {
	t.Helper()
	return []*cloudeventsv1.CloudEvent{
		added(t, 1, "plan-a"),
		measurementRequested(t, 2, "plan-a", "m1", "tree-1", thresholds),
		result(t, 3, "m1", nil, report),
	}
}

// Verifies: MTR-007
func TestBudgetsBreachedIsEmptyWhenEveryUnitIsUnderEveryThreshold(t *testing.T) {
	t.Parallel()
	log := measured(t, bothThresholds, reportFor("tree-1", "1.0",
		unitOf("a.go", 1, "f", 15, 7), unitOf("b.go", 2, "g", 3, 2)))
	want := &factsv1alpha1.BudgetsBreached{Tree: "tree-1", MetricsAdapterVersion: "1.0"}
	if got := breachedOf(t, log); !proto.Equal(got, want) {
		t.Errorf("budgets.breached = %v, want %v, because a value equal to its threshold is not over it", got, want)
	}
}

// Verifies: MTR-007
func TestBudgetsBreachedNamesAMetricOverItsThresholdOnceForSeveralUnits(t *testing.T) {
	t.Parallel()
	log := measured(t, bothThresholds, reportFor("tree-1", "1.0",
		unitOf("a.go", 1, "f", 16, 3), unitOf("b.go", 2, "g", 17, 2), unitOf("b.go", 9, "h", 1, 0)))
	want := &factsv1alpha1.BudgetsBreached{Tree: "tree-1", MetricsAdapterVersion: "1.0", Value: []string{complexity}}
	if got := breachedOf(t, log); !proto.Equal(got, want) {
		t.Errorf("budgets.breached = %v, want %v", got, want)
	}
	log = measured(t, bothThresholds, reportFor("tree-1", "1.0", unitOf("a.go", 1, "f", 99, 99)))
	want.Value = []string{complexity, parameters}
	if got := breachedOf(t, log); !proto.Equal(got, want) {
		t.Errorf("budgets.breached = %v, want %v, sorted", got, want)
	}
}

// Verifies: MTR-007
func TestBudgetsBreachedHoldsACheckedMetricThatNoUnitGives(t *testing.T) {
	t.Parallel()
	// Every unit gives the cyclomatic complexity and an unchecked metric at 99.
	unit := func(name string) *metricsv1alpha1.Unit {
		return &metricsv1alpha1.Unit{File: "a.go", Line: 1, Name: name, Values: map[string]int64{complexity: 3, "function.unchecked": 99}}
	}
	log := measured(t, bothThresholds, reportFor("tree-1", "1.0", unit("f"), unit("g")))
	want := &factsv1alpha1.BudgetsBreached{Tree: "tree-1", MetricsAdapterVersion: "1.0", Value: []string{parameters}}
	if got := breachedOf(t, log); !proto.Equal(got, want) {
		t.Errorf("budgets.breached = %v, want %v", got, want)
	}
}

// Verifies: MTR-007
func TestBudgetsBreachedIsMissingWithoutAMeasurementOfTheHeadTree(t *testing.T) {
	t.Parallel()
	under := unitOf("a.go", 1, "f", 1, 1)
	for name, log := range map[string][]*cloudeventsv1.CloudEvent{
		"no measurement": {added(t, 1, "plan-a")},
		"a measurement of another tree": {
			added(t, 1, "plan-a"),
			measurementRequested(t, 2, "plan-a", "m1", "tree-2", bothThresholds),
			result(t, 3, "m1", nil, reportFor("tree-2", "1.0", under)),
		},
		"a measurement of another tree whose report names the head tree": {
			added(t, 1, "plan-a"),
			measurementRequested(t, 2, "plan-a", "m1", "tree-2", bothThresholds),
			result(t, 3, "m1", nil, reportFor("tree-1", "1.0", under)),
		},
		"a report of another tree": {
			added(t, 1, "plan-a"),
			measurementRequested(t, 2, "plan-a", "m1", "tree-1", bothThresholds),
			result(t, 3, "m1", nil, reportFor("tree-2", "1.0", under)),
		},
		"a report with no adapter version": measured(t, bothThresholds, reportFor("tree-1", "", under)),
		"a measurement with no result": {
			added(t, 1, "plan-a"),
			measurementRequested(t, 2, "plan-a", "m1", "tree-1", bothThresholds),
		},
		"a measurement of another plan": {
			added(t, 1, "plan-a"),
			added(t, 2, "plan-b"),
			measurementRequested(t, 3, "plan-b", "m1", "tree-1", bothThresholds),
			result(t, 4, "m1", nil, reportFor("tree-1", "1.0", under)),
		},
		"an output of another message": {
			added(t, 1, "plan-a"),
			checkingRequested(t, 2, "plan-a", "m1", "base"),
			result(t, 3, "m1", nil, checkingOutput("tree-1", "base", true)),
		},
		"a plan that was never added": {
			measurementRequested(t, 1, "plan-a", "m1", "tree-1", bothThresholds),
			result(t, 2, "m1", nil, reportFor("tree-1", "1.0", under)),
		},
	} {
		if got := breachedOf(t, log); got != nil {
			t.Errorf("budgets.breached with %s = %v, want no fact", name, got)
		}
	}
	p := byFact(t, "budgets.breached")
	log := measured(t, bothThresholds, reportFor("tree-1", "1.0", under))
	if got := project(t, p, projections.Keys{Plan: "plan-a"}, log); got != nil {
		t.Errorf("budgets.breached with no head tree = %v, want no fact", got)
	}
}

// Verifies: MTR-007
func TestBudgetsBreachedIsTheLastMeasurementOfTheHeadTreeAndTheReportsTreeAndVersion(t *testing.T) {
	t.Parallel()
	over := reportFor("tree-1", "1.0", unitOf("a.go", 1, "f", 99, 99))
	under := reportFor("tree-1", "2.0", unitOf("a.go", 1, "f", 1, 1))
	log := []*cloudeventsv1.CloudEvent{
		added(t, 1, "plan-a"),
		measurementRequested(t, 2, "plan-a", "m1", "tree-1", bothThresholds),
		measurementRequested(t, 3, "plan-a", "m2", "tree-2", bothThresholds),
		measurementRequested(t, 4, "plan-a", "m3", "tree-1", bothThresholds),
		measurementRequested(t, 5, "plan-a", "m4", "tree-1", bothThresholds),
		result(t, 6, "m1", nil, over),
		result(t, 7, "m2", nil, reportFor("tree-2", "1.0", unitOf("a.go", 1, "f", 99, 99))),
		result(t, 8, "m3", nil, under),
		// A measurement with no output, as a failed one has, does not count.
		result(t, 9, "m4", nil, nil),
	}
	want := &factsv1alpha1.BudgetsBreached{Tree: "tree-1", MetricsAdapterVersion: "2.0"}
	if got := breachedOf(t, log); !proto.Equal(got, want) {
		t.Errorf("budgets.breached = %v, want %v from the last measurement of tree-1", got, want)
	}
}

// Verifies: MTR-007
func TestBudgetsBreachedUsesTheThresholdsOfTheMeasurementsOwnDocument(t *testing.T) {
	t.Parallel()
	report := reportFor("tree-1", "1.0", unitOf("a.go", 1, "f", 10, 3))
	log := measured(t, map[string]int64{complexity: 5, parameters: 7}, report)
	want := &factsv1alpha1.BudgetsBreached{Tree: "tree-1", MetricsAdapterVersion: "1.0", Value: []string{complexity}}
	if got := breachedOf(t, log); !proto.Equal(got, want) {
		t.Errorf("budgets.breached = %v, want %v", got, want)
	}
	// A document with no threshold checks no metric, so nothing is over.
	log = measured(t, nil, report)
	want.Value = nil
	if got := breachedOf(t, log); !proto.Equal(got, want) {
		t.Errorf("budgets.breached with no threshold = %v, want %v", got, want)
	}
}

// Verifies: MTR-007
func TestAMetricsReportThatDoesNotParseIsAnErrorThatNamesTheInvocation(t *testing.T) {
	t.Parallel()
	log := []*cloudeventsv1.CloudEvent{
		added(t, 1, "plan-a"),
		measurementRequested(t, 2, "plan-a", "m1", "tree-1", bothThresholds),
		measurementRequested(t, 3, "plan-a", "m2", "tree-1", bothThresholds),
		event(t, 4, &eventsv1alpha1.InvocationResult{Invocation: "m1", Output: "{not a report"}),
		result(t, 5, "m2", nil, reportFor("tree-1", "1.0", unitOf("a.go", 1, "f", 1, 1))),
	}
	_, err := byFact(t, "budgets.breached").Project(projections.Keys{Plan: "plan-a", HeadTree: "tree-1"}, log)
	if err == nil || !strings.HasPrefix(err.Error(), "the invocation m1: the metrics report does not parse") {
		t.Errorf("budgets.breached with a report that does not parse = %v, want the error of m1", err)
	}
}
