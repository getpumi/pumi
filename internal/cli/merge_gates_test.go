// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Pumi Authors

package cli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"getpumi.dev/pumi/api/events"
	"getpumi.dev/pumi/api/gen/pumi/controlplane/v1alpha1/controlplanev1alpha1connect"
	eventsv1alpha1 "getpumi.dev/pumi/api/gen/pumi/events/v1alpha1"
	harnessv1alpha1 "getpumi.dev/pumi/api/gen/pumi/harness/v1alpha1"
)

// The tests of the sign-off, of pumi ingest and of the sign-off that pumi
// branch passes on (merge gates MRG-002, MRG-006 and MRG-011).

// gitUserOf returns the wiring of a clone whose git user is name and email.
func gitUserOf(name, email string) func(context.Context) (string, string, error) {
	return func(context.Context) (string, string, error) { return name, email, nil }
}

// ann is the git user of the tests.
var ann = gitUserOf("Ann", "ann@example.com")

// gatesRun runs the command args on log as the person, with the git user
// that gitUser reads, and returns its output and error.
func gatesRun(t *testing.T, log controlplanev1alpha1connect.ControlPlaneServiceClient, gitUser func(context.Context) (string, string, error), args ...string) (string, error) {
	t.Helper()
	return gatesRunWith(t, log, gitUser, nil, args...)
}

// gatesRunWith is gatesRun with changeTree as the wiring's ChangeTree.
func gatesRunWith(t *testing.T, log controlplanev1alpha1connect.ControlPlaneServiceClient, gitUser func(context.Context) (string, string, error),
	changeTree func(context.Context, string, string) (string, bool, error), args ...string,
) (string, error) {
	t.Helper()
	var out, stderr bytes.Buffer
	err := Main(t.Context(), args, Env{
		Stdout: &out, Stderr: &stderr, GitUser: gitUser, ChangeTree: changeTree,
		Connect: func(context.Context, string) (*Session, error) {
			return &Session{Client: log, Person: "person@example.com", Close: func() error { return nil }}, nil
		},
	})
	return out.String() + stderr.String(), err
}

// appendedPlans returns the plan.added events that log's appends hold.
func appendedPlans(t *testing.T, log *fakeLog) []*eventsv1alpha1.PlanAdded {
	t.Helper()
	var plans []*eventsv1alpha1.PlanAdded
	for _, req := range log.appends {
		for _, e := range req.GetEvents() {
			var a eventsv1alpha1.PlanAdded
			if e.GetType() == events.TypePlanAdded && e.GetProtoData().UnmarshalTo(&a) == nil {
				plans = append(plans, &a)
			}
		}
	}
	return plans
}

// Verifies: MRG-002
func TestAddRecordsTheGitUsersSignOffOnlyWithTheFlag(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"add", "--track", "t", "--signoff", "p"}, "Ann <ann@example.com>"},
		{[]string{"add", "--track", "t", "p"}, ""},
	} {
		log := &fakeLog{t: t}
		if out, err := gatesRun(t, log, ann, tc.args...); err != nil {
			t.Fatalf("pumi %v: %v\n%s", tc.args, err, out)
		}
		plans := appendedPlans(t, log)
		if len(plans) != 1 || plans[0].GetPlan() != "p" || plans[0].GetSignedOffBy() != tc.want {
			t.Errorf("pumi %v appended %v, want the plan p with the sign-off %q", tc.args, plans, tc.want)
		}
	}
}

// addRun runs pumi add with args on log, with a ChangeTree that finds the
// folder openspec/changes/p only in the commit local-commit.
func addRun(t *testing.T, log *fakeLog, args ...string) (string, error) {
	t.Helper()
	return gatesRunWith(t, log, ann, func(_ context.Context, tree, folder string) (string, bool, error) {
		if tree == "local-commit" && folder == "openspec/changes/p" {
			return "change-of-p", true, nil
		}
		return "", false, nil
	}, append([]string{"add"}, args...)...)
}

