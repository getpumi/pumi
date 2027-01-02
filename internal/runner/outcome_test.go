// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package runner

import (
	"errors"
	"strings"
	"testing"

	eventsv1alpha1 "form31.dev/form31/api/gen/form31/events/v1alpha1"
	harnessv1alpha1 "form31.dev/form31/api/gen/form31/harness/v1alpha1"
)

// The outcomes and statuses of the rows of TestTheOutcomeOfEveryEnding.
const (
	succeeded = eventsv1alpha1.InvocationFinished_OUTCOME_SUCCEEDED
	failed    = eventsv1alpha1.InvocationFinished_OUTCOME_FAILED
	capped    = eventsv1alpha1.InvocationFinished_OUTCOME_CAP_REACHED
	cancelled = eventsv1alpha1.InvocationFinished_OUTCOME_CANCELLED

	completed = harnessv1alpha1.Result_STATUS_COMPLETED
	failedRun = harnessv1alpha1.Result_STATUS_FAILED
	limited   = harnessv1alpha1.Result_STATUS_LIMITED
	stopped   = harnessv1alpha1.Result_STATUS_STOPPED
	noStatus  = harnessv1alpha1.Result_STATUS_UNSPECIFIED
)

// The errors of the facts of the rows.
var (
	errUnpriced = errors.New("the list-price table does not list the model")
	errTotals   = errors.New("the model gateway's totals could not be read")
	errExit     = errors.New("the adapter ended with exit status 1")
	errNoResult = errors.New("the adapter wrote no result")
	errLater    = errors.New("the output file could not be stored")
)

// TestTheOutcomeOfEveryEnding: decide gives the outcome of requirement END-003
// for each way in which an adapter can exit against each stop and each status,
// and says whether the provider's limit stopped the run.
//
// Verifies: END-003
func TestTheOutcomeOfEveryEnding(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name    string
		e       ending
		outcome eventsv1alpha1.InvocationFinished_Outcome
		reason  string
		limited bool
	}{
		// The adapter's exit with no stop.
		{"status 0 and completed", ending{status: completed}, succeeded, "", false},
		{"status 0 and failed", ending{status: failedRun}, failed, "the status failed", false},
		{"status 0 and limited", ending{status: limited}, failed, "the status limited", true},
		{"status 0 and stopped though nothing asked", ending{status: stopped}, failed, "did not ask it to", false},
		{"status 0 and no status", ending{status: noStatus}, failed, "has no status", false},
		{"a non-zero status with a completed result", ending{status: completed, waitErr: errExit}, failed, "exit status 1", false},
		{"a non-zero status with a limited result", ending{status: limited, waitErr: errExit}, failed, "exit status 1", false},
		{"a non-zero status with no result", ending{waitErr: errExit, readErr: errNoResult}, failed, "exit status 1", false},
		{"status 0 with no result", ending{readErr: errNoResult}, failed, "wrote no result", false},
		{"a line that does not parse", ending{readErr: errors.New("a line of its output does not parse")}, failed, "does not parse", false},
		{"a line after the result", ending{status: completed, readErr: errors.New("it wrote a line after the result")}, failed, "after the result", false},
		{"a later step fails a completed result", ending{status: completed, later: errLater}, failed, "could not be stored", false},
		{"a later step fails a limited result", ending{status: limited, later: errLater}, failed, "could not be stored", true},
		// The stops.
		{"a cancel with a stopped result", ending{cancelled: true, status: stopped}, cancelled, "", false},
		{"a cancel and the adapter killed", ending{cancelled: true, waitErr: errExit, readErr: errNoResult}, cancelled, "", false},
		{"a cancel and a later step's error", ending{cancelled: true, status: stopped, later: errLater}, cancelled, "", false},
		{"a cancel with a limited result", ending{cancelled: true, status: limited}, cancelled, "", false},
		{"the wall-time limit and an exit with an error", ending{capped: true, waitErr: errExit, readErr: errNoResult}, capped, "", false},
		{"the runner's count at a cap and no result", ending{capped: true, readErr: errNoResult}, capped, "", false},
		{"the wall-time limit and a later step's error", ending{capped: true, status: stopped, later: errLater}, capped, "", false},
		{"the gateway's cap and a completed result", ending{gatewayCap: true, status: completed}, capped, "", false},
		{"the gateway's cap and an exit with an error", ending{gatewayCap: true, waitErr: errExit, readErr: errNoResult}, capped, "", false},
		{"the gateway's cap and a limited result", ending{gatewayCap: true, status: limited}, capped, "", false},
		// Usage that cannot be counted outranks everything.
		{"an unpriced figure and an exit with an error", ending{unpriced: errUnpriced, waitErr: errExit, readErr: errNoResult}, failed, "does not list the model", false},
		{"an unpriced figure at the runner's count", ending{unpriced: errUnpriced, capped: true, readErr: errNoResult}, failed, "does not list the model", false},
		{"an unpriced figure and a cancel", ending{unpriced: errUnpriced, cancelled: true, readErr: errNoResult}, failed, "does not list the model", false},
		{"an unpriced figure and a completed result", ending{unpriced: errUnpriced, status: completed}, failed, "does not list the model", false},
		{"an unpriced figure and a limited result", ending{unpriced: errUnpriced, status: limited}, failed, "does not list the model", false},
		{"totals that could not be read and a cancel", ending{totalsErr: errTotals, cancelled: true, status: stopped}, failed, "totals could not be read", false},
		{"totals that could not be read and the gateway's cap", ending{totalsErr: errTotals, gatewayCap: true, status: completed}, failed, "totals could not be read", false},
		{"totals that could not be read and a completed result", ending{totalsErr: errTotals, status: completed}, failed, "totals could not be read", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			got := decide(c.e)
			if got.outcome != c.outcome {
				t.Errorf("decide gives the outcome %v, want %v", got.outcome, c.outcome)
			}
			switch {
			case c.reason == "" && got.reason != nil:
				t.Errorf("decide gives the reason %q, want none", got.reason)
			case c.reason != "" && (got.reason == nil || !strings.Contains(got.reason.Error(), c.reason)):
				t.Errorf("decide gives the reason %v, want one that says %q", got.reason, c.reason)
			}
			if got.limited != c.limited {
				t.Errorf("decide says the provider's limit stopped the run: %v, want %v", got.limited, c.limited)
			}
		})
	}
}

