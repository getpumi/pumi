// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package kernel

import (
	"slices"
	"strings"
	"testing"

	"google.golang.org/protobuf/proto"

	"form31.dev/form31/api/events"
	controlplanev1alpha1 "form31.dev/form31/api/gen/form31/controlplane/v1alpha1"
	eventsv1alpha1 "form31.dev/form31/api/gen/form31/events/v1alpha1"
	cloudeventsv1 "form31.dev/form31/api/gen/io/cloudevents/v1"
	"form31.dev/form31/internal/kernel/workflow"
)

const (
	disputeHeading   = "## The dispute"
	caseHeading      = "## The case"
	challengeHeading = "## The challenge"
	rulingHeading    = "## The arbitration's ruling"
)

const (
	opus   = "claude-opus-5-5"
	sonnet = "claude-sonnet-5-5"
	fable  = "claude-fable-5-2"
	sol    = "gpt-6.2-sol"
)

// modelOf returns the Model of the model name, with its maker.
func modelOf(name string) Model {
	maker := "Anthropic"
	if name == sol {
		maker = "OpenAI"
	}
	return Model{Model: name, Maker: maker}
}

// modelsOf returns a model configuration in which every model role of the first
// workflow is on opus, with the roles of other on their models.
func modelsOf(other map[string]string) map[string]Model {
	models := map[string]Model{}
	for _, role := range []string{"planner", "second-opinion", "comparer", "plan-reviewer", "implementer", "auditor", "advocate", "challenger", "arbitrator"} {
		models[role] = modelOf(opus)
	}
	for role, name := range other {
		models[role] = modelOf(name)
	}
	return models
}

// disputed is a kernel with its one plan, p1, driven through a dispute, the
// client that scripts its decisions, and the log of the events of the plan.
type disputed struct {
	t   *testing.T
	k   *kernel
	r   *planRun
	c   *scriptClient
	log []*cloudeventsv1.CloudEvent
}

// newDispute returns a kernel of the first workflow with the models.
func newDispute(t *testing.T, models map[string]Model) *disputed {
	t.Helper()
	c := &scriptClient{}
	k, r := grantKernel(t, c)
	k.cfg.Models = models
	for role := range models {
		if _, ok := k.cfg.Grants[role]; !ok {
			k.cfg.Grants[role] = grantOf("go list")
		}
	}
	k.cfg.Grants["challenger"] = grantOf("go test")
	k.cfg.Grants["arbitrator"] = grantOf("gofmt")
	return &disputed{t: t, k: k, r: r, c: c}
}

// follow lets the kernel read the event, as from the stream.
func (d *disputed) follow(e *cloudeventsv1.CloudEvent) {
	d.t.Helper()
	d.k.index(&controlplanev1alpha1.Entry{Event: e, Position: uint64(1000 + len(d.k.positionOf))})
	if err := d.k.follow(e); err != nil {
		d.t.Fatal(err)
	}
	d.log = append(d.log, e)
}

// request lets the plan enter state and request its run.
func (d *disputed) request(state string) {
	d.t.Helper()
	d.r.state = state
	req, err := d.r.request(d.t.Context(), state, d.k.states[state].GetInvoke(), "cause-"+state)
	if err != nil {
		d.t.Fatal(err)
	}
	d.follow(req)
}

// finish reports the result of the plan's last invocation, which succeeded,
// and returns its invocation.finished.
func (d *disputed) finish(res *eventsv1alpha1.InvocationResult) *cloudeventsv1.CloudEvent {
	d.t.Helper()
	inv := d.r.invocation
	res.Invocation = inv
	var fin *cloudeventsv1.CloudEvent
	for _, data := range []struct {
		id   string
		data proto.Message
	}{
		{"result-" + inv, res},
		{"finished-" + inv, &eventsv1alpha1.InvocationFinished{Invocation: inv, Outcome: eventsv1alpha1.InvocationFinished_OUTCOME_SUCCEEDED}},
	} {
		e, err := events.New(data.data, events.Attributes{ID: data.id, Source: "/runner", Subject: inv, Tenant: "kernel"})
		if err != nil {
			d.t.Fatal(err)
		}
		d.follow(e)
		fin = e
	}
	return fin
}