// Verifies: PLN-016
func TestAddRecordsTheChangeOfACommit(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"--track", "t", "--change", "local-commit", "p"}, "change-of-p"},
		{[]string{"--track", "t", "p"}, ""},
	} {
		log := &fakeLog{t: t}
		if out, err := addRun(t, log, tc.args...); err != nil {
			t.Fatalf("pumi add %v: %v\n%s", tc.args, err, out)
		}
		plans := appendedPlans(t, log)
		if len(plans) != 1 || plans[0].GetPlan() != "p" || plans[0].GetChangeTree() != tc.want {
			t.Errorf("pumi add %v appended %v, want the plan p with the change tree %q", tc.args, plans, tc.want)
		}
	}
}

// Verifies: PLN-016
func TestAddRefusesACommitWithoutTheChangeFolder(t *testing.T) {
	t.Parallel()
	log := &fakeLog{t: t}
	out, err := addRun(t, log, "--track", "t", "--change", "other-commit", "p")
	if err == nil || !strings.Contains(err.Error(), "other-commit") || !strings.Contains(err.Error(), "openspec/changes/p") {
		t.Errorf("pumi add --change other-commit = %v, want an error that names the commit and the folder\n%s", err, out)
	}
	if len(log.appends) != 0 {
		t.Errorf("pumi add --change other-commit appended %v, want nothing", log.appends)
	}
}

// Verifies: MRG-002
func TestAddWithoutTheFlagDoesNotReadTheGitUser(t *testing.T) {
	t.Parallel()
	log := &fakeLog{t: t}
	readUser := func(context.Context) (string, string, error) {
		t.Error("pumi add read the git user without --signoff")
		return "", "", nil
	}
	if out, err := gatesRun(t, log, readUser, "add", "--track", "t", "p"); err != nil {
		t.Fatalf("pumi add: %v\n%s", err, out)
	}
}

// Verifies: MRG-002
func TestConfirmRecordsTheGitUsersSignOffInEachPlan(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"--signoff", "refine-e"}, "Ann <ann@example.com>"},
		{[]string{"refine-e"}, ""},
	} {
		log := confirmLog(t, "confirming", defaultProposal())
		if out, err := confirmRunAs(t, log, writtenTree(), ann, tc.args...); err != nil {
			t.Fatalf("pumi confirm %v: %v\n%s", tc.args, err, out)
		}
		plans := appendedPlans(t, log)
		if len(plans) != 2 {
			t.Fatalf("pumi confirm %v appended %d plans, want two", tc.args, len(plans))
		}
		for _, p := range plans {
			if p.GetSignedOffBy() != tc.want {
				t.Errorf("pumi confirm %v added %s with the sign-off %q, want %q", tc.args, p.GetPlan(), p.GetSignedOffBy(), tc.want)
			}
		}
	}
}

// Verifies: MRG-002
func TestASignOffIsRefusedWhenTheGitUserLacksANameOrAnEmail(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		user func(context.Context) (string, string, error)
		want string
	}{
		"no name":               {gitUserOf("", "ann@example.com"), "no name"},
		"no email":              {gitUserOf("Ann", ""), "no email"},
		"a blank name":          {gitUserOf("  ", "ann@example.com"), "no name"},
		"an angle in it":        {gitUserOf("Ann <x>", "ann@example.com"), "name"},
		"a line in it":          {gitUserOf("Ann\nSigned-off-by: Bob <b@example.com>", "ann@example.com"), "name"},
		"a blank in the email":  {gitUserOf("Ann", "ann @example.com"), "email"},
		"an angle in the email": {gitUserOf("Ann", "ann@example.com>"), "email"},
		"the read fails":        {func(context.Context) (string, string, error) { return "", "", errors.New("git is not here") }, "git is not here"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			log := &fakeLog{t: t}
			out, err := gatesRun(t, log, tc.user, "add", "--track", "t", "--signoff", "p")
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("pumi add --signoff = %v, want an error that says %q\n%s", err, tc.want, out)
			}
			if len(log.appends) != 0 {
				t.Errorf("pumi add --signoff appended %v, want nothing", log.appends)
			}
			log = confirmLog(t, "confirming", defaultProposal())
			if _, err := confirmRunAs(t, log, writtenTree(), tc.user, "--signoff", "refine-e"); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("pumi confirm --signoff = %v, want an error that says %q", err, tc.want)
			}
			if len(log.appends) != 0 {
				t.Errorf("pumi confirm --signoff appended %v, want nothing", log.appends)
			}
		})
	}
}

