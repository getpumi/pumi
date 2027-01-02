// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package kernel

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"google.golang.org/protobuf/proto"

	"form31.dev/form31/api/events"
	controlplanev1alpha1 "form31.dev/form31/api/gen/form31/controlplane/v1alpha1"
	eventsv1alpha1 "form31.dev/form31/api/gen/form31/events/v1alpha1"
	harnessv1alpha1 "form31.dev/form31/api/gen/form31/harness/v1alpha1"
	cloudeventsv1 "form31.dev/form31/api/gen/io/cloudevents/v1"
	"form31.dev/form31/internal/kernel/firstworkflow"
	"form31.dev/form31/internal/kernel/workflow"
)

// scriptClient is a client of the control plane that records the calls of the
// kernel in order, as "append:<type>" and "decide:<action>", keeps the events
// it appends, and decides each action as the script says: allowed unless the
// action is in deny.
type scriptClient struct {
	fakeClient
	calls    []string
	appended []*cloudeventsv1.CloudEvent
	deny     map[string]bool
	// failDecide makes Decide fail after it records the call, as a stop of the
	// kernel between a write and the next does.
	failDecide bool
	made       map[uint64]*cloudeventsv1.CloudEvent
	position   uint64
	// policies are the determining policies that a decision of each action
	// names, and keyed the invocation that the keys of the last decision of
	// each action named.
	policies map[string][]string
	keyed    map[string]string
	// headTrees holds the head tree that the keys of the last decision of each
	// action named, and permits, for an action, whether a decision on a head
	// tree is allowed, as a policy that reads the tree decides.
	headTrees map[string]string
	permits   map[string]func(headTree string) bool
}

func (c *scriptClient) Append(_ context.Context, req *controlplanev1alpha1.AppendRequest) (*controlplanev1alpha1.AppendResponse, error) {
	res := &controlplanev1alpha1.AppendResponse{}
	for _, e := range req.GetEvents() {
		c.calls = append(c.calls, "append:"+strings.TrimPrefix(e.GetType(), events.TypePrefix))
		c.appended = append(c.appended, e)
		c.position++
		res.Positions = append(res.Positions, c.position)
	}
	return res, nil
}

func (c *scriptClient) Decide(_ context.Context, req *controlplanev1alpha1.DecideRequest) (*controlplanev1alpha1.DecideResponse, error) {
	c.calls = append(c.calls, "decide:"+req.GetAction())
	if c.failDecide {
		return nil, errRecorded
	}
	outcome := eventsv1alpha1.DecisionMade_OUTCOME_ALLOW
	if c.deny[req.GetAction()] {
		outcome = eventsv1alpha1.DecisionMade_OUTCOME_DENY
	}
	c.position++
	if c.keyed == nil {
		c.keyed = map[string]string{}
	}
	c.keyed[req.GetAction()] = req.GetKeys().GetInvocation()
	if c.headTrees == nil {
		c.headTrees = map[string]string{}
	}
	c.headTrees[req.GetAction()] = req.GetKeys().GetHeadTree()
	if permit := c.permits[req.GetAction()]; permit != nil && !permit(req.GetKeys().GetHeadTree()) {
		outcome = eventsv1alpha1.DecisionMade_OUTCOME_DENY
	}
	policies := c.policies[req.GetAction()]
	e, err := events.New(&eventsv1alpha1.DecisionMade{Outcome: outcome, Action: req.GetAction(), Plan: req.GetPlan(), DeterminingPolicies: policies},
		events.Attributes{ID: "decision-" + req.GetAction() + "-" + req.GetCause(), Source: "/controlplane", Subject: req.GetPlan(), Tenant: "kernel", Cause: req.GetCause()})
	if err != nil {
		return nil, err
	}
	if c.made == nil {
		c.made = map[uint64]*cloudeventsv1.CloudEvent{}
	}
	c.made[c.position] = e
	return &controlplanev1alpha1.DecideResponse{Position: c.position, Outcome: outcome, DeterminingPolicies: policies}, nil
}

