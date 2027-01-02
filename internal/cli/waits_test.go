// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package cli

import (
	"strings"
	"testing"
	"time"

	"form31.dev/form31/api/events"
	eventsv1alpha1 "form31.dev/form31/api/gen/form31/events/v1alpha1"
)

// rowOf returns the line of the plans' table of out that starts with plan.
func rowOf(t *testing.T, out, plan string) []string {
	t.Helper()
	for line := range strings.SplitSeq(out, "\n") {
		if fields := strings.Fields(line); len(fields) > 0 && fields[0] == plan {
			return fields
		}
	}
	t.Fatalf("f31 status wrote no line for the plan %s:\n%s", plan, out)
	return nil
}

// TestStatusShowsTheCauseOfAnOpenWait: for a plan whose last transition.fired
// has a wait cause, f31 status shows the cause in words and the time of that
// event; it shows no cause for a plan that runs, and none for a plan whose wait
// ended at a later transition.fired.
//
// Verifies: WAI-004, WAI-005
func TestStatusShowsTheCauseOfAnOpenWait(t *testing.T) {
	t.Parallel()
	start := time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC)
	f := &fakeLog{t: t}
	for _, plan := range []string{"waits", "runs", "answered"} {
		f.add(events.New(&eventsv1alpha1.PlanAdded{Plan: plan, Track: "t"}, f.next()))
	}
	f.addAt(start)(events.New(&eventsv1alpha1.TransitionFired{
		Plan: "waits", FromState: "planning", ToState: "waiting-for-you", Trigger: "result", Gate: "mergeApproval",
		WaitCause: eventsv1alpha1.WaitCause_WAIT_CAUSE_APPROVAL,
	}, f.next()))
	f.addAt(start)(events.New(&eventsv1alpha1.TransitionFired{Plan: "runs", FromState: "x", ToState: "planning", Trigger: "result"}, f.next()))
	f.addAt(start)(events.New(&eventsv1alpha1.TransitionFired{
		Plan: "answered", FromState: "planning", ToState: "waiting-for-you", Trigger: "failed", Action: "escalate",
		WaitCause: eventsv1alpha1.WaitCause_WAIT_CAUSE_ATTEMPTS,
	}, f.next()))
	f.addAt(start.Add(30 * time.Minute))(events.New(&eventsv1alpha1.TransitionFired{
		Plan: "answered", FromState: "waiting-for-you", ToState: "planning", Trigger: "escalation.resolved", Action: "resume",
	}, f.next()))
	out := statusRun(t, f, approvalWorkflow)

	waits := strings.Join(rowOf(t, out, "waits"), " ")
	for _, want := range []string{"approval", "2026-12-11T10:00:00Z"} {
		if !strings.Contains(waits, want) {
			t.Errorf("the line of the plan that waits is %q, want it to hold %q", waits, want)
		}
	}
	for _, plan := range []string{"runs", "answered"} {
		row := strings.Join(rowOf(t, out, plan), " ")
		for _, notWant := range []string{"approval", "attempts", "2026-12-11"} {
			if strings.Contains(row, notWant) {
				t.Errorf("the line of the plan %s is %q, want no cause or time (%q)", plan, row, notWant)
			}
		}
	}
}

// TestStatusShowsTheCauseAloneForAnEventWithNoTime: for a plan whose last
// transition.fired has a wait cause and no time, f31 status shows the cause in
// words alone, with no time.
//
// Verifies: WAI-005
func TestStatusShowsTheCauseAloneForAnEventWithNoTime(t *testing.T) {
	t.Parallel()
	f := &fakeLog{t: t}
	f.add(events.New(&eventsv1alpha1.PlanAdded{Plan: "p", Track: "t"}, f.next()))
	f.add(events.New(&eventsv1alpha1.TransitionFired{
		Plan: "p", FromState: "planning", ToState: "waiting-for-you", Trigger: "failed", Action: "escalate",
		WaitCause: eventsv1alpha1.WaitCause_WAIT_CAUSE_CAP,
	}, f.next()))
	row := rowOf(t, statusRun(t, f, approvalWorkflow), "p")
	joined := strings.Join(row, " ")
	if !strings.Contains(joined, "cap reached") {
		t.Errorf("the line of the plan is %q, want it to hold the cause", joined)
	}
	for _, notWant := range []string{"since", "0001-01-01"} {
		if strings.Contains(joined, notWant) {
			t.Errorf("the line of the plan is %q, want no time (%q)", joined, notWant)
		}
	}
}

// TestStatusNamesEveryCauseInWords: f31 status names each wait cause in words.
//
// Verifies: WAI-005
func TestStatusNamesEveryCauseInWords(t *testing.T) {
	t.Parallel()
	for cause, want := range map[eventsv1alpha1.WaitCause]string{
		eventsv1alpha1.WaitCause_WAIT_CAUSE_QUESTION: "question",
		eventsv1alpha1.WaitCause_WAIT_CAUSE_APPROVAL: "approval",
		eventsv1alpha1.WaitCause_WAIT_CAUSE_ATTEMPTS: "attempts used up",
		eventsv1alpha1.WaitCause_WAIT_CAUSE_CAP:      "cap reached",
		eventsv1alpha1.WaitCause_WAIT_CAUSE_FAILED:   "failed run",
		eventsv1alpha1.WaitCause_WAIT_CAUSE_IN_DOUBT: "in doubt",
	} {
		f := &fakeLog{t: t}
		f.add(events.New(&eventsv1alpha1.PlanAdded{Plan: "p", Track: "t"}, f.next()))
		f.addAt(time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC))(events.New(&eventsv1alpha1.TransitionFired{
			Plan: "p", FromState: "planning", ToState: "planning", Trigger: "failed", Action: "escalate", WaitCause: cause,
		}, f.next()))
		if row := strings.Join(rowOf(t, statusRun(t, f, approvalWorkflow), "p"), " "); !strings.Contains(row, want+" since 2026-12-11T10:00:00Z") {
			t.Errorf("the line for the cause %v is %q, want it to hold %q since the time", cause, row, want)
		}
	}
}