// Verifies: MRG-002
func TestASignOffNeedsTheWiringToReadTheGitUser(t *testing.T) {
	t.Parallel()
	log := &fakeLog{t: t}
	out, err := gatesRun(t, log, nil, "add", "--track", "t", "--signoff", "p")
	if err == nil || len(log.appends) != 0 {
		t.Errorf("pumi add --signoff with no wiring = %v and %d appends, want an error and none\n%s", err, len(log.appends), out)
	}
}

// commit is a commit name of the tests, 40 lower-case hex digits.
var commit = strings.Repeat("ab", 20)

// dcoRequest returns the invocation.requested of the DCO check inv of plan,
// with the head commit head as the input's.
func dcoRequest(t *testing.T, plan, inv, head string) *eventsv1alpha1.InvocationRequested {
	t.Helper()
	req := requested(t, plan, inv, "tree-0", "commit-0")
	doc, err := events.Document(req)
	if err != nil {
		t.Fatal(err)
	}
	doc.Component.Kind = harnessv1alpha1.Component_KIND_CHECK
	doc.Input.HeadCommit = &harnessv1alpha1.Commit{Name: head, Text: "the text of " + head}
	if req, err = events.InvocationRequested(plan, doc); err != nil {
		t.Fatal(err)
	}
	return req
}

// dcoLog returns a log in which the kernel requested the DCO check of the plan
// p with the head commit h, after an earlier request with the head commit of
// an earlier tree, and that of the plan q with another head commit. A request
// of p's agent run holds no head commit.
func dcoLog(t *testing.T, h string) *fakeLog {
	t.Helper()
	f := &fakeLog{t: t}
	f.add(events.New(&eventsv1alpha1.PlanAdded{Plan: "p", Track: "t"}, f.next()))
	f.add(events.New(&eventsv1alpha1.PlanAdded{Plan: "q", Track: "t"}, f.next()))
	f.add(events.New(requested(t, "p", "p/1", "tree-0", "commit-0"), f.next()))
	f.add(events.New(dcoRequest(t, "p", "p/2", strings.Repeat("99", 20)), f.next()))
	f.add(events.New(dcoRequest(t, "q", "q/1", strings.Repeat("cd", 20)), f.next()))
	f.add(events.New(dcoRequest(t, "p", "p/3", h), f.next()))
	return f
}

// decidedLog is dcoLog with the head commit commit.
func decidedLog(t *testing.T) *fakeLog { return dcoLog(t, commit) }

// ingested returns the check.ingested events that log's appends hold, with
// the subject of each.
func ingested(t *testing.T, log *fakeLog) ([]*eventsv1alpha1.CheckIngested, []string) {
	t.Helper()
	var data []*eventsv1alpha1.CheckIngested
	var subjects []string
	for _, req := range log.appends {
		for _, e := range req.GetEvents() {
			var c eventsv1alpha1.CheckIngested
			if e.GetType() != events.TypeCheckIngested || e.GetProtoData().UnmarshalTo(&c) != nil {
				t.Fatalf("the append holds %s, want only check.ingested", e.GetType())
			}
			if src := e.GetSource(); src != "/person/person@example.com" {
				t.Errorf("the check.ingested comes from %q, want the person", src)
			}
			data = append(data, &c)
			subjects = append(subjects, e.GetAttributes()["subject"].GetCeString())
		}
	}
	return data, subjects
}

// Verifies: MRG-006
func TestIngestAppendsTheResultOfACheckAsThePerson(t *testing.T) {
	t.Parallel()
	for arg, want := range map[string]eventsv1alpha1.CheckIngested_Result{
		"passed":  eventsv1alpha1.CheckIngested_RESULT_PASSED,
		"failed":  eventsv1alpha1.CheckIngested_RESULT_FAILED,
		"pending": eventsv1alpha1.CheckIngested_RESULT_PENDING,
	} {
		t.Run(arg, func(t *testing.T) {
			t.Parallel()
			log := decidedLog(t)
			if out, err := gatesRun(t, log, nil, "ingest", commit, "ci", arg); err != nil {
				t.Fatalf("pumi ingest %s ci %s: %v\n%s", commit, arg, err, out)
			}
			data, subjects := ingested(t, log)
			if len(data) != 1 || data[0].GetCommit() != commit || data[0].GetCheck() != "ci" || data[0].GetResult() != want {
				t.Fatalf("pumi ingest appended %v, want the check ci for %s with %v", data, commit, want)
			}
			if subjects[0] != "p" {
				t.Errorf("the check.ingested is about %q, want the plan p, whose DCO check was requested with the commit", subjects[0])
			}
		})
	}
}