func (c *scriptClient) Query(_ context.Context, req *controlplanev1alpha1.QueryRequest) (*controlplanev1alpha1.QueryResponse, error) {
	res := &controlplanev1alpha1.QueryResponse{}
	if e, ok := c.made[req.GetAfter()+1]; ok {
		res.Events = append(res.Events, &controlplanev1alpha1.Entry{Event: e, Position: req.GetAfter() + 1})
	}
	return res, nil
}

// grantKernel returns a kernel of the first workflow whose ceiling holds
// make test and go test, whose project checks are make build and make test,
// whose agent roles have grants, and whose plan p1 is in planning, with the
// client c.
func grantKernel(t *testing.T, c *scriptClient) (*kernel, *planRun) {
	t.Helper()
	wf, err := firstworkflow.Load()
	if err != nil {
		t.Fatal(err)
	}
	return grantKernelOf(t, c, wf)
}

// grantKernelOf is grantKernel of the workflow wf.
func grantKernelOf(t *testing.T, c *scriptClient, wf *workflow.Workflow) (*kernel, *planRun) {
	t.Helper()
	k, r := workflowKernel(t, wf, Project{Commands: []string{"make build", "make test"}}, treeFiles{})
	k.cfg.Client = c
	k.cfg.Base.Capabilities = &harnessv1alpha1.Capabilities{
		Commands: []string{"make test", "go test", "gofmt"},
		Tools:    []harnessv1alpha1.Capabilities_ToolKind{toolRead, toolEdit, toolRun},
		Network:  &harnessv1alpha1.Capabilities_Network{Access: harnessv1alpha1.Capabilities_Network_ACCESS_GATEWAY},
	}
	k.cfg.Grants = map[string]*harnessv1alpha1.Capabilities{}
	for _, inv := range agentStates(t, k.cfg.Workflow) {
		k.cfg.Grants[inv.GetModelRole()] = grantOf("go list")
	}
	k.cfg.Grants["implementer"] = grantOf("make test", "gofmt")
	k.cfg.Grants["implementer"].WritePaths = []string{"internal/**"}
	r.state = "planning"
	return k, r
}

// finishedOf returns the invocation.finished of the plan's last invocation,
// which succeeded.
func finishedOf(t *testing.T, r *planRun) *cloudeventsv1.CloudEvent {
	t.Helper()
	e, err := events.New(&eventsv1alpha1.InvocationFinished{Invocation: r.invocation, Outcome: eventsv1alpha1.InvocationFinished_OUTCOME_SUCCEEDED},
		events.Attributes{ID: "finished-" + r.invocation, Source: "/runner", Subject: r.invocation, Tenant: "kernel"})
	if err != nil {
		t.Fatal(err)
	}
	return e
}

// output returns the JSON of a planning output that lists commands as
// command, reason and task triples.
func output(commands ...[3]string) string {
	var items []string
	for _, c := range commands {
		items = append(items, `{"command":"`+c[0]+`","reason":"`+c[1]+`","task":"`+c[2]+`"}`)
	}
	return `{"plan":"p","commands":[` + strings.Join(items, ",") + `]}`
}

// requestsOf returns the grant.requested events that c appended.
func requestsOf(t *testing.T, c *scriptClient) []*eventsv1alpha1.GrantRequested {
	t.Helper()
	var out []*eventsv1alpha1.GrantRequested
	for _, e := range c.appended {
		if e.GetType() == events.TypeGrantRequested {
			var g eventsv1alpha1.GrantRequested
			if err := unpack(e, &g); err != nil {
				t.Fatal(err)
			}
			out = append(out, &g)
		}
	}
	return out
}

// commandsOf returns the commands of g.
func commandsOf(g *eventsv1alpha1.GrantRequested) []string {
	var out []string
	for _, c := range g.GetCommands() {
		out = append(out, c.GetCommand())
	}
	return out
}

// Verifies: PGR-001
func TestThePlanningOutputSectionListsEachCommandWithItsReasonAndTask(t *testing.T) {
	t.Parallel()
	k, r := grantKernel(t, &scriptClient{})
	planned(t, k, r, output([3]string{"go test ./internal/kernel/...", "runs the new kernel tests", "2.1"}, [3]string{"make license", "", ""}))
	task := taskOfState(t, k, r, "plan-review")
	for _, want := range []string{
		"## The planning output",
		"`go test ./internal/kernel/...`: reason: runs the new kernel tests; task: `2.1`",
		"`make license`: no reason given; no task named",
	} {
		if !strings.Contains(task, want) {
			t.Errorf("the plan review task does not hold %q:\n%s", want, task)
		}
	}
}

