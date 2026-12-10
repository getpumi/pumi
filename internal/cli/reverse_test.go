// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Pumi Authors

package cli

import (
	"strings"
	"testing"

	"getpumi.dev/pumi/api/events"
	eventsv1alpha1 "getpumi.dev/pumi/api/gen/pumi/events/v1alpha1"
	harnessv1alpha1 "getpumi.dev/pumi/api/gen/pumi/harness/v1alpha1"
)

// deferral is a deferral that an implementing run asked for.
func deferral() *harnessv1alpha1.ExceptionRequest {
	return &harnessv1alpha1.ExceptionRequest{
		Kind: harnessv1alpha1.ExceptionRequest_KIND_DEFERRAL, Rule: "0092", Reason: "no runner", Task: "3.2", Deferred: "the Windows build",
	}
}

// rulingLog is a log of plans that wait for approval after rulings: p1, whose
// plan review dispute (planReviewRuling) an arbitration ruled for from other
// makers and whose deferral of the Windows build (deferralRuling) it ruled for
// from the same maker, on the tree tree-9; p2, with no ruling; and p3, with a
// ruling, in implementing.
type rulingLog struct {
	*fakeLog
	planReviewRuling, deferralRuling, request string
}

// newRulingLog returns the log of the plans above.
func newRulingLog(t *testing.T) *rulingLog {
	t.Helper()
	f := &fakeLog{t: t}
	for _, name := range []string{"p1", "p2", "p3"} {
		f.add(events.New(&eventsv1alpha1.PlanAdded{Plan: name, Track: "t"}, f.next()))
	}
	f.add(events.New(requested(t, "p1", "p1/9", "tree-9", ""), f.next()))
	l := &rulingLog{fakeLog: f, planReviewRuling: f.next().ID}
	f.add(events.New(&eventsv1alpha1.ArbitrationRuled{
		Plan: "p1", Matter: "planReview", Tree: "tree-9", ForWork: true, OtherMakers: true, Reason: "the plan is sound",
	}, f.next()))
	l.request = f.next().ID
	f.add(events.New(&eventsv1alpha1.ExceptionRequested{
		Plan: "p1", Invocation: "p1/9", ModelRole: "implementer", State: "implementing", Request: deferral(), Tree: "tree-9",
	}, f.next()))
	l.deferralRuling = f.next().ID
	f.add(events.New(&eventsv1alpha1.ArbitrationRuled{
		Plan: "p1", Matter: l.request, Tree: "tree-9", ForWork: true, Reason: "no runner exists",
	}, f.next()))
	f.add(events.New(&eventsv1alpha1.ArbitrationRuled{Plan: "p3", Matter: "conformance", Tree: "tree-3", Reason: "FOO-002 has no code"}, f.next()))
	for _, name := range []string{"p1", "p2"} {
		f.add(events.New(&eventsv1alpha1.TransitionFired{Plan: name, FromState: "implementing", ToState: "awaiting-approval", Trigger: "result"}, f.next()))
	}
	f.add(events.New(&eventsv1alpha1.TransitionFired{Plan: "p3", FromState: "planning", ToState: "implementing", Trigger: "result"}, f.next()))
	return l
}

// Verifies: RVS-001
func TestStatusListsEveryRulingOfAPlanThatAwaitsFinalApproval(t *testing.T) {
	t.Parallel()
	l := newRulingLog(t)
	out := statusRun(t, l.fakeLog, exceptionWorkflow)
	want := strings.Join([]string{
		"",
		"Rulings: p1",
		"- " + l.planReviewRuling + ": the gate `planReview`, for the work, from other makers; reason: the plan is sound",
		"- " + l.deferralRuling + ": the request for the deferral, rule `0092`, deferred work: the Windows build, for the work, not from other makers; reason: no runner exists",
		"Reverse a ruling with `pumi reverse p1 <ruling> <reason>`.",
		"",
		"Rulings: p2",
		"- none",
		"Reverse a ruling with `pumi reverse p2 <ruling> <reason>`.",
		"",
	}, "\n")
	if !strings.Contains(out, want) {
		t.Errorf("pumi status wrote\n%s\nwant it to hold\n%s", out, want)
	}
	if strings.Contains(out, "Rulings: p3") || strings.Contains(out, "FOO-002") {
		t.Errorf("pumi status lists the rulings of a plan that does not await approval:\n%s", out)
	}
}

