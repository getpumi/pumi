// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Pumi Authors

package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"getpumi.dev/pumi/api/events"
	controlplanev1alpha1 "getpumi.dev/pumi/api/gen/pumi/controlplane/v1alpha1"
	eventsv1alpha1 "getpumi.dev/pumi/api/gen/pumi/events/v1alpha1"
	harnessv1alpha1 "getpumi.dev/pumi/api/gen/pumi/harness/v1alpha1"
	runnerv1alpha1 "getpumi.dev/pumi/api/gen/pumi/runner/v1alpha1"
	workflowv1alpha1 "getpumi.dev/pumi/api/gen/pumi/workflow/v1alpha1"
)

// refinementWorkflow is the part of the refinement workflow that pumi
// status and pumi confirm read: the state of the confirmation gate.
var refinementWorkflow = &workflowv1alpha1.Workflow{
	Initial: "check",
	States: []*workflowv1alpha1.State{
		{Name: "check", Gate: "refinementCheck"},
		{Name: "refining"},
		{Name: "confirming", Gate: "confirmation"},
		{Name: "refined"},
	},
}

// confirmHandoff is the handoff document of the refinement plan refine-e of
// the tests of pumi confirm: two sub-narratives, the second with an
// intended difference.
func confirmHandoff() *eventsv1alpha1.PlanAdded_Handoff {
	return &eventsv1alpha1.PlanAdded_Handoff{
		Document: "# E\n", EpicNarrative: "A person confirms\nthe order.", Background: "Grooming happens outside Pumi.",
		SubNarratives: []*eventsv1alpha1.PlanAdded_SubNarrative{
			{Title: "Start plans", Narrative: "Plans start\nat once.", DoneWhen: "A plan starts."},
			{Title: "Order plans", Narrative: "Plans run in order.", DoneWhen: "The order is kept.", IntendedDifference: "Order is loose."},
		},
		HandedOverOn: "2026-11-30",
	}
}

// proposed is one plan of a RefiningOutput, as protojson writes it.
type proposed struct {
	Plan      string   `json:"plan"`
	Title     string   `json:"title"`
	DependsOn []string `json:"dependsOn,omitempty"`
	Reason    string   `json:"reason"`
}

// defaultProposal is the proposal of the tests: order-plans depends on
// start-plans.
func defaultProposal() []proposed {
	return []proposed{
		{Plan: "start-plans", Title: "Start plans", Reason: "It comes first."},
		{Plan: "order-plans", Title: "Order plans", DependsOn: []string{"start-plans"}, Reason: "It needs started plans."},
	}
}

// proposalOf returns the proposal.md of a change written for the
// sub-narrative with narrative and intended, with the agreement line line.
func proposalOf(narrative, intended, line string) string {
	return proposalWith(narrative, intended, line,
		"Plans need their purpose written down so that the spec gate passes them.", "- The plan is written.")
}

// proposalWith is proposalOf followed by a ## Why section that holds why,
// unless why is "-", and a ## What Changes section that holds changes, unless
// changes is "-". An empty string writes the heading with nothing under it.
func proposalWith(narrative, intended, line, why, changes string) string {
	text := "# change\n\n## Narrative\n\n" + narrative + "\n\n" + line + "\n\n## Epic narrative\n\nA person confirms the order.\n"
	if intended != "" {
		text += "\n## Intended difference\n\nIntended difference: " + intended + "\n"
	}
	if why != "-" {
		text += "\n## Why\n\n" + why + "\n"
	}
	if changes != "-" {
		text += "\n## What Changes\n\n" + changes + "\n"
	}
	return text
}

// writtenTree returns the files of the result tree of the writing: the
// changes of both plans, each with its parts.
func writtenTree() map[string]string {
	line := "Agreed by person@example.com on 2026-11-30."
	return map[string]string{
		"openspec/changes/start-plans/proposal.md": proposalOf("Plans start at\nonce.", "", line),
		"openspec/changes/start-plans/design.md":   "## Background\n\nGrooming happens outside Pumi.\n\n## Done when\n\nA plan starts.\n",
		"openspec/changes/order-plans/proposal.md": proposalOf("Plans run in order.", "Order is loose.", line),
		"openspec/changes/order-plans/design.md":   "## Background\n\nGrooming happens outside Pumi.\n\n## Done when\n\nThe order is kept.\n",
	}
}