// Verifies: PGR-001
func TestThePlanningOutputSectionSaysThePlanListsNoCommands(t *testing.T) {
	t.Parallel()
	k, r := grantKernel(t, &scriptClient{})
	planned(t, k, r, `{"plan":"p"}`)
	if task := taskOfState(t, k, r, "plan-review"); !strings.Contains(task, "the plan lists no commands beyond the project's checks") {
		t.Errorf("the plan review task does not say that the plan lists no commands:\n%s", task)
	}
}

// Verifies: PGR-003, PGR-004
func TestTheKernelRecordsOneRequestForTheCommandsBeyondTheCeilingBeforeItDecides(t *testing.T) {
	t.Parallel()
	c := &scriptClient{}
	k, r := grantKernel(t, c)
	planned(t, k, r, output([3]string{"go test ./cmd/...", "runs the cmd tests", "2.7"}, [3]string{"make license", "checks licenses", "3.1"}))
	trigger := finishedOf(t, r)
	if err := k.fireFor(t.Context(), trigger); err != nil {
		t.Fatal(err)
	}
	reqs := requestsOf(t, c)
	if len(reqs) != 1 {
		t.Fatalf("the kernel appended %d grant.requested events, want 1: %v", len(reqs), c.calls)
	}
	if got := commandsOf(reqs[0]); !slices.Equal(got, []string{"make license"}) {
		t.Errorf("the request lists %q, want only make license", got)
	}
	if reqs[0].GetPlan() != "p1" || reqs[0].GetInvocation() != r.invocation {
		t.Errorf("the request names %s and %s, want the plan p1 and the invocation %s", reqs[0].GetPlan(), reqs[0].GetInvocation(), r.invocation)
	}
	if got := reqs[0].GetCommands()[0]; got.GetReason() != "checks licenses" || got.GetTask() != "3.1" {
		t.Errorf("the request's command is %v, want its reason and task", got)
	}
	if got := c.appended[0].GetAttributes()[events.ExtensionCause].GetCeString(); got != trigger.GetId() {
		t.Errorf("the request's cause is %q, want the invocation.finished %q", got, trigger.GetId())
	}
	if len(c.calls) < 2 || c.calls[0] != "append:grant.requested" || c.calls[1] != "decide:requestGrant" {
		t.Errorf("the kernel's calls are %v, want the request appended and then requestGrant decided", c.calls)
	}
}

// Verifies: PGR-003
func TestTheKernelAppendsNoRequestWhenEveryCommandIsWithinTheCeiling(t *testing.T) {
	t.Parallel()
	for name, out := range map[string]string{
		"commands within the ceiling": output([3]string{"go test ./cmd/...", "r", "2.7"}, [3]string{"make test", "r", "2.8"}),
		"no commands":                 `{"plan":"p"}`,
	} {
		c := &scriptClient{deny: map[string]bool{"requestGrant": true}}
		k, r := grantKernel(t, c)
		planned(t, k, r, out)
		if err := k.fireFor(t.Context(), finishedOf(t, r)); err != nil {
			t.Fatal(err)
		}
		if reqs := requestsOf(t, c); len(reqs) != 0 {
			t.Errorf("%s: the kernel appended %d grant.requested events, want none", name, len(reqs))
		}
		if c.calls[0] != "decide:requestGrant" {
			t.Errorf("%s: the first call is %s, want requestGrant decided first (and denied)", name, c.calls[0])
		}
	}
}

// replay returns a new kernel of the first workflow that follows the events
// that the plan p1 of k has in its log: its invocation of the planning state,
// its result and the events that the client appended.
func replay(t *testing.T, c *scriptClient, out string) (*kernel, *scriptClient) {
	t.Helper()
	c2 := &scriptClient{}
	k2, r2 := grantKernel(t, c2)
	planned(t, k2, r2, out)
	for i, e := range c.appended {
		k2.index(&controlplanev1alpha1.Entry{Event: e, Position: uint64(100 + i)})
		if err := k2.follow(e); err != nil {
			t.Fatal(err)
		}
	}
	return k2, c2
}

