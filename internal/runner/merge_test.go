// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package runner

import (
	"slices"
	"strings"
	"testing"

	"google.golang.org/protobuf/proto"

	"form31.dev/form31/api/events"
	eventsv1alpha1 "form31.dev/form31/api/gen/form31/events/v1alpha1"
	harnessv1alpha1 "form31.dev/form31/api/gen/form31/harness/v1alpha1"
)

// headStateFixture returns a fixture whose invocation is a read of the head
// state of the head commit h2, which the fake forge adapter answers with the
// state of the commit commit.
func headStateFixture(t *testing.T, commit string) *fixture {
	t.Helper()
	f := newFixture(t, forgeReadMode)
	setFake(t, fakeAdapterOutput, `{"change":"1","value":{"commit":"`+commit+`","tree":"t","upToDate":true}}`)
	f.withForge(t)
	f.externalAction()
	f.doc.OutputMessage = "form31.facts.v1alpha1.HeadState"
	f.doc.ForgeAction = &harnessv1alpha1.ForgeAction{
		Kind: harnessv1alpha1.ForgeAction_KIND_HEAD_STATE, HeadCommit: &harnessv1alpha1.Commit{Name: "h2"}, Trunk: "main",
	}
	return f
}

// TestAHeadStateReadOfAnotherCommitFails: the runner fails a read of the head
// state whose output names another commit than the document's head commit, with
// no output, and passes the state of the head commit.
//
// Verifies: AMG-001
func TestAHeadStateReadOfAnotherCommitFails(t *testing.T) {
	t.Parallel()
	good := headStateFixture(t, "h2").runOne(t)
	if good.GetOutcome() != eventsv1alpha1.InvocationFinished_OUTCOME_SUCCEEDED || good.GetResult().GetOutput() == "" {
		t.Errorf("the read of h2 is %v with the output %q, want succeeded with an output", good.GetOutcome(), good.GetResult().GetOutput())
	}
	f := headStateFixture(t, "h1")
	report := f.runOne(t)
	if report.GetOutcome() != eventsv1alpha1.InvocationFinished_OUTCOME_FAILED || report.GetResult().GetOutput() != "" {
		t.Errorf("the read of h1 is %v with the output %q, want failed with none", report.GetOutcome(), report.GetResult().GetOutput())
	}
	if log := f.service.log(); !strings.Contains(log, "another commit") {
		t.Errorf("the log does not say that the state is of another commit; it is\n%s", log)
	}
}

// TestTheResultOfAnAgentRunNamesItsHarness: the result of an agent run names the
// harness adapter that ran it, the fallback's adapter when the fallback ran,
// and an external action's names none.
//
// Verifies: AMG-004
func TestTheResultOfAnAgentRunNamesItsHarness(t *testing.T) {
	t.Parallel()
	report := newFixture(t, "success").runOne(t)
	if got := report.GetResult().GetHarness(); got != fakeAdapterName {
		t.Errorf("the harness is %q, want %q", got, fakeAdapterName)
	}
	f := newFixture(t, "limited but the fallback")
	f.withFallback(t, false)
	if got := f.runOne(t).GetResult().GetHarness(); got != fallbackAdapterName {
		t.Errorf("the harness after the fallback is %q, want %q", got, fallbackAdapterName)
	}
	if got := headStateFixture(t, "h2").runOne(t).GetResult().GetHarness(); got != "" {
		t.Errorf("an external action names the harness %q, want none", got)
	}
}

// mergeMessage is the merge message of the merges of these tests.
const mergeMessage = "Plan a1\n\nSummary.\n\nSigned-off-by: J <j@example.com>\nForm31-Decision: d1"

// mergeFixture returns a fixture whose invocation is a merge with mergeMessage,
// which the fake forge adapter answers with out.
func mergeFixture(t *testing.T, out string) *fixture {
	t.Helper()
	f := newFixture(t, forgeReadMode)
	setFake(t, fakeAdapterOutput, out)
	f.withForge(t)
	f.externalAction()
	f.doc.ForgeAction.MergeMessage = mergeMessage
	return f
}