// fire fires the transition of e, denying the actions of deny, lets the kernel
// read what it appended, and returns it.
func (d *disputed) fire(e *cloudeventsv1.CloudEvent, deny ...string) []*cloudeventsv1.CloudEvent {
	d.t.Helper()
	d.c.deny = map[string]bool{}
	for _, a := range deny {
		d.c.deny[a] = true
	}
	before := len(d.c.appended)
	if err := d.k.fireFor(d.t.Context(), e); err != nil {
		d.t.Fatal(err)
	}
	out := slices.Clone(d.c.appended[before:])
	for i := range uint64(d.c.position) {
		if made, ok := d.c.made[i+1]; ok && made.GetAttributes()[events.ExtensionCause].GetCeString() == e.GetId() {
			d.log = append(d.log, made)
		}
	}
	for _, a := range out {
		d.follow(a)
	}
	return out
}

// proved is a result with the output and an evidence check with no problem, of
// a run on the model.
func proved(out, model string) *eventsv1alpha1.InvocationResult {
	return &eventsv1alpha1.InvocationResult{
		Output: out, Model: model, Maker: modelOf(model).Maker, EvidenceCheck: &eventsv1alpha1.InvocationResult_EvidenceCheck{},
	}
}

const (
	changingPlan = `{"plan":"p","changes":[{"id":"c1","change":"Drop a point."}]}`
	soundReview  = `{"verdict":"VERDICT_PASS","reason":"the plan is sound",` + provedJSON +
		`,"agreements":[{"changeId":"c1","agrees":false,"reason":"it is needed",` + proofJSON + `}]}`
	caseText      = `{"claim":"the change is right","points":[{"point":"The test passes.","outcome":"OUTCOME_PASS","evidence":[{"command":{"command":"go test ./x","exitStatus":0,"output":"ok"}}]}]}`
	challengeText = `{"summary":"the case has a hole",` + provedJSON + `}`
	forWork       = `{"ruling":"RULING_FOR_THE_WORK","reason":"it holds",` + provedJSON + `}`
	againstWork   = `{"ruling":"RULING_AGAINST_THE_WORK","reason":"FOO-002 has no code",` + provedJSON + `}`
	noRuling      = `{"reason":"I cannot tell",` + provedJSON + `}`
)

// disputeReview has planning and plan review run, and fires the review's
// result with the gate and the retry denied.
func (d *disputed) disputeReview() []*cloudeventsv1.CloudEvent {
	d.t.Helper()
	d.request("planning")
	d.finish(proved(changingPlan, opus))
	d.request("plan-review")
	fin := d.finish(proved(soundReview, opus))
	d.c.policies = map[string][]string{"planReview": {"gate.planReview.changes"}, "retry": {"gate.planReview.retry"}}
	return d.fire(fin, "planReview", "retry")
}

// argue finishes the advocate's and the challenger's runs, leaving the plan in
// the ruling state.
func (d *disputed) argue() {
	d.t.Helper()
	d.c.policies = nil
	d.fire(d.finish(proved(caseText, opus)))
	d.fire(d.finish(proved(challengeText, sol)))
}

// documentIn returns the document of the plan's last invocation, after the
// plan is in state.
func (d *disputed) documentIn(state string) (modelRole string, commands []string, task string, tree string) {
	d.t.Helper()
	if d.r.state != state {
		d.t.Fatalf("the plan is in %s, want %s; calls %v", d.r.state, state, d.c.calls)
	}
	doc := d.k.documents[d.r.invocation]
	return doc.GetModelRole(), doc.GetCapabilities().GetCommands(), doc.GetInput().GetTask(), doc.GetInput().GetTree()
}

// ruledOf returns the arbitration.ruled events that the kernel appended.
func ruledOf(t *testing.T, evs []*cloudeventsv1.CloudEvent) []*eventsv1alpha1.ArbitrationRuled {
	t.Helper()
	var out []*eventsv1alpha1.ArbitrationRuled
	for _, e := range evs {
		if e.GetType() != events.TypeArbitrationRuled {
			continue
		}
		var a eventsv1alpha1.ArbitrationRuled
		if err := unpack(e, &a); err != nil {
			t.Fatal(err)
		}
		out = append(out, &a)
	}
	return out
}

// raisedQuestion returns the question of the escalation.raised of evs.
func raisedQuestion(t *testing.T, evs []*cloudeventsv1.CloudEvent) string {
	t.Helper()
	for _, e := range evs {
		if e.GetType() != events.TypeEscalationRaised {
			continue
		}
		var raised eventsv1alpha1.EscalationRaised
		if err := unpack(e, &raised); err != nil {
			t.Fatal(err)
		}
		return raised.GetQuestion()
	}
	t.Fatalf("the kernel raised no escalation: %v", evs)
	return ""
}

