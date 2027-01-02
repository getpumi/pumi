// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package kernel

import (
	"io/fs"
	"os"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"form31.dev/form31/api/events"
	controlplanev1alpha1 "form31.dev/form31/api/gen/form31/controlplane/v1alpha1"
	eventsv1alpha1 "form31.dev/form31/api/gen/form31/events/v1alpha1"
	harnessv1alpha1 "form31.dev/form31/api/gen/form31/harness/v1alpha1"
	cloudeventsv1 "form31.dev/form31/api/gen/io/cloudevents/v1"
	"form31.dev/form31/internal/kernel/firstworkflow"
	"form31.dev/form31/internal/kernel/workflow"
)

// reversalHeading is the heading of the section of a task after a person
// reversed a ruling (requirement RVS-006).
const reversalHeading = "## A person's reversal of a ruling"

// planReviewRuling lets plan review of the plan be disputed and the arbitrator
// rule for the work, then leaves the plan waiting at final approval, as after the
// conformance audit.
func (d *disputed) planReviewRuling() {
	d.t.Helper()
	d.disputeReview()
	d.argue()
	d.fire(d.finish(proved(forWork, sol)), "rework")
	d.r.state = "awaiting-approval"
}

// auditRuling lets the conformance audit fail the work, the dispute be argued
// and the arbitrator rule with out, then leaves the plan waiting at final
// approval.
func (d *disputed) auditRuling(out string, deny ...string) {
	d.t.Helper()
	d.request("implementing")
	d.finish(proved(implementationText, opus))
	d.request("conformance-audit")
	d.fire(d.finish(proved(`{"verdict":"VERDICT_FAIL",`+provedJSON+`}`, opus)), "conformance", "retry")
	d.argue()
	d.fire(d.finish(proved(out, sol)), deny...)
	d.r.state = "awaiting-approval"
}

// eventOf returns the event of the log with the id.
func (d *disputed) eventOf(id string) *cloudeventsv1.CloudEvent {
	d.t.Helper()
	for _, e := range d.log {
		if e.GetId() == id {
			return e
		}
	}
	d.t.Fatalf("the log holds no event %s", id)
	return nil
}

// requestRuling lets the run of state ask with out, the arbitrator rule with
// ruling, and the plan wait at final approval.
func (d *disputed) requestRuling(state, out, ruling string) {
	d.t.Helper()
	d.askFor(state, out, "")
	d.rule(ruling)
	d.r.state = "awaiting-approval"
}

// lastRuling returns the id of the last arbitration.ruled of the log.
func (d *disputed) lastRuling() string {
	d.t.Helper()
	id := ""
	for _, e := range d.log {
		if e.GetType() == events.TypeArbitrationRuled {
			id = e.GetId()
		}
	}
	if id == "" {
		d.t.Fatal("the log holds no arbitration.ruled")
	}
	return id
}

// reversalEvent returns a person's ruling.reversed of p1.
func reversalEvent(t *testing.T, id string, data *eventsv1alpha1.RulingReversed) *cloudeventsv1.CloudEvent {
	t.Helper()
	data.Plan, data.Person = "p1", "michael"
	if data.Tree == "" {
		data.Tree = inputTree
	}
	e, err := events.New(data, events.Attributes{ID: id, Source: "/person/michael", Subject: "p1", Tenant: "kernel"})
	if err != nil {
		t.Fatal(err)
	}
	return e
}

// reverse lets the person reverse the ruling with the reason, as the control
// plane would append it, and the kernel fire the transitions on it, denying the
// actions of deny. It returns what the kernel appended.
func (d *disputed) reverse(ruling, reason string, deny ...string) []*cloudeventsv1.CloudEvent {
	d.t.Helper()
	return d.reverseWith(&eventsv1alpha1.RulingReversed{Ruling: ruling, Reason: reason}, deny...)
}

// reverseWith is reverse for a reversal with more of its data.
func (d *disputed) reverseWith(data *eventsv1alpha1.RulingReversed, deny ...string) []*cloudeventsv1.CloudEvent {
	d.t.Helper()
	e := reversalEvent(d.t, "reversal-"+data.GetRuling(), data)
	d.follow(e)
	return d.fire(e, deny...)
}