// TestAMergeIsReportedAsMergePerformed: the report of a merge that succeeds
// holds a merge.performed of the merge commit with its trailers, whose subject
// is the invocation.
//
// Verifies: AMG-008
func TestAMergeIsReportedAsMergePerformed(t *testing.T) {
	t.Parallel()
	f := mergeFixture(t, `{"commit":"m","trailers":[{"key":"Signed-off-by","value":"J <j@example.com>"},{"key":"Form31-Decision","value":"d1"}]}`)
	report := f.runOne(t)
	if report.GetOutcome() != eventsv1alpha1.InvocationFinished_OUTCOME_SUCCEEDED || len(report.GetEvents()) != 1 {
		t.Fatalf("the report is %v with the events %v, want succeeded with one; the log is\n%s", report.GetOutcome(), report.GetEvents(), f.service.log())
	}
	e := report.GetEvents()[0]
	if err := events.Validate(e); err != nil {
		t.Errorf("the event is not valid: %v", err)
	}
	var got eventsv1alpha1.MergePerformed
	if e.GetType() != events.TypeMergePerformed || e.GetProtoData().UnmarshalTo(&got) != nil ||
		e.GetSource() != "/runner" || e.GetAttributes()["subject"].GetCeString() != "plan-1/1" {
		t.Fatalf("the report holds %v, want the runner's merge.performed about plan-1/1", e)
	}
	want := &eventsv1alpha1.MergePerformed{Commit: "m", Trailers: []*eventsv1alpha1.MergePerformed_Trailer{
		{Key: "Signed-off-by", Value: "J <j@example.com>"}, {Key: "Form31-Decision", Value: "d1"},
	}}
	if !proto.Equal(&got, want) {
		t.Errorf("merge.performed is %v, want %v", &got, want)
	}
}

// TestAMergeWithNoCommitOrOtherTrailersFails: the runner fails a merge whose
// output has no commit, or trailers other than the merge message's in order,
// records no merge.performed and says why in the log.
//
// Verifies: AMG-008
func TestAMergeWithNoCommitOrOtherTrailersFails(t *testing.T) {
	t.Parallel()
	const signed = `{"key":"Signed-off-by","value":"J <j@example.com>"}`
	const decision = `{"key":"Form31-Decision","value":"d1"}`
	for name, tc := range map[string]struct{ out, why string }{
		"no commit":                 {`{"trailers":[` + signed + `,` + decision + `]}`, "no merge commit"},
		"without Form31-Decision":   {`{"commit":"m","trailers":[` + signed + `]}`, "trailers"},
		"in another order":          {`{"commit":"m","trailers":[` + decision + `,` + signed + `]}`, "trailers"},
		"with another value":        {`{"commit":"m","trailers":[` + signed + `,{"key":"Form31-Decision","value":"d2"}]}`, "trailers"},
		"with a trailer of its own": {`{"commit":"m","trailers":[` + signed + `,` + decision + `,` + decision + `]}`, "trailers"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			mergeFixture(t, tc.out).checkFailsWithNothing(t, tc.why)
		})
	}
}

// TestMergeStatusAsksTheForgeAdapter: MergeStatus starts the forge adapter of
// the configuration with the document's forge action changed to merge status
// and the output MergeStatus, and returns whether it merged and the commit.
//
// Verifies: AMG-009
func TestMergeStatusAsksTheForgeAdapter(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		out    string
		merged bool
		commit string
	}{
		"merged":     {`{"merged":true,"commit":"m"}`, true, "m"},
		"not merged": {`{}`, false, ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := mergeFixture(t, tc.out)
			out := &syncBuffer{}
			f.cfg.Output = out
			merged, commit, err := MergeStatus(t.Context(), f.cfg, f.doc)
			if err != nil || merged != tc.merged || commit != tc.commit {
				t.Fatalf("MergeStatus = %v, %q, %v; want %v, %q; the log is\n%s", merged, commit, err, tc.merged, tc.commit, out.buf.String())
			}
			checkAskedTheMergeStatus(t, f, out.buf.String())
		})
	}
}

// checkAskedTheMergeStatus checks that the forge adapter, whose log is log, got
// the merge status of the merge of f, which left the document as it was and
// reported nothing.
func checkAskedTheMergeStatus(t *testing.T, f *fixture, log string) {
	t.Helper()
	sent := sentInvocation(t, strings.ReplaceAll(log, "plan-1/1: ", ""))
	action := sent.GetForge().GetAction()
	if action.GetKind() != harnessv1alpha1.ForgeAction_KIND_MERGE_STATUS || action.GetMergeMessage() != mergeMessage ||
		action.GetHeadCommit().GetName() != "c" || sent.GetOutputSchema().GetMessage() != "form31.forge.v1alpha1.MergeStatus" {
		t.Errorf("the forge adapter got %v, want the merge status of the merge's head commit and message", sent)
	}
	if f.doc.GetForgeAction().GetKind() != harnessv1alpha1.ForgeAction_KIND_MERGE || f.doc.GetOutputMessage() != "form31.events.v1alpha1.MergePerformed" {
		t.Errorf("MergeStatus changed the document it was given: %v", f.doc)
	}
	if len(f.service.reports) != 0 {
		t.Errorf("MergeStatus reported %v, want nothing", f.service.reports)
	}
}