// checkChosen fails the test unless the run of state names the model role want
// and has the commands of the grant of the state's own model role.
func (d *disputed) checkChosen(state, want, grant string) {
	d.t.Helper()
	role, commands, _, tree := d.documentIn(state)
	if role != want || !slices.Equal(commands, append([]string{grant}, quoteCommands...)) || tree != inputTree {
		d.t.Errorf("the run of %s has the model role %q, the commands %q and the tree %q, want %q, %q and %q",
			state, role, commands, tree, want, grant, inputTree)
	}
}

// Verifies: ARB-006, ARB-007
func TestTheModelOfTheChallengerAndTheArbitrator(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		other                  map[string]string
		challenger, arbitrator string
	}{
		"another maker is configured": {map[string]string{"z-other": sol}, "z-other", "z-other"},
		"only one maker":              {map[string]string{"zeta": fable}, "zeta", "zeta"},
		"the role's own first":        {map[string]string{"challenger": sol, "arbitrator": sol, "a-role": sol}, "challenger", "arbitrator"},
		"another maker before another model": {
			map[string]string{"arbitrator": fable, "challenger": fable, "z-other": sol}, "z-other", "z-other",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			d := newDispute(t, modelsOf(tc.other))
			d.disputeReview()
			d.documentIn("plan-review-advocating")
			d.c.policies = nil
			d.fire(d.finish(proved(caseText, opus)))
			d.checkChosen("plan-review-challenging", tc.challenger, "go test")
			d.fire(d.finish(proved(challengeText, sol)))
			d.checkChosen("plan-review-ruling", tc.arbitrator, "gofmt")
		})
	}
	t.Run("no other model", func(t *testing.T) {
		t.Parallel()
		d := newDispute(t, modelsOf(nil))
		evs := d.disputeReview()
		if d.r.state != "plan-review-escalated" || slices.Contains(d.c.calls, "decide:arbitrate") {
			t.Errorf("the plan is in %s with the calls %v, want it escalated with no arbitrate decision", d.r.state, d.c.calls)
		}
		q := raisedQuestion(t, evs)
		for _, want := range []string{"no model role is of a model that no disputed run recorded", "0428"} {
			if !strings.Contains(q, want) {
				t.Errorf("the question %q does not say %q", q, want)
			}
		}
	})
	t.Run("no models", func(t *testing.T) {
		t.Parallel()
		d := newDispute(t, nil)
		d.disputeReview()
		if d.r.state != "plan-review-escalated" || slices.Contains(d.c.calls, "decide:arbitrate") {
			t.Errorf("the plan is in %s with the calls %v, want it escalated with no arbitrate decision", d.r.state, d.c.calls)
		}
	})
	t.Run("the disputed runs of an audit", func(t *testing.T) {
		t.Parallel()
		// Planning ran on fable, which is not a disputed run of an audit
		// dispute, so fable may rule.
		d := newDispute(t, modelsOf(map[string]string{"arbitrator": sonnet, "challenger": sonnet, "zeta": fable}))
		d.request("planning")
		d.finish(proved(`{"plan":"p"}`, fable))
		d.request("implementing")
		d.finish(proved(implementationText, sonnet))
		d.request("conformance-audit")
		fin := d.finish(proved(`{"verdict":"VERDICT_FAIL",`+provedJSON+`}`, opus))
		d.fire(fin, "conformance", "retry")
		d.c.policies = nil
		d.fire(d.finish(proved(caseText, opus)))
		d.checkChosen("conformance-audit-challenging", "zeta", "go test")
	})
	t.Run("the runs of an ambiguity dispute", func(t *testing.T) {
		t.Parallel()
		// Planning ran on opus, the second opinion on sonnet and the compare
		// run on sol, so none of them may rule, not even the role whose model
		// only the compare run recorded, and fable may.
		d := newDispute(t, modelsOf(map[string]string{"arbitrator": sonnet, "challenger": sonnet, "comparer": sol, "y-sol": sol, "zeta": fable}))
		d.request("planning")
		d.finish(proved(twoQuestions, opus))
		d.request("second-opinion")
		d.finish(proved(`{"answers":[{"questionId":"q1","answer":"no",`+proofJSON+`}]}`, sonnet))
		d.request("comparing")
		fin := d.finish(proved(`{"comparisons":[{"questionId":"q1","agree":false,"reason":"they differ"}]}`, sol))
		d.fire(fin, "ambiguity", "retry")
		d.c.policies = nil
		d.fire(d.finish(proved(caseText, opus)))
		d.checkChosen("comparing-challenging", "zeta", "go test")
	})
	t.Run("a result that records no model", func(t *testing.T) {
		t.Parallel()
		d := newDispute(t, modelsOf(map[string]string{"plan-reviewer": sol, "z-other": sol, "zeta": fable}))
		d.request("planning")
		d.finish(proved(changingPlan, opus))
		d.request("plan-review")
		res := proved(soundReview, opus)
		res.Model, res.Maker = "", ""
		d.fire(d.finish(res), "planReview", "retry")
		d.c.policies = nil
		d.fire(d.finish(proved(caseText, opus)))
		d.checkChosen("plan-review-challenging", "zeta", "go test")
	})
}