// Verifies: RVS-001
func TestStatusListsTheRulingsOfACommandRequestAndAReversedRuling(t *testing.T) {
	t.Parallel()
	l := newRulingLog(t)
	l.add(events.New(&eventsv1alpha1.GrantRequested{
		Plan: "p1", Invocation: "p1/9", ModelRole: "implementer", State: "implementing",
		Commands: []*eventsv1alpha1.GrantRequested_Command{{Command: "make license", Reason: "r", Task: "3.1"}},
	}, l.next()))
	request := l.fakeLog.entries[len(l.entries)-1].GetEvent().GetId()
	l.add(events.New(&eventsv1alpha1.ArbitrationRuled{Plan: "p1", Matter: request, Tree: "tree-9", Reason: "make test runs it"}, l.next()))
	ruling := l.fakeLog.entries[len(l.entries)-1].GetEvent().GetId()
	l.add(events.New(&eventsv1alpha1.RulingReversed{
		Plan: "p1", Ruling: l.planReviewRuling, Person: "michael@example.com", Reason: "the plan misses FOO-002", Tree: "tree-9",
	}, l.next()))
	out := statusRun(t, l.fakeLog, exceptionWorkflow)
	for _, want := range []string{
		"- " + ruling + ": the request for the commands `make license`, against the work, not from other makers; reason: make test runs it",
		"- " + l.planReviewRuling + ": the gate `planReview`, for the work, from other makers; reason: the plan is sound; reversed by michael@example.com: the plan misses FOO-002",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("pumi status wrote\n%s\nwant it to hold %q", out, want)
		}
	}
	if n := strings.Count(out, "reversed by"); n != 1 {
		t.Errorf("pumi status says %d rulings were reversed, want 1:\n%s", n, out)
	}
}

// reverseRun runs pumi reverse with args on log, with a wiring whose tree of the
// entries is tree-entries, and returns the tree and entries it was asked for,
// the output and the error.
func reverseRun(t *testing.T, log *fakeLog, args ...string) (asked []any, out string, err error) {
	t.Helper()
	return approvalRun(t, log, "reverse", args...)
}

// Verifies: RVS-002
func TestAPersonReversesARulingWithAReasonOnThePlansTree(t *testing.T) {
	t.Parallel()
	l := newRulingLog(t)
	_, out, err := reverseRun(t, l.fakeLog, "p1", l.planReviewRuling, "the", "plan\nmisses", "FOO-002")
	if err != nil {
		t.Fatalf("pumi reverse: %v\n%s", err, out)
	}
	data, subjects := appendedEvents(t, l.fakeLog)
	want := &eventsv1alpha1.RulingReversed{
		Plan: "p1", Ruling: l.planReviewRuling, Person: "person@example.com", Reason: "the plan misses FOO-002", Tree: "tree-9",
	}
	got, ok := data[0].(*eventsv1alpha1.RulingReversed)
	if len(data) != 1 || !ok || subjects[0] != "p1" || got.GetPlan() != want.GetPlan() || got.GetRuling() != want.GetRuling() ||
		got.GetPerson() != want.GetPerson() || got.GetReason() != want.GetReason() || got.GetTree() != want.GetTree() ||
		got.GetEntriesTree() != "" || len(got.GetTreeChanges()) != 0 {
		t.Errorf("the person appended %v with the subjects %v, want %v for p1", data, subjects, want)
	}
	if !strings.Contains(out, l.planReviewRuling) {
		t.Errorf("pumi reverse wrote %q, want it to name the ruling", out)
	}
}

// Verifies: RVS-002
func TestAReversalThatIsRefusedAppendsNothing(t *testing.T) {
	t.Parallel()
	l := newRulingLog(t)
	l.add(events.New(&eventsv1alpha1.RulingReversed{Plan: "p1", Ruling: l.deferralRuling, Person: "someone", Reason: "no", Tree: "tree-9"}, l.next()))
	for name, tc := range map[string]struct {
		args []string
		want string
	}{
		"no reason":                 {[]string{"p1", l.planReviewRuling}, "needs a reason"},
		"a blank reason":            {[]string{"p1", l.planReviewRuling, " "}, "needs a reason"},
		"a plan in another state":   {[]string{"p3", "x", "why"}, "reversed at final approval"},
		"a ruling of another plan":  {[]string{"p2", l.planReviewRuling, "why"}, "has no ruling"},
		"an id that is no ruling":   {[]string{"p1", "event-1", "why"}, "has no ruling"},
		"a plan the log lacks":      {[]string{"p9", l.planReviewRuling, "why"}, "no plan p9"},
		"a ruling reversed already": {[]string{"p1", l.deferralRuling, "why"}, "reversed already"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			before := len(l.appends)
			_, _, err := reverseRun(t, l.fakeLog, tc.args...)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("pumi reverse %v = %v, want an error that holds %q", tc.args, err, tc.want)
			}
			if len(l.appends) != before {
				t.Errorf("pumi reverse %v appended %d events, want none", tc.args, len(l.appends)-before)
			}
		})
	}
}

