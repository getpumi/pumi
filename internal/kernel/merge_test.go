// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package kernel

import (
	"context"
	"errors"
	"io/fs"
	"slices"
	"strings"
	"testing"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	"form31.dev/form31/api/events"
	controlplanev1alpha1 "form31.dev/form31/api/gen/form31/controlplane/v1alpha1"
	eventsv1alpha1 "form31.dev/form31/api/gen/form31/events/v1alpha1"
	harnessv1alpha1 "form31.dev/form31/api/gen/form31/harness/v1alpha1"
	runnerv1alpha1 "form31.dev/form31/api/gen/form31/runner/v1alpha1"
	cloudeventsv1 "form31.dev/form31/api/gen/io/cloudevents/v1"
	"form31.dev/form31/internal/shared"
)

// signOff is the sign-off of the plan of the merge tests.
const signOff = "Jane <jane@example.com>"

// mergeGate is a control plane whose decisions are made at the log head l1 in
// the enforced mode, and that records the head commit that the keys of the last
// decision of each action named.
type mergeGate struct {
	*scriptClient
	headCommits map[string]string
}

func (g *mergeGate) Decide(ctx context.Context, req *controlplanev1alpha1.DecideRequest) (*controlplanev1alpha1.DecideResponse, error) {
	g.headCommits[req.GetAction()] = req.GetKeys().GetHeadCommit()
	res, err := g.scriptClient.Decide(ctx, req)
	if err != nil {
		return nil, err
	}
	e := g.made[res.GetPosition()]
	var data eventsv1alpha1.DecisionMade
	if err := unpack(e, &data); err != nil {
		return nil, err
	}
	data.LogHead, data.Mode, data.PolicySetDigest = "l1", eventsv1alpha1.DecisionMade_MODE_ENFORCED, "digest-1"
	remade, err := events.New(&data, events.Attributes{
		ID: e.GetId(), Source: e.GetSource(), Subject: req.GetPlan(), Tenant: "kernel", Cause: req.GetCause(),
	})
	if err != nil {
		return nil, err
	}
	g.made[res.GetPosition()] = remade
	return res, nil
}

// mergePlan is a kernel with the plan a1, whose events the test keeps, so that
// another kernel can read them again.
type mergePlan struct {
	k    *kernel
	r    *planRun
	gate *mergeGate
	log  []*cloudeventsv1.CloudEvent
}

// newMergePlan returns the plan a1 with the sign-off signoff, of a kernel of the
// version v1.
func newMergePlan(t *testing.T, signoff string) *mergePlan {
	t.Helper()
	gate := &mergeGate{scriptClient: &scriptClient{}, headCommits: map[string]string{}}
	k, r := pushKernel(t, gate.scriptClient)
	k.cfg.Client = gate
	r.signedOffBy = signoff
	return &mergePlan{k: k, r: r, gate: gate}
}

// follow lets the kernel follow e and keeps it.
func (p *mergePlan) follow(t *testing.T, e *cloudeventsv1.CloudEvent) {
	t.Helper()
	p.log = append(p.log, e)
	if err := p.k.follow(e); err != nil {
		t.Fatal(err)
	}
}

// ran runs the next invocation of state, an agent run of the harness and model,
// which ends with the outcome, the output out and the tree.
func (p *mergePlan) ran(t *testing.T, state, harness, model, out, tree string, outcome eventsv1alpha1.InvocationFinished_Outcome) {
	t.Helper()
	p.r.state = state
	p.follow(t, mustRequest(t, p.r, state, p.k.states[state].GetInvoke()))
	inv := p.r.invocation
	p.follow(t, runnerEvent(t, "result-"+inv, inv, &eventsv1alpha1.InvocationResult{
		Invocation: inv, Output: out, Tree: tree, Harness: harness, Model: model, EvidenceCheck: &eventsv1alpha1.InvocationResult_EvidenceCheck{},
	}))
	p.follow(t, runnerEvent(t, "finished-"+inv, inv, &eventsv1alpha1.InvocationFinished{Invocation: inv, Outcome: outcome}))
}