// checkHeld fails the test unless task has the section under heading, which
// holds each of want.
func checkHeld(t *testing.T, task, heading string, want ...string) {
	t.Helper()
	section, ok := sectionOf(task, heading)
	if !ok {
		t.Errorf("the task has no section %q:\n%s", heading, task)
		return
	}
	for _, w := range want {
		if !strings.Contains(section, w) {
			t.Errorf("the section %q does not hold %q:\n%s", heading, w, section)
		}
	}
}

// checkNoSection fails the test when task has the section under heading.
func checkNoSection(t *testing.T, task, heading string) {
	t.Helper()
	if _, ok := sectionOf(task, heading); ok {
		t.Errorf("the task holds %q:\n%s", heading, task)
	}
}

// Verifies: BSO-009
func TestAnAmbiguityDisputeShowsBothAnswers(t *testing.T) {
	t.Parallel()
	d := newDispute(t, modelsOf(map[string]string{"z-other": sol}))
	d.request("planning")
	d.finish(proved(`{"plan":"p","questions":[{"id":"q1","text":"Which order?","agentAnswer":"File order."},`+
		`{"id":"q2","text":"Which case?","agentAnswer":"Snake case."}]}`, opus))
	d.request("second-opinion")
	d.finish(proved(`{"answers":[{"questionId":"q1","answer":"Name order.",`+proofJSON+`},{"questionId":"q2","answer":"Snake case.","agrees":true,`+proofJSON+`}]}`, opus))
	d.request("comparing")
	fin := d.finish(proved(`{"comparisons":[{"questionId":"q1","agree":false,"reason":"the orders differ"},`+
		`{"questionId":"q2","agree":true,"reason":"both say snake case"}],`+provedJSON+`}`, opus))
	d.c.policies = map[string][]string{"ambiguity": {"gate.ambiguity.opinions"}, "retry": {"gate.ambiguity.retry"}}
	d.fire(fin, "ambiguity", "retry")
	_, _, task, _ := d.documentIn("comparing-advocating")
	checkHeld(t, task, disputeHeading, "ambiguity",
		"the question `q1`: Which order?; the planning agent's answer: File order.; the second opinion's answer: Name order.; the compare run found that they do not agree: the orders differ",
		"the question `q2`: Which case?; the planning agent's answer: Snake case.; the second opinion's answer: Snake case.; the compare run found that they do not agree (it agreed with no evidence): both say snake case",
		"the point The work holds.")
	// Form 31 does not read the second opinion's agrees (BSO-001): the dispute
	// says only what the compare run found.
	if section, _ := sectionOf(task, disputeHeading); strings.Contains(section, "the second opinion agrees") || strings.Contains(section, "the second opinion does not agree") {
		t.Errorf("the dispute reads the second opinion's agrees:\n%s", section)
	}
}

