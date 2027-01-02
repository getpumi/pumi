// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package kernel

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"

	"google.golang.org/protobuf/proto"

	"form31.dev/form31/api/events"
	attestationv1alpha1 "form31.dev/form31/api/gen/form31/attestation/v1alpha1"
	controlplanev1alpha1 "form31.dev/form31/api/gen/form31/controlplane/v1alpha1"
	eventsv1alpha1 "form31.dev/form31/api/gen/form31/events/v1alpha1"
	harnessv1alpha1 "form31.dev/form31/api/gen/form31/harness/v1alpha1"
	cloudeventsv1 "form31.dev/form31/api/gen/io/cloudevents/v1"
)

// fakeTrunk is a CheckTrunk that records each call in the calls of the
// client and gives the commits of unattested as unattested, or err.
type fakeTrunk struct {
	c          *scriptClient
	unattested []string
	err        error
	checks     int
	given      []map[string]*cloudeventsv1.CloudEvent
	// head is the trunk commit of the reports, and reached the commit that
	// each check was given as the one the last check reached.
	head    string
	reached []string
}

func (f *fakeTrunk) check(_ context.Context, decisions map[string]*cloudeventsv1.CloudEvent, reached string) (*attestationv1alpha1.TrunkReport, error) {
	f.checks++
	f.reached = append(f.reached, reached)
	f.c.calls = append(f.c.calls, "check")
	f.given = append(f.given, maps.Clone(decisions))
	if f.err != nil {
		return nil, f.err
	}
	report := &attestationv1alpha1.TrunkReport{TrunkCommit: f.head}
	for _, commit := range f.unattested {
		report.Commits = append(report.Commits, &attestationv1alpha1.TrunkReport_Commit{
			Commit: commit, Status: attestationv1alpha1.TrunkReport_Commit_STATUS_UNATTESTED, Reason: "by hand: " + commit,
		})
	}
	report.Commits = append(report.Commits, &attestationv1alpha1.TrunkReport_Commit{
		Commit: "merged-1", Status: attestationv1alpha1.TrunkReport_Commit_STATUS_ATTESTED, Decision: "d",
	})
	return report, nil
}