// confirmLog returns a log in which the refinement plan refine-e, handed
// over by person@example.com, wrote its changes in the invocation refine-e/2
// on the input tree tree-1, whose result tree is tree-2, and is in state.
func confirmLog(t *testing.T, state string, plans []proposed) *fakeLog {
	t.Helper()
	f := &fakeLog{t: t}
	person := events.Attributes{Source: "/person/person@example.com", Subject: "refine-e", Tenant: "local"}
	kernel := func(subject string) events.Attributes {
		a := f.next()
		a.Source, a.Subject = "/kernel", subject
		return a
	}
	person.ID = "add-refine-e"
	f.add(events.New(&eventsv1alpha1.PlanAdded{Plan: "refine-e", Track: "e", Handoff: confirmHandoff()}, person))
	f.add(events.New(&eventsv1alpha1.PlanAdded{Plan: "other", Track: "o"}, events.Attributes{
		ID: "add-other", Source: "/person/person@example.com", Subject: "other", Tenant: "local",
	}))
	f.add(events.New(&eventsv1alpha1.TransitionFired{Plan: "refine-e", FromState: "check", ToState: "refining", Trigger: "result"}, kernel("refine-e")))
	req, err := events.InvocationRequested("refine-e", &runnerv1alpha1.Invocation{
		Invocation: "refine-e/2", IdempotencyKey: "refine-e/2", Role: harnessv1alpha1.Role_ROLE_AGENT,
		Component:     &harnessv1alpha1.Component{Kind: harnessv1alpha1.Component_KIND_AGENT_RUN},
		Input:         &harnessv1alpha1.Input{Tree: "tree-1", BaseTree: "tree-0"},
		OutputMessage: "pumi.workflow.v1alpha1.RefiningOutput",
	})
	if err != nil {
		t.Fatal(err)
	}
	f.add(events.New(req, kernel("refine-e/2")))
	out, err := json.Marshal(map[string]any{"plans": plans, "reason": "Starting comes before order."})
	if err != nil {
		t.Fatal(err)
	}
	f.add(events.New(&eventsv1alpha1.InvocationResult{Invocation: "refine-e/2", Output: string(out), Tree: "tree-2"}, kernel("refine-e/2")))
	f.add(events.New(&eventsv1alpha1.InvocationFinished{Invocation: "refine-e/2", Outcome: eventsv1alpha1.InvocationFinished_OUTCOME_SUCCEEDED}, kernel("refine-e/2")))
	if state != "refining" {
		f.add(events.New(&eventsv1alpha1.TransitionFired{Plan: "refine-e", FromState: "refining", ToState: state, Trigger: "result"}, kernel("refine-e")))
	}
	return f
}

// confirmRun runs pumi confirm with args on log, whose result tree tree-2
// holds files, and returns its output and error.
func confirmRun(t *testing.T, log *fakeLog, files map[string]string, args ...string) (string, error) {
	t.Helper()
	return confirmRunAs(t, log, files, nil, args...)
}

// confirmRunAs is confirmRun with the git user that the wiring reads for
// --signoff.
func confirmRunAs(t *testing.T, log *fakeLog, files map[string]string, gitUser func(context.Context) (string, string, error), args ...string) (string, error) {
	t.Helper()
	var out, stderr bytes.Buffer
	err := Main(t.Context(), append([]string{"confirm"}, args...), Env{
		Stdout: &out, Stderr: &stderr, GitUser: gitUser,
		Connect: func(context.Context, string) (*Session, error) {
			return &Session{
				Client: log, View: fakeView{workflow: approvalWorkflow, refinement: refinementWorkflow},
				Person: "person@example.com", Close: func() error { return nil },
			}, nil
		},
		ReadFile: func(_ context.Context, tree, path string) ([]byte, bool, error) {
			if tree != "tree-2" {
				t.Errorf("pumi confirm read %s of the tree %s, want the result tree tree-2", path, tree)
			}
			text, ok := files[path]
			return []byte(text), ok, nil
		},
		ChangeTree: func(_ context.Context, tree, folder string) (string, bool, error) {
			if tree != "tree-2" {
				t.Errorf("pumi confirm took the change folder %s of the tree %s, want the result tree tree-2", folder, tree)
			}
			for path := range files {
				if strings.HasPrefix(path, folder+"/") {
					return "change-of-" + folder, true, nil
				}
			}
			return "", false, nil
		},
	})
	if err != nil {
		return out.String(), err
	}
	return out.String(), nil
}