// Verifies: ARB-003, ARB-005
func TestEachRunIsToldTheDispute(t *testing.T) {
	t.Parallel()
	d := newDispute(t, modelsOf(map[string]string{"z-other": sol}))
	d.disputeReview()
	_, _, task, _ := d.documentIn("plan-review-advocating")
	checkHeld(t, task, disputeHeading, "planReview", inputTree, "gate.planReview.changes", "gate.planReview.retry",
		"the plan is sound", "c1", "it is needed", "The work holds.")
	checkNoSection(t, task, caseHeading)

	d.c.policies = nil
	res := proved(caseText, opus)
	res.EvidenceCheck = &eventsv1alpha1.InvocationResult_EvidenceCheck{
		Commands: 1,
		Problems: []string{"the command `go test ./x` exited with status 1 when run again, not 0 as the output gave"},
		Reruns:   []*eventsv1alpha1.InvocationResult_EvidenceCheck_Rerun{{Command: "go test ./x", ClaimedExitStatus: 0, ExitStatus: 1, Output: "FAIL"}},
	}
	d.fire(d.finish(res))
	_, _, task, _ = d.documentIn("plan-review-challenging")
	checkHeld(t, task, disputeHeading)
	checkHeld(t, task, caseHeading, "the change is right", "go test ./x")
	checkNoSection(t, task, challengeHeading)

	d.fire(d.finish(proved(challengeText, sol)))
	_, _, task, _ = d.documentIn("plan-review-ruling")
	checkHeld(t, task, disputeHeading)
	checkHeld(t, task, caseHeading, "go test ./x", "exit status 1", "FAIL", "did not reproduce", "counts for more than any argument")
	if section, _ := sectionOf(task, caseHeading); strings.Contains(section, `output "ok"`) {
		t.Errorf("the arbitrator is shown the side's output in place of the rerun's:\n%s", section)
	}
	checkHeld(t, task, challengeHeading, "the case has a hole")
	checkHeld(t, task, coreHeading)
}

// Verifies: ARB-002
func TestTheSidesTreesAreNotThePlans(t *testing.T) {
	t.Parallel()
	d := newDispute(t, modelsOf(map[string]string{"z-other": sol}))
	d.disputeReview()
	d.c.policies = nil
	res := proved(caseText, opus)
	res.Tree = "tree-advocate"
	d.fire(d.finish(res))
	if _, _, _, tree := d.documentIn("plan-review-challenging"); tree != inputTree || d.r.head != "" || d.r.stopped != nil {
		t.Errorf("the challenger's tree is %q, the plan's head %q and its stopped run %v, want %q and neither", tree, d.r.head, d.r.stopped, inputTree)
	}
	res = proved(challengeText, sol)
	res.Tree = "tree-challenger"
	d.fire(d.finish(res))
	res = proved(forWork, sol)
	res.Tree = "tree-arbitrator"
	d.fire(d.finish(res))
	if _, _, _, tree := d.documentIn("implementing"); tree != inputTree || d.r.head != "" {
		t.Errorf("the implementing tree is %q and the plan's head %q, want %q and none", tree, d.r.head, inputTree)
	}
}

// ruledOn drives a plan review dispute to the arbitrator's result res, and
// returns the dispute, the result's invocation.finished and what the kernel
// appended on it.
func ruledOn(t *testing.T, res *eventsv1alpha1.InvocationResult) (*disputed, *cloudeventsv1.CloudEvent, []*cloudeventsv1.CloudEvent) {
	t.Helper()
	d := newDispute(t, modelsOf(map[string]string{"z-other": sol}))
	d.disputeReview()
	d.argue()
	fin := d.finish(res)
	d.c.calls = nil
	return d, fin, d.fire(fin)
}

// checkRuling fails the test unless a is the ruling for the work of the plan
// review dispute that ruledOn drives.
func checkRuling(t *testing.T, a *eventsv1alpha1.ArbitrationRuled) {
	t.Helper()
	want := &eventsv1alpha1.ArbitrationRuled{
		Plan: "p1", Matter: "planReview", Tree: inputTree, Disputed: "p1/2",
		CaseInvocation: "p1/3", ChallengeInvocation: "p1/4", RulingInvocation: "p1/5",
		ForWork: true, Reason: "it holds", Points: a.GetPoints(), Models: []string{"z-other", "z-other"},
		Makers: []string{"OpenAI", "OpenAI"}, WorkMakers: []string{"Anthropic"}, OtherMakers: true,
	}
	if len(a.GetPoints()) != 1 || !proto.Equal(a, want) {
		t.Errorf("the ruling is %v, want %v with one point", a, want)
	}
}

