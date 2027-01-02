// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"form31.dev/form31/api/events"
	eventsv1alpha1 "form31.dev/form31/api/gen/form31/events/v1alpha1"
	harnessv1alpha1 "form31.dev/form31/api/gen/form31/harness/v1alpha1"
)

// adapterRefines is the mode of the test adapter that serves a refinement
// plan: it passes the check, and as the writing it writes the change of
// each sub-narrative that the task gives, from the task's parts, and
// proposes the plans in the task's order, each depending on the one before.
const adapterRefines = "refines"

// writingSection is the heading of the section of the task of the writing
// that gives the agreement line (decision 0342).
const writingSection = "## The plans to write"

// refines does what the mode adapterRefines does for inv in the workspace,
// the working directory, and returns the output.
func refines(inv *harnessv1alpha1.Invocation) string {
	task := inv.GetInput().GetTask()
	if !strings.Contains(task, writingSection) {
		return `{"verdict":"VERDICT_PASS","reason":"Each piece belongs to the story.",` + epicPoints + `}`
	}
	parts := taskParts(task)
	type plan struct {
		Plan      string   `json:"plan"`
		Title     string   `json:"title"`
		DependsOn []string `json:"dependsOn,omitempty"`
		Reason    string   `json:"reason"`
	}
	var plans []plan
	for _, title := range parts.titles {
		sub := parts.subs[title]
		name := strings.ToLower(strings.Join(strings.Fields(title), "-"))
		proposal := "# " + name + "\n\n## Narrative\n\n" + sub["Its narrative:"] + "\n\n" + parts.line + "\n\n## Epic narrative\n\n" + parts.epic + "\n"
		if d := sub["Its `Intended difference:` paragraph, or none:"]; d != "none" {
			proposal += "\n## Intended difference\n\nIntended difference: " + d + "\n"
		}
		proposal += "\n## Why\n\nThe plan carries out its sub-narrative, as the epic narrative asks of it.\n" +
			"\n## What Changes\n\n- " + sub["Its rough definition of done (its `Done when:` paragraph):"] + "\n"
		design := "# " + name + "\n\n## Background\n\n" + parts.background + "\n\n## Done when\n\n" +
			sub["Its rough definition of done (its `Done when:` paragraph):"] + "\n"
		for file, text := range map[string]string{"proposal.md": proposal, "design.md": design} {
			path := filepath.Join("openspec", "changes", name, file)
			if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
				panic(err)
			}
			if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
				panic(err)
			}
		}
		p := plan{Plan: name, Title: title, Reason: "It is next."}
		if len(plans) > 0 {
			p.DependsOn = []string{plans[len(plans)-1].Plan}
		}
		plans = append(plans, p)
	}
	out, err := json.Marshal(map[string]any{"plans": plans, "reason": "In the order of the document."})
	if err != nil {
		panic(err)
	}
	return string(out)
}

// writingParts are the parts of the task of the writing that the mode
// adapterRefines reads.
type writingParts struct {
	epic, background, line string
	// titles are the sub-narratives' titles in order, and subs their
	// quoted parts by their lead-in.
	titles []string
	subs   map[string]map[string]string
}

// taskParts reads the quoted parts of the task of the writing: each quote
// follows its lead-in line, which ends with a colon, and a blank line.
func taskParts(task string) writingParts {
	p := writingParts{subs: map[string]map[string]string{}}
	lead, sub := "", ""
	quotes := map[string][]string{}
	flush := func() {
		if lead == "" || len(quotes[lead]) == 0 {
			return
		}
		text := strings.Join(quotes[lead], "\n")
		switch {
		case sub != "":
			p.subs[sub][lead] = text
		case lead == "The epic narrative:":
			p.epic = text
		case lead == "The background:":
			p.background = text
		case strings.HasPrefix(lead, "The agreement line"):
			p.line = text
		}
		quotes = map[string][]string{}
	}
	for line := range strings.SplitSeq(task, "\n") {
		switch {
		case strings.HasPrefix(line, "> ") || line == ">":
			quotes[lead] = append(quotes[lead], strings.TrimPrefix(strings.TrimPrefix(line, ">"), " "))
		case strings.HasPrefix(line, "### Sub-narrative: "):
			flush()
			lead, sub = "", strings.TrimPrefix(line, "### Sub-narrative: ")
			p.titles = append(p.titles, sub)
			p.subs[sub] = map[string]string{}
		case strings.HasPrefix(line, "## "):
			flush()
			lead, sub = "", ""
		case strings.HasSuffix(line, ":"):
			flush()
			lead = line
		}
	}
	flush()
	return p
}

