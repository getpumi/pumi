// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Pumi Authors

package runner

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"getpumi.dev/pumi/api/events"
	cloudeventsv1 "getpumi.dev/pumi/api/gen/io/cloudevents/v1"
	eventsv1alpha1 "getpumi.dev/pumi/api/gen/pumi/events/v1alpha1"
	forgev1alpha1 "getpumi.dev/pumi/api/gen/pumi/forge/v1alpha1"
	harnessv1alpha1 "getpumi.dev/pumi/api/gen/pumi/harness/v1alpha1"
	"google.golang.org/protobuf/encoding/protojson"
)

// readsChecks reports whether the invocation is a read of the check results:
// an external action whose forge action is check results.
func (r *run) readsChecks() bool {
	return r.doc.GetComponent().GetKind() == harnessv1alpha1.Component_KIND_EXTERNAL_ACTION &&
		r.doc.GetForgeAction().GetKind() == harnessv1alpha1.ForgeAction_KIND_CHECK_RESULTS
}

// waiter stands for the standard input of the process that a supervisor stops,
// while the runner only waits: closing it ends the wait.
type waiter struct {
	once    sync.Once
	stopped chan struct{}
}

// Close ends the wait.
func (w *waiter) Close() error {
	w.once.Do(func() { close(w.stopped) })
	return nil
}

// readsForRejections reports whether the invocation is a read of the reviews
// whose document has rejections, which is one while the plan awaits approval.
func (r *run) readsForRejections() bool {
	return r.doc.GetComponent().GetKind() == harnessv1alpha1.Component_KIND_EXTERNAL_ACTION &&
		r.doc.GetForgeAction().GetKind() == harnessv1alpha1.ForgeAction_KIND_REVIEWS && r.doc.GetRejections() != nil
}

// await waits the check interval before a read of the check results, or of the
// reviews whose document has rejections, so that the reads of a plan are
// spaced; a heartbeat's response that says that the reviews are available ends
// the wait for them (review-comments RVW-002). Any other invocation, and a zero
// interval, wait not at all. The wait is supervised as an adapter is: the runner renews
// the lease, sends the log, and stops waiting on a cancel or when it stops. It
// is not part of the wall time of the invocation's budget or usage (ci-results
// CIR-005). It returns nil when the adapter may start, and otherwise how the
// invocation ended without it.
func (r *run) await(ctx context.Context) *execution {
	reviews := r.readsForRejections()
	if (!r.readsChecks() && !reviews) || r.cfg.CheckInterval <= 0 {
		return nil
	}
	input := &waiter{stopped: make(chan struct{})}
	written := make(chan struct{})
	close(written)
	done := make(chan error, 1)
	go func() {
		timer := time.NewTimer(r.cfg.CheckInterval)
		defer timer.Stop()
		select {
		case <-timer.C:
		case <-input.stopped:
		}
		done <- nil
	}()
	s := &supervisor{run: r, stdin: input, written: written, done: done, beatLast: true}
	if reviews {
		s.available = func() { _ = input.Close() }
	}
	ex := s.supervise(ctx)
	if ex.ended == nil {
		ex.ended = ctx.Err()
	}
	if ex.ended == nil && !ex.cancelled {
		return nil
	}
	ex.unstarted = true
	return ex
}

