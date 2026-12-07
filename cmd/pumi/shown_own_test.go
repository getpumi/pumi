// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Pumi Authors

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"

	"getpumi.dev/pumi/api/events"
	cloudeventsv1 "getpumi.dev/pumi/api/gen/io/cloudevents/v1"
	eventsv1alpha1 "getpumi.dev/pumi/api/gen/pumi/events/v1alpha1"
	harnessv1alpha1 "getpumi.dev/pumi/api/gen/pumi/harness/v1alpha1"
	runnerv1alpha1 "getpumi.dev/pumi/api/gen/pumi/runner/v1alpha1"
	workflowv1alpha1 "getpumi.dev/pumi/api/gen/pumi/workflow/v1alpha1"
	"getpumi.dev/pumi/internal/controlplane/embeddedlog"
)

// The variables of the shown run of one of Pumi's own changes: a clone of
// getpumi/pumi that ran it, and the plan of the clone's log.
const (
	envOwnClone = "PUMI_SHOWN_OWN_CLONE"
	envOwnPlan  = "PUMI_SHOWN_OWN_PLAN"
)

// judgeMessages are the output messages that make a run a judge's whatever its
// role (judging-rules JRL-001).
var judgeMessages = []protoreflect.FullName{
	(&workflowv1alpha1.PlanReviewOutput{}).ProtoReflect().Descriptor().FullName(),
	(&workflowv1alpha1.RefinementCheckOutput{}).ProtoReflect().Descriptor().FullName(),
	(&workflowv1alpha1.SecondOpinion{}).ProtoReflect().Descriptor().FullName(),
	(&eventsv1alpha1.VerdictRecorded{}).ProtoReflect().Descriptor().FullName(),
}

// judgesRun reports whether the run of the invocation document doc is a judge's:
// an agent run in the gate role, or a run with the output message of a judge
// (JRL-001). A check in the gate role, such as the spec check, is not one.
func judgesRun(doc *runnerv1alpha1.Invocation) bool {
	return (doc.GetComponent().GetKind() == harnessv1alpha1.Component_KIND_AGENT_RUN && doc.GetRole() == harnessv1alpha1.Role_ROLE_GATE) ||
		slices.Contains(judgeMessages, protoreflect.FullName(doc.GetOutputMessage()))
}

// judgeResult is a judge's run with its result.
type judgeResult struct {
	doc    *runnerv1alpha1.Invocation
	result *eventsv1alpha1.InvocationResult
}

// judging is what a plan's log holds of its judging: the judges' runs by
// invocation, their results in the order of the log, and the rulings of the
// plan's arbitrations.
type judging struct {
	plan    string
	judges  map[string]*runnerv1alpha1.Invocation
	results []judgeResult
	rulings []*eventsv1alpha1.ArbitrationRuled
}

// judgingOf reads the judging of the plan from its log.
func judgingOf(plan string, evs []*cloudeventsv1.CloudEvent) (*judging, error) {
	j := &judging{plan: plan, judges: map[string]*runnerv1alpha1.Invocation{}}
	readers := map[string]func(*cloudeventsv1.CloudEvent) error{
		events.TypeInvocationRequested: j.requested,
		events.TypeInvocationResult:    j.reported,
		events.TypeArbitrationRuled:    j.ruled,
	}
	for _, e := range evs {
		if read, ok := readers[e.GetType()]; ok {
			if err := read(e); err != nil {
				return nil, fmt.Errorf("the %s event %s does not parse: %w", e.GetType(), e.GetId(), err)
			}
		}
	}
	return j, nil
}

// requested reads an invocation.requested: it keeps the document of a judge's
// run of the plan.
func (j *judging) requested(e *cloudeventsv1.CloudEvent) error {
	var req eventsv1alpha1.InvocationRequested
	if err := e.GetProtoData().UnmarshalTo(&req); err != nil || req.GetPlan() != j.plan {
		return err
	}
	doc := &runnerv1alpha1.Invocation{}
	if err := proto.Unmarshal(req.GetDocument(), doc); err != nil {
		return err
	}
	if judgesRun(doc) {
		j.judges[req.GetInvocation()] = doc
	}
	return nil
}

