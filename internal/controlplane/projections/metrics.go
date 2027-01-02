// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package projections

import (
	"fmt"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"

	"form31.dev/form31/api/events"
	eventsv1alpha1 "form31.dev/form31/api/gen/form31/events/v1alpha1"
	factsv1alpha1 "form31.dev/form31/api/gen/form31/facts/v1alpha1"
	metricsv1alpha1 "form31.dev/form31/api/gen/form31/metrics/v1alpha1"
	runnerv1alpha1 "form31.dev/form31/api/gen/form31/runner/v1alpha1"
	cloudeventsv1 "form31.dev/form31/api/gen/io/cloudevents/v1"
	"form31.dev/form31/internal/shared"
)

// The names of the facts that the control plane's own code names too, such as a
// shadow decision's missing facts (shadow-profile SHD-004 and SHD-006).
const (
	FactBudgetsBreached  = "budgets.breached"
	FactPlanReview       = "plan.review"
	FactConformanceAudit = "conformance.audit"
	FactOutsideChecks    = "outside.checks"
)

// budgetsBreached projects budgets.breached: the names of the thresholds in
// the document of the plan's last measurement of the head tree for which a
// unit of its report has a value over the threshold, or no unit gives a
// value (metrics MTR-007). The measurement is the plan's last invocation
// whose document names the report as its output message, whose document's
// input tree and report's tree are both the head tree and that has an
// output. Form 31 compares the report with the thresholds, with the function
// that the kernel's findings use; the metrics adapter gets no threshold
// (MTR-002). The fact's tree and adapter version are the report's. It is
// missing, so the budgets gate of a level that checks a metric denies
// (decision 0143 and MTR-008), when no head tree is named, when the plan has
// no such measurement, and when the last one's report names no adapter
// version; a report that does not parse is an error.
//
// For a shadow decision (shadow-profile SHD-005), shadow is true and the
// thresholds are the shadow profile's, not the document's: the measurement is
// the one that the profile in use asked for, which the document's thresholds
// are the profile in use's of. The fact is then missing also when the shadow
// checks a metric that the document's thresholds do not and that no unit of the
// report gives, because the run did not measure what the shadow needs.
func budgetsBreached(shadow bool, thresholds map[string]int64) Projection {
	return Projection{
		Fact:  FactBudgetsBreached,
		Types: invocationTypes,
		Project: func(keys Keys, evs []*cloudeventsv1.CloudEvent) (proto.Message, error) {
			doc, report, err := lastMeasurement(keys, evs)
			if err != nil || report == nil || report.GetAdapterVersion() == "" {
				return nil, err
			}
			use := doc.GetMetricThresholds()
			if shadow {
				use = thresholds
			}
			breaches := shared.MetricBreaches(report, use)
			for _, b := range breaches {
				if _, measured := doc.GetMetricThresholds()[b.Metric]; shadow && b.NoValue && !measured {
					return nil, nil
				}
			}
			return &factsv1alpha1.BudgetsBreached{
				Tree:                  report.GetTree(),
				MetricsAdapterVersion: report.GetAdapterVersion(),
				Value:                 shared.BreachedMetrics(breaches),
			}, nil
		},
	}
}

// ShadowBudgetsBreached projects budgets.breached for a shadow decision with
// the shadow profile's thresholds (see budgetsBreached).
func ShadowBudgetsBreached(thresholds map[string]int64) Projection {
	return budgetsBreached(true, thresholds)
}

// lastMeasurement returns the document and the report of the plan's last
// measurement of the head tree (see budgetsBreached), or no report when
// there is none, no head tree is named or the plan does not exist. A document
// of the plan that cannot be read is an error, and so is the first report that
// does not parse.
func lastMeasurement(keys Keys, evs []*cloudeventsv1.CloudEvent) (*runnerv1alpha1.Invocation, *metricsv1alpha1.Report, error) {
	var doc *runnerv1alpha1.Invocation
	var found *metricsv1alpha1.Report
	err := eachOutput(keys, evs, "metrics report", func(d *runnerv1alpha1.Invocation, report *metricsv1alpha1.Report) {
		if d.GetInput().GetTree() == keys.HeadTree && report.GetTree() == keys.HeadTree {
			doc, found = d, report
		}
	})
	if err != nil {
		return nil, nil, err
	}
	return doc, found, nil
}

// documentsOf returns the documents of the invocations of plan whose
// document names the message as its output message, by invocation. A
// document of the plan that cannot be read is an error.
func documentsOf(plan string, evs []*cloudeventsv1.CloudEvent, message protoreflect.FullName) (map[string]*runnerv1alpha1.Invocation, error) {
	docs := map[string]*runnerv1alpha1.Invocation{}
	var failure error
	err := each(evs, events.TypeInvocationRequested, func(r *eventsv1alpha1.InvocationRequested) {
		if r.GetPlan() != plan || failure != nil {
			return
		}
		doc, err := events.Document(r)
		if err != nil {
			failure = fmt.Errorf("the invocation %s: %w", r.GetInvocation(), err)
			return
		}
		if protoreflect.FullName(doc.GetOutputMessage()) == message {
			docs[r.GetInvocation()] = doc
		}
	})
	if err != nil {
		return nil, err
	}
	return docs, failure
}
