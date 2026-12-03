// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Pumi Authors

package projections

import (
	"fmt"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"

	"getpumi.dev/pumi/api/events"
	cloudeventsv1 "getpumi.dev/pumi/api/gen/io/cloudevents/v1"
	eventsv1alpha1 "getpumi.dev/pumi/api/gen/pumi/events/v1alpha1"
	factsv1alpha1 "getpumi.dev/pumi/api/gen/pumi/facts/v1alpha1"
	metricsv1alpha1 "getpumi.dev/pumi/api/gen/pumi/metrics/v1alpha1"
	runnerv1alpha1 "getpumi.dev/pumi/api/gen/pumi/runner/v1alpha1"
	"getpumi.dev/pumi/internal/shared"
)

// budgetsBreached projects budgets.breached: the names of the thresholds in
// the document of the plan's last measurement of the head tree for which a
// unit of its report has a value over the threshold, or no unit gives a
// value (metrics MTR-007). The measurement is the plan's last invocation
// whose document names the report as its output message, whose document's
// input tree and report's tree are both the head tree and that has an
// output. Pumi compares the report with the thresholds, with the function
// that the kernel's findings use; the metrics adapter gets no threshold
// (MTR-002). The fact's tree and adapter version are the report's. It is
// missing, so the budgets gate of a level that checks a metric denies
// (decision 0143 and MTR-008), when no head tree is named, when the plan has
// no such measurement, and when the last one's report names no adapter
// version; a report that does not parse is an error.
func budgetsBreached() Projection {
	return Projection{
		Fact:  "budgets.breached",
		Types: invocationTypes,
		Project: func(keys Keys, evs []*cloudeventsv1.CloudEvent) (proto.Message, error) {
			doc, report, err := lastMeasurement(keys, evs)
			if err != nil || report == nil || report.GetAdapterVersion() == "" {
				return nil, err
			}
			breaches := shared.MetricBreaches(report, doc.GetMetricThresholds())
			return &factsv1alpha1.BudgetsBreached{
				Tree:                  report.GetTree(),
				MetricsAdapterVersion: report.GetAdapterVersion(),
				Value:                 shared.BreachedMetrics(breaches),
			}, nil
		},
	}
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