// callsOf counts the calls of the client that are call.
func callsOf(c *scriptClient, call string) int {
	n := 0
	for _, got := range c.calls {
		if got == call {
			n++
		}
	}
	return n
}

// Verifies: RVS-005
func TestAReversalSendsTheWorkBack(t *testing.T) {
	t.Parallel()
	const command = "go test ./x"
	for _, tc := range []struct {
		name, want string
		ruled      func(d *disputed)
	}{
		{"a plan review ruling", "planning", func(d *disputed) { d.planReviewRuling() }},
		{"an audit ruling", "implementing", func(d *disputed) { d.auditRuling(forWork) }},
		{"an audit ruling against the work", "implementing", func(d *disputed) { d.auditRuling(againstWork, "conformance") }},
		{"a deferral that an implementing run asked for", "implementing", func(d *disputed) {
			d.requestRuling("implementing", deferralOut, rulingOf(true, "no runner exists"))
		}},
		{"a command that a plan review run asked for", "plan-review", func(d *disputed) {
			d.requestRuling("plan-review", asking("", [3]string{command, "r", "2.1"}), rulingOf(true, "it holds"))
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			checkReversalGoesTo(t, tc.ruled, tc.want)
		})
	}
}

// checkReversalGoesTo lets the plan wait at final approval after the ruling that
// ruled makes, and fails the test unless a person's reversal of it takes the plan
// to want with one transition, after the kernel decided reverse once, and a
// restart finds the plan there.
func checkReversalGoesTo(t *testing.T, ruled func(d *disputed), want string) {
	t.Helper()
	d := exceptionDispute(t)
	ruled(d)
	ruling := d.lastRuling()
	before := callsOf(d.c, "decide:reverse")
	evs := d.reverse(ruling, "the plan misses FOO-002")
	if to := lastTo(t, evs); to != want {
		t.Fatalf("the plan went to %q, want %q", to, want)
	}
	if n := callsOf(d.c, "decide:reverse") - before; n != 1 {
		t.Errorf("the kernel decided reverse %d times, want once: the other reversal transitions are skipped", n)
	}
	if n := countOf(evs, events.TypeTransitionFired); n != 1 {
		t.Errorf("the kernel fired %d transitions, want one", n)
	}
	// After a restart the plan is where it went, with no transition more.
	again := exceptionDispute(t)
	for _, e := range d.log {
		again.follow(e)
	}
	again.r.state = "awaiting-approval"
	if got := again.fire(d.eventOf("reversal-" + ruling)); len(got) != 0 {
		t.Fatalf("after a restart the kernel appended %d events, want none", len(got))
	}
	if again.r.state != want {
		t.Errorf("after a restart the plan is in %q, want %q", again.r.state, want)
	}
}

// renamedDispute is exceptionDispute with a first workflow in which the state
// from is named to.
func renamedDispute(t *testing.T, from, to string) *disputed {
	t.Helper()
	dir := os.DirFS("firstworkflow")
	files := fstest.MapFS{}
	names, err := fs.Glob(dir, "*.md")
	if err != nil {
		t.Fatal(err)
	}
	names = append(names, firstworkflow.File)
	for _, name := range names {
		data, err := fs.ReadFile(dir, name)
		if err != nil {
			t.Fatal(err)
		}
		if name == firstworkflow.File {
			renamed := strings.ReplaceAll(string(data), `"`+from+`"`, `"`+to+`"`)
			if renamed == string(data) {
				t.Fatalf("the first workflow has no state %q to rename", from)
			}
			data = []byte(renamed)
		}
		files[name] = &fstest.MapFile{Data: data}
	}
	wf, err := workflow.Load(files, firstworkflow.File)
	if err != nil {
		t.Fatal(err)
	}
	d := exceptionDispute(t)
	d.k, d.r = grantKernelOf(t, d.c, wf)
	d.k.cfg.Models = modelsOf(map[string]string{"z-other": sol})
	for role := range d.k.cfg.Models {
		if _, ok := d.k.cfg.Grants[role]; !ok {
			d.k.cfg.Grants[role] = grantOf("go list")
		}
	}
	d.k.cfg.Grants["challenger"] = grantOf("go test")
	d.k.cfg.Grants["arbitrator"] = grantOf("gofmt")
	return d
}

