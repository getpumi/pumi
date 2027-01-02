// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package shared

import (
	"cmp"
	"maps"
	"slices"

	metricsv1alpha1 "form31.dev/form31/api/gen/form31/metrics/v1alpha1"
)

// MetricBreach is one breach of a metric's threshold by a metrics adapter's
// report (metrics MTR-007): a unit with a value over the threshold, or a
// checked metric that no unit gives.
type MetricBreach struct {
	// Metric is the metric's name.
	Metric string
	// File, Line and Name are where the unit is, and Value its value. They
	// are empty for a metric that no unit gives.
	File  string
	Line  int64
	Name  string
	Value int64
	// Threshold is the metric's threshold.
	Threshold int64
	// NoValue is set when no unit of the report gives the metric.
	NoValue bool
}

// MetricBreaches compares the units of report with thresholds, by metric
// name, and returns each breach, sorted by metric, file, line and name. A
// value strictly over its threshold breaches it, and a value equal to it does
// not. A checked metric that no unit gives counts as breached, as one breach
// with NoValue set. A metric with no threshold is not checked. The projection
// of budgets.breached and the kernel's findings for the implementer both use
// it, so that they agree (metrics MTR-007 and MTR-009).
func MetricBreaches(report *metricsv1alpha1.Report, thresholds map[string]int64) []MetricBreach {
	var out []MetricBreach
	given := map[string]bool{}
	for _, u := range report.GetUnits() {
		for metric, value := range u.GetValues() {
			threshold, checked := thresholds[metric]
			if !checked {
				continue
			}
			given[metric] = true
			if value > threshold {
				out = append(out, MetricBreach{
					Metric: metric, File: u.GetFile(), Line: u.GetLine(), Name: u.GetName(),
					Value: value, Threshold: threshold,
				})
			}
		}
	}
	for metric, threshold := range thresholds {
		if !given[metric] {
			out = append(out, MetricBreach{Metric: metric, Threshold: threshold, NoValue: true})
		}
	}
	slices.SortFunc(out, func(a, b MetricBreach) int {
		return cmp.Or(
			cmp.Compare(a.Metric, b.Metric),
			cmp.Compare(a.File, b.File),
			cmp.Compare(a.Line, b.Line),
			cmp.Compare(a.Name, b.Name),
		)
	})
	return out
}

// BreachedMetrics returns the names of the metrics of breaches, sorted and
// each once. It returns an empty list, not nil, for none.
func BreachedMetrics(breaches []MetricBreach) []string {
	names := map[string]bool{}
	for _, b := range breaches {
		names[b.Metric] = true
	}
	out := slices.Collect(maps.Keys(names))
	if out == nil {
		out = []string{}
	}
	slices.Sort(out)
	return out
}