// runnerEvent returns an event of the runner about the invocation.
func runnerEvent(t *testing.T, id, invocation string, data proto.Message) *cloudeventsv1.CloudEvent {
	t.Helper()
	e, err := events.New(data, events.Attributes{ID: id, Source: "/runner", Subject: invocation, Tenant: "kernel"})
	if err != nil {
		t.Fatal(err)
	}
	return e
}

// approve follows the answer of a person about the tree.
func (p *mergePlan) approve(t *testing.T, person, tree string, answer eventsv1alpha1.ApprovalRecorded_Answer) {
	t.Helper()
	e, err := events.New(&eventsv1alpha1.ApprovalRecorded{Person: person, Tree: tree, Answer: answer},
		events.Attributes{ID: "answer-" + person + "-" + tree + "-" + answer.String(), Source: "/person/" + person, Subject: "a1", Tenant: "kernel"})
	if err != nil {
		t.Fatal(err)
	}
	p.follow(t, e)
}

const (
	approved = eventsv1alpha1.ApprovalRecorded_ANSWER_APPROVED
	rejected = eventsv1alpha1.ApprovalRecorded_ANSWER_REJECTED
	passedOK = eventsv1alpha1.InvocationFinished_OUTCOME_SUCCEEDED
)

// fire handles the trigger e and follows what the kernel appended for it.
func (p *mergePlan) fire(t *testing.T, e *cloudeventsv1.CloudEvent) {
	t.Helper()
	before := len(p.gate.appended)
	if err := p.k.fireFor(t.Context(), e); err != nil {
		t.Fatal(err)
	}
	for _, a := range p.gate.appended[before:] {
		p.follow(t, a)
	}
}

// readHead runs the read of the head state in ready-to-merge and handles its
// finish as the trigger it is.
func (p *mergePlan) readHead(t *testing.T) {
	t.Helper()
	p.ran(t, "ready-to-merge", "", "", `{"change":"1"}`, "", passedOK)
	p.fire(t, p.log[len(p.log)-1])
}

// mergeAction returns the forge action of the last invocation that the kernel
// requested, which must be a merge.
func (p *mergePlan) mergeAction(t *testing.T) *harnessv1alpha1.ForgeAction {
	t.Helper()
	requested := requestedOf(t, p.gate.scriptClient)
	if len(requested) == 0 {
		t.Fatalf("the kernel requested nothing; it fired %v", firedOf(t, p.gate.scriptClient))
	}
	action := requested[len(requested)-1].GetForgeAction()
	if action.GetKind() != harnessv1alpha1.ForgeAction_KIND_MERGE {
		t.Fatalf("the kernel requested %v, want a merge", action)
	}
	return action
}

// mergeDecision returns the id of the decision.made of merge that the control
// plane of the plan made last.
func (p *mergePlan) mergeDecision(t *testing.T) string {
	t.Helper()
	fired := firedOf(t, p.gate.scriptClient)
	for _, f := range slices.Backward(fired) {
		if f.GetAction() == "merge" {
			return f.GetDecision()
		}
	}
	t.Fatalf("the kernel fired %v, and no merge", fired)
	return ""
}

// restarted returns the plan of a new kernel that read p's log again, in
// merging, with the decisions of p's control plane.
func (p *mergePlan) restarted(t *testing.T) *mergePlan {
	t.Helper()
	again := newMergePlan(t, p.r.signedOffBy)
	again.gate.made, again.gate.position = p.gate.made, p.gate.position
	for position, e := range p.gate.made {
		again.k.index(&controlplanev1alpha1.Entry{Event: e, Position: position})
	}
	for _, e := range p.log {
		again.follow(t, e)
	}
	again.r.state = "merging"
	return again
}

