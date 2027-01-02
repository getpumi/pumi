// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package controlplane

import (
	"context"
	"sync"

	"connectrpc.com/connect/v2"

	"form31.dev/form31/api/events"
	controlplanev1alpha1 "form31.dev/form31/api/gen/form31/controlplane/v1alpha1"
	eventsv1alpha1 "form31.dev/form31/api/gen/form31/events/v1alpha1"
	runnerv1alpha1 "form31.dev/form31/api/gen/form31/runner/v1alpha1"
	cloudeventsv1 "form31.dev/form31/api/gen/io/cloudevents/v1"
)

// checkRejection refuses, with invalid argument, event i of the report of the
// invocation of doc when it is an approval.recorded that is not a rejection, by
// a read whose document has rejections, of the document's input tree, naming
// the read, with the document's plan as subject (review-comments RVW-005).
func checkRejection(i int, e *cloudeventsv1.CloudEvent, doc *runnerv1alpha1.Invocation) error {
	if e.GetType() != events.TypeApprovalRecorded {
		return nil
	}
	var a eventsv1alpha1.ApprovalRecorded
	if err := e.GetProtoData().UnmarshalTo(&a); err != nil {
		return connect.Errorf(connect.CodeInvalidArgument, "event %d of the report: %v", i+1, err)
	}
	refuse := func(why string) error {
		return connect.Errorf(connect.CodeInvalidArgument, "event %d of the report, an approval.recorded, %s (review-comments RVW-005)", i+1, why)
	}
	switch rejections := doc.GetRejections(); {
	case rejections == nil:
		return refuse("is not in the report of a read of the reviews that rejects")
	case a.GetAnswer() != eventsv1alpha1.ApprovalRecorded_ANSWER_REJECTED:
		return refuse("does not reject, and only a person approves")
	case a.GetTree() != doc.GetInput().GetTree():
		return refuse("is not of the read's tree")
	case a.GetInvocation() != doc.GetInvocation():
		return refuse("does not name the read")
	case e.GetAttributes()["subject"].GetCeString() != rejections.GetPlan():
		return refuse("is not about the read's plan, " + rejections.GetPlan())
	}
	return nil
}

// availableReviews holds the plans whose reviews someone said are available,
// outside the event log.
type availableReviews struct {
	mu    sync.Mutex
	plans map[string]bool
}

// set records that the reviews of the plan are available.
func (a *availableReviews) set(plan string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.plans == nil {
		a.plans = map[string]bool{}
	}
	a.plans[plan] = true
}

// take reports whether the reviews of the plan are available, once.
func (a *availableReviews) take(plan string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	found := a.plans[plan]
	delete(a.plans, plan)
	return found
}

// reviewsAvailable reports whether the heartbeat of invocation says that the
// reviews are available: it is a read of the reviews whose document has
// rejections, and someone said so of its plan (review-comments RVW-002).
func (s *Service) reviewsAvailable(invocation string) (bool, error) {
	doc, err := s.document(invocation)
	if err != nil {
		return false, logError(err)
	}
	rejections := doc.GetRejections()
	return rejections != nil && s.reviews.take(rejections.GetPlan()), nil
}

// ReviewsAvailable tells the control plane that the plan's reviews are
// available. It appends no event and records nobody (review-comments RVW-002).
func (h *viewHandler) ReviewsAvailable(_ context.Context, req *controlplanev1alpha1.ReviewsAvailableRequest) (*controlplanev1alpha1.ReviewsAvailableResponse, error) {
	if err := h.refuseRunner(); err != nil {
		return nil, err
	}
	if req.GetPlan() == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, "the request names no plan")
	}
	h.svc.reviews.set(req.GetPlan())
	return &controlplanev1alpha1.ReviewsAvailableResponse{}, nil
}
