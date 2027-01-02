// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package projections

import (
	"slices"

	"google.golang.org/protobuf/proto"

	"form31.dev/form31/api/events"
	eventsv1alpha1 "form31.dev/form31/api/gen/form31/events/v1alpha1"
	factsv1alpha1 "form31.dev/form31/api/gen/form31/facts/v1alpha1"
	cloudeventsv1 "form31.dev/form31/api/gen/io/cloudevents/v1"
)

// outsideChecks projects outside.checks: the names of the checks whose last
// check.ingested for the head commit of the keys passed, sorted and once each
// (merge gates MRG-007, decision 0140). It is empty for a plan that exists when
// no check passed (decision 0174), and missing when the keys name no head
// commit or the plan does not exist.
func outsideChecks() Projection {
	return Projection{
		Fact:  FactOutsideChecks,
		Types: []string{events.TypePlanAdded, events.TypeCheckIngested},
		Project: func(keys Keys, evs []*cloudeventsv1.CloudEvent) (proto.Message, error) {
			if ok, err := planned(keys.Plan, evs); err != nil || !ok || keys.HeadCommit == "" {
				return nil, err
			}
			last := map[string]eventsv1alpha1.CheckIngested_Result{}
			err := each(evs, events.TypeCheckIngested, func(c *eventsv1alpha1.CheckIngested) {
				if c.GetCommit() == keys.HeadCommit {
					last[c.GetCheck()] = c.GetResult()
				}
			})
			if err != nil {
				return nil, err
			}
			passed := []string{}
			for check, result := range last {
				if result == eventsv1alpha1.CheckIngested_RESULT_PASSED {
					passed = append(passed, check)
				}
			}
			slices.Sort(passed)
			return &factsv1alpha1.OutsideChecks{HeadCommit: keys.HeadCommit, Value: passed}, nil
		},
	}
}