// writtenAndApproved returns a plan whose tree t2 two harnesses wrote and Jane
// approved, with a judge that wrote nothing.
func writtenAndApproved(t *testing.T, signoff string) *mergePlan {
	t.Helper()
	p := newMergePlan(t, signoff)
	p.ran(t, "implementing", "claude-code", "m1", `{"summary":"Adds X."}`, "t1", passedOK)
	p.ran(t, "implementing", "codex", "m2", `{"summary":"Adds X."}`, "t2", passedOK)
	p.ran(t, "conformance-audit", "codex", "m3", `{"verdict":"VERDICT_PASS"}`, "", passedOK)
	p.ran(t, "implementing", "codex", "m2", `{"summary":"Adds X.\n"}`, "t2b", passedOK)
	p.approve(t, "ann@example.com", "t2b", approved)
	p.approve(t, "ann@example.com", "t2b", rejected)
	p.approve(t, "jane@example.com", "t2b", approved)
	p.approve(t, "someone@example.com", "t1", approved)
	return p
}

// trailersOf returns the message of the merge of the plan a1, with the
// trailers before the Form 31- trailers, of the tree t2b and the decision.
func trailersOf(decision string, before ...string) string {
	return "Adds X\n\nAdds X.\n\n" + strings.Join(append(before,
		"Form31-Decision: "+decision, "Form31-Tree: t2b", "Form31-Log-Head: l1", "Form31-Mode: enforced", "Form31-Kernel: v1"), "\n")
}

// TestTheMergeHasTheMergeMessageAndTheDecision: the merge decision's keys name
// the plan's head commit, and the merge's forge action names the head commit of
// the approved tree, has the merge message with the sign-off, an Assisted-by for
// each harness and model that wrote code, a Reviewed-by for each person who
// approved the tree and the Form 31- trailers, and the decision.made that allowed
// it.
//
// Verifies: AMG-002, AMG-003, AMG-004, AMG-006, AMG-007
func TestTheMergeHasTheMergeMessageAndTheDecision(t *testing.T) {
	t.Parallel()
	p := writtenAndApproved(t, signOff)
	p.readHead(t)
	if got := p.gate.headCommits["merge"]; got != "head-t2b" {
		t.Errorf("the merge is decided for the head commit %q, want head-t2b", got)
	}
	action := p.mergeAction(t)
	if got := action.GetHeadCommit().GetName(); got != "head-t2b" {
		t.Errorf("the merge names the head commit %q, want that of the approved tree", got)
	}
	decision := p.mergeDecision(t)
	want := trailersOf(decision, "Signed-off-by: "+signOff, "Assisted-by: claude-code (m1)", "Assisted-by: codex (m2)",
		"Reviewed-by: jane@example.com")
	if got := action.GetMergeMessage(); got != want {
		t.Errorf("the merge message is\n%s\nwant\n%s", got, want)
	}
	checkDecisionField(t, action.GetDecision(), decision)
}

// checkDecisionField fails the test unless text is the protojson of the
// CloudEvent of the decision id, with its basis and log head.
func checkDecisionField(t *testing.T, text, id string) {
	t.Helper()
	var e cloudeventsv1.CloudEvent
	if err := protojson.Unmarshal([]byte(text), &e); err != nil {
		t.Fatalf("the decision %q does not parse as a CloudEvent: %v", text, err)
	}
	var data eventsv1alpha1.DecisionMade
	if err := unpack(&e, &data); err != nil {
		t.Fatal(err)
	}
	if e.GetId() != id || e.GetType() != events.TypeDecisionMade || data.GetAction() != "merge" || data.GetPlan() != "a1" ||
		data.GetLogHead() != "l1" || data.GetPolicySetDigest() != "digest-1" {
		t.Errorf("the decision is %v with the data %v, want the decision.made %s of the merge of a1", &e, &data, id)
	}
	if strings.Contains(text, "\n") {
		t.Errorf("the decision is not on one line: %q", text)
	}
}