// restartInto lets the kernel of again read the log of d as a restarted kernel
// does: it indexes the whole log, then follows each event in order and moves the
// plan as the log's transitions say.
func (d *disputed) restartInto(again *disputed) {
	d.t.Helper()
	for i, e := range d.log {
		again.k.index(&controlplanev1alpha1.Entry{Event: e, Position: uint64(1000 + i)})
	}
	for _, e := range d.log {
		if err := again.k.follow(e); err != nil {
			d.t.Fatal(err)
		}
		if f, ok := again.k.firedBy[e.GetId()]; ok {
			again.r.state = f.to
		}
	}
	again.log = slices.Clone(d.log)
}

// Verifies: RVS-005
func TestTheWorkGoesBackFromTheStateThatRuled(t *testing.T) {
	t.Parallel()
	const from, to = "plan-review-ruling", "plan-review-judge"
	t.Run("a ruling state of any name", func(t *testing.T) {
		t.Parallel()
		d := renamedDispute(t, from, to)
		d.planReviewRuling()
		if got := lastTo(t, d.reverse(d.lastRuling(), "no")); got != "planning" {
			t.Errorf("the plan went to %q, want planning", got)
		}
	})
	t.Run("after a restart before the reversal", func(t *testing.T) {
		t.Parallel()
		d := renamedDispute(t, from, to)
		d.planReviewRuling()
		again := renamedDispute(t, from, to)
		d.restartInto(again)
		again.r.state = "awaiting-approval"
		if got := lastTo(t, again.reverse(again.lastRuling(), "no")); got != "planning" {
			t.Errorf("the plan went to %q, want planning", got)
		}
	})
}

// Verifies: RVS-004
func TestAReversalIsBoundToTheTree(t *testing.T) {
	t.Parallel()
	// The plan's tree is tree-9, which implementing left and the audit judged,
	// and not the tree that the plan started from. The decision of reverse is
	// allowed, as core.reverse allows it, only on the tree of the reversal.
	for _, tc := range []struct{ name, reversed, want string }{
		{"on the plan's tree", "tree-9", "implementing"},
		{"on another tree", "tree-8", "awaiting-approval-escalated"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			d := exceptionDispute(t)
			d.request("implementing")
			res := proved(implementationText, opus)
			res.Tree = "tree-9"
			d.finish(res)
			d.request("conformance-audit")
			d.fire(d.finish(proved(`{"verdict":"VERDICT_FAIL",`+provedJSON+`}`, opus)), "conformance", "retry")
			d.argue()
			d.fire(d.finish(proved(forWork, sol)))
			d.r.state = "awaiting-approval"
			d.c.permits = map[string]func(string) bool{"reverse": func(head string) bool { return head == tc.reversed }}
			evs := d.reverseWith(&eventsv1alpha1.RulingReversed{Ruling: d.lastRuling(), Reason: "no", Tree: tc.reversed})
			if got := d.c.headTrees["reverse"]; got != "tree-9" {
				t.Errorf("the kernel decided reverse on the tree %q, want the plan's tree tree-9", got)
			}
			if got := lastTo(t, evs); got != tc.want {
				t.Errorf("the plan went to %q, want %q", got, tc.want)
			}
		})
	}
	t.Run("over a hard cap", func(t *testing.T) {
		t.Parallel()
		d := exceptionDispute(t)
		d.planReviewRuling()
		d.c.policies = map[string][]string{"reverse": {"invariant.caps"}}
		evs := d.reverse(d.lastRuling(), "no", "reverse")
		if to := lastTo(t, evs); to != "awaiting-approval-escalated" {
			t.Fatalf("the plan went to %q, want awaiting-approval-escalated", to)
		}
		checkTask(t, raisedQuestion(t, evs), "reverse denied by invariant.caps")
	})
	t.Run("a reversal of a ruling of another plan", func(t *testing.T) {
		t.Parallel()
		d := exceptionDispute(t)
		d.planReviewRuling()
		other := d.lastRuling()
		d.k.rulingEvents[other].Plan = "p2"
		d.reverse(other, "no")
		if d.r.state == "planning" {
			t.Error("a reversal of another plan's ruling sent the plan back to planning")
		}
	})
}