// TestTheOutcomeIsTheSameWhateverTheCombination: for every combination of the
// facts of an ending, decide gives an outcome that keeps the invariants that
// hold whatever the precedence: only a failed outcome has a reason, a run that
// the provider's limit stopped is a failed one, and a run that succeeded had no
// stop, no failed fact and a completed result. The order in which the facts
// decide is the table of TestTheOutcomeOfEveryEnding.
//
// Verifies: END-003
func TestTheOutcomeIsTheSameWhateverTheCombination(t *testing.T) {
	t.Parallel()
	// Each dimension is the ways in which one fact can be; the endings are
	// every combination of them.
	dimensions := [][]func(*ending){
		{func(*ending) {}, func(e *ending) { e.unpriced = errUnpriced }},
		{func(*ending) {}, func(e *ending) { e.totalsErr = errTotals }},
		{func(*ending) {}, func(e *ending) { e.waitErr = errExit }},
		{func(*ending) {}, func(e *ending) { e.readErr = errNoResult }},
		{func(*ending) {}, func(e *ending) { e.later = errLater }},
		{func(e *ending) { e.status = noStatus }, func(e *ending) { e.status = completed }, func(e *ending) { e.status = failedRun },
			func(e *ending) { e.status = limited }, func(e *ending) { e.status = stopped }},
		{func(*ending) {}, func(e *ending) { e.cancelled = true }, func(e *ending) { e.capped = true }, func(e *ending) { e.gatewayCap = true }},
	}
	endings := []ending{{}}
	for _, ways := range dimensions {
		var next []ending
		for _, e := range endings {
			for _, set := range ways {
				combined := e
				set(&combined)
				next = append(next, combined)
			}
		}
		endings = next
	}
	for _, e := range endings {
		checkDecision(t, e)
	}
}

// checkDecision fails the test unless decide's decision on e keeps the
// invariants of requirement END-003 that do not depend on its order.
func checkDecision(t *testing.T, e ending) {
	t.Helper()
	got := decide(e)
	if (got.reason != nil) != (got.outcome == failed) {
		t.Errorf("decide(%+v) gives the reason %v with the outcome %v, want a reason for failed only", e, got.reason, got.outcome)
	}
	if got.limited && got.outcome != failed {
		t.Errorf("decide(%+v) says the provider's limit stopped the run, with the outcome %v, want failed", e, got.outcome)
	}
	clean := e.read() && !e.cancelled && !e.capped && !e.gatewayCap && e.status == completed
	if got.outcome == succeeded && !clean {
		t.Errorf("decide(%+v) gives the outcome succeeded, want it only for a run with no stop, no failed fact and a completed result", e)
	}
}

// TestAFactOfAFailedEndingIsNotARead: an ending whose adapter exited with an
// error, wrote no result, could not be priced or counted, or whose later step
// failed, is not one whose result was read, which is what keeps its tree and
// output (keepFor).
//
// Verifies: END-005
func TestAFactOfAFailedEndingIsNotARead(t *testing.T) {
	t.Parallel()
	if !(ending{status: completed}).read() || !(ending{cancelled: true, capped: true, gatewayCap: true, status: limited}).read() {
		t.Error("an ending with no failed fact is not a read, want a stop or a status to leave it one")
	}
	for name, e := range map[string]ending{
		"an exit with an error": {waitErr: errExit},
		"no result":             {readErr: errNoResult},
		"an unpriced figure":    {unpriced: errUnpriced},
		"unread totals":         {totalsErr: errTotals},
		"a later step's error":  {later: errLater},
	} {
		if e.read() {
			t.Errorf("an ending with %s is a read, want none", name)
		}
	}
}
