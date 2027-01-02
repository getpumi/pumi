// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"

	"form31.dev/form31/api/events"
	eventsv1alpha1 "form31.dev/form31/api/gen/form31/events/v1alpha1"
	harnessv1alpha1 "form31.dev/form31/api/gen/form31/harness/v1alpha1"
	runnerv1alpha1 "form31.dev/form31/api/gen/form31/runner/v1alpha1"
	cloudeventsv1 "form31.dev/form31/api/gen/io/cloudevents/v1"
	"form31.dev/form31/internal/controlplane/embeddedlog"
	"form31.dev/form31/internal/shared"
)

// The variables of the shown run of one of Form 31's own changes: a clone of
// form31/form31 that ran it, and the plan of the clone's log.
const (
	envOwnClone = "FORM31_SHOWN_OWN_CLONE"
	envOwnPlan  = "FORM31_SHOWN_OWN_PLAN"
)

// judgesRun reports whether the run of the invocation document doc is a judge's:
// an agent run in the gate role, or a run with the output message of a judge,
// one of shared.JudgeOutputs, whose evidence the runner checks (JRL-001). A
// check in the gate role, such as the spec check, is not one. JRL-001 also
// makes a judge of an agent run in the agent role in a state with a gate,
// which the invocation document does not show; Form 31's own full workflow has
// no such state.
func judgesRun(doc *runnerv1alpha1.Invocation) bool {
	return (doc.GetComponent().GetKind() == harnessv1alpha1.Component_KIND_AGENT_RUN && doc.GetRole() == harnessv1alpha1.Role_ROLE_GATE) ||
		slices.Contains(shared.JudgeOutputs, doc.GetOutputMessage())
}

