// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package shared

import (
	"slices"
	"testing"

	metricsv1alpha1 "form31.dev/form31/api/gen/form31/metrics/v1alpha1"
)

const (
	complexity = "function.cyclomatic_complexity"
	parameters = "function.parameters"
)

// unit returns a unit with the given values.
func unit(file string, line int64, name string, values map[string]int64) *metricsv1alpha1.Unit {
	return &metricsv1alpha1.Unit{File: file, Line: line, Name: name, Values: values}
}

// reportOf returns a report of the units.
func reportOf(units ...*metricsv1alpha1.Unit) *metricsv1alpha1.Report {
	return &metricsv1alpha1.Report{Tree: "t", Adapter: "a", AdapterVersion: "1", Units: units}
}

// Verifies: MTR-007
func TestNoMetricIsOverWhenEveryValueIsUnderItsThreshold(t *testing.T) {
	t.Parallel()
	r := reportOf(
		unit("a.go", 1, "f", map[string]int64{complexity: 15, parameters: 7}),
		unit("b.go", 2, "g", map[string]int64{complexity: 3, parameters: 2}),
	)
	if got := MetricBreaches(r, map[string]int64{complexity: 15, parameters: 7}); len(got) != 0 {
		t.Errorf("MetricBreaches = %v, want none, because a value equal to its threshold is not over it", got)
	}
}

// Verifies: MTR-007
func TestAValueOverItsThresholdIsReturnedWithItsPlace(t *testing.T) {
	t.Parallel()
	r := reportOf(unit("src/a.go", 3, "Run", map[string]int64{parameters: 9}))
	got := MetricBreaches(r, map[string]int64{parameters: 7})
	want := []MetricBreach{{Metric: parameters, File: "src/a.go", Line: 3, Name: "Run", Value: 9, Threshold: 7}}
	if !slices.Equal(got, want) {
		t.Errorf("MetricBreaches = %+v, want %+v", got, want)
	}
}

// Verifies: MTR-007
func TestAValueEqualToItsThresholdIsNotOver(t *testing.T) {
	t.Parallel()
	r := reportOf(unit("a.go", 1, "f", map[string]int64{parameters: 7}))
	if got := MetricBreaches(r, map[string]int64{parameters: 7}); len(got) != 0 {
		t.Errorf("MetricBreaches = %v, want none", got)
	}
	r = reportOf(unit("a.go", 1, "f", map[string]int64{parameters: 8}))
	if got := MetricBreaches(r, map[string]int64{parameters: 7}); len(got) != 1 {
		t.Errorf("MetricBreaches = %v, want the value 8 over 7", got)
	}
}

// Verifies: MTR-007, MTR-009
func TestSeveralUnitsOverTheSameThresholdAreEachReturned(t *testing.T) {
	t.Parallel()
	r := reportOf(
		unit("a.go", 1, "f", map[string]int64{complexity: 16, parameters: 3}),
		unit("b.go", 2, "g", map[string]int64{complexity: 17, parameters: 2}),
		unit("c.go", 3, "h", map[string]int64{complexity: 1, parameters: 0}),
	)
	got := MetricBreaches(r, map[string]int64{complexity: 15, parameters: 7})
	want := []MetricBreach{
		{Metric: complexity, File: "a.go", Line: 1, Name: "f", Value: 16, Threshold: 15},
		{Metric: complexity, File: "b.go", Line: 2, Name: "g", Value: 17, Threshold: 15},
	}
	if !slices.Equal(got, want) {
		t.Errorf("MetricBreaches = %+v, want %+v", got, want)
	}
}

// Verifies: MTR-007, MTR-009
func TestACheckedMetricThatNoUnitGivesIsReturnedAsGivenByNone(t *testing.T) {
	t.Parallel()
	// Every unit gives only the cyclomatic complexity and an unchecked
	// metric at 99.
	r := reportOf(
		unit("a.go", 1, "f", map[string]int64{complexity: 3, "function.unchecked": 99}),
		unit("b.go", 2, "g", map[string]int64{complexity: 3, "function.unchecked": 99}),
	)
	got := MetricBreaches(r, map[string]int64{complexity: 15, parameters: 7})
	want := []MetricBreach{{Metric: parameters, Threshold: 7, NoValue: true}}
	if !slices.Equal(got, want) {
		t.Errorf("MetricBreaches = %+v, want %+v", got, want)
	}
	// A report with no unit gives no value for any checked metric.
	got = MetricBreaches(reportOf(), map[string]int64{complexity: 15, parameters: 7})
	if len(got) != 2 || !got[0].NoValue || !got[1].NoValue {
		t.Errorf("MetricBreaches of a report with no unit = %+v, want both metrics given by none", got)
	}
}

// Verifies: MTR-007
func TestAMetricThatIsNotCheckedIsIgnored(t *testing.T) {
	t.Parallel()
	r := reportOf(unit("a.go", 1, "f", map[string]int64{complexity: 99, parameters: 99}))
	if got := MetricBreaches(r, map[string]int64{parameters: 100}); len(got) != 0 {
		t.Errorf("MetricBreaches = %v, want none, because only the parameters are checked and they are under 100", got)
	}
	if got := MetricBreaches(r, nil); len(got) != 0 {
		t.Errorf("MetricBreaches with no threshold = %v, want none", got)
	}
}

// Verifies: MTR-009
func TestTheBreachesAreSortedByMetricFileLineAndName(t *testing.T) {
	t.Parallel()
	r := reportOf(
		unit("b.go", 9, "z", map[string]int64{parameters: 9, complexity: 20}),
		unit("a.go", 9, "y", map[string]int64{parameters: 9}),
		unit("a.go", 2, "x", map[string]int64{parameters: 9}),
		unit("a.go", 2, "w", map[string]int64{parameters: 9}),
	)
	got := MetricBreaches(r, map[string]int64{parameters: 7, complexity: 15})
	type key struct {
		metric, file string
		line         int64
		name         string
	}
	want := []key{
		{complexity, "b.go", 9, "z"},
		{parameters, "a.go", 2, "w"},
		{parameters, "a.go", 2, "x"},
		{parameters, "a.go", 9, "y"},
		{parameters, "b.go", 9, "z"},
	}
	have := []key{}
	for _, b := range got {
		have = append(have, key{b.Metric, b.File, b.Line, b.Name})
	}
	if !slices.Equal(have, want) {
		t.Errorf("MetricBreaches are in the order %v, want %v", have, want)
	}
}

// Verifies: MTR-007
func TestTheNamesOfTheBreachedMetricsAreSortedAndEachOnce(t *testing.T) {
	t.Parallel()
	breaches := []MetricBreach{
		{Metric: parameters, File: "a.go", Value: 9, Threshold: 7},
		{Metric: complexity, File: "a.go", Value: 20, Threshold: 15},
		{Metric: parameters, File: "b.go", Value: 8, Threshold: 7},
		{Metric: "function.zeta", NoValue: true},
	}
	want := []string{complexity, parameters, "function.zeta"}
	if got := BreachedMetrics(breaches); !slices.Equal(got, want) {
		t.Errorf("BreachedMetrics = %q, want %q", got, want)
	}
	if got := BreachedMetrics(nil); got == nil || len(got) != 0 {
		t.Errorf("BreachedMetrics of none = %#v, want an empty list that is not nil", got)
	}
}