// Verifies: MRG-006
func TestIngestRefusesWhatItCannotTake(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		args []string
		want string
	}{
		"a result it does not know": {[]string{commit, "ci", "green"}, "passed, failed or pending"},
		"a short commit":            {[]string{"c1", "ci", "passed"}, "lower-case hex digits"},
		"upper-case digits":         {[]string{strings.ToUpper(commit), "ci", "passed"}, "lower-case hex digits"},
		"letters that are not hex":  {[]string{strings.Repeat("g", 40), "ci", "passed"}, "lower-case hex digits"},
		"a commit of 41 digits":     {[]string{commit + "a", "ci", "passed"}, "lower-case hex digits"},
		"an empty check":            {[]string{commit, "", "passed"}, "check"},
		"a blank check":             {[]string{commit, " ", "passed"}, "check"},
		"a commit no plan has":      {[]string{strings.Repeat("ef", 20), "ci", "passed"}, "no plan"},
		"too few arguments":         {[]string{commit, "ci"}, "takes 3 arguments"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			log := decidedLog(t)
			out, err := gatesRun(t, log, nil, append([]string{"ingest"}, tc.args...)...)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("pumi ingest %v = %v, want an error that says %q\n%s", tc.args, err, tc.want, out)
			}
			if len(log.appends) != 0 {
				t.Errorf("pumi ingest %v appended %v, want nothing", tc.args, log.appends)
			}
		})
	}
}

// Verifies: MRG-006
func TestIngestTakesACommitOf64Digits(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("0f", 32)
	log := dcoLog(t, long)
	if out, err := gatesRun(t, log, nil, "ingest", long, "ci", "passed"); err != nil {
		t.Fatalf("pumi ingest: %v\n%s", err, out)
	}
	if data, _ := ingested(t, log); len(data) != 1 || data[0].GetCommit() != long {
		t.Errorf("pumi ingest appended %v, want one result for %s", data, long)
	}
}

// signedLog is the log of the plan p of the track t, signed off by Ann, whose
// one invocation succeeded with the tree tree-1 on the base commit commit-0.
func signedLog(t *testing.T) *fakeLog {
	t.Helper()
	f := &fakeLog{t: t}
	f.add(events.New(&eventsv1alpha1.PlanAdded{Plan: "p", Track: "t", SignedOffBy: "Ann <ann@example.com>"}, f.next()))
	f.add(events.New(requested(t, "p", "p/1", "tree-0", "commit-0"), f.next()))
	f.add(events.New(&eventsv1alpha1.InvocationResult{Invocation: "p/1", Tree: "tree-1"}, f.next()))
	f.add(events.New(&eventsv1alpha1.InvocationFinished{Invocation: "p/1", Outcome: eventsv1alpha1.InvocationFinished_OUTCOME_SUCCEEDED}, f.next()))
	return f
}

// Verifies: MRG-011
func TestBranchPassesThePlanItsTrackAndItsSignOffToTheWiring(t *testing.T) {
	t.Parallel()
	b, out, err := branchRun(t, signedLog(t), "p", "pumi/p")
	if err != nil {
		t.Fatalf("pumi branch p pumi/p: %v\n%s", err, out)
	}
	want := Branch{Name: "pumi/p", Plan: "p", Track: "t", SignedOffBy: "Ann <ann@example.com>", Tree: "tree-1", Parent: "commit-0", Title: "Plan p"}
	if b == nil || *b != want {
		t.Fatalf("pumi branch asked for %+v, want %+v", b, want)
	}
	for _, s := range []string{"commit-1", "pumi/p", "p/1"} {
		if !strings.Contains(out, s) {
			t.Errorf("pumi branch wrote %q, want a line that names %s", out, s)
		}
	}
}