// reported reads an invocation.result: it keeps the result of a judge's run.
func (j *judging) reported(e *cloudeventsv1.CloudEvent) error {
	res := &eventsv1alpha1.InvocationResult{}
	if err := e.GetProtoData().UnmarshalTo(res); err != nil {
		return err
	}
	if doc, ok := j.judges[res.GetInvocation()]; ok {
		j.results = append(j.results, judgeResult{doc, res})
	}
	return nil
}

// ruled reads an arbitration.ruled: it keeps a ruling of the plan.
func (j *judging) ruled(e *cloudeventsv1.CloudEvent) error {
	ruled := &eventsv1alpha1.ArbitrationRuled{}
	if err := e.GetProtoData().UnmarshalTo(ruled); err != nil {
		return err
	}
	if ruled.GetPlan() == j.plan {
		j.rulings = append(j.rulings, ruled)
	}
	return nil
}

// judgedThisWay returns what shows that the plan of the log was not judged this
// way (own-judging OJD-003, decisions 0423 to 0425): each result of a judge's
// run that has an output and no evidence check, or whose evidence check has no
// problem and counts no quote and no command, and that no dispute or request
// was settled by arbitration. A result whose evidence check has a problem is no
// verdict (EVD-004), so it is not reported.
func judgedThisWay(plan string, evs []*cloudeventsv1.CloudEvent) []string {
	read, err := judgingOf(plan, evs)
	if err != nil {
		return []string{err.Error()}
	}
	var findings []string
	for _, j := range read.results {
		check := j.result.GetEvidenceCheck()
		switch {
		case check == nil:
			if j.result.GetOutput() != "" {
				findings = append(findings, "the judge's run "+j.result.GetInvocation()+" has an output and no evidence check")
			}
		case len(check.GetProblems()) == 0 && check.GetQuotes() == 0 && check.GetCommands() == 0:
			findings = append(findings, "the judge's run "+j.result.GetInvocation()+" cites no quote and no command")
		}
	}
	if len(read.rulings) == 0 {
		findings = append(findings, "no dispute or request was settled by arbitration")
	}
	return findings
}

// TestShownOwnRunIsJudgedThisWay reads the log of a run of one of Pumi's own
// changes with .pumi/pumi.txtpb: the check of OJD-003 reports nothing on it, and
// the plan reached awaiting approval or done. It shows each judge's result with
// the counts of its quotes and commands, and each ruling. A person makes the
// run, which needs the real models, so it is skipped unless the variables name
// the clone and the plan (own-judging OJD-004).
//
// Verifies: OJD-004
func TestShownOwnRunIsJudgedThisWay(t *testing.T) {
	clone, plan := os.Getenv(envOwnClone), os.Getenv(envOwnPlan)
	if clone == "" || plan == "" {
		t.Skipf("%s and %s are not set; a person makes the shown run of one of Pumi's own changes", envOwnClone, envOwnPlan)
	}
	evs := readLog(t, shownRun{Repository: clone})
	for _, finding := range judgedThisWay(plan, evs) {
		t.Error(finding)
	}
	state := ""
	for _, f := range firedIn(t, evs) {
		if f.GetPlan() == plan {
			state = f.GetToState()
		}
	}
	if state != "awaiting-approval" && state != "done" {
		t.Errorf("the plan %s is in the state %q, want awaiting-approval or done", plan, state)
	}
	read, err := judgingOf(plan, evs)
	if err != nil {
		t.Fatal(err)
	}
	for _, j := range read.results {
		check := j.result.GetEvidenceCheck()
		t.Logf("judge %s (%s, %s): %d quotes, %d commands, problems %q", j.result.GetInvocation(), j.doc.GetModelRole(),
			j.doc.GetOutputMessage(), check.GetQuotes(), check.GetCommands(), check.GetProblems())
	}
	for _, r := range read.rulings {
		t.Logf("ruling on %s: for the work %t, from other makers %t", r.GetMatter(), r.GetForWork(), r.GetOtherMakers())
	}
}

// logOf builds a log of the plan casePlan from the data of its events.
func logOf(t *testing.T, data ...proto.Message) []*cloudeventsv1.CloudEvent {
	t.Helper()
	var out []*cloudeventsv1.CloudEvent
	for i, d := range data {
		e, err := events.New(d, events.Attributes{ID: lineID(i + 1), Source: "/test", Subject: casePlan, Tenant: embeddedlog.Tenant})
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, e)
	}
	return out
}