// Verifies: AMG-003
func TestAPlanWithNoSignOffHasNoSignedOffByTrailer(t *testing.T) {
	t.Parallel()
	p := writtenAndApproved(t, "")
	p.readHead(t)
	want := trailersOf(p.mergeDecision(t), "Assisted-by: claude-code (m1)", "Assisted-by: codex (m2)", "Reviewed-by: jane@example.com")
	if got := p.mergeAction(t).GetMergeMessage(); got != want {
		t.Errorf("the merge message is\n%s\nwant\n%s", got, want)
	}
}

// TestTheWorkOfAStoppedRunThatARetryKeptIsCredited: when the retry of a
// stopped run adds nothing, the stopped run's tree becomes the plan's, so its
// harness and model wrote code.
//
// Verifies: AMG-004
func TestTheWorkOfAStoppedRunThatARetryKeptIsCredited(t *testing.T) {
	t.Parallel()
	p := newMergePlan(t, "")
	p.ran(t, "implementing", "claude-code", "m1", "", "t2b", eventsv1alpha1.InvocationFinished_OUTCOME_FAILED)
	p.ran(t, "implementing", "codex", "m2", `{"summary":"Adds X."}`, "", passedOK)
	p.readHead(t)
	want := trailersOf(p.mergeDecision(t), "Assisted-by: claude-code (m1)")
	if got := p.mergeAction(t).GetMergeMessage(); got != want {
		t.Errorf("the merge message is\n%s\nwant\n%s", got, want)
	}
}

// TestAnOverrideOfTheDeniedMergeGivesTheMergeItsDecision: after an override in
// ready-to-merge-escalated, the merge names the decision that the override led
// to.
//
// Verifies: AMG-006
func TestAnOverrideOfTheDeniedMergeGivesTheMergeItsDecision(t *testing.T) {
	t.Parallel()
	p := writtenAndApproved(t, signOff)
	p.gate.deny = map[string]bool{"merge": true, "retry": true}
	p.readHead(t)
	if p.r.state != "ready-to-merge-escalated" {
		t.Fatalf("the plan is in %s, want ready-to-merge-escalated", p.r.state)
	}
	p.gate.deny = nil
	e, err := events.New(&eventsv1alpha1.OverrideRecorded{Person: "jane@example.com", Decision: "d", Gate: "merge", Tree: "t2b", Reason: "r", Plan: "a1"},
		events.Attributes{ID: "override-1", Source: "/person/jane@example.com", Subject: "a1", Tenant: "kernel"})
	if err != nil {
		t.Fatal(err)
	}
	p.follow(t, e)
	p.fire(t, e)
	decision := p.mergeDecision(t)
	if !strings.Contains(decision, "override-1") {
		t.Errorf("the merge's decision is %s, want the one caused by the override", decision)
	}
	action := p.mergeAction(t)
	checkDecisionField(t, action.GetDecision(), decision)
	if !strings.Contains(action.GetMergeMessage(), "\nForm31-Decision: "+decision+"\n") {
		t.Errorf("the merge message does not name the decision %s:\n%s", decision, action.GetMergeMessage())
	}
}

// TestARetriedMergeKeepsItsMessageAndDecision: a merge that fails runs again
// with the same message and decision, also in a kernel that read the log again.
//
// Verifies: AMG-004, AMG-006
func TestARetriedMergeKeepsItsMessageAndDecision(t *testing.T) {
	t.Parallel()
	p := writtenAndApproved(t, signOff)
	p.readHead(t)
	first := p.mergeAction(t)
	again := p.restarted(t)
	inv := again.r.invocation
	finished := runnerEvent(t, "failed-"+inv, inv, &eventsv1alpha1.InvocationFinished{Invocation: inv, Outcome: eventsv1alpha1.InvocationFinished_OUTCOME_FAILED})
	again.follow(t, finished)
	again.fire(t, finished)
	if got := again.mergeAction(t); !proto.Equal(got, first) {
		t.Errorf("the retried merge is\n%v\nwant\n%v", got, first)
	}
}