// appended returns the data of the events of log's only append, and the
// append.
func appended(t *testing.T, log *fakeLog) ([]any, *controlplanev1alpha1.AppendRequest) {
	t.Helper()
	if len(log.appends) != 1 {
		t.Fatalf("pumi confirm made %d appends, want one", len(log.appends))
	}
	var out []any
	for _, e := range log.appends[0].GetEvents() {
		data, err := events.Data(e.GetType())
		if err != nil {
			t.Fatal(err)
		}
		if err := e.GetProtoData().UnmarshalTo(data); err != nil {
			t.Fatal(err)
		}
		out = append(out, data)
	}
	return out, log.appends[0]
}

// planAddedAt returns the data of the event i of an append, which is a
// plan.added.
func planAddedAt(t *testing.T, data []any, i int) *eventsv1alpha1.PlanAdded {
	t.Helper()
	a, ok := data[i].(*eventsv1alpha1.PlanAdded)
	if !ok {
		t.Fatalf("event %d of the append is %v, want a plan.added", i+1, data[i])
	}
	return a
}

// Verifies: PLN-002, PLN-003, PLN-005
func TestConfirmAddsTheProposedPlansWithTheApprovalInOneAppend(t *testing.T) {
	log := confirmLog(t, "confirming", defaultProposal())
	out, err := confirmRun(t, log, writtenTree(), "refine-e")
	if err != nil {
		t.Fatalf("pumi confirm: %v", err)
	}
	data, req := appended(t, log)
	if len(data) != 3 {
		t.Fatalf("pumi confirm appended %d events, want the approval and two plans", len(data))
	}
	approval, ok := data[0].(*eventsv1alpha1.ApprovalRecorded)
	if !ok || approval.GetPerson() != "person@example.com" || approval.GetTree() != "tree-1" ||
		approval.GetAnswer() != eventsv1alpha1.ApprovalRecorded_ANSWER_APPROVED {
		t.Errorf("the first event is %v, want the person's approval of tree-1, the input tree of the writing", data[0])
	}
	if s := req.GetEvents()[0].GetAttributes()["subject"].GetCeString(); s != "refine-e" {
		t.Errorf("the approval's subject is %q, want the refinement plan", s)
	}
	for i, want := range []*eventsv1alpha1.PlanAdded{
		{Plan: "start-plans", Track: "e", ChangeTree: "change-of-openspec/changes/start-plans"},
		{Plan: "order-plans", Track: "e", DependsOn: []string{"start-plans"}, ChangeTree: "change-of-openspec/changes/order-plans"},
	} {
		got, ok := data[i+1].(*eventsv1alpha1.PlanAdded)
		if !ok || got.GetPlan() != want.GetPlan() || got.GetTrack() != want.GetTrack() ||
			!slices.Equal(got.GetDependsOn(), want.GetDependsOn()) || got.GetChangeTree() != want.GetChangeTree() || got.GetHandoff() != nil {
			t.Errorf("event %d is %v, want %v", i+2, data[i+1], want)
		}
	}
	// The append holds only while the refinement plan is where pumi confirm
	// read it.
	if c := req.GetConditions(); len(c) != 1 || c[0].GetSubject() != "refine-e" || c[0].GetVersion() != log.versionOf("refine-e") {
		t.Errorf("the conditions are %v, want refine-e at its version %d", c, log.versionOf("refine-e"))
	}
	for _, want := range []string{"refine-e", "start-plans", "order-plans"} {
		if !strings.Contains(out, want) {
			t.Errorf("pumi confirm wrote %q, want it to name %s", out, want)
		}
	}
}