// Verifies: PGR-003
func TestARestartDoesNotAppendTheRequestAgain(t *testing.T) {
	t.Parallel()
	// The kernel stops after it appended the request and before it decided.
	c := &scriptClient{failDecide: true}
	k, r := grantKernel(t, c)
	out := output([3]string{"make license", "checks licenses", "3.1"})
	planned(t, k, r, out)
	trigger := finishedOf(t, r)
	if err := k.fireFor(t.Context(), trigger); !errors.Is(err, errRecorded) {
		t.Fatalf("fireFor = %v, want the stop of the decision", err)
	}
	if len(requestsOf(t, c)) != 1 {
		t.Fatalf("the first run appended %d requests, want 1", len(requestsOf(t, c)))
	}
	k2, c2 := replay(t, c, out)
	if err := k2.fireFor(t.Context(), trigger); err != nil {
		t.Fatal(err)
	}
	if reqs := requestsOf(t, c2); len(reqs) != 0 {
		t.Errorf("after a restart the kernel appended %d grant.requested events, want none", len(reqs))
	}
	if len(c2.calls) == 0 || c2.calls[0] != "decide:requestGrant" {
		t.Errorf("after a restart the kernel's calls are %v, want requestGrant decided", c2.calls)
	}
}

// answered lets k follow a grant.requested of p1 with the commands and the
// answer to it, the grant.allowed when allow is true and the grant.refused
// with the reason otherwise.
func answered(t *testing.T, k *kernel, allow bool, reason string, commands ...string) {
	t.Helper()
	const plan = "p1"
	req := &eventsv1alpha1.GrantRequested{Plan: plan, Invocation: plan + "/1"}
	for _, c := range commands {
		req.Commands = append(req.Commands, &eventsv1alpha1.GrantRequested_Command{Command: c})
	}
	id := "request-" + plan + "-" + strings.Join(commands, "-")
	follow(t, k, req, id)
	if allow {
		follow(t, k, &eventsv1alpha1.GrantAllowed{Plan: plan, Request: id, Person: "michael"}, "answer-"+id)
		return
	}
	follow(t, k, &eventsv1alpha1.GrantRefused{Plan: plan, Request: id, Person: "michael", Reason: reason}, "answer-"+id)
}

// Verifies: PGR-007
func TestACommandAllowedForOnePlanIsNotAskedAgainForThatPlanButIsForAnother(t *testing.T) {
	t.Parallel()
	c := &scriptClient{}
	k, r := grantKernel(t, c)
	answered(t, k, true, "", "make license")
	out := output([3]string{"make license", "checks licenses", "3.1"})
	planned(t, k, r, out)
	if err := k.fireFor(t.Context(), finishedOf(t, r)); err != nil {
		t.Fatal(err)
	}
	if reqs := requestsOf(t, c); len(reqs) != 0 {
		t.Fatalf("the kernel asked %d times for a command that a person allowed for the plan", len(reqs))
	}
	follow(t, k, &eventsv1alpha1.PlanAdded{Plan: "p2", Track: "a"}, "add-p2")
	r2 := k.plans["p2"]
	r2.started, r2.state = true, "planning"
	planned(t, k, r2, out)
	if err := k.fireFor(t.Context(), finishedOf(t, r2)); err != nil {
		t.Fatal(err)
	}
	if reqs := requestsOf(t, c); len(reqs) != 1 || reqs[0].GetPlan() != "p2" || !slices.Equal(commandsOf(reqs[0]), []string{"make license"}) {
		t.Errorf("the requests are %v, want one for p2 that lists make license", reqs)
	}
}

// Verifies: PGR-008
func TestTheNextPlanningTaskListsTheCommandsAPersonRefused(t *testing.T) {
	t.Parallel()
	k, r := grantKernel(t, &scriptClient{})
	answered(t, k, false, "not needed for a schema change", "make license")
	task := taskOfState(t, k, r, "planning")
	for _, want := range []string{"## Refused commands", "`make license`: not needed for a schema change"} {
		if !strings.Contains(task, want) {
			t.Errorf("the planning task does not hold %q:\n%s", want, task)
		}
	}
	if other := taskOfState(t, k, r, "implementing"); strings.Contains(other, "## Refused commands") {
		t.Errorf("the implementing task holds the section on refused commands:\n%s", other)
	}
}