// TestThePushShowsTheMergeMessage: the body of a push ends with the merge
// message as it stands at the push, with <set at merge> for what only the
// approval and the merge decision give.
//
// Verifies: AMG-005
func TestThePushShowsTheMergeMessage(t *testing.T) {
	t.Parallel()
	p := newMergePlan(t, signOff)
	p.ran(t, "implementing", "claude-code", "m1", `{"summary":"Adds X."}`, "t1", passedOK)
	want := "Adds X.\n\n## Merge commit message\n\n```\nAdds X\n\nAdds X.\n\n" +
		"Signed-off-by: " + signOff + "\nAssisted-by: claude-code (m1)\nReviewed-by: <set at merge>\n" +
		"Form31-Decision: <set at merge>\nForm31-Tree: t1\nForm31-Log-Head: <set at merge>\nForm31-Mode: enforced\nForm31-Kernel: v1\n```"
	for _, state := range []string{"pushing", "archived-pushing"} {
		if got := pushOf(t, p.k, p.r, state).GetBody(); got != want {
			t.Errorf("the body of %s is\n%s\nwant\n%s", state, got, want)
		}
	}
}

// changedFromBase is a wiring of ChangedPaths that reports paths for the trees
// from the plan's base tree to the tree to, and nothing for any others.
func changedFromBase(to string, paths ...string) func(context.Context, string, string) ([]string, error) {
	return func(_ context.Context, from, got string) ([]string, error) {
		if from != inputTree || got != to {
			return nil, nil
		}
		return paths, nil
	}
}

// archivedPaths are what the archive step of a plan changes beside its code.
var archivedPaths = []string{
	"internal/x.go",
	"openspec/changes/archive/2026-12-10-a1/proposal.md",
	"openspec/specs/review-comments/spec.md",
	"openspec/specs/merge-message/spec.md",
}

const livingSpecsLine = "Living specs changed by the archive step: openspec/specs/merge-message/spec.md, openspec/specs/review-comments/spec.md"

// Verifies: MSG-004, PUL-003, AMG-003, AMG-005
func TestThePushAndTheMergeNameTheLivingSpecsTheArchiveStepChanged(t *testing.T) {
	t.Parallel()
	p := newMergePlan(t, "")
	p.k.cfg.ChangedPaths = changedFromBase("t1", archivedPaths...)
	p.ran(t, "implementing", "", "", `{"summary":"Adds X.","followUps":[{"work":"Rename Y","reason":"another topic"}]}`, "t1", passedOK)
	message := "Adds X\n\nAdds X.\n\n" + livingSpecsLine + "\n\nReviewed-by: <set at merge>\nForm31-Decision: <set at merge>\n" +
		"Form31-Tree: t1\nForm31-Log-Head: <set at merge>\nForm31-Mode: enforced\nForm31-Kernel: v1"
	want := "Adds X.\n\n" + livingSpecsLine + "\n\n## Proposed follow-up\n\n- Rename Y: another topic\n\n" +
		"## Merge commit message\n\n```\n" + message + "\n```"
	if got := pushOf(t, p.k, p.r, "archived-pushing").GetBody(); got != want {
		t.Errorf("the body of the push is\n%s\nwant\n%s", got, want)
	}
	p.approve(t, "jane@example.com", "t1", approved)
	p.readHead(t)
	merge := "Adds X\n\nAdds X.\n\n" + livingSpecsLine + "\n\nReviewed-by: jane@example.com\nForm31-Decision: " + p.mergeDecision(t) +
		"\nForm31-Tree: t1\nForm31-Log-Head: l1\nForm31-Mode: enforced\nForm31-Kernel: v1"
	if got := p.mergeAction(t).GetMergeMessage(); got != merge {
		t.Errorf("the merge message is\n%s\nwant\n%s", got, merge)
	}
}