// TestMergeStatusGivesTheForgeAdapterTheTokenAndMasksIt: the forge adapter of a
// merge status has the token's variable, and the log of its run masks the value.
//
// Verifies: AMG-009, FRG-005
func TestMergeStatusGivesTheForgeAdapterTheTokenAndMasksIt(t *testing.T) {
	t.Parallel()
	f := newFixture(t, forgeTokenMode)
	f.withForge(t)
	f.externalAction()
	out := &syncBuffer{}
	f.cfg.Output = out
	if _, _, err := MergeStatus(t.Context(), f.cfg, f.doc); err != nil {
		t.Fatalf("MergeStatus: %v; the log is\n%s", err, out.buf.String())
	}
	log := out.buf.String()
	if !strings.Contains(log, heldBy(true, forgeValue)) || strings.Contains(log, forgeValue) || !strings.Contains(log, "value "+maskedCredential) {
		t.Errorf("the forge adapter did not have the token, or the log does not mask it; it is\n%s", log)
	}
}

// TestMergeStatusRefusesWhatItMayNotReadFrom: MergeStatus returns an error, and
// starts no adapter, for the document of a check; and returns one that says it
// reached the wall-time limit for a forge adapter that does not end before the
// limit, which the test fires through the seam, and one that names the status
// for a forge adapter that ends with the status failed.
//
// Verifies: GRD-006
func TestMergeStatusRefusesWhatItMayNotReadFrom(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		mode, why string
		change    func(*fixture)
	}{
		"a check's document": {forgeReadMode, "no external action", func(f *fixture) {
			f.doc.Component = &harnessv1alpha1.Component{Kind: harnessv1alpha1.Component_KIND_CHECK, Name: "spec"}
		}},
		"an external action with no forge action": {forgeReadMode, "no external action", func(f *fixture) { f.doc.ForgeAction = nil }},
		"the wall-time limit": {"sleep", "wall-time limit", func(f *fixture) {
			f.doc.Budget = &harnessv1alpha1.Usage{Tokens: 50_000, CostMicrodollars: 70_000, Seconds: 3_600}
			f.cfg.timers = timers{wall: firedAtOnce, grace: firedAtOnce}
		}},
		"a result that is not completed": {"failed", "STATUS_FAILED", func(*fixture) {}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := mergeFixture(t, `{}`)
			setFake(t, fakeAdapterMode, tc.mode)
			tc.change(f)
			merged, commit, err := MergeStatus(t.Context(), f.cfg, f.doc)
			if err == nil || !strings.Contains(err.Error(), tc.why) || merged || commit != "" {
				t.Errorf("MergeStatus = %v, %q, %v; want an error that says %q", merged, commit, err, tc.why)
			}
			if name == "a check's document" {
				f.checkNotStarted(t)
			}
		})
	}
}

// TestMergeStatusRefusesAWrongAdapterOrAnswer: MergeStatus returns an error for
// a forge adapter with another SHA-256, which it does not start, and for an
// output that does not parse or that is merged with no commit.
//
// Verifies: AMG-009
func TestMergeStatusRefusesAWrongAdapterOrAnswer(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		out, why string
		change   func(*Config)
	}{
		"another SHA-256":           {`{}`, "SHA-256", func(c *Config) { c.Forge.SHA256 = strings.Repeat("0", 64) }},
		"no forge adapter":          {`{}`, "no forge adapter", func(c *Config) { c.Forge = nil }},
		"an output that is no JSON": {`merged`, "does not parse", func(*Config) {}},
		"merged with no commit":     {`{"merged":true}`, "no merge commit", func(*Config) {}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := mergeFixture(t, tc.out)
			tc.change(&f.cfg)
			merged, commit, err := MergeStatus(t.Context(), f.cfg, f.doc)
			if err == nil || !strings.Contains(err.Error(), tc.why) || merged || commit != "" {
				t.Errorf("MergeStatus = %v, %q, %v; want an error that says %q", merged, commit, err, tc.why)
			}
			if slices.Contains([]string{"another SHA-256", "no forge adapter"}, name) {
				f.checkNotStarted(t)
			}
		})
	}
}