// Verifies: PLN-002
func TestConfirmAddsThePlansInThePersonsOrder(t *testing.T) {
	// The person removes the dependency, so the plans are added with none,
	// in the proposal's order.
	log := confirmLog(t, "confirming", defaultProposal())
	if _, err := confirmRun(t, log, writtenTree(), "--depends-on", "order-plans=", "refine-e"); err != nil {
		t.Fatalf("pumi confirm: %v", err)
	}
	data, _ := appended(t, log)
	for i, name := range []string{"start-plans", "order-plans"} {
		got := planAddedAt(t, data, i+1)
		if got.GetPlan() != name || len(got.GetDependsOn()) != 0 {
			t.Errorf("event %d adds %s depending on %q, want %s with no dependency", i+2, got.GetPlan(), got.GetDependsOn(), name)
		}
	}
	// The person makes start-plans depend on order-plans: order-plans is
	// added first, in dependency order.
	log = confirmLog(t, "confirming", defaultProposal())
	if _, err := confirmRun(t, log, writtenTree(), "--depends-on", "order-plans=", "--depends-on", "start-plans=order-plans", "refine-e"); err != nil {
		t.Fatalf("pumi confirm: %v", err)
	}
	data, _ = appended(t, log)
	if first, second := planAddedAt(t, data, 1), planAddedAt(t, data, 2); first.GetPlan() != "order-plans" ||
		second.GetPlan() != "start-plans" || !slices.Equal(second.GetDependsOn(), []string{"order-plans"}) {
		t.Errorf("the plans are added as %v, then %v; want order-plans, then start-plans depending on it", first, second)
	}
}

