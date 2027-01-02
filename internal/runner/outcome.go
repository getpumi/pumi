// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package runner

import (
	"errors"
	"fmt"

	eventsv1alpha1 "form31.dev/form31/api/gen/form31/events/v1alpha1"
	harnessv1alpha1 "form31.dev/form31/api/gen/form31/harness/v1alpha1"
)

// ending is what happened to one run of an adapter, from which decide gives the
// outcome of the invocation (requirement END-003). Each field is a fact; none
// is an outcome.
type ending struct {
	// cancelled and capped are the supervision's first stop: a cancel request,
	// or the wall-time limit or the runner's count of the usage figures at a cap.
	// The supervisor ignores a stop after the first, so at most one is set.
	cancelled, capped bool
	// gatewayCap is set when the model gateway refused a call at the token or
	// cost cap, or, on the sign-in path, the usage that the run ended with
	// reaches one.
	gatewayCap bool
	// unpriced is why the usage cannot be counted: a usage figure whose model
	// the price table does not list. totalsErr is why the gateway's totals could
	// not be read.
	unpriced, totalsErr error
	// waitErr is how the adapter's exit failed, with a non-zero status or a
	// signal, and readErr why its standard output holds no result: none, a line
	// that does not parse, or a line after the result.
	waitErr, readErr error
	// status is the status of the result that the adapter wrote, or none.
	status harnessv1alpha1.Result_Status
	// later is the error of a step after the adapter's exit: the tree, the
	// structured output, the evidence check, the forge's record or the upload of
	// the output files.
	later error
}

// read reports whether the adapter's result was read and nothing around it
// failed: it exited with status 0 and wrote a result, its usage could be priced
// and counted, and no later step failed. A stop and the result's status do not
// change it. It is the one list of the failure facts that keepFor reads, beside
// the order in which decide reads them, so that a new fact is added in
// ending, here and in decide only.
func (e ending) read() bool {
	return e.waitErr == nil && e.readErr == nil && e.unpriced == nil && e.totalsErr == nil && e.later == nil
}

// decision is the outcome that decide gives, with the reason when it is failed,
// and whether the provider's limit stopped the run.
type decision struct {
	outcome eventsv1alpha1.InvocationFinished_Outcome
	reason  error
	// limited is set when the provider's usage or rate limit stopped the run,
	// which nothing else stopped (decision 0249).
	limited bool
}

// decide gives the outcome of an ending, in the order of requirement END-003:
// usage that cannot be counted gives failed; else a cancel that stopped the run
// gives cancelled; else the wall-time limit or a token or cost cap gives cap
// reached; else a failed exit, result or later step gives failed; else the
// result's status decides. It is the one place that names an outcome from what
// happened.
func decide(e ending) decision {
	switch {
	case e.unpriced != nil:
		return decision{outcome: eventsv1alpha1.InvocationFinished_OUTCOME_FAILED, reason: e.unpriced}
	case e.totalsErr != nil:
		return decision{outcome: eventsv1alpha1.InvocationFinished_OUTCOME_FAILED, reason: e.totalsErr}
	case e.cancelled:
		return decision{outcome: eventsv1alpha1.InvocationFinished_OUTCOME_CANCELLED}
	case e.capped || e.gatewayCap:
		return decision{outcome: eventsv1alpha1.InvocationFinished_OUTCOME_CAP_REACHED}
	}
	for _, err := range []error{e.waitErr, e.readErr} {
		if err != nil {
			return decision{outcome: eventsv1alpha1.InvocationFinished_OUTCOME_FAILED, reason: err}
		}
	}
	// The provider's limit stopped a run that nothing else stopped, whatever a
	// later step did to its result.
	byLimit := e.status == harnessv1alpha1.Result_STATUS_LIMITED
	if e.later != nil {
		return decision{outcome: eventsv1alpha1.InvocationFinished_OUTCOME_FAILED, reason: e.later, limited: byLimit}
	}
	return byStatus(e.status)
}

// byStatus gives the outcome of a result with the status, which no stop, exit
// or later step contradicts.
func byStatus(status harnessv1alpha1.Result_Status) decision {
	fail := func(reason error) decision {
		return decision{outcome: eventsv1alpha1.InvocationFinished_OUTCOME_FAILED, reason: reason}
	}
	switch status {
	case harnessv1alpha1.Result_STATUS_COMPLETED:
		return decision{outcome: eventsv1alpha1.InvocationFinished_OUTCOME_SUCCEEDED}
	case harnessv1alpha1.Result_STATUS_FAILED:
		return fail(errors.New("the adapter reported the status failed"))
	case harnessv1alpha1.Result_STATUS_LIMITED:
		// The run fails with the limit as its reason (decision 0249).
		d := fail(errors.New("the adapter reported the status limited, which the provider's usage or rate limit caused (decision 0249)"))
		d.limited = true
		return d
	case harnessv1alpha1.Result_STATUS_STOPPED:
		return fail(errors.New("the adapter stopped, but the runner did not ask it to"))
	case harnessv1alpha1.Result_STATUS_UNSPECIFIED:
		return fail(errors.New("the adapter's result has no status"))
	}
	return fail(fmt.Errorf("the adapter's result has the status %v", status))
}
