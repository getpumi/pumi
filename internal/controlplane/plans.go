// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package controlplane

import (
	"maps"
	"slices"
	"strings"

	"connectrpc.com/connect/v2"

	"form31.dev/form31/api/events"
	eventsv1alpha1 "form31.dev/form31/api/gen/form31/events/v1alpha1"
	cloudeventsv1 "form31.dev/form31/api/gen/io/cloudevents/v1"
	"form31.dev/form31/internal/controlplane/embeddedlog"
)

// addedPlans returns the data of each plan.added of evs, by its index in
// evs. It refuses, with invalid argument, a plan.added that names no plan
// or no track, whose plan or track holds a line break, which would add a
// line to the message of the plan's head commit (MRG-001), or whose subject
// is not the plan.
func addedPlans(evs []*cloudeventsv1.CloudEvent) (map[int]*eventsv1alpha1.PlanAdded, error) {
	out := map[int]*eventsv1alpha1.PlanAdded{}
	for i, e := range evs {
		if e.GetType() != events.TypePlanAdded {
			continue
		}
		var a eventsv1alpha1.PlanAdded
		if err := e.GetProtoData().UnmarshalTo(&a); err != nil {
			return nil, connect.Errorf(connect.CodeInvalidArgument, "event %d of the append: %v", i+1, err)
		}
		switch {
		case a.GetPlan() == "":
			return nil, connect.Errorf(connect.CodeInvalidArgument, "event %d of the append: the plan.added names no plan", i+1)
		case a.GetTrack() == "":
			return nil, connect.Errorf(connect.CodeInvalidArgument, "event %d of the append: the plan.added of %s names no track",
				i+1, a.GetPlan())
		case strings.ContainsAny(a.GetPlan()+a.GetTrack(), "\r\n"):
			return nil, connect.Errorf(connect.CodeInvalidArgument, "event %d of the append: the plan.added of %q holds a line break in its plan or track",
				i+1, a.GetPlan())
		case e.GetAttributes()["subject"].GetCeString() != a.GetPlan():
			return nil, connect.Errorf(connect.CodeInvalidArgument,
				"event %d of the append: the subject of the plan.added of %s is not the plan", i+1, a.GetPlan())
		}
		out[i] = &a
	}
	return out, nil
}

// addedPlan is what checkPlanAdded reads of a plan added before: its track,
// and whether a handoff document added it as a refinement plan.
type addedPlan struct {
	track      string
	refinement bool
}

// addedPlanOf returns what checkPlanAdded reads of a.
func addedPlanOf(a *eventsv1alpha1.PlanAdded) addedPlan {
	return addedPlan{track: a.GetTrack(), refinement: a.GetHandoff() != nil}
}

// checkAdded refuses, with failed precondition, a plan.added of added, the
// plan.added events of an append of n events by their index, that adds a
// plan which the log as of at or an earlier event of the append already
// adds, or that depends on a plan that neither adds earlier in the same
// track (decision 0196), or on a refinement plan, which never merges
// (PLN-003 of create-the-plans).
func (s *Service) checkAdded(at uint64, added map[int]*eventsv1alpha1.PlanAdded, n int) error {
	trackOf, err := s.tracksAt(at)
	if err != nil {
		return err
	}
	for i := range n {
		a, ok := added[i]
		if !ok {
			continue
		}
		if err := checkPlanAdded(i, a, trackOf); err != nil {
			return err
		}
		trackOf[a.GetPlan()] = addedPlanOf(a)
	}
	return nil
}

// tracksAt returns what checkPlanAdded reads of each plan that the log as
// of at adds.
func (s *Service) tracksAt(at uint64) (map[string]addedPlan, error) {
	entries, _, err := s.log.Read(embeddedlog.Filter{Types: []string{events.TypePlanAdded}})
	if err != nil {
		return nil, logError(err)
	}
	trackOf := map[string]addedPlan{}
	for _, e := range entries {
		if e.Position > at {
			break
		}
		var a eventsv1alpha1.PlanAdded
		if err := e.Event.GetProtoData().UnmarshalTo(&a); err != nil {
			return nil, logError(err)
		}
		if _, ok := trackOf[a.GetPlan()]; !ok {
			trackOf[a.GetPlan()] = addedPlanOf(&a)
		}
	}
	return trackOf, nil
}