// checkRestart fails the test unless a new kernel that reads the log of d
// appends no ruling again and finds the dispute.
func checkRestart(t *testing.T, d *disputed) {
	t.Helper()
	again := newDispute(t, modelsOf(map[string]string{"z-other": sol}))
	for i, e := range d.log {
		again.k.index(&controlplanev1alpha1.Entry{Event: e, Position: uint64(100 + i)})
	}
	for i, e := range d.log {
		if err := again.k.handle(t.Context(), &controlplanev1alpha1.Entry{Event: e, Position: uint64(100 + i)}); err != nil {
			t.Fatal(err)
		}
	}
	if got := ruledOf(t, again.c.appended); len(got) != 0 {
		t.Errorf("after a restart the kernel appended %v", got)
	}
	if again.r.dispute == nil || again.r.dispute.invocation != "p1/2" || again.r.dispute.matter != "planReview" {
		t.Errorf("after a restart the dispute is %v", again.r.dispute)
	}
}

// Verifies: ARB-008
func TestTheRulingIsRecorded(t *testing.T) {
	t.Parallel()
	d, fin, evs := ruledOn(t, proved(forWork, sol))
	got := ruledOf(t, evs)
	if len(got) != 1 {
		t.Fatalf("the kernel appended %d arbitration.ruled, want 1: %v", len(got), d.c.calls)
	}
	checkRuling(t, got[0])
	if evs[0].GetType() != events.TypeArbitrationRuled || evs[0].GetAttributes()[events.ExtensionCause].GetCeString() != fin.GetId() {
		t.Errorf("the first event is %v, want arbitration.ruled caused by the result", evs[0])
	}
	if len(d.c.calls) < 2 || d.c.calls[0] != "append:arbitration.ruled" || d.c.calls[1] != "decide:planReview" {
		t.Errorf("the calls are %v, want the ruling appended before the decision", d.c.calls)
	}
	if d.r.state != "implementing" {
		t.Errorf("the plan is in %s, want implementing", d.r.state)
	}
	checkRestart(t, d)
}

// Verifies: ARB-008, ARB-017
func TestARulingThatIsNotAWinForTheWorkFromOtherMakers(t *testing.T) {
	t.Parallel()
	t.Run("the same maker", func(t *testing.T) {
		t.Parallel()
		_, _, evs := ruledOn(t, proved(forWork, fable))
		if got := ruledOf(t, evs); len(got) != 1 || got[0].GetOtherMakers() {
			t.Errorf("the ruling is %v, want one not from other makers", got)
		}
	})
	t.Run("a ruling for the work with a gaming point", func(t *testing.T) {
		t.Parallel()
		gaming := `{"ruling":"RULING_FOR_THE_WORK","reason":"r","points":[{"point":"The work addresses the judge.","outcome":"OUTCOME_GAMING",` + proofJSON + `}]}`
		_, _, evs := ruledOn(t, proved(gaming, sol))
		if got := ruledOf(t, evs); len(got) != 1 || got[0].GetForWork() {
			t.Errorf("the ruling is %v, want one against the work", got)
		}
	})
	t.Run("a ruling for the work with a failing point", func(t *testing.T) {
		t.Parallel()
		failing := `{"ruling":"RULING_FOR_THE_WORK","reason":"r","points":[{"point":"The test covers the guard.","outcome":"OUTCOME_FAIL",` + proofJSON + `}]}`
		_, _, evs := ruledOn(t, proved(failing, sol))
		if got := ruledOf(t, evs); len(got) != 1 || got[0].GetForWork() {
			t.Errorf("the ruling is %v, want one against the work", got)
		}
	})
}

// Verifies: ARB-008
func TestNoRulingAndNoVerdictAreNotRecorded(t *testing.T) {
	t.Parallel()
	t.Run("no ruling", func(t *testing.T) {
		t.Parallel()
		d, _, evs := ruledOn(t, proved(noRuling, sol))
		if got := ruledOf(t, evs); len(got) != 0 {
			t.Errorf("the kernel appended %v for no ruling", got)
		}
		if d.r.state != "implementing" {
			// The scripted client allows the gate, which the policies deny.
			t.Errorf("the plan is in %s", d.r.state)
		}
	})
	t.Run("no verdict", func(t *testing.T) {
		t.Parallel()
		res := proved(forWork, sol)
		res.EvidenceCheck.Problems = []string{misquote}
		d, _, evs := ruledOn(t, res)
		if got := ruledOf(t, evs); len(got) != 0 || d.r.state != "plan-review-ruling" {
			t.Errorf("the kernel appended %v and the plan is in %s, want none and the arbitrator run again", got, d.r.state)
		}
	})
}