// asksForCommands reports whether the output of the run doc lists command
// requests, which makes it a request and not a verdict, so that the runner
// checks no evidence in it (decision 0357, asksForCommands in internal/runner).
// An output of a message that the registry does not know, or that does not
// parse, is not one.
func asksForCommands(doc *runnerv1alpha1.Invocation, output string) bool {
	mt, err := protoregistry.GlobalTypes.FindMessageByName(protoreflect.FullName(doc.GetOutputMessage()))
	if err != nil {
		return false
	}
	m := mt.New()
	if protojson.Unmarshal([]byte(output), m.Interface()) != nil {
		return false
	}
	fd := m.Descriptor().Fields().ByName("command_requests")
	return fd != nil && m.Get(fd).List().Len() > 0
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
// verdict (EVD-004), so it is not reported, and neither is an output that asks
// for commands, which is a request (decision 0357). The quotes that the check
// counts include those of the handoff document (decision 0455).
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
			if j.result.GetOutput() != "" && !asksForCommands(j.doc, j.result.GetOutput()) {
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

// TestShownOwnRunIsJudgedThisWay reads the log of a run of one of Form 31's own
// changes with .form31/form31.txtpb: the check of OJD-003 reports nothing on it, and
// the plan reached awaiting approval, done, which ended Form 31's own runs before
// they went on to the merge (decision 0507), or a state after merge approval.
// It shows each judge's result with the counts of its quotes and commands, and
// each ruling. A person makes the run, which needs the real models, so it is
// skipped unless the variables name the clone and the plan (own-judging
// OJD-004).
//
// Verifies: OJD-004
func TestShownOwnRunIsJudgedThisWay(t *testing.T) {
	t.Parallel()
	clone, plan := os.Getenv(envOwnClone), os.Getenv(envOwnPlan)
	if clone == "" || plan == "" {
		t.Skipf("%s and %s are not set; a person makes the shown run of one of Form 31's own changes", envOwnClone, envOwnPlan)
	}
	evs := readLog(t, shownRun{Repository: clone})
	for _, finding := range judgedThisWay(plan, evs) {
		t.Error(finding)
	}
	state := lastStateOf(t, evs, plan)
	if !slices.Contains([]string{"awaiting-approval", "done", "ready-to-merge", "merging", "merged"}, state) {
		t.Errorf("the plan %s is in the state %q, want awaiting-approval, done or a state after merge approval", plan, state)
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
// result of a judge's run that cites no proof that Form 31 checked, and a log with
// no arbitration (own-judging OJD-003, decisions 0423 to 0425).
//
// Verifies: OJD-003
func TestTheLogCheckOfJudgingThisWay(t *testing.T) {
	t.Parallel()
	const (
		review = "form31.workflow.v1alpha1.PlanReviewOutput"
		audit  = "form31.events.v1alpha1.VerdictRecorded"
		run    = judgedInvocation
	)
	ruled := &eventsv1alpha1.ArbitrationRuled{Plan: casePlan, Matter: "planReview", ForWork: true}
	result := func(check *eventsv1alpha1.InvocationResult_EvidenceCheck) *eventsv1alpha1.InvocationResult {
		return &eventsv1alpha1.InvocationResult{Invocation: run, Output: `{}`, EvidenceCheck: check}
	}
	proved := result(&eventsv1alpha1.InvocationResult_EvidenceCheck{Quotes: 1})
	gate, agent := harnessv1alpha1.Role_ROLE_GATE, harnessv1alpha1.Role_ROLE_AGENT
	elsewhere := requestedRun(t, gate, review)
	elsewhere.Plan = "plan-b"
	unparsed := logOf(t, ruled)
	unparsed[0].Type = events.TypeInvocationRequested
	asks := &eventsv1alpha1.InvocationResult{Invocation: run, Output: `{"commandRequests":[{"command":"make generate","reason":"r"}]}`}
	type logCase struct {
		name string
		log  []*cloudeventsv1.CloudEvent
		// want is what the one finding holds, or empty for no finding.
		want string
	}
	cases := []logCase{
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
			logOf(t, requestedRun(t, agent, "form31.workflow.v1alpha1.ImplementationOutput"), result(nil), ruled),
			"",
		},
		// A judge by its output message alone, and one by its role alone
		// (JRL-001).
		{
			"a second opinion in the agent role",
			logOf(t, requestedRun(t, agent, "form31.workflow.v1alpha1.SecondOpinion"), result(nil), ruled),
			run,
		},
		{
			"a compare run in the gate role",
			logOf(t, requestedRun(t, gate, "form31.workflow.v1alpha1.AnswerComparison"), result(nil), ruled),
			run,
		},
		{
			"an agent run in the gate role with another output message",
			logOf(t, requestedRun(t, gate, "form31.workflow.v1alpha1.CheckingOutput"), result(nil), ruled),
			run,
		},
		{
			"a verdict proved by a command alone",
			logOf(t, requestedRun(t, gate, audit), result(&eventsv1alpha1.InvocationResult_EvidenceCheck{Commands: 1}), ruled),
			"",
		},
		{
			"a judge's run with no output",
			logOf(t, requestedRun(t, gate, review), &eventsv1alpha1.InvocationResult{Invocation: run}, ruled),
			"",
		},
		// A judge's output that asks for commands is a request, not a
		// verdict, so the runner checks no evidence in it (decision 0357).
		{
			"a judge's request for a command",
			logOf(t, requestedRun(t, gate, review), asks, ruled),
			"",
		},
		{
			"a judge and a ruling of another plan",
			logOf(t, elsewhere, result(nil), &eventsv1alpha1.ArbitrationRuled{Plan: "plan-b", Matter: "planReview", ForWork: true}),
			"no dispute or request was settled by arbitration",
		},
		{
			"an event that does not parse",
			unparsed,
			"does not parse",
		},
	}
	// Each output message of a judge makes a judge in the agent role too
	// (JRL-001).
	for _, message := range []string{review, "form31.workflow.v1alpha1.RefinementCheckOutput", "form31.workflow.v1alpha1.SecondOpinion", audit} {
		cases = append(cases, logCase{"a " + message + " in the agent role", logOf(t, requestedRun(t, agent, message), result(nil), ruled), run})
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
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