// checkPlanAdded refuses a, event i of an append, when trackOf, the plans
// added before it, has its plan or lacks a plan it depends on in its track,
// or when it depends on a refinement plan.
func checkPlanAdded(i int, a *eventsv1alpha1.PlanAdded, trackOf map[string]addedPlan) error {
	if _, dup := trackOf[a.GetPlan()]; dup {
		return connect.Errorf(connect.CodeFailedPrecondition, "event %d of the append: the plan %s was already added",
			i+1, a.GetPlan())
	}
	if a.GetHandoff() != nil {
		for _, p := range trackOf {
			if p.track == a.GetTrack() {
				return connect.Errorf(connect.CodeFailedPrecondition,
					"event %d of the append: the track %s already has a plan, and a handoff document starts a new track (decision 0337)",
					i+1, a.GetTrack())
			}
		}
	}
	for _, d := range a.GetDependsOn() {
		p, ok := trackOf[d]
		if !ok || p.track != a.GetTrack() {
			return connect.Errorf(connect.CodeFailedPrecondition,
				"event %d of the append: the plan %s depends on %s, which is not a plan added earlier in the track %s (decision 0196)",
				i+1, a.GetPlan(), d, a.GetTrack())
		}
		if p.refinement {
			return connect.Errorf(connect.CodeFailedPrecondition,
				"event %d of the append: the plan %s depends on %s, a refinement plan, which never merges (decision 0337)",
				i+1, a.GetPlan(), d)
		}
	}
	return nil
}

// recoveredBy returns the data of each invocation.finished of evs that the
// kernel, p, appends, by its index in evs. The kernel finishes an external
// action in doubt that its adapter says happened (decision 0202), so it
// refuses, with invalid argument, one with any outcome but resolved on
// recovery, one that names no invocation, and one whose subject is not
// the invocation.
func recoveredBy(p principal, evs []*cloudeventsv1.CloudEvent) (map[int]*eventsv1alpha1.InvocationFinished, error) {
	out := map[int]*eventsv1alpha1.InvocationFinished{}
	if p.caller != CallerKernel {
		return out, nil
	}
	for i, e := range evs {
		if e.GetType() != events.TypeInvocationFinished {
			continue
		}
		var f eventsv1alpha1.InvocationFinished
		if err := e.GetProtoData().UnmarshalTo(&f); err != nil {
			return nil, connect.Errorf(connect.CodeInvalidArgument, "event %d of the append: %v", i+1, err)
		}
		switch {
		case f.GetOutcome() != eventsv1alpha1.InvocationFinished_OUTCOME_RESOLVED_ON_RECOVERY:
			return nil, connect.Errorf(connect.CodeInvalidArgument,
				"event %d of the append: the kernel finishes an invocation only with the outcome resolved on recovery, not %s (decision 0202)",
				i+1, f.GetOutcome())
		case f.GetInvocation() == "":
			return nil, connect.Errorf(connect.CodeInvalidArgument, "event %d of the append: the invocation.finished names no invocation", i+1)
		case e.GetAttributes()["subject"].GetCeString() != f.GetInvocation():
			return nil, connect.Errorf(connect.CodeInvalidArgument,
				"event %d of the append: the subject of the invocation.finished of %s is not the invocation", i+1, f.GetInvocation())
		}
		out[i] = &f
	}
	return out, nil
}

// checkRecovered refuses, with failed precondition, an invocation.finished
// of recovered whose invocation is not in doubt: it was never requested,
// it has finished, or its last lease did not end (decisions 0191 and
// 0199). Its state is read from the log, and the append is written only
// while the head is where the caller took it, so a change after the read
// moves the head and the check runs again.
func (s *Service) checkRecovered(recovered map[int]*eventsv1alpha1.InvocationFinished) error {
	for _, i := range slices.Sorted(maps.Keys(recovered)) {
		inv := recovered[i].GetInvocation()
		doc, err := s.document(inv)
		if err != nil {
			return logError(err)
		}
		if doc == nil {
			return connect.Errorf(connect.CodeFailedPrecondition, "event %d of the append: the invocation %s was never requested", i+1, inv)
		}
		st, err := s.state(inv)
		if err != nil {
			return logError(err)
		}
		if st.finished || st.grant == nil || !st.ended {
			return connect.Errorf(connect.CodeFailedPrecondition,
				"event %d of the append: the invocation %s is not in doubt: it has finished, or its last lease did not end (decision 0199)",
				i+1, inv)
		}
	}
	return nil
}