// Verifies: MRG-011
func TestBranchPassesNoSignOffForAPlanWithNone(t *testing.T) {
	t.Parallel()
	b, out, err := branchRun(t, planLog(t, "commit-7"), "p", "pumi/p")
	if err != nil {
		t.Fatalf("pumi branch p pumi/p: %v\n%s", err, out)
	}
	if want := (Branch{Name: "pumi/p", Plan: "p", Track: "t", Tree: "tree-1", Parent: "commit-7", Title: "Plan p"}); b == nil || *b != want {
		t.Errorf("pumi branch asked for %+v, want %+v, with no sign-off", b, want)
	}
}

// planningRun adds to the log f the planning run inv of the plan p, whose
// output is output.
func planningRun(t *testing.T, f *fakeLog, inv, output string) {
	t.Helper()
	f.add(events.New(planning(t, "p", inv), f.next()))
	f.add(events.New(&eventsv1alpha1.InvocationResult{Invocation: inv, Output: output}, f.next()))
	f.add(events.New(&eventsv1alpha1.InvocationFinished{Invocation: inv, Outcome: eventsv1alpha1.InvocationFinished_OUTCOME_SUCCEEDED}, f.next()))
}

// The wiring's reader, which fakeTitle stands in for, tells which output
// gives a title; the kernel's tests show how it reads one.
//
// Verifies: MRG-011, MSG-002
func TestBranchGivesTheWiringThePlansTitle(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		outputs []string
		want    string
	}{
		"the last output that gives a title": {[]string{"Adds X", noTitle, noTitle}, "Adds X"},
		"a later title":                      {[]string{"Adds X", "Adds X\n  and Y "}, "Adds X and Y"},
		"an empty title":                     {[]string{"Adds X", ""}, "Plan p"},
		"no planning output":                 {nil, "Plan p"},
		"a trailer":                          {[]string{"Adds X", "Signed-off-by: Jane <jane@example.com>"}, "Plan p"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			log := signedLog(t)
			for i, out := range tc.outputs {
				planningRun(t, log, fmt.Sprintf("p/%d", i+2), out)
			}
			b, out, err := branchRun(t, log, "p", "pumi/p")
			if err != nil {
				t.Fatalf("pumi branch p pumi/p: %v\n%s", err, out)
			}
			if b == nil || b.Title != tc.want {
				t.Errorf("pumi branch asked for %+v, want the title %q", b, tc.want)
			}
		})
	}
}

// updateRun adds to the log f the trunk update inv of the plan p, which ended
// with outcome, whose trunk commit is commit and whose merged tree is tree.
func updateRun(t *testing.T, f *fakeLog, inv, commit, tree string, outcome eventsv1alpha1.InvocationFinished_Outcome) {
	t.Helper()
	req := planning(t, "p", inv)
	doc, err := events.Document(req)
	if err != nil {
		t.Fatal(err)
	}
	doc.Component.Kind, doc.OutputMessage = harnessv1alpha1.Component_KIND_EXTERNAL_ACTION, updateName
	if req, err = events.InvocationRequested("p", doc); err != nil {
		t.Fatal(err)
	}
	f.add(events.New(req, f.next()))
	f.add(events.New(&eventsv1alpha1.InvocationResult{Invocation: inv, Output: commit, Tree: tree}, f.next()))
	f.add(events.New(&eventsv1alpha1.InvocationFinished{Invocation: inv, Outcome: outcome}, f.next()))
}

