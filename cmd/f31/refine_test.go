// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"form31.dev/form31/api/events"
	eventsv1alpha1 "form31.dev/form31/api/gen/form31/events/v1alpha1"
)

// completeEpic is a complete handoff document, with a section of its own.
const completeEpic = `# Epic 15

## Epic narrative

A groomed epic reaches Form 31 as a story.

## Background

Grooming happens outside Form 31.

## Sub-narratives

### Handing over

A person gives the epic to Form 31.

Done when: f31 refine keeps the document.

### Checking

Form 31 reads the story with fresh eyes.

Done when: a finding goes back to the people.

Intended difference: this one may differ from the epic narrative.

## Notes

Other sections are kept and ignored.
`

// writeEpic writes the handoff document text as the file name in a new
// directory and returns its path.
func writeEpic(t *testing.T, name, text string) string {
	t.Helper()
	dir := t.TempDir()
	writeFile(t, dir, name, text)
	return filepath.Join(dir, name)
}

// refineClone returns a clone whose log exists: it holds one plan of
// another track, so that a test can compare the log before and after.
func refineClone(t *testing.T) *commandClone {
	t.Helper()
	c := newCommandClone(t, "tracks", adapterSucceeds)
	c.must("add", "--config", c.config, "--track", "base", "base-plan")
	return c
}

// headOf returns the commit that HEAD names in the clone.
func headOf(t *testing.T, c *commandClone) string {
	t.Helper()
	return gitOutput(t, c.dir, exec.CommandContext(t.Context(), "git", "rev-parse", "HEAD"))
}

// Verifies: HND-002
func TestRefineRefusesADocumentThatIsMissingAPart(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name, text, reason string
	}{
		{
			"a sub-narrative with no rough definition of done",
			strings.Replace(completeEpic, "Done when: a finding goes back to the people.\n", "", 1),
			`"Checking"`,
		},
		{"a document with no background", strings.Replace(completeEpic, "## Background", "## Context", 1), "background"},
		{
			"a document with no sub-narratives",
			strings.ReplaceAll(completeEpic, "### ", ""),
			"sub-narratives",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			c := refineClone(t)
			before := len(c.log())
			file := writeEpic(t, "epic.md", tc.text)
			out, err := c.form31("refine", "--config", c.config, file)
			if err == nil {
				t.Fatalf("f31 refine accepted the document, want a refusal; it wrote\n%s", out)
			}
			if !strings.Contains(err.Error(), tc.reason) {
				t.Errorf("the refusal is %q, want it to name %s", err, tc.reason)
			}
			if after := len(c.log()); after != before {
				t.Errorf("the log has %d events after the refusal, want the %d before it", after, before)
			}
		})
	}
}

// Verifies: HND-001, HND-003
func TestRefineKeepsACompleteDocumentAndStartsATrack(t *testing.T) {
	t.Parallel()
	c := refineClone(t)
	head := headOf(t, c)
	file := writeEpic(t, "epic-15.md", completeEpic)
	c.must("refine", "--config", c.config, file)
	var added *eventsv1alpha1.PlanAdded
	for _, e := range ofType(c.log(), events.TypePlanAdded) {
		if d := dataOf(t, e, &eventsv1alpha1.PlanAdded{}); d.GetHandoff() != nil {
			added = d
			if e.GetSource() != "/person/"+testPerson {
				t.Errorf("the plan.added has the source %q, want the person's", e.GetSource())
			}
		}
	}
	if added == nil {
		t.Fatal("the log has no plan.added with a handoff document")
	}
	if added.GetPlan() != "refine-epic-15" || added.GetTrack() != "epic-15" {
		t.Errorf("the plan.added is plan %q in track %q, want refine-epic-15 in epic-15", added.GetPlan(), added.GetTrack())
	}
	h := added.GetHandoff()
	if h.GetDocument() != completeEpic {
		t.Errorf("the log keeps the document %q, want the file's text, with its extra section", h.GetDocument())
	}
	if h.GetEpicNarrative() != "A groomed epic reaches Form 31 as a story." || h.GetBackground() != "Grooming happens outside Form 31." {
		t.Errorf("the log keeps the epic narrative %q and the background %q", h.GetEpicNarrative(), h.GetBackground())
	}
	subs := h.GetSubNarratives()
	if len(subs) != 2 || subs[0].GetTitle() != "Handing over" || subs[0].GetNarrative() != "A person gives the epic to Form 31." ||
		subs[0].GetDoneWhen() != "f31 refine keeps the document." || subs[0].GetIntendedDifference() != "" ||
		subs[1].GetTitle() != "Checking" || subs[1].GetDoneWhen() != "a finding goes back to the people." ||
		subs[1].GetIntendedDifference() != "this one may differ from the epic narrative." {
		t.Errorf("the log keeps the sub-narratives %v", subs)
	}
	if got := headOf(t, c); got != head {
		t.Errorf("HEAD is %s after f31 refine, want %s: it commits nothing", got, head)
	}
}