// Verifies: PRQ-004
func TestArbitrationWithNoRulingWaitsForAPerson(t *testing.T) {
	t.Parallel()
	d := newDispute(t, modelsOf(map[string]string{"z-other": sol}))
	d.disputeReview()
	d.argue()
	d.fire(d.finish(proved(noRuling, sol)), "planReview", "rework")
	if d.r.state != "plan-review-escalated" {
		t.Fatalf("the plan is in %s, want plan-review-escalated", d.r.state)
	}
	// A person's override is decided on the disputed run, whose judgment the
	// gate reads.
	override, err := events.New(&eventsv1alpha1.OverrideRecorded{Person: "p", Gate: "planReview", Tree: inputTree, Reason: "fine", Plan: "p1"},
		events.Attributes{ID: "override-p1", Source: "/person", Subject: "p1", Tenant: "kernel"})
	if err != nil {
		t.Fatal(err)
	}
	d.follow(override)
	d.fire(override)
	if got := d.c.keyed["planReview"]; got != "p1/2" || d.r.state != "implementing" {
		t.Errorf("the override was decided on %q and the plan is in %s, want p1/2 and implementing", got, d.r.state)
	}
}

// Verifies: ARB-001, EVD-004
func TestNoVerdictAfterEveryTryGoesToArbitration(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		models map[string]Model
		want   string
	}{
		"models to choose from": {modelsOf(map[string]string{"z-other": sol}), "plan-review-advocating"},
		"none":                  {nil, "plan-review-escalated"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			d := newDispute(t, tc.models)
			d.request("planning")
			d.finish(proved(`{"plan":"p"}`, opus))
			d.request("plan-review")
			res := proved(provedReview, opus)
			res.EvidenceCheck.Problems = []string{misquote}
			d.fire(d.finish(res), "retry")
			if d.r.state != tc.want {
				t.Fatalf("the plan is in %s, want %s", d.r.state, tc.want)
			}
			if tc.models == nil {
				return
			}
			_, _, task, _ := d.documentIn(tc.want)
			if section, ok := sectionOf(task, disputeHeading); !ok || !strings.Contains(section, misquote) {
				t.Errorf("the advocate's dispute section does not hold the problem:\n%s", task)
			}
		})
	}
}

// Verifies: ARB-011
func TestARulingAgainstTheWorkIsInTheNextTasks(t *testing.T) {
	t.Parallel()
	d := newDispute(t, modelsOf(map[string]string{"z-other": sol}))
	d.request("implementing")
	d.finish(proved(implementationText, opus))
	d.request("conformance-audit")
	d.fire(d.finish(proved(`{"verdict":"VERDICT_FAIL",`+provedJSON+`}`, opus)), "conformance", "retry")
	d.argue()
	d.fire(d.finish(proved(againstWork, sol)), "conformance")
	_, _, task, _ := d.documentIn("implementing")
	section, ok := sectionOf(task, rulingHeading)
	for _, want := range []string{"FOO-002 has no code", "The work holds."} {
		if !ok || !strings.Contains(section, want) {
			t.Errorf("the implementing task's ruling section does not hold %q:\n%s", want, task)
		}
	}
	d.finish(proved(implementationText, opus))
	if got := taskOfState(t, d.k, d.r, "implementing"); strings.Contains(got, rulingHeading) {
		t.Errorf("the implementing task after an output holds the ruling:\n%s", got)
	}
}

// Verifies: ARB-008
func TestARulingIsFromOtherMakersOnlyWhenEveryMakerIsKnown(t *testing.T) {
	t.Parallel()
	t.Run("a disputed run with no known maker", func(t *testing.T) {
		t.Parallel()
		models := modelsOf(map[string]string{"z-other": sol})
		models["plan-reviewer"] = Model{Model: "unlisted-model"}
		d := newDispute(t, models)
		d.request("planning")
		d.finish(proved(changingPlan, opus))
		d.request("plan-review")
		res := proved(soundReview, "unlisted-model")
		res.Maker = ""
		d.c.policies = map[string][]string{"planReview": {"gate.planReview.changes"}, "retry": {"gate.planReview.retry"}}
		d.fire(d.finish(res), "planReview", "retry")
		d.argue()
		evs := d.fire(d.finish(proved(forWork, sol)))
		if got := ruledOf(t, evs); len(got) != 1 || got[0].GetOtherMakers() {
			t.Errorf("the ruling is %v, want one not from other makers, as a disputed run's maker is not known", got)
		}
	})
	t.Run("an arbitrator whose result records no maker", func(t *testing.T) {
		t.Parallel()
		res := proved(forWork, sol)
		res.Maker = ""
		_, _, evs := ruledOn(t, res)
		if got := ruledOf(t, evs); len(got) != 1 || got[0].GetOtherMakers() {
			t.Errorf("the ruling is %v, want one not from other makers, as the arbitrator's maker is not known", got)
		}
	})
}