// checkIngested returns the check.ingested of each result of the output of a
// read of the check results, whose subject is the invocation, so that it is no
// trigger of the plan. It returns an error, and no events, for an output that
// names another head commit than the document's, or that holds a result for
// another commit, with no check name or that is not passed, failed or pending
// (ci-results CIR-002 and CIR-003).
func (r *run) checkIngested(output string) ([]*cloudeventsv1.CloudEvent, error) {
	var out forgev1alpha1.CheckResults
	if err := protojson.Unmarshal([]byte(output), &out); err != nil {
		return nil, fmt.Errorf("the check results do not parse: %w", err)
	}
	head := r.doc.GetForgeAction().GetHeadCommit().GetName()
	if out.GetHeadCommit() != head {
		return nil, fmt.Errorf("the check results are for another commit, %q, than the head commit %s", out.GetHeadCommit(), head)
	}
	evs := make([]*cloudeventsv1.CloudEvent, 0, len(out.GetResults()))
	for i, result := range out.GetResults() {
		if err := checkReadResult(result, head); err != nil {
			return nil, fmt.Errorf("check result %d: %w", i+1, err)
		}
		e, err := events.New(&eventsv1alpha1.CheckIngested{Check: result.GetCheck(), Commit: head, Result: result.GetResult()}, events.Attributes{
			ID: fmt.Sprintf("%s/check-ingested/%d", r.doc.GetInvocation(), i+1), Source: switchSource,
			Subject: r.doc.GetInvocation(), Tenant: switchTenant,
		})
		if err != nil {
			return nil, fmt.Errorf("check result %d could not be written: %w", i+1, err)
		}
		evs = append(evs, e)
	}
	return evs, nil
}

// checkReadResult refuses a result of a read of the head commit head that is
// for another commit, has no check name or is not passed, failed or pending.
func checkReadResult(result *eventsv1alpha1.CheckIngested, head string) error {
	switch {
	case result.GetCommit() != head:
		return fmt.Errorf("the result of %q is for another commit, %q, than the head commit %s", result.GetCheck(), result.GetCommit(), head)
	case result.GetCheck() == "":
		return errors.New("the result has no check name")
	}
	switch result.GetResult() {
	case eventsv1alpha1.CheckIngested_RESULT_PASSED, eventsv1alpha1.CheckIngested_RESULT_FAILED, eventsv1alpha1.CheckIngested_RESULT_PENDING:
		return nil
	case eventsv1alpha1.CheckIngested_RESULT_UNSPECIFIED:
	}
	return fmt.Errorf("the result of %q is %v, not passed, failed or pending", result.GetCheck(), result.GetResult())
}

// recordForge returns a, the attempt of an external action that succeeded, with
// the events of its output: a read of the check results with its results, and a
// merge with its merge.performed, and an update with the trunk merged into the
// head commit, from the workspace work. It returns it failed, with none of its
// result, when checkIngested, checkHeadState, mergePerformed or mergeTrunk
// refuses its output. It returns any other attempt as it is.
func (r *run) recordForge(ctx context.Context, work string, a attempt) attempt {
	if r.doc.GetComponent().GetKind() != harnessv1alpha1.Component_KIND_EXTERNAL_ACTION ||
		a.problem != nil || a.outcome != eventsv1alpha1.InvocationFinished_OUTCOME_SUCCEEDED {
		return a
	}
	var evs []*cloudeventsv1.CloudEvent
	var err error
	switch r.doc.GetForgeAction().GetKind() {
	case harnessv1alpha1.ForgeAction_KIND_CHECK_RESULTS:
		evs, err = r.checkIngested(a.result.GetOutput())
	case harnessv1alpha1.ForgeAction_KIND_HEAD_STATE:
		err = r.checkHeadState(a.result.GetOutput())
	case harnessv1alpha1.ForgeAction_KIND_MERGE:
		evs, err = r.mergePerformed(a.result.GetOutput())
	case harnessv1alpha1.ForgeAction_KIND_UPDATE:
		err = r.mergeTrunk(ctx, work, &a)
	case harnessv1alpha1.ForgeAction_KIND_REVIEWS:
		evs, err = r.recordReviews(a.result.GetOutput())
	case harnessv1alpha1.ForgeAction_KIND_COMMENT:
		err = checkComment(a.result.GetOutput())
	case harnessv1alpha1.ForgeAction_KIND_PUSH, harnessv1alpha1.ForgeAction_KIND_MERGE_STATUS,
		harnessv1alpha1.ForgeAction_KIND_UNSPECIFIED:
	}
	if err != nil {
		a.result.Output, a.result.Tree, a.result.OutputFiles = "", "", nil
		a.outcome, a.problem = eventsv1alpha1.InvocationFinished_OUTCOME_FAILED, err
		return a
	}
	a.events = evs
	return a
}