// Verifies: MSG-004, PUL-003
func TestATreeThatChangesNoLivingSpecGetsNoLine(t *testing.T) {
	t.Parallel()
	for name, wiring := range map[string]func(context.Context, string, string) ([]string, error){
		"no living spec changed": changedFromBase("t1", "internal/x.go", "openspec/changes/a1/tasks.md"),
		"no wiring":              nil,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			k, r := pushKernel(t, &scriptClient{})
			k.cfg.ChangedPaths = wiring
			succeeded(t, k, r, "implementing", `{"summary":"Adds X."}`, "t1")
			checkPush(t, pushOf(t, k, r, "pushing"), "t1", "Adds X.", "Adds X.")
		})
	}
}

// Verifies: MSG-004
func TestAnErrorReadingTheChangedPathsFailsThePush(t *testing.T) {
	t.Parallel()
	k, r := pushKernel(t, &scriptClient{})
	k.cfg.ChangedPaths = func(context.Context, string, string) ([]string, error) { return nil, fs.ErrPermission }
	succeeded(t, k, r, "implementing", `{"summary":"Adds X."}`, "t1")
	if _, err := r.request(t.Context(), "pushing", k.states["pushing"].GetInvoke(), "cause"); !errors.Is(err, fs.ErrPermission) {
		t.Errorf("the push when ChangedPaths fails = %v, want its error", err)
	}
}

// Verifies: MSG-004, AMG-003
func TestAnErrorReadingTheChangedPathsFailsTheMerge(t *testing.T) {
	t.Parallel()
	p := writtenAndApproved(t, "")
	p.readHead(t)
	p.k.cfg.ChangedPaths = func(context.Context, string, string) ([]string, error) { return nil, fs.ErrPermission }
	if _, err := p.r.request(t.Context(), "merging", p.k.states["merging"].GetInvoke(), "cause"); !errors.Is(err, fs.ErrPermission) {
		t.Errorf("the merge when ChangedPaths fails = %v, want its error", err)
	}
}

// TestAMergeWithNoDecisionReadsNoChangedPaths: a merge that no decision of merge
// allowed gets no merge message, so an error of ChangedPaths does not fail it.
//
// Verifies: AMG-003
func TestAMergeWithNoDecisionReadsNoChangedPaths(t *testing.T) {
	t.Parallel()
	k, r := pushKernel(t, &scriptClient{})
	succeeded(t, k, r, "implementing", `{"summary":"Adds X."}`, "t1")
	k.cfg.ChangedPaths = func(context.Context, string, string) ([]string, error) { return nil, fs.ErrPermission }
	if _, err := r.request(t.Context(), "merging", k.states["merging"].GetInvoke(), "cause"); err != nil {
		t.Errorf("the merge with no decision = %v, want no error", err)
	}
}

// Verifies: MSG-006, AMG-005
func TestReviewedByNamesThePublishedIdentity(t *testing.T) {
	t.Parallel()
	p := newMergePlan(t, "")
	p.k.cfg.Identities = map[string]string{"jane@example.com": "Jane Doe <jane@users.noreply.example.com>"}
	p.ran(t, "implementing", "", "", `{"summary":"Adds X."}`, "t2b", passedOK)
	if got := pushOf(t, p.k, p.r, "pushing").GetBody(); !strings.Contains(got, "\nReviewed-by: <set at merge>\n") {
		t.Errorf("the body of the push is\n%s\nwant Reviewed-by: <set at merge>", got)
	}
	p.approve(t, "jane@example.com", "t2b", approved)
	p.approve(t, "ann@example.com", "t2b", approved)
	p.readHead(t)
	want := trailersOf(p.mergeDecision(t), "Reviewed-by: ann@example.com", "Reviewed-by: Jane Doe <jane@users.noreply.example.com>")
	if got := p.mergeAction(t).GetMergeMessage(); got != want {
		t.Errorf("the merge message is\n%s\nwant\n%s", got, want)
	}
}