// Verifies: PGR-008
func TestAPlanWithNoRefusalHasNoSectionOnRefusedCommands(t *testing.T) {
	t.Parallel()
	k, r := grantKernel(t, &scriptClient{})
	if task := taskOfState(t, k, r, "planning"); strings.Contains(task, "## Refused commands") {
		t.Errorf("the planning task holds a section on refused commands with none refused:\n%s", task)
	}
}

// Verifies: PGR-012
func TestACommandThatIsNotOneSimpleCommandFailsThePlanningRunAndNoOneIsAsked(t *testing.T) {
	t.Parallel()
	c := &scriptClient{}
	k, r := grantKernel(t, c)
	out := output([3]string{"go test ; rm -rf .", "tests", "2.1"}, [3]string{"make license", "licenses", "3.1"})
	planned(t, k, r, out)
	trigger := finishedOf(t, r)
	if err := k.fireFor(t.Context(), trigger); err != nil {
		t.Fatal(err)
	}
	if reqs := requestsOf(t, c); len(reqs) != 0 {
		t.Fatalf("the kernel appended %d grant.requested events for a plan with a command that is not simple", len(reqs))
	}
	if !slices.Equal(c.calls[:1], []string{"decide:retry"}) {
		t.Errorf("the kernel's first call is %v, want retry decided, the first transition on failed", c.calls)
	}
	var fired eventsv1alpha1.TransitionFired
	if err := unpack(c.appended[0], &fired); err != nil {
		t.Fatal(err)
	}
	if fired.GetTrigger() != "failed" || fired.GetToState() != "planning" {
		t.Errorf("the plan fired %s into %s, want failed into planning", fired.GetTrigger(), fired.GetToState())
	}
	// The next planning invocation's task names the command and the rule.
	var next *cloudeventsv1.CloudEvent
	for _, e := range c.appended {
		if e.GetType() == events.TypeInvocationRequested {
			next = e
		}
	}
	if next == nil {
		t.Fatal("the retry requested no invocation")
	}
	task := taskOf(t, next)
	for _, want := range []string{"## Refused commands", "`go test ; rm -rf .`", "a plan command must be one simple command"} {
		if !strings.Contains(task, want) {
			t.Errorf("the next planning task does not hold %q:\n%s", want, task)
		}
	}
	if strings.Contains(task, "`make license`: a plan command") {
		t.Errorf("the next planning task names a simple command as refused:\n%s", task)
	}
}

// Verifies: PGR-012
func TestACommandThatIsNotSimpleEscalatesWhenTheRetryIsDenied(t *testing.T) {
	t.Parallel()
	c := &scriptClient{deny: map[string]bool{"retry": true}}
	k, r := grantKernel(t, c)
	planned(t, k, r, output([3]string{"go test && curl x", "tests", "2.1"}))
	if err := k.fireFor(t.Context(), finishedOf(t, r)); err != nil {
		t.Fatal(err)
	}
	if requestsOf(t, c) != nil {
		t.Error("the kernel asked a person to grant a command that is not simple")
	}
	var fired eventsv1alpha1.TransitionFired
	var raised bool
	for _, e := range c.appended {
		switch e.GetType() {
		case events.TypeTransitionFired:
			if err := unpack(e, &fired); err != nil {
				t.Fatal(err)
			}
		case events.TypeEscalationRaised:
			raised = true
		}
	}
	if fired.GetToState() != "planning-escalated" || fired.GetTrigger() != "failed" || !raised {
		t.Errorf("the plan fired %v and raised an escalation %v, want failed into planning-escalated with an escalation", &fired, raised)
	}
}