// Verifies: RVS-006
func TestTheNextTaskCarriesTheReversal(t *testing.T) {
	t.Parallel()
	d := exceptionDispute(t)
	d.planReviewRuling()
	d.reverse(d.lastRuling(), "the plan misses FOO-002")
	_, _, task, _ := d.documentIn("planning")
	section, ok := sectionOf(task, reversalHeading)
	for _, want := range []string{"`planReview`", "for the work", "it holds", "The work holds.", "the plan misses FOO-002", "stands in place of the ruling", "cannot be appealed"} {
		if !ok || !strings.Contains(section, want) {
			t.Errorf("the planning task's reversal section does not hold %q:\n%s", want, task)
		}
	}
	// The planning run reports an output, so the next tasks have no section.
	d.finish(proved(`{"plan":"p"}`, opus))
	if got := d.nextTask("plan-review"); strings.Contains(got, reversalHeading) {
		t.Errorf("the plan review task after an output holds the reversal:\n%s", got)
	}
}

// Verifies: RVS-006
func TestTheNextTaskCarriesTheReversalOfARulingAgainstTheWork(t *testing.T) {
	t.Parallel()
	d := exceptionDispute(t)
	d.auditRuling(againstWork, "conformance")
	d.reverse(d.lastRuling(), "it is fine")
	_, _, task, _ := d.documentIn("implementing")
	section, ok := sectionOf(task, reversalHeading)
	for _, want := range []string{"`conformance`", "against the work", "FOO-002 has no code", "it is fine"} {
		if !ok || !strings.Contains(section, want) {
			t.Errorf("the implementing task's reversal section does not hold %q:\n%s", want, task)
		}
	}
}

// Verifies: RVS-006
func TestTheNextTaskCarriesTheReversalAfterARestart(t *testing.T) {
	t.Parallel()
	d := exceptionDispute(t)
	d.planReviewRuling()
	d.reverse(d.lastRuling(), "the plan misses FOO-002")
	again := exceptionDispute(t)
	for _, e := range d.log {
		again.follow(e)
	}
	checkTask(t, again.nextTask("planning"), reversalHeading, "the plan misses FOO-002")
}

// Verifies: RVS-007
func TestAReversedGrantedDeferral(t *testing.T) {
	t.Parallel()
	d := exceptionDispute(t)
	d.requestRuling("implementing", deferralOut, rulingOf(true, "no runner exists"))
	checkTask(t, d.nextTask("implementing"), "## Granted exceptions", "the Windows build")
	evs := d.reverse(d.lastRuling(), "build it now")
	if to := lastTo(t, evs); to != "implementing" {
		t.Fatalf("the plan went to %q, want implementing", to)
	}
	task := d.nextTask("implementing")
	checkTask(t, task, "## Refused exceptions", "`0092`", "build it now")
	if strings.Contains(task, "## Granted exceptions") {
		t.Errorf("the task lists the reversed deferral as granted:\n%s", task)
	}
}

// Verifies: RVS-007
func TestAReversedRefusedExceptionWithEntries(t *testing.T) {
	t.Parallel()
	d := exceptionDispute(t)
	d.requestRuling("implementing", licenseOut, rulingOf(false, "the standard library suffices"))
	change := &harnessv1alpha1.PersonChange{Path: ".form31/license-exceptions.json", Object: "object-1"}
	evs := d.reverseWith(&eventsv1alpha1.RulingReversed{
		Ruling: d.lastRuling(), Reason: "the module is needed", EntriesTree: "tree-entries", TreeChanges: []*harnessv1alpha1.PersonChange{change},
	})
	if to := lastTo(t, evs); to != "implementing" {
		t.Fatalf("the plan went to %q, want implementing", to)
	}
	if d.r.head != "tree-entries" || len(d.r.personChanges) != 1 || d.r.personChanges[0].GetPath() != change.GetPath() {
		t.Errorf("the plan's head is %q with the changes %v, want tree-entries and the entry's path", d.r.head, d.r.personChanges)
	}
	if _, _, _, tree := d.documentIn("implementing"); tree != "tree-entries" {
		t.Errorf("the next implementing run starts from %q, want tree-entries", tree)
	}
	task := d.nextTask("implementing")
	checkTask(t, task, "## Granted exceptions", "`.form31/license-exceptions.json`", "the module is needed")
	// The kernel opens the reversal as it fires reverse and again as it follows
	// its own transition.fired, and grants the exception once.
	if granted, _ := sectionOf(task, "## Granted exceptions"); strings.Count(granted, "the module is needed") != 1 {
		t.Errorf("the granted exceptions list the reversed exception %d times, want once:\n%s", strings.Count(granted, "the module is needed"), granted)
	}
	if strings.Contains(task, "## Refused exceptions") {
		t.Errorf("the task lists the reversed exception as refused:\n%s", task)
	}
	// The checks are given the entry's path as a person's change, also after
	// the next implementing round and a restart.
	if got := documentOfState(t, d.k, d.r, "checking").GetInput().GetProjectChecks().GetPersonChanges(); len(got) != 1 || got[0].GetPath() != change.GetPath() {
		t.Errorf("the checks are given the changes %v, want the entry's path", got)
	}
	again := exceptionDispute(t)
	for _, e := range d.log {
		again.follow(e)
	}
	if got := documentOfState(t, again.k, again.r, "checking").GetInput().GetProjectChecks().GetPersonChanges(); len(got) != 1 {
		t.Errorf("after a restart the checks are given %v, want the entry's path", got)
	}
}