// Verifies: HND-003
func TestRefineNamesTheTrackWithTheFlag(t *testing.T) {
	t.Parallel()
	c := refineClone(t)
	c.must("refine", "--config", c.config, "--track", "e15", writeEpic(t, "epic-15.md", completeEpic))
	rows := c.status("--config", c.config)
	if row, ok := rows["refine-e15"]; !ok || row.track != "e15" {
		t.Errorf("f31 status shows %v, want refine-e15 in the track e15", rows)
	}
}

// Verifies: HND-003
func TestRefineRefusesATrackThatHasAPlan(t *testing.T) {
	t.Parallel()
	c := refineClone(t)
	before := len(c.log())
	out, err := c.form31("refine", "--config", c.config, "--track", "base", writeEpic(t, "epic.md", completeEpic))
	if err == nil {
		t.Fatalf("f31 refine accepted a track that has a plan; it wrote\n%s", out)
	}
	if !strings.Contains(err.Error(), "base") {
		t.Errorf("the refusal is %q, want it to name the track base", err)
	}
	if after := len(c.log()); after != before {
		t.Errorf("the log has %d events after the refusal, want the %d before it", after, before)
	}
}

// Verifies: HND-004
func TestARefinementPlanWaitsAndTakesNoSlot(t *testing.T) {
	t.Parallel()
	c := newCommandClone(t, "tracks", adapterWaits)
	r := c.start()
	c.must("add", "--track", "a", "a1")
	c.waitEvent(r, events.TypeInvocationStarted)
	c.must("refine", "--track", "epic", writeEpic(t, "epic.md", completeEpic))
	// The parallelism setting is 1 and a1 runs, yet the refinement plan
	// starts its check: the kernel requests the check's invocation at once.
	// The embedded runner runs one invocation at a time, so the check waits
	// for a1's to end before it is claimed.
	c.waitRequested(r, "refine-epic/1")
	if row := c.status("--config", c.config)["refine-epic"]; row.state != "check" {
		t.Errorf("f31 status shows refine-epic in %q, want check", row.state)
	}
	if row := c.status("--config", c.config)["a1"]; row.state != "implementing" {
		t.Errorf("f31 status shows a1 in %q, want it still implementing", row.state)
	}
	c.must("cancel", "refine-epic")
	c.waitState(r, "refine-epic", "sent-back")
	if row := c.status("--config", c.config)["a1"]; row.state != "implementing" {
		t.Errorf("f31 status shows a1 in %q after the cancel of the refinement plan, want it still implementing", row.state)
	}
}

// waitRequested waits until the clone's log requests the invocation.
func (c *commandClone) waitRequested(r *running, invocation string) {
	c.t.Helper()
	deadline := time.Now().Add(commandWait)
	for {
		for _, e := range ofType(c.log(), events.TypeInvocationRequested) {
			if dataOf(c.t, e, &eventsv1alpha1.InvocationRequested{}).GetInvocation() == invocation {
				return
			}
		}
		if time.Now().After(deadline) {
			c.t.Fatalf("the log does not request %s after %s; the output of f31 run:\n%s", invocation, commandWait, r.out.String())
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// TestRefineReadsTheFile: f31 refine fails for a file that does not
// exist.
func TestRefineReadsTheFile(t *testing.T) {
	t.Parallel()
	c := refineClone(t)
	if _, err := c.form31("refine", "--config", c.config, filepath.Join(t.TempDir(), "missing.md")); err == nil || !os.IsNotExist(unwrapAll(err)) {
		t.Errorf("f31 refine of a missing file returned %v, want a not-exist error", err)
	}
}

// unwrapAll returns the innermost error of err.
func unwrapAll(err error) error {
	for {
		u, ok := err.(interface{ Unwrap() error })
		if !ok || u.Unwrap() == nil {
			return err
		}
		err = u.Unwrap()
	}
}