// judgedInvocation is the one run of the logs that the test builds.
const judgedInvocation = casePlan + "/4"

// requestedRun returns the invocation.requested of the agent run
// judgedInvocation of the plan casePlan, in the role, with the output message.
func requestedRun(t *testing.T, role harnessv1alpha1.Role, output string) *eventsv1alpha1.InvocationRequested {
	t.Helper()
	const invocation = judgedInvocation
	doc, err := proto.Marshal(&runnerv1alpha1.Invocation{
		Invocation: invocation, IdempotencyKey: invocation, Role: role, OutputMessage: output,
		Component: &harnessv1alpha1.Component{Kind: harnessv1alpha1.Component_KIND_AGENT_RUN, Name: "agent", Version: "1"},
	})
	if err != nil {
		t.Fatal(err)
	}
	return &eventsv1alpha1.InvocationRequested{
		Invocation: invocation, IdempotencyKey: invocation, Document: doc, DocumentHash: events.HashOf(doc), Plan: casePlan,
	}
}

// TestTheLogCheckOfJudgingThisWay: the check of a plan's log reports each
// result of a judge's run that cites no proof that Pumi checked, and a log with
// no arbitration (own-judging OJD-003, decisions 0423 to 0425).
//
// Verifies: OJD-003
func TestTheLogCheckOfJudgingThisWay(t *testing.T) {
	const (
		review = "pumi.workflow.v1alpha1.PlanReviewOutput"
		audit  = "pumi.events.v1alpha1.VerdictRecorded"
		run    = judgedInvocation
	)
	ruled := &eventsv1alpha1.ArbitrationRuled{Plan: casePlan, Matter: "planReview", ForWork: true}
	result := func(check *eventsv1alpha1.InvocationResult_EvidenceCheck) *eventsv1alpha1.InvocationResult {
		return &eventsv1alpha1.InvocationResult{Invocation: run, Output: `{}`, EvidenceCheck: check}
	}
	proved := result(&eventsv1alpha1.InvocationResult_EvidenceCheck{Quotes: 1})
	gate, agent := harnessv1alpha1.Role_ROLE_GATE, harnessv1alpha1.Role_ROLE_AGENT
	cases := []struct {
		name string
		log  []*cloudeventsv1.CloudEvent
		// want is what the one finding holds, or empty for no finding.
		want string
	}{
		{
			"a log judged this way",
			readCase(t, filepath.Join(goldenDir, "arbitration", "plan-review-ruled-for")),
			"",
		},
		{
			"a judge's result with no evidence check",
			logOf(t, requestedRun(t, gate, review), result(nil), ruled),
			run,
		},
		{
			"a verdict with no proof",
			logOf(t, requestedRun(t, gate, audit), result(&eventsv1alpha1.InvocationResult_EvidenceCheck{}), ruled),
			run,
		},
		{
			"a verdict that did not count",
			logOf(t, requestedRun(t, gate, review), result(&eventsv1alpha1.InvocationResult_EvidenceCheck{Problems: []string{misquoted}}), ruled),
			"",
		},
		{
			"no arbitration",
			logOf(t, requestedRun(t, gate, review), proved),
			"no dispute or request was settled by arbitration",
		},
		{
			"not a judge",
			logOf(t, requestedRun(t, agent, "pumi.workflow.v1alpha1.ImplementationOutput"), result(nil), ruled),
			"",
		},
		// A judge by its output message alone, and one by its role alone
		// (JRL-001).
		{
			"a second opinion in the agent role",
			logOf(t, requestedRun(t, agent, "pumi.workflow.v1alpha1.SecondOpinion"), result(nil), ruled),
			run,
		},
		{
			"a compare run in the gate role",
			logOf(t, requestedRun(t, gate, "pumi.workflow.v1alpha1.AnswerComparison"), result(nil), ruled),
			run,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := judgedThisWay(casePlan, c.log)
			switch {
			case c.want == "" && len(got) != 0:
				t.Errorf("the check reports %q, want nothing", got)
			case c.want != "" && (len(got) != 1 || !strings.Contains(got[0], c.want)):
				t.Errorf("the check reports %q, want one finding that holds %q", got, c.want)
			}
		})
	}
}