// Verifies: RVS-008
func TestAReversedCommandRuling(t *testing.T) {
	t.Parallel()
	const command = "go test ./internal/kernel/..."
	commandsOf := func(d *disputed, state string) []string {
		return documentOf(t, mustRequest(t, d.r, state, d.k.states[state].GetInvoke())).GetCapabilities().GetCommands()
	}
	t.Run("a granted command", func(t *testing.T) {
		t.Parallel()
		d := exceptionDispute(t)
		d.requestRuling("implementing", asking("", [3]string{command, "to see it", "2.1"}), rulingOf(true, "it holds"))
		if !slices.Contains(commandsOf(d, "implementing"), command) {
			t.Fatalf("the implementing run does not have %q before the reversal", command)
		}
		d.reverse(d.lastRuling(), "make test runs it")
		if got := commandsOf(d, "implementing"); slices.Contains(got, command) {
			t.Errorf("the next implementing run's commands are %q, want %q refused", got, command)
		}
		checkTask(t, d.nextTask("implementing"), "## Refused commands", "`"+command+"`", "make test runs it")
		if got := commandsOf(d, "plan-review"); slices.Contains(got, command) {
			t.Errorf("the plan review run's commands are %q, which the implementer alone asked for", got)
		}
		follow(t, d.k, &eventsv1alpha1.PlanAdded{Plan: "p2", Track: "a"}, "add-p2")
		r2 := d.k.plans["p2"]
		r2.started, r2.state = true, "implementing"
		if other := documentOf(t, mustRequest(t, r2, "implementing", d.k.states["implementing"].GetInvoke())); slices.Contains(other.GetCapabilities().GetCommands(), command) {
			t.Errorf("the commands of another plan's implementing run hold %q", command)
		}
	})
	t.Run("a refused command", func(t *testing.T) {
		t.Parallel()
		d := exceptionDispute(t)
		d.requestRuling("implementing", asking("", [3]string{command, "to see it", "2.1"}), rulingOf(false, "make test runs it"))
		if slices.Contains(commandsOf(d, "implementing"), command) {
			t.Fatalf("the implementing run has %q before the reversal", command)
		}
		d.reverse(d.lastRuling(), "it is needed")
		if got := commandsOf(d, "implementing"); !slices.Contains(got, command) {
			t.Errorf("the next implementing run's commands are %q, want %q", got, command)
		}
		if strings.Contains(d.nextTask("implementing"), "## Refused commands") {
			t.Error("the task lists the command that the reversal granted as refused")
		}
	})
}