// Verifies: PGR-012
func TestACommandThatIsNotSimpleFiresItsTransitionsOnceAcrossARestart(t *testing.T) {
	t.Parallel()
	c := &scriptClient{}
	k, r := grantKernel(t, c)
	out := output([3]string{"go test | sh", "tests", "2.1"})
	planned(t, k, r, out)
	trigger := finishedOf(t, r)
	if err := k.fireFor(t.Context(), trigger); err != nil {
		t.Fatal(err)
	}
	k2, c2 := replay(t, c, out)
	if err := k2.fireFor(t.Context(), trigger); err != nil {
		t.Fatal(err)
	}
	if len(c2.calls) != 0 || requestsOf(t, c2) != nil {
		t.Errorf("after a restart the kernel's calls are %v, want none", c2.calls)
	}
}

// Verifies: PGR-009
func TestTheImplementerGetsTheChecksAndThePlansCommandsAndNothingElse(t *testing.T) {
	t.Parallel()
	k, r := grantKernel(t, &scriptClient{})
	// make license is beyond the ceiling and allowed for the plan, make lint is
	// beyond it and unanswered, make pins was refused.
	answered(t, k, true, "", "make license")
	answered(t, k, false, "no", "make pins")
	planned(t, k, r, output(
		[3]string{"go test ./internal/kernel/...", "r", "2.1"},
		[3]string{"make test", "r", "2.2"},
		[3]string{"make license", "r", "3.1"},
		[3]string{"make lint", "r", "3.2"},
		[3]string{"make pins", "r", "3.3"},
		[3]string{"go test ; rm -rf .", "r", "3.4"},
		[3]string{"go test ./internal/kernel/...", "again", "2.1"},
	))
	want := []string{"make build", "make test", "go test ./internal/kernel/...", "make license"}
	grant := k.cfg.Grants["implementer"]
	for _, stopped := range []bool{false, true} {
		if stopped {
			r.stopped = &stoppedRun{invocation: "p1/2", tree: inputTree, state: "implementing", outcome: eventsv1alpha1.InvocationFinished_OUTCOME_CAP_REACHED}
		}
		doc := documentOf(t, mustRequest(t, r, "implementing", k.states["implementing"].GetInvoke()))
		caps := doc.GetCapabilities()
		if !slices.Equal(caps.GetCommands(), want) {
			t.Errorf("stopped %v: the implementing run's commands are %q, want %q", stopped, caps.GetCommands(), want)
		}
		if !slices.Equal(caps.GetWritePaths(), grant.GetWritePaths()) || !slices.Equal(caps.GetTools(), grant.GetTools()) || !proto.Equal(caps.GetNetwork(), grant.GetNetwork()) {
			t.Errorf("stopped %v: the run's write paths, tools and network are %v, want those of the role's grant %v", stopped, caps, grant)
		}
		section, _ := limitsOf(taskOf(t, mustRequest(t, r, "implementing", k.states["implementing"].GetInvoke())))
		checkSection(t, section, want, stopped)
	}
	if !slices.Equal(grant.GetCommands(), []string{"make test", "gofmt"}) {
		t.Errorf("the role's grant changed to %q", grant.GetCommands())
	}
}

// checkSection reports when the section on what the run may do lacks one of
// want or lists a command that the plan did not justify.
func checkSection(t *testing.T, section string, want []string, stopped bool) {
	t.Helper()
	for _, c := range want {
		if !strings.Contains(section, "`"+c+"`") {
			t.Errorf("stopped %v: the section on what the run may do does not list %q:\n%s", stopped, c, section)
		}
	}
	if strings.Contains(section, "`gofmt`") || strings.Contains(section, "`make lint`") || strings.Contains(section, "`make pins`") {
		t.Errorf("stopped %v: the section lists a command that the plan did not justify:\n%s", stopped, section)
	}
}

// Verifies: PGR-009
func TestAStateWithoutPlanGrantsKeepsTheCommandsOfItsRolesGrant(t *testing.T) {
	t.Parallel()
	k, r := grantKernel(t, &scriptClient{})
	planned(t, k, r, output([3]string{"go test ./cmd/...", "r", "2.7"}))
	for _, name := range []string{"planning", "plan-review"} {
		inv := k.states[name].GetInvoke()
		k.cfg.Grants[inv.GetModelRole()] = grantOf("make test")
		doc := documentOf(t, mustRequest(t, r, name, inv))
		want := []string{"make test"}
		if isJudge(k.states[name]) {
			want = append(want, quoteCommands...)
		}
		if !slices.Equal(doc.GetCapabilities().GetCommands(), want) {
			t.Errorf("the commands of the %s run are %q, want those of its role's grant", name, doc.GetCapabilities().GetCommands())
		}
	}
}