// TestBranchTakesTheBaseOfTheLastUpdate: after a trunk update that succeeded,
// the kernel writes the plan's head commit on the update's trunk commit, and
// so does pumi branch. An update that did not succeed moves no base.
//
// Verifies: MRG-011
func TestBranchTakesTheBaseOfTheLastUpdate(t *testing.T) {
	t.Parallel()
	ok, failed := eventsv1alpha1.InvocationFinished_OUTCOME_SUCCEEDED, eventsv1alpha1.InvocationFinished_OUTCOME_FAILED
	type update struct {
		commit  string
		outcome eventsv1alpha1.InvocationFinished_Outcome
	}
	for name, tc := range map[string]struct {
		updates []update
		want    string
	}{
		"an update":                 {[]update{{"commit-2", ok}}, "commit-2"},
		"a later update":            {[]update{{"commit-2", ok}, {"commit-3", ok}}, "commit-3"},
		"an update that failed":     {[]update{{"commit-2", failed}}, "commit-0"},
		"a failure after an update": {[]update{{"commit-2", ok}, {"commit-3", failed}}, "commit-2"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			log := signedLog(t)
			for i, u := range tc.updates {
				updateRun(t, log, fmt.Sprintf("p/%d", i+2), u.commit, "tree-2", u.outcome)
			}
			b, out, err := branchRun(t, log, "p", "pumi/p")
			if err != nil {
				t.Fatalf("pumi branch p pumi/p: %v\n%s", err, out)
			}
			if b == nil || b.Parent != tc.want || !strings.Contains(out, "with the parent "+tc.want) {
				t.Errorf("pumi branch asked for %+v and wrote %q, want the parent %s", b, out, tc.want)
			}
		})
	}
}

// TestTheUsageNamesIngestAndTheSignOffFlag checks only that the usage text
// names the command and the flag, not what either does, so it verifies no
// requirement.
func TestTheUsageNamesIngestAndTheSignOffFlag(t *testing.T) {
	t.Parallel()
	var out, stderr bytes.Buffer
	_ = Main(t.Context(), nil, Env{Stdout: &out, Stderr: &stderr})
	for _, s := range []string{"ingest", "--signoff"} {
		if !strings.Contains(stderr.String(), s) {
			t.Errorf("the usage does not name %s", s)
		}
	}
}

// Verifies: MRG-001
func TestAddRefusesALineBreakInThePlanOrTrack(t *testing.T) {
	t.Parallel()
	for _, args := range [][]string{
		{"add", "--track", "t", "p\nSigned-off-by: X <x@example.com>"},
		{"add", "--track", "t", "p\rx"},
		{"add", "--track", "t\nSigned-off-by: X <x@example.com>", "p"},
		{"add", "--track", "t\rx", "p"},
	} {
		log := &fakeLog{t: t}
		out, err := gatesRun(t, log, ann, args...)
		if err == nil || !strings.Contains(err.Error(), "line break") {
			t.Errorf("pumi %q: %v\n%s, want an error that names the line break", args, err, out)
		}
		if len(log.appends) != 0 {
			t.Errorf("pumi %q appended %v, want nothing", args, log.appends)
		}
	}
}

// Verifies: PLN-016
func TestAddWithAChangeRefusesAPlanThatIsNotAChangeName(t *testing.T) {
	t.Parallel()
	// Every folder is found, so only the check of the name refuses.
	found := func(context.Context, string, string) (string, bool, error) { return "change", true, nil }
	for _, name := range []string{"p/", "a/b", "P", "p--q"} {
		log := &fakeLog{t: t}
		out, err := gatesRunWith(t, log, ann, found, "add", "--track", "t", "--change", "local-commit", name)
		if err == nil || !strings.Contains(err.Error(), "change name") {
			t.Errorf("pumi add --change local-commit %q = %v, want an error that the plan is not a change name\n%s", name, err, out)
		}
		if len(log.appends) != 0 {
			t.Errorf("pumi add --change local-commit %q appended %v, want nothing", name, log.appends)
		}
	}
}

// Verifies: PLN-016
func TestAddWithAChangeReportsTheErrorOfReadingTheClone(t *testing.T) {
	t.Parallel()
	log := &fakeLog{t: t}
	broken := func(context.Context, string, string) (string, bool, error) {
		return "", false, errors.New("git cat-file: broken")
	}
	out, err := gatesRunWith(t, log, ann, broken, "add", "--track", "t", "--change", "local-commit", "p")
	if err == nil || !strings.Contains(err.Error(), "git cat-file: broken") || len(log.appends) != 0 {
		t.Errorf("pumi add --change with a failing read = %v, appended %v, want the read's error and nothing appended\n%s", err, log.appends, out)
	}
}