// Verifies: RVS-003
func TestNoAgentReopensARuling(t *testing.T) {
	t.Parallel()
	t.Run("a later dispute of a reversed matter", func(t *testing.T) {
		t.Parallel()
		d := exceptionDispute(t)
		d.planReviewRuling()
		d.reverse(d.lastRuling(), "the plan misses FOO-002")
		// The plan is back in planning, and plan review fails again with no
		// attempts left: the control plane denies arbitrate, as the gate has a
		// ruling that the reversal does not take away, and the plan escalates.
		d.finish(proved(changingPlan, opus))
		d.request("plan-review")
		d.c.policies = map[string][]string{"arbitrate": {"core.arbitration.once"}}
		evs := d.fire(d.finish(proved(soundReview, opus)), "planReview", "retry", "arbitrate")
		if to := lastTo(t, evs); to != "plan-review-escalated" {
			t.Errorf("the plan went to %q, want plan-review-escalated", to)
		}
	})
	t.Run("asked again after a reversal", func(t *testing.T) {
		t.Parallel()
		d := exceptionDispute(t)
		d.requestRuling("implementing", deferralOut, rulingOf(true, "no runner exists"))
		d.reverse(d.lastRuling(), "build it now")
		again := d.askFor("implementing", deferralOut, "")
		if len(exceptionsOf(t, again)) != 0 {
			t.Fatal("the kernel appended an exception.requested for a deferral that a person's reversal refused")
		}
		if n := callsOf(d.c, "decide:arbitrate"); n != 1 {
			t.Errorf("the kernel decided arbitrate %d times, want only for the first request", n)
		}
		checkTask(t, d.nextTask("implementing"), "## Refused exceptions", "build it now", "cannot appeal")
	})
	t.Run("a refused exception that a reversal granted", func(t *testing.T) {
		t.Parallel()
		d := exceptionDispute(t)
		d.requestRuling("implementing", deferralOut, rulingOf(false, "the work can be done"))
		d.reverse(d.lastRuling(), "it cannot")
		again := d.askFor("implementing", deferralOut, "")
		if len(exceptionsOf(t, again)) != 0 {
			t.Error("the kernel appended an exception.requested for a deferral that a reversal had decided")
		}
		if task := d.nextTask("implementing"); strings.Contains(task, "was refused for this plan") {
			t.Errorf("the task calls the deferral that a reversal granted refused:\n%s", task)
		}
	})
	// A reversed ruling on a command still counts (EXC-008): a later request for
	// the command, by another role after a reversal that granted it or by the
	// same role after one that refused it, goes to a person, not to arbitration.
	for _, tc := range []struct {
		name, again, rulingReason, reason string
		forWork                           bool
	}{
		{"a command that a reversal granted", "plan-review", "make test runs it", "it is needed", false},
		{"a command that a reversal refused", "implementing", "it holds", "make test runs it", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			d := exceptionDispute(t)
			const command = "go test ./x"
			d.requestRuling("implementing", asking("", [3]string{command, "r", "2.1"}), rulingOf(tc.forWork, tc.rulingReason))
			d.reverse(d.lastRuling(), tc.reason)
			before := callsOf(d.c, "decide:arbitrate")
			d.askFor(tc.again, asking("", [3]string{command, "again", "2.1"}), "")
			if got := callsOf(d.c, "decide:arbitrate"); got != before {
				t.Errorf("the kernel decided arbitrate %d times for a command whose ruling a person reversed, want none more", got-before)
			}
		})
	}
}

// TestAReversalWithNoStateToGoBackToEscalatesWithWhy: when the kernel cannot
// find where the reversed ruling's work is done, it tries no reversal
// transition, and the escalation's question says why, naming the ruling's
// matter (requirement RVS-005).
//
// Verifies: RVS-005
func TestAReversalWithNoStateToGoBackToEscalatesWithWhy(t *testing.T) {
	t.Parallel()
	d := exceptionDispute(t)
	d.planReviewRuling()
	ruling := d.lastRuling()
	d.k.ruledIn[d.k.rulingEvents[ruling].GetRulingInvocation()] = "no-such-state"
	before := callsOf(d.c, "decide:reverse")
	evs := d.reverse(ruling, "the plan misses FOO-002")
	if got := lastTo(t, evs); got != "awaiting-approval-escalated" {
		t.Fatalf("the plan went to %q, want awaiting-approval-escalated", got)
	}
	if n := callsOf(d.c, "decide:reverse") - before; n != 0 {
		t.Errorf("the kernel decided reverse %d times, want none", n)
	}
	if q := questionOf(t, d.c); !strings.Contains(q, "no state to go back to") || !strings.Contains(q, "`planReview`") {
		t.Errorf("the question is %q, want it to say that the ruling on `planReview` has no state to go back to", q)
	}
}