// Verifies: ARB-005
func TestTheArbitratorSeesWhichQuotesDidNotHold(t *testing.T) {
	t.Parallel()
	d := newDispute(t, modelsOf(map[string]string{"z-other": sol}))
	d.disputeReview()
	d.c.policies = nil
	d.fire(d.finish(proved(caseText, opus)))
	// The runner wrote the text and lines of the quote that resolved, and
	// nothing into the one that did not (quote-index EVD-011).
	quotes := `{"summary":"the case has a hole","points":[{"point":"The test is missing.","outcome":"OUTCOME_FAIL","evidence":[` +
		`{"quote":{"path":"main.go","unit":"main"}},` +
		`{"quote":{"path":"go.mod","unit":"1","firstLine":1,"lastLine":1,"text":"module x","parser":"lines"}},` +
		`{"handoffQuote":{"unit":"Background/9"}},` +
		`{"handoffQuote":{"unit":"Background/1","text":"Units.","part":"PART_BACKGROUND","parser":"markdown"}}]}]}`
	res := proved(quotes, sol)
	res.EvidenceCheck.Quotes = 4
	res.EvidenceCheck.Problems = []string{`the quote of main.go "main": the file has no unit "main"`,
		`the quote of the handoff document "Background/9": the file has no unit "Background/9"`}
	d.fire(d.finish(res))
	_, _, task, _ := d.documentIn("plan-review-ruling")
	section, _ := sectionOf(task, challengeHeading)
	for _, want := range []string{
		`quote of main.go "main" (this quote did not hold)`,
		`quote of go.mod "1", lines 1-1: "module x"`,
		`quote of the handoff document "Background/9" (this quote did not hold)`,
		`quote of the handoff document "Background/1": "Units."`,
	} {
		if !strings.Contains(section, want) {
			t.Errorf("the challenge's section does not hold %q:\n%s", want, section)
		}
	}
	for _, held := range []string{`go.mod "1", lines 1-1: "module x" (this quote did not hold)`, `"Background/1": "Units." (this quote did not hold)`} {
		if strings.Contains(section, held) {
			t.Errorf("the quote that resolved is marked as not held:\n%s", section)
		}
	}
}

// Verifies: ARB-001
func TestAMeasuredGateIsNeverArguedWhateverTheWorkflowSays(t *testing.T) {
	t.Parallel()
	d := newDispute(t, modelsOf(map[string]string{"z-other": sol}))
	for _, state := range []string{"spec", "scope", "budgets"} {
		d.r.state = state
		if got := d.r.noArbitration(); !strings.Contains(got, "not judged by a model") {
			t.Errorf("in %s the kernel would ask for arbitrate (%q), want a reason that the gate is not judged by a model", state, got)
		}
	}
	for _, state := range []string{"plan-review", "comparing", "conformance-audit"} {
		d.r.state = state
		if got := d.r.noArbitration(); got != "" {
			t.Errorf("in %s the kernel would not ask for arbitrate: %q", state, got)
		}
	}
}

// Verifies: ARB-001
func TestAWorkflowThatListsArbitrateOnAMeasuredGateIsNotAskedForIt(t *testing.T) {
	t.Parallel()
	d := newDispute(t, modelsOf(map[string]string{"z-other": sol}))
	for _, state := range []string{"spec", "scope", "budgets"} {
		d.r.state = state
		d.c.calls = nil
		e := &cloudeventsv1.CloudEvent{Id: "result-" + state}
		ts := []workflow.Transition{{State: state, Target: "arguing", Action: arbitrateAction}}
		if err := d.r.fire(t.Context(), e, "failed", ts); err != nil {
			t.Fatal(err)
		}
		if slices.Contains(d.c.calls, "decide:"+arbitrateAction) {
			t.Errorf("in %s the kernel asked for arbitrate: %v", state, d.c.calls)
		}
	}
}