// TestTheMergeMessagesFenceOutlastsTheSummarys: a summary that holds a fence
// does not end the block that shows the merge message.
//
// Verifies: AMG-005
func TestTheMergeMessagesFenceOutlastsTheSummarys(t *testing.T) {
	t.Parallel()
	p := newMergePlan(t, "")
	p.ran(t, "implementing", "", "", `{"summary":"Run:\n\n`+"````"+`\nmake test\n`+"````"+`"}`, "t1", passedOK)
	body := pushOf(t, p.k, p.r, "pushing").GetBody()
	_, section, ok := strings.Cut(body, "## Merge commit message\n\n")
	if !ok || !strings.HasPrefix(section, "`````\n") || !strings.HasSuffix(section, "\n`````") {
		t.Errorf("the section is not fenced with more backticks than the summary holds:\n%s", body)
	}
}

// Verifies: AMG-001
func TestAHeadStateReadInDoubtRunsAgainWithoutAsking(t *testing.T) {
	t.Parallel()
	k, r := pushKernel(t, &scriptClient{})
	req := mustRequest(t, r, "ready-to-merge", k.states["ready-to-merge"].GetInvoke())
	checkRetriedWithoutAsking(t, req, "ready-to-merge", harnessv1alpha1.ForgeAction_KIND_HEAD_STATE)
}

// mergeInDoubt returns a plan of a kernel that starts again while the merge of
// the plan was requested and never finished, with the merge's action, and
// resolves it with the answer.
func mergeInDoubt(t *testing.T, happened bool, commit string) (*mergePlan, *harnessv1alpha1.ForgeAction) {
	t.Helper()
	p := writtenAndApproved(t, signOff)
	p.readHead(t)
	action := p.mergeAction(t)
	again := p.restarted(t)
	again.k.cfg.Resolve = func(_ context.Context, doc *runnerv1alpha1.Invocation) (bool, string, error) {
		if !proto.Equal(doc.GetForgeAction(), action) {
			t.Errorf("Resolve was asked about %v, want the merge %v", doc.GetForgeAction(), action)
		}
		return happened, commit, nil
	}
	again.k.ended[again.r.invocation] = true
	if err := again.r.recoverInDoubt(t.Context()); err != nil {
		t.Fatal(err)
	}
	return again, action
}

// TestAMergeInDoubtThatHappenedIsRecordedAndThePlanMerges: the kernel appends
// merge.performed of the merge commit with the merge message's trailers, then
// invocation.finished resolved on recovery, and the plan goes on to merged with
// no second merge.
//
// Verifies: AMG-009
func TestAMergeInDoubtThatHappenedIsRecordedAndThePlanMerges(t *testing.T) {
	t.Parallel()
	p, action := mergeInDoubt(t, true, "m")
	appended := slices.Clone(p.gate.appended)
	if len(appended) != 2 || appended[0].GetType() != events.TypeMergePerformed || appended[1].GetType() != events.TypeInvocationFinished {
		t.Fatalf("the kernel appended %v, want merge.performed and invocation.finished", appended)
	}
	var performed eventsv1alpha1.MergePerformed
	var finished eventsv1alpha1.InvocationFinished
	if err := unpack(appended[0], &performed); err != nil {
		t.Fatal(err)
	}
	if err := unpack(appended[1], &finished); err != nil {
		t.Fatal(err)
	}
	want := &eventsv1alpha1.MergePerformed{Commit: "m", Trailers: shared.Trailers(action.GetMergeMessage())}
	if !proto.Equal(&performed, want) || len(want.GetTrailers()) != 9 {
		t.Errorf("merge.performed is %v, want %v", &performed, want)
	}
	if subjectOf(appended[0]) != p.r.invocation || finished.GetOutcome() != eventsv1alpha1.InvocationFinished_OUTCOME_RESOLVED_ON_RECOVERY {
		t.Errorf("the events are %v, want both about %s, resolved on recovery", appended, p.r.invocation)
	}
	for _, e := range appended {
		p.follow(t, e)
	}
	p.fire(t, appended[1])
	requests := requestedOf(t, p.gate.scriptClient)
	if p.r.state != "reading-comments" || len(requests) != 1 || requests[0].GetForgeAction().GetKind() != harnessv1alpha1.ForgeAction_KIND_REVIEWS {
		t.Errorf("the plan is in %s with the requests %v, want reading-comments with its read and no second merge", p.r.state, requests)
	}
}