// withChangeWrites lets the runs of the clone's configuration write the
// changes under openspec/changes/.
func (c *commandClone) withChangeWrites() *commandClone {
	c.t.Helper()
	b, err := os.ReadFile(c.config)
	if err != nil {
		c.t.Fatal(err)
	}
	text := strings.Replace(string(b), "capabilities { network", `capabilities { write_paths: "openspec/changes/**" network`, 1)
	text = withGrantsWritePath(c.t, text, "openspec/changes/**")
	if text == string(b) {
		c.t.Fatal("the configuration file has no capabilities to add write paths to")
	}
	writeFile(c.t, filepath.Dir(c.config), filepath.Base(c.config), text)
	return c
}

// confirmClone returns a running clone in the mode adapterRefines with the
// epic completeEpic handed over as the track epic, whose refinement plan
// waits for confirmation.
func confirmClone(t *testing.T) (*commandClone, *running) {
	t.Helper()
	c := newCommandClone(t, "tracks", adapterRefines).withChangeWrites()
	r := c.start()
	c.must("refine", "--track", "epic", writeEpic(t, "epic.md", completeEpic))
	c.waitState(r, "refine-epic", "confirming")
	return c, r
}

// requestOf returns the first invocation.requested of plan in the clone's
// log, or nil.
func (c *commandClone) requestOf(plan string) *eventsv1alpha1.InvocationRequested {
	c.t.Helper()
	for _, e := range ofType(c.log(), events.TypeInvocationRequested) {
		if req := dataOf(c.t, e, &eventsv1alpha1.InvocationRequested{}); req.GetPlan() == plan {
			return req
		}
	}
	return nil
}

// checkWriting checks that the writing of the clone's refinement plan
// refine-epic ran on the model role planner with the agreement line of the
// person in its task, and that f31 status shows its proposal.
func (c *commandClone) checkWriting() {
	c.t.Helper()
	var writing *eventsv1alpha1.InvocationRequested
	for _, e := range ofType(c.log(), events.TypeInvocationRequested) {
		if req := dataOf(c.t, e, &eventsv1alpha1.InvocationRequested{}); req.GetInvocation() == "refine-epic/2" {
			writing = req
		}
	}
	doc, err := events.Document(writing)
	if err != nil {
		c.t.Fatal(err)
	}
	line := "Agreed by " + testPerson + " on " + time.Now().UTC().Format(time.DateOnly) + "."
	if doc.GetModelRole() != "planner" || !strings.Contains(doc.GetInput().GetTask(), line) {
		c.t.Errorf("the writing runs on the model role %q with a task that does not give the agreement line %q:\n%s",
			doc.GetModelRole(), line, doc.GetInput().GetTask())
	}
	c.checkStatus(
		"Proposed plans: refine-epic (invocation refine-epic/2)",
		"- handing-over: Handing over\n  Depends on: none",
		"- checking: Checking\n  Depends on: handing-over",
		"Confirm them with: f31 confirm refine-epic",
	)
}

// checkConfirmed checks that the clone's log adds handing-over and then
// checking, which depends on it, in the track epic, each with a change
// tree that holds only its change folder, with one approval of the person
// and no merge.
func (c *commandClone) checkConfirmed() {
	c.t.Helper()
	var added []*eventsv1alpha1.PlanAdded
	for _, e := range ofType(c.log(), events.TypePlanAdded) {
		if a := dataOf(c.t, e, &eventsv1alpha1.PlanAdded{}); a.GetHandoff() == nil {
			added = append(added, a)
		}
	}
	if len(added) != 2 || added[0].GetPlan() != "handing-over" || added[1].GetPlan() != "checking" ||
		added[0].GetTrack() != "epic" || !slices.Equal(added[1].GetDependsOn(), []string{"handing-over"}) {
		c.t.Fatalf("the log adds %v, want handing-over and then checking, which depends on it, in the track epic", added)
	}
	for _, a := range added {
		want := "openspec/changes/" + a.GetPlan() + "/design.md\nopenspec/changes/" + a.GetPlan() + "/proposal.md"
		if got := filesOf(c.t, c.dir, a.GetChangeTree()); got != want {
			c.t.Errorf("the change tree of %s holds\n%s\nwant\n%s", a.GetPlan(), got, want)
		}
	}
	approvals := ofType(c.log(), events.TypeApprovalRecorded)
	if len(approvals) != 1 || dataOf(c.t, approvals[0], &eventsv1alpha1.ApprovalRecorded{}).GetPerson() != testPerson {
		c.t.Errorf("the log holds the approvals %v, want one of %s", approvals, testPerson)
	}
	if n := len(ofType(c.log(), events.TypeMergePerformed)); n != 0 {
		c.t.Errorf("the log holds %d merges, want none: a refinement plan never merges", n)
	}
}

