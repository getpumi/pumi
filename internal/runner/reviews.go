// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package runner

import (
	"errors"
	"fmt"

	"google.golang.org/protobuf/encoding/protojson"

	"form31.dev/form31/api/events"
	eventsv1alpha1 "form31.dev/form31/api/gen/form31/events/v1alpha1"
	forgev1alpha1 "form31.dev/form31/api/gen/form31/forge/v1alpha1"
	cloudeventsv1 "form31.dev/form31/api/gen/io/cloudevents/v1"
)

// recordReviews checks the output of a read of the reviews and returns, for a
// read whose document has rejections, an approval.recorded that rejects for
// each review that requests changes, whose login the configuration maps to a
// person and whose id the document does not list as recorded (review-comments
// RVW-003 and RVW-004).
func (r *run) recordReviews(output string) ([]*cloudeventsv1.CloudEvent, error) {
	var out forgev1alpha1.Reviews
	if err := protojson.Unmarshal([]byte(output), &out); err != nil {
		return nil, fmt.Errorf("the reviews do not parse: %w", err)
	}
	head := r.doc.GetForgeAction().GetHeadCommit().GetName()
	if out.GetHeadCommit() != head {
		return nil, fmt.Errorf("the reviews are of another commit, %q, than the head commit %s", out.GetHeadCommit(), head)
	}
	for i, review := range out.GetReviews() {
		if err := checkReview(review); err != nil {
			return nil, fmt.Errorf("review %d %w", i+1, err)
		}
	}
	rejections := r.doc.GetRejections()
	if rejections == nil {
		return nil, nil
	}
	recorded := map[string]bool{}
	for _, id := range rejections.GetRecordedReviews() {
		recorded[id] = true
	}
	var evs []*cloudeventsv1.CloudEvent
	for _, review := range out.GetReviews() {
		person := r.reviewer(review.GetLogin())
		if review.GetState() != forgev1alpha1.Reviews_Review_STATE_CHANGES_REQUESTED || person == "" || recorded[review.GetId()] {
			continue
		}
		e, err := events.New(&eventsv1alpha1.ApprovalRecorded{
			Person: person, Tree: r.doc.GetInput().GetTree(), Answer: eventsv1alpha1.ApprovalRecorded_ANSWER_REJECTED,
			Comment: review.GetBody(), LineComments: review.GetComments(), Review: review.GetId(), Invocation: r.doc.GetInvocation(),
		}, events.Attributes{
			ID: fmt.Sprintf("%s/rejection/%d", r.doc.GetInvocation(), len(evs)+1), Source: switchSource,
			Subject: rejections.GetPlan(), Tenant: switchTenant,
		})
		if err != nil {
			return nil, fmt.Errorf("the rejection of the review %s could not be written: %w", review.GetId(), err)
		}
		recorded[review.GetId()] = true
		evs = append(evs, e)
	}
	return evs, nil
}

// reviewer returns the person of the forge login, or "" when the configuration
// does not map it (review-comments RVW-008).
func (r *run) reviewer(login string) string {
	if r.cfg.Forge == nil {
		return ""
	}
	return r.cfg.Forge.Reviewers[login]
}

// checkReview refuses a review with no id or login, with a state that is not
// requests changes, commented, approved or dismissed, or with a line comment
// with no path or a line below 1.
func checkReview(review *forgev1alpha1.Reviews_Review) error {
	if review.GetId() == "" {
		return errors.New("has no id")
	}
	if review.GetLogin() == "" {
		return fmt.Errorf("(%s) has no login", review.GetId())
	}
	switch review.GetState() {
	case forgev1alpha1.Reviews_Review_STATE_CHANGES_REQUESTED, forgev1alpha1.Reviews_Review_STATE_COMMENTED,
		forgev1alpha1.Reviews_Review_STATE_APPROVED, forgev1alpha1.Reviews_Review_STATE_DISMISSED:
	case forgev1alpha1.Reviews_Review_STATE_UNSPECIFIED:
		return fmt.Errorf("(%s) has no state", review.GetId())
	default:
		return fmt.Errorf("(%s) has the unknown state %v", review.GetId(), review.GetState())
	}
	for _, c := range review.GetComments() {
		if c.GetPath() == "" {
			return fmt.Errorf("(%s) has a line comment with no path", review.GetId())
		}
		if c.GetLine() < 1 {
			return fmt.Errorf("(%s) has a line comment on %s with the line %d, below 1", review.GetId(), c.GetPath(), c.GetLine())
		}
	}
	return nil
}

// checkComment refuses the output of a comment that names no comment
// (forge-adapter FRG-001).
func checkComment(output string) error {
	var out forgev1alpha1.CommentPosted
	if err := protojson.Unmarshal([]byte(output), &out); err != nil {
		return fmt.Errorf("the comment does not parse: %w", err)
	}
	if out.GetId() == "" {
		return errors.New("the comment has no id")
	}
	return nil
}