// Verifies: RVS-002, RVS-007
func TestARulingForAnExceptionWithEntriesIsNotReversed(t *testing.T) {
	t.Parallel()
	f := exceptionLog(t, licenseRequest(), "awaiting-approval")
	f.add(events.New(requested(t, "p1", "p1/9", "tree-9", ""), f.next()))
	before := len(f.appends)
	_, _, err := reverseRun(t, f, "p1", "event-3", "why")
	if err == nil || !strings.Contains(err.Error(), "own answer") {
		t.Errorf("pumi reverse = %v, want an error that says a person's own answer decided it", err)
	}
	if len(f.appends) != before {
		t.Errorf("pumi reverse appended %d events, want none", len(f.appends)-before)
	}
}

// Verifies: RVS-007
func TestAReversalOfARulingAgainstAnExceptionWithEntriesCarriesTheEntriesTree(t *testing.T) {
	t.Parallel()
	f := &fakeLog{t: t}
	f.add(events.New(&eventsv1alpha1.PlanAdded{Plan: "p1", Track: "t"}, f.next()))
	f.add(events.New(requested(t, "p1", "p1/9", "tree-9", ""), f.next()))
	f.add(events.New(&eventsv1alpha1.ExceptionRequested{
		Plan: "p1", Invocation: "p1/9", ModelRole: "implementer", State: "implementing", Request: licenseRequest(), Tree: "tree-9",
	}, f.next()))
	ruling := f.next().ID
	f.add(events.New(&eventsv1alpha1.ArbitrationRuled{Plan: "p1", Matter: "event-3", Tree: "tree-9", Reason: "the standard library suffices"}, f.next()))
	f.add(events.New(&eventsv1alpha1.TransitionFired{Plan: "p1", FromState: "request-ruling", ToState: "awaiting-approval", Trigger: "result"}, f.next()))
	asked, out, err := reverseRun(t, f, "p1", ruling, "the module is needed")
	if err != nil {
		t.Fatalf("pumi reverse: %v\n%s", err, out)
	}
	var entries []*harnessv1alpha1.ExceptionRequest_Entry
	if len(asked) == 2 {
		entries, _ = asked[1].([]*harnessv1alpha1.ExceptionRequest_Entry)
	}
	if len(asked) != 2 || asked[0] != "tree-9" || len(entries) != 1 || entries[0].GetPath() != ".pumi/license-exceptions.json" {
		t.Errorf("the wiring was asked for %v, want the plan's tree tree-9 and the entry", asked)
	}
	data, _ := appendedEvents(t, f)
	got, ok := data[0].(*eventsv1alpha1.RulingReversed)
	if len(data) != 1 || !ok || got.GetRuling() != ruling || got.GetTree() != "tree-9" || got.GetEntriesTree() != "tree-entries" ||
		len(got.GetTreeChanges()) != 1 || got.GetTreeChanges()[0].GetPath() != ".pumi/license-exceptions.json" || got.GetTreeChanges()[0].GetObject() != "object-1" {
		t.Errorf("the person appended %v, want a reversal on tree-9 with tree-entries and the entry's change", data)
	}
}

// TestARulingReversedOnAnEarlierTreeIsReversedAgain: a reversal on an earlier
// tree, which the kernel denied, does not keep a person from reversing the ruling
// on the tree that now waits for approval (requirement RVS-002, decision 0489).
//
// Verifies: RVS-002
func TestARulingReversedOnAnEarlierTreeIsReversedAgain(t *testing.T) {
	t.Parallel()
	l := newRulingLog(t)
	l.add(events.New(&eventsv1alpha1.RulingReversed{Plan: "p1", Ruling: l.deferralRuling, Person: "someone", Reason: "no", Tree: "tree-8"}, l.next()))
	before := len(l.appends)
	if _, out, err := reverseRun(t, l.fakeLog, "p1", l.deferralRuling, "why"); err != nil {
		t.Fatalf("pumi reverse of a ruling reversed on tree-8, with tree-9 waiting: %v\n%s", err, out)
	}
	if n := len(l.appends) - before; n != 1 {
		t.Errorf("pumi reverse appended %d events, want one", n)
	}
}