// TestAMergeInDoubtThatHappenedWithNoCommitIsAnError: an adapter that says the
// merge in doubt happened but names no merge commit gives the kernel nothing to
// record, so recovery fails and the kernel appends nothing.
//
// Verifies: AMG-009
func TestAMergeInDoubtThatHappenedWithNoCommitIsAnError(t *testing.T) {
	t.Parallel()
	p := writtenAndApproved(t, signOff)
	p.readHead(t)
	p.mergeAction(t)
	again := p.restarted(t)
	again.k.cfg.Resolve = func(context.Context, *runnerv1alpha1.Invocation) (bool, string, error) {
		return true, "", nil
	}
	again.k.ended[again.r.invocation] = true
	err := again.r.recoverInDoubt(t.Context())
	if err == nil || !strings.Contains(err.Error(), "names no merge commit") {
		t.Errorf("recovery returned %v, want an error that the adapter names no merge commit", err)
	}
	if len(again.gate.appended) != 0 {
		t.Errorf("the kernel appended %v, want nothing", again.gate.appended)
	}
}

// TestAMergeInDoubtThatDidNotHappenRunsAgain: when the adapter says the merge
// in doubt did not happen, the kernel records nothing and merging runs the
// merge again as a new invocation.
//
// Verifies: AMG-009
func TestAMergeInDoubtThatDidNotHappenRunsAgain(t *testing.T) {
	t.Parallel()
	p, _ := mergeInDoubt(t, false, "")
	for _, e := range p.gate.appended {
		if e.GetType() == events.TypeMergePerformed || e.GetType() == events.TypeInvocationFinished {
			t.Errorf("the kernel appended %s for a merge that did not happen", e.GetType())
		}
	}
	fired := firedOf(t, p.gate.scriptClient)
	if len(fired) != 1 || fired[0].GetToState() != "merging" || fired[0].GetAction() != "retry" {
		t.Fatalf("the kernel fired %v, want the retry of merging", fired)
	}
	p.mergeAction(t)
}

// TestAStoppedRunThatARetryContinuedIsCredited: a run that reached a cap with a
// tree, whose retry on another harness and model starts from that tree and moves
// it further, wrote code in the merged tree, so the merge message credits both
// runs, the stopped one first (decision 0532).
//
// Verifies: AMG-004
func TestAStoppedRunThatARetryContinuedIsCredited(t *testing.T) {
	t.Parallel()
	p := newMergePlan(t, "")
	p.ran(t, "implementing", "claude-code", "m1", "", "t2b", eventsv1alpha1.InvocationFinished_OUTCOME_CAP_REACHED)
	p.ran(t, "implementing", "codex", "m2", `{"summary":"Adds X."}`, "t2c", passedOK)
	p.readHead(t)
	want := "\n\nAssisted-by: claude-code (m1)\nAssisted-by: codex (m2)\nForm31-Decision: "
	if got := p.mergeAction(t).GetMergeMessage(); !strings.Contains(got, want) {
		t.Errorf("the merge message is\n%s\nwant the trailers to start with%s", got, want)
	}
}