// checkStartsWithItsChange checks that the first invocation of plan starts
// on its base tree, which is the trunk's tree with the plan's change folder,
// with the trunk's commit.
func (c *commandClone) checkStartsWithItsChange(plan string) {
	c.t.Helper()
	first, err := events.Document(c.requestOf(plan))
	if err != nil {
		c.t.Fatal(err)
	}
	trunk, err := trunkHead(c.t.Context(), plainClone(c.dir), "main")
	if err != nil {
		c.t.Fatal(err)
	}
	in := first.GetInput()
	if in.GetTree() != in.GetBaseTree() || first.GetBaseCommit() != trunk.Commit {
		c.t.Errorf("%s starts on %s with the base %s and the commit %s, want its base tree and the trunk's commit %s",
			plan, in.GetTree(), in.GetBaseTree(), first.GetBaseCommit(), trunk.Commit)
	}
	files := slices.DeleteFunc(strings.Split(filesOf(c.t, c.dir, trunk.Tree), "\n"), func(f string) bool { return f == "" })
	files = append(files, "openspec/changes/"+plan+"/design.md", "openspec/changes/"+plan+"/proposal.md")
	slices.Sort(files)
	if got, want := filesOf(c.t, c.dir, in.GetBaseTree()), strings.Join(files, "\n"); got != want {
		c.t.Errorf("the base tree of %s holds\n%s\nwant the trunk's files and its change folder\n%s", plan, got, want)
	}
	text, ok, err := readTreeFile(c.t.Context(), plainClone(c.dir), in.GetBaseTree(), "openspec/changes/"+plan+"/proposal.md")
	if err != nil || !ok || !strings.Contains(string(text), "A person gives the epic to Form 31.") {
		c.t.Errorf("the proposal of %s in its base tree is %q, %v, %v", plan, text, ok, err)
	}
	for _, want := range []string{"## Why", "## What Changes"} {
		if !strings.Contains(string(text), want) {
			c.t.Errorf("the proposal of %s in its base tree does not hold %q", plan, want)
		}
	}
}

// TestAPersonConfirmsTheWrittenPlansThroughForm31Run: the refinement plan's
// check passes, its writing writes a change for each sub-narrative and
// proposes the order, and the plan waits in confirming, which f31 status
// shows with the command that confirms it. f31 confirm refuses an order
// with a cycle and appends nothing; then it records the person's approval
// and adds both plans with their change trees, the refinement plan is
// refined, and the first plan starts from the trunk's tree with its change
// folder and the trunk's commit (decision 0345).
//
// Verifies: PLN-001, PLN-002, PLN-003, PLN-004, PLN-005, PLN-006, PLN-011, PLN-013, PLN-015, HND-004
func TestAPersonConfirmsTheWrittenPlansThroughForm31Run(t *testing.T) {
	t.Parallel()
	c, r := confirmClone(t)
	c.checkWriting()
	before := len(c.log())
	if out, err := c.form31("confirm", "--depends-on", "handing-over=checking", "refine-epic"); err == nil || !strings.Contains(err.Error(), "cycle") {
		t.Errorf("f31 confirm with a cycle = %v, want an error that names the cycle; its output:\n%s", err, out)
	}
	if n := len(c.log()); n != before {
		t.Errorf("the refused f31 confirm appended %d events", n-before)
	}
	c.must("confirm", "refine-epic")
	c.waitState(r, "refine-epic", "refined")
	c.checkConfirmed()
	c.waitRequested(r, "handing-over/1")
	c.checkStartsWithItsChange("handing-over")
}