// Verifies: PLN-007, PLN-010, PLN-011, PLN-012
func TestConfirmRefusesAndAppendsNothing(t *testing.T) {
	without := func(path string) map[string]string {
		files := writtenTree()
		delete(files, path)
		return files
	}
	with := func(path, text string) map[string]string {
		files := writtenTree()
		files[path] = text
		return files
	}
	tests := []struct {
		name  string
		state string
		plans []proposed
		files map[string]string
		args  []string
		want  string
	}{
		{"a plan that is not a refinement plan", "confirming", defaultProposal(), writtenTree(), []string{"other"}, "not a refinement plan"},
		{"a plan the log does not have", "confirming", defaultProposal(), writtenTree(), []string{"nobody"}, "nobody"},
		{"a refinement plan that is still writing", "refining", defaultProposal(), writtenTree(), []string{"refine-e"}, "does not wait for confirmation"},
		{"a proposal that leaves out a sub-narrative", "confirming", defaultProposal()[:1], writtenTree(), []string{"refine-e"}, `"Order plans"`},
		{"a proposal with a title that is no sub-narrative", "confirming", append(defaultProposal(), proposed{Plan: "more", Title: "More"}), writtenTree(),
			[]string{"refine-e"}, `"More"`},
		{"a name that is not a change name", "confirming", []proposed{{Plan: "Add_Plans", Title: "Start plans"}, defaultProposal()[1]}, writtenTree(),
			[]string{"refine-e"}, "Add_Plans"},
		{"a name that the log already has", "confirming", []proposed{{Plan: "other", Title: "Start plans"}, {Plan: "order-plans", Title: "Order plans"}}, writtenTree(),
			[]string{"refine-e"}, "other"},
		{"an order with a cycle", "confirming", defaultProposal(), writtenTree(), []string{"--depends-on", "start-plans=order-plans", "refine-e"}, "cycle"},
		{"a dependency that is not a plan of the proposal", "confirming", defaultProposal(), writtenTree(), []string{"--depends-on", "order-plans=Z", "refine-e"}, "Z"},
		{"a dependency of a plan that is not in the proposal", "confirming", defaultProposal(), writtenTree(), []string{"--depends-on", "Y=start-plans", "refine-e"}, "Y"},
		{"a dependency on itself", "confirming", defaultProposal(), writtenTree(), []string{"--depends-on", "order-plans=order-plans", "refine-e"}, "order-plans"},
		{"a missing change folder", "confirming", defaultProposal(),
			without("openspec/changes/order-plans/proposal.md"), []string{"refine-e"}, "order-plans"},
		{"a missing design", "confirming", defaultProposal(), without("openspec/changes/order-plans/design.md"), []string{"refine-e"}, "order-plans"},
		{"a narrative that is not word for word", "confirming", defaultProposal(),
			with("openspec/changes/start-plans/proposal.md", proposalOf("Plans start soon.", "", "Agreed by person@example.com on 2026-11-30.")),
			[]string{"refine-e"}, "start-plans"},
		{"another agreement line", "confirming", defaultProposal(),
			with("openspec/changes/start-plans/proposal.md", proposalOf("Plans start at once.", "", "Agreed by Michael on 2026-11-29.")),
			[]string{"refine-e"}, "start-plans"},
		{"no intended difference", "confirming", defaultProposal(),
			with("openspec/changes/order-plans/proposal.md", proposalOf("Plans run in order.", "", "Agreed by person@example.com on 2026-11-30.")),
			[]string{"refine-e"}, "order-plans"},
		{"no epic narrative", "confirming", defaultProposal(),
			with("openspec/changes/start-plans/proposal.md", "## Narrative\n\nPlans start at once.\n\nAgreed by person@example.com on 2026-11-30.\n"),
			[]string{"refine-e"}, "start-plans"},
		{"no rough definition of done", "confirming", defaultProposal(),
			with("openspec/changes/start-plans/design.md", "## Background\n\nGrooming happens outside Pumi.\n"), []string{"refine-e"}, "start-plans"},
		{"no background", "confirming", defaultProposal(),
			with("openspec/changes/start-plans/design.md", "## Done when\n\nA plan starts.\n"), []string{"refine-e"}, "start-plans"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			log := confirmLog(t, tt.state, tt.plans)
			_, err := confirmRun(t, log, tt.files, tt.args...)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("pumi confirm = %v, want an error that names %q", err, tt.want)
			}
			if len(log.appends) != 0 {
				t.Errorf("pumi confirm appended %v", log.appends)
			}
		})
	}
}

// Verifies: PLN-015
func TestConfirmRefusesAChangeWithoutWhyOrWhatChanges(t *testing.T) {
	tests := []struct {
		name         string
		why, changes string
		want         []string
	}{
		{"no Why", "-", "- A change.", []string{"start-plans", "## Why"}},
		{"no What Changes", strings.Repeat("w", 60), "-", []string{"start-plans", "## What Changes"}},
		{"an empty What Changes", strings.Repeat("w", 60), " \n\t", []string{"start-plans", "## What Changes"}},
		{"an empty Why", "", "- A change.", []string{"start-plans", "## Why"}},
		{"a Why of 49 characters", strings.Repeat("w", 49), "- A change.", []string{"start-plans", "## Why"}},
		{"a Why of 25 two-byte characters", strings.Repeat("é", 25), "- A change.", []string{"start-plans", "## Why"}},
		{"a Why of 1,001 characters", strings.Repeat("w", 1001), "- A change.", []string{"start-plans", "## Why"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			files := writtenTree()
			files["openspec/changes/start-plans/proposal.md"] = proposalWith("Plans start at once.", "",
				"Agreed by person@example.com on 2026-11-30.", tt.why, tt.changes)
			log := confirmLog(t, "confirming", defaultProposal())
			_, err := confirmRun(t, log, files, "refine-e")
			if err == nil {
				t.Fatalf("pumi confirm succeeded, want an error that names %q", tt.want)
			}
			for _, w := range tt.want {
				if !strings.Contains(err.Error(), w) {
					t.Errorf("pumi confirm = %v, want an error that names %q", err, w)
				}
			}
			if len(log.appends) != 0 {
				t.Errorf("pumi confirm appended %v", log.appends)
			}
		})
	}
}