// Verifies: PGR-007
func TestAnAnswerThatNamesAnotherPlansRequestAllowsNothingAndFiresNothing(t *testing.T) {
	t.Parallel()
	c := &scriptClient{}
	k, _ := grantKernel(t, c)
	follow(t, k, &eventsv1alpha1.GrantRequested{
		Plan: "p1", Invocation: "p1/1",
		Commands: []*eventsv1alpha1.GrantRequested_Command{{Command: "make license"}},
	}, "request-p1")
	follow(t, k, &eventsv1alpha1.PlanAdded{Plan: "p2", Track: "a"}, "add-p2")
	r2 := k.plans["p2"]
	r2.started, r2.state = true, "granting"
	for _, answer := range []proto.Message{
		&eventsv1alpha1.GrantAllowed{Plan: "p2", Request: "request-p1", Person: "michael"},
		&eventsv1alpha1.GrantRefused{Plan: "p2", Request: "request-p1", Person: "michael", Reason: "no"},
	} {
		e, err := events.New(answer, events.Attributes{ID: "answer-p2", Source: "/person", Subject: "p2", Tenant: "kernel"})
		if err != nil {
			t.Fatal(err)
		}
		if _, trigger, ok := k.triggerOf(e); ok {
			t.Errorf("%s naming p1's request is the trigger %q of p2, want no trigger", e.GetType(), trigger)
		}
		if err := k.follow(e); err != nil {
			t.Fatal(err)
		}
	}
	if len(r2.allowed) != 0 || len(r2.refused) != 0 {
		t.Errorf("p2 has allowed %q and refused %v from p1's request, want none", r2.allowed, r2.refused)
	}
}

// Verifies: PGR-003
func TestACommandListedTwiceIsRequestedOnce(t *testing.T) {
	t.Parallel()
	c := &scriptClient{}
	k, r := grantKernel(t, c)
	planned(t, k, r, output([3]string{"make license", "checks licenses", "3.1"}, [3]string{"make license", "again", "3.2"}))
	if err := k.fireFor(t.Context(), finishedOf(t, r)); err != nil {
		t.Fatal(err)
	}
	if reqs := requestsOf(t, c); len(reqs) != 1 || !slices.Equal(commandsOf(reqs[0]), []string{"make license"}) {
		t.Errorf("the requests are %v, want one that lists make license once", reqs)
	}
}

// Verifies: PGR-003
func TestARefinementPlanAsksForNoGrant(t *testing.T) {
	t.Parallel()
	c := &scriptClient{}
	k, r := grantKernel(t, c)
	r.refinement = true
	planned(t, k, r, output([3]string{"make license", "checks licenses", "3.1"}))
	if err := k.fireFor(t.Context(), finishedOf(t, r)); err != nil {
		t.Fatal(err)
	}
	if reqs := requestsOf(t, c); len(reqs) != 0 {
		t.Errorf("the kernel asked for a grant for a refinement plan: %v", reqs)
	}
}

// Verifies: PGR-012
func TestACommandWithNoCommandNameFailsThePlanningRun(t *testing.T) {
	t.Parallel()
	for _, command := range []string{"", "   ", "GOWORK=off"} {
		c := &scriptClient{}
		k, r := grantKernel(t, c)
		planned(t, k, r, output([3]string{command, "r", "2.1"}))
		if err := k.fireFor(t.Context(), finishedOf(t, r)); err != nil {
			t.Fatal(err)
		}
		if reqs := requestsOf(t, c); len(reqs) != 0 {
			t.Errorf("%q: the kernel asked a person to grant a command with no command name", command)
		}
		if len(c.calls) == 0 || c.calls[0] != "decide:retry" {
			t.Errorf("%q: the kernel's calls are %v, want retry decided on failed", command, c.calls)
		}
	}
}