// trunkKernel returns a kernel of the first workflow that checks the trunk with
// f and reads the trunk from a fixed head.
func trunkKernel(t *testing.T, f *fakeTrunk) *kernel {
	t.Helper()
	k, _ := pushKernel(t, f.c)
	cfg := k.cfg
	cfg.CheckTrunk = f.check
	cfg.Trunk = func(context.Context) (TrunkHead, error) { return TrunkHead{Tree: inputTree, Commit: "c0"}, nil }
	again, err := newKernel(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return again
}

// started starts the kernel on the log of evs.
func started(t *testing.T, k *kernel, evs ...*cloudeventsv1.CloudEvent) {
	t.Helper()
	var known []*controlplanev1alpha1.Entry
	for i, e := range evs {
		known = append(known, &controlplanev1alpha1.Entry{Event: e, Position: uint64(i + 1)})
	}
	if err := k.start(t.Context(), known); err != nil {
		t.Fatal(err)
	}
}

// logEvent returns an event of the log about subject.
func logEvent(t *testing.T, id, subject string, data proto.Message) *cloudeventsv1.CloudEvent {
	t.Helper()
	e, err := events.New(data, events.Attributes{ID: id, Source: "/test", Subject: subject, Tenant: "kernel"})
	if err != nil {
		t.Fatal(err)
	}
	return e
}

// unattestedOf returns the trunk.unattested that c appended, as
// "<subject> <commit> <reason>".
func unattestedOf(t *testing.T, c *scriptClient) []string {
	t.Helper()
	var out []string
	for _, e := range c.appended {
		if e.GetType() != events.TypeTrunkUnattested {
			continue
		}
		var data eventsv1alpha1.TrunkUnattested
		if err := unpack(e, &data); err != nil {
			t.Fatal(err)
		}
		if e.GetSource() != Source {
			t.Errorf("the source is %q, want the kernel's", e.GetSource())
		}
		out = append(out, subjectOf(e)+" "+data.GetCommit()+" "+data.GetReason())
	}
	slices.Sort(out)
	return out
}

// TestTheKernelChecksTheTrunkWhenItStartsAndBeforeAPlanStarts: the check comes
// before the first invocation of a plan, and each unattested commit gets one
// trunk.unattested.
//
// Verifies: TRK-006, TRK-007
func TestTheKernelChecksTheTrunkWhenItStartsAndBeforeAPlanStarts(t *testing.T) {
	t.Parallel()
	f := &fakeTrunk{c: &scriptClient{}, unattested: []string{"h2", "h1"}}
	k := trunkKernel(t, f)
	started(t, k, logEvent(t, "add", "a1", &eventsv1alpha1.PlanAdded{Plan: "a1", Track: "a"}))
	requested := slices.Index(f.c.calls, "append:invocation.requested")
	if requested < 0 {
		t.Fatalf("no invocation was requested: %v", f.c.calls)
	}
	if first := slices.Index(f.c.calls, "check"); first < 0 || first > requested || f.checks < 2 {
		t.Errorf("the calls are %v, want a check at the start and one before the plan starts", f.c.calls)
	}
	want := []string{"h1 h1 by hand: h1", "h2 h2 by hand: h2"}
	if got := unattestedOf(t, f.c); !slices.Equal(got, want) {
		t.Errorf("trunk.unattested %q, want %q", got, want)
	}
}

// TestTheKernelChecksAgainAfterAMerge: a merge.performed runs the check, which
// records only the commits not checked before.
//
// Verifies: TRK-006, TRK-007
func TestTheKernelChecksAgainAfterAMerge(t *testing.T) {
	t.Parallel()
	f := &fakeTrunk{c: &scriptClient{}, unattested: []string{"h1"}}
	k := trunkKernel(t, f)
	started(t, k)
	before := f.checks
	f.unattested = []string{"h2", "h1"}
	merged := logEvent(t, "merged", "i", &eventsv1alpha1.MergePerformed{Commit: "merged-1"})
	if err := k.handle(t.Context(), &controlplanev1alpha1.Entry{Event: merged, Position: 7}); err != nil {
		t.Fatal(err)
	}
	if f.checks != before+1 {
		t.Errorf("%d checks after the merge, want %d", f.checks, before+1)
	}
	want := []string{"h1 h1 by hand: h1", "h2 h2 by hand: h2"}
	if got := unattestedOf(t, f.c); !slices.Equal(got, want) {
		t.Errorf("trunk.unattested %q, want %q", got, want)
	}
}

// TestARestartedKernelRecordsNoCommitTwice: a commit that a trunk.unattested of
// the log names gets none.
//
// Verifies: TRK-007
func TestARestartedKernelRecordsNoCommitTwice(t *testing.T) {
	t.Parallel()
	f := &fakeTrunk{c: &scriptClient{}, unattested: []string{"h2", "h1"}}
	started(t, trunkKernel(t, f), logEvent(t, "u", "h1", &eventsv1alpha1.TrunkUnattested{Commit: "h1", Reason: "r"}))
	if got, want := unattestedOf(t, f.c), []string{"h2 h2 by hand: h2"}; !slices.Equal(got, want) {
		t.Errorf("trunk.unattested %q, want %q", got, want)
	}
}

// TestTheCheckGetsTheDecisionOfEachMergeFromTheLog: the check gets, by commit,
// the decision.made that the Form31-Decision of each merge.performed names.
//
// Verifies: TRK-009
func TestTheCheckGetsTheDecisionOfEachMergeFromTheLog(t *testing.T) {
	t.Parallel()
	f := &fakeTrunk{c: &scriptClient{}}
	k := trunkKernel(t, f)
	made := logEvent(t, "d1", "a1", &eventsv1alpha1.DecisionMade{Action: "merge", Plan: "a1"})
	f.c.made = map[uint64]*cloudeventsv1.CloudEvent{1: made}
	started(t, k, made, logEvent(t, "m1", "i", &eventsv1alpha1.MergePerformed{
		Commit: "merged-1", Trailers: []*eventsv1alpha1.MergePerformed_Trailer{{Key: "Form31-Decision", Value: "d1"}},
	}))
	if len(f.given) == 0 || !proto.Equal(f.given[0]["merged-1"], made) || len(f.given[0]) != 1 {
		t.Errorf("the check was given %v, want the decision of merged-1", f.given)
	}
}

// TestAFailedTrunkCheckStopsNothing: its error goes to TrunkCheckFailed, the
// plan goes on, and the next check checks the commits again.
//
// Verifies: TRK-006
func TestAFailedTrunkCheckStopsNothing(t *testing.T) {
	t.Parallel()
	f := &fakeTrunk{c: &scriptClient{}, unattested: []string{"h1"}, err: errors.New("no trunk")}
	k := trunkKernel(t, f)
	var failed []string
	k.cfg.TrunkCheckFailed = func(err error) { failed = append(failed, err.Error()) }
	started(t, k, logEvent(t, "add", "a1", &eventsv1alpha1.PlanAdded{Plan: "a1", Track: "a"}))
	if len(failed) == 0 || !strings.Contains(failed[0], "no trunk") {
		t.Errorf("TrunkCheckFailed got %q", failed)
	}
	if !slices.Contains(f.c.calls, "append:invocation.requested") {
		t.Errorf("the plan did not start: %v", f.c.calls)
	}
	if got := unattestedOf(t, f.c); len(got) != 0 {
		t.Errorf("trunk.unattested %q after a failed check", got)
	}
	f.err = nil
	merged := logEvent(t, "merged", "i", &eventsv1alpha1.MergePerformed{Commit: "merged-1"})
	if err := k.handle(t.Context(), &controlplanev1alpha1.Entry{Event: merged, Position: 20}); err != nil {
		t.Fatal(err)
	}
	if got, want := unattestedOf(t, f.c), []string{"h1 h1 by hand: h1"}; !slices.Equal(got, want) {
		t.Errorf("trunk.unattested %q, want %q", got, want)
	}
}

// TestThePushAndTheMergeCarryTheStart: the forge action of a push and of a
// merge has the start that the wiring gives, and no other action has one.
//
// Verifies: TRK-008
func TestThePushAndTheMergeCarryTheStart(t *testing.T) {
	t.Parallel()
	k, r := pushKernel(t, &scriptClient{})
	k.cfg.Start = func(context.Context) (string, error) { return "c1", nil }
	for state, want := range map[string]string{"pushing": "c1", "archived-pushing": "c1", "merging": "c1", "outside-checks": ""} {
		action := documentOfState(t, k, r, state).GetForgeAction()
		if action.GetKind() == harnessv1alpha1.ForgeAction_KIND_UNSPECIFIED {
			t.Fatalf("%s has no forge action", state)
		}
		if got := action.GetStart(); got != want {
			t.Errorf("the forge action of %s has the start %q, want %q", state, got, want)
		}
	}
}

// TestARestartChecksTheTrunkOnceForTheMergesOfItsLog: the merge.performed
// events of the log the kernel starts on run no check of their own.
//
// Verifies: TRK-006
func TestARestartChecksTheTrunkOnceForTheMergesOfItsLog(t *testing.T) {
	t.Parallel()
	f := &fakeTrunk{c: &scriptClient{}}
	started(t, trunkKernel(t, f),
		logEvent(t, "m1", "i1", &eventsv1alpha1.MergePerformed{Commit: "merged-1"}),
		logEvent(t, "m2", "i2", &eventsv1alpha1.MergePerformed{Commit: "merged-2"}))
	if f.checks != 1 {
		t.Errorf("%d checks at the start, want 1", f.checks)
	}
}

// TestACheckEndedByTheKernelsStopIsNotReportedAsFailed: a check whose error
// comes from a cancelled context is not given to TrunkCheckFailed.
//
// Verifies: TRK-006
func TestACheckEndedByTheKernelsStopIsNotReportedAsFailed(t *testing.T) {
	t.Parallel()
	f := &fakeTrunk{c: &scriptClient{}, err: context.Canceled}
	k := trunkKernel(t, f)
	var failed []error
	k.cfg.TrunkCheckFailed = func(err error) { failed = append(failed, err) }
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := k.checkTrunk(ctx); err != nil {
		t.Fatal(err)
	}
	if len(failed) != 0 {
		t.Errorf("TrunkCheckFailed got %v after the kernel stopped", failed)
	}
}

// TestALaterCheckIsGivenTheCommitTheLastCheckReached: the kernel gives each
// check the trunk commit of the last check that succeeded, and none before
// its first.
//
// Verifies: TRK-006
func TestALaterCheckIsGivenTheCommitTheLastCheckReached(t *testing.T) {
	t.Parallel()
	f := &fakeTrunk{c: &scriptClient{}, head: "c1"}
	k := trunkKernel(t, f)
	started(t, k)
	f.head, f.err = "c2", errors.New("no trunk")
	if err := k.checkTrunk(t.Context()); err != nil {
		t.Fatal(err)
	}
	f.err = nil
	for range 2 {
		if err := k.checkTrunk(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	if want := []string{"", "c1", "c1", "c2"}; !slices.Equal(f.reached, want) {
		t.Errorf("the checks were given %q, want %q", f.reached, want)
	}
}