// Verifies: PLN-015, PLN-014
func TestConfirmAcceptsAWhyAtEitherBound(t *testing.T) {
	line := "Agreed by person@example.com on 2026-11-30."
	files := writtenTree()
	files["openspec/changes/start-plans/proposal.md"] = proposalWith("Plans start at\nonce.", "", line, strings.Repeat("é", 50), "- A change.")
	files["openspec/changes/order-plans/proposal.md"] = proposalWith("Plans run in order.", "Order is loose.", line,
		"\n  "+strings.Repeat("w", 1000)+"  \n", "- A change.")
	log := confirmLog(t, "confirming", defaultProposal())
	if _, err := confirmRun(t, log, files, "refine-e"); err != nil {
		t.Fatalf("pumi confirm: %v", err)
	}
	if data, _ := appended(t, log); len(data) != 3 {
		t.Errorf("pumi confirm appended %d events, want the approval and two plans", len(data))
	}
}

// Verifies: PLN-006
func TestStatusShowsTheProposalOfARefinementPlanThatWaitsForConfirmation(t *testing.T) {
	log := confirmLog(t, "confirming", defaultProposal())
	out := statusRunWith(t, log, fakeView{workflow: approvalWorkflow, refinement: refinementWorkflow})
	want := strings.Join([]string{
		"",
		"Proposed plans: refine-e (invocation refine-e/2)",
		"Reason: Starting comes before order.",
		"- start-plans: Start plans",
		"  Depends on: none",
		"  Reason: It comes first.",
		"- order-plans: Order plans",
		"  Depends on: start-plans",
		"  Reason: It needs started plans.",
		"Confirm them with: pumi confirm refine-e",
		"",
	}, "\n")
	if !strings.Contains(out, want) {
		t.Errorf("pumi status wrote\n%s\nwant it to hold\n%s", out, want)
	}
	// Before the writing reports, there is no proposal to show.
	log = confirmLog(t, "refining", defaultProposal())
	if out := statusRunWith(t, log, fakeView{workflow: approvalWorkflow, refinement: refinementWorkflow}); strings.Contains(out, "Proposed plans") {
		t.Errorf("pumi status shows a proposal for a plan that does not wait for confirmation:\n%s", out)
	}
}

// statusRunWith runs pumi status on log with the view view, and returns its
// output.
func statusRunWith(t *testing.T, log *fakeLog, view fakeView) string {
	t.Helper()
	var out, stderr bytes.Buffer
	err := Main(t.Context(), []string{"status"}, Env{
		Stdout: &out, Stderr: &stderr,
		Connect: func(context.Context, string) (*Session, error) {
			return &Session{Client: log, View: view, Person: "person@example.com", Close: func() error { return nil }}, nil
		},
	})
	if err != nil {
		t.Fatalf("pumi status: %v; %s", err, stderr.String())
	}
	return out.String()
}

// Verifies: PLN-013
func TestRefineKeepsTheUTCDateOfTheHandover(t *testing.T) {
	file := filepath.Join(t.TempDir(), "e.md")
	if err := os.WriteFile(file, []byte(complete), 0o600); err != nil {
		t.Fatal(err)
	}
	log := &fakeLog{t: t}
	var stderr bytes.Buffer
	// 23:30 in UTC-5 is the next day in UTC.
	now := time.Date(2026, 11, 29, 23, 30, 0, 0, time.FixedZone("UTC-5", -5*60*60))
	err := Main(t.Context(), []string{"refine", file}, Env{
		Stdout: &bytes.Buffer{}, Stderr: &stderr,
		Connect: func(context.Context, string) (*Session, error) {
			return &Session{Client: log, Person: "person@example.com", Close: func() error { return nil }}, nil
		},
		Now: func() time.Time { return now },
	})
	if err != nil {
		t.Fatalf("pumi refine: %v; %s", err, stderr.String())
	}
	data, _ := appended(t, log)
	if got := planAddedAt(t, data, 0).GetHandoff().GetHandedOverOn(); got != "2026-11-30" {
		t.Errorf("the day of the hand-over is %q, want the UTC date 2026-11-30", got)
	}
}
