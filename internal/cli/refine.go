// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"form31.dev/form31/api/events"
	eventsv1alpha1 "form31.dev/form31/api/gen/form31/events/v1alpha1"
)

// The section headings of the handoff document (requirement HND-001).
const (
	headingEpic        = "Epic narrative"
	headingBackground  = "Background"
	headingSubNarrates = "Sub-narratives"
	doneWhen           = "Done when:"
	intendedDifference = "Intended difference:"
)

// subNarrative is one sub-narrative of a handoff document.
type subNarrative struct {
	title string
	// narrative is the text of the sub-narrative before its Done when:
	// paragraph, and done the text of that paragraph.
	narrative, done string
	// intended is the text of its Intended difference: paragraph.
	intended string
}

// handoff is what f31 refine reads of a handoff document.
type handoff struct {
	epic, background string
	subs             []subNarrative
}

// record returns the handoff document text with the parts h read from it,
// as plan.added keeps them (decision 0337).
func (h *handoff) record(text string) *eventsv1alpha1.PlanAdded_Handoff {
	r := &eventsv1alpha1.PlanAdded_Handoff{Document: text, EpicNarrative: h.epic, Background: h.background}
	for _, s := range h.subs {
		r.SubNarratives = append(r.SubNarratives, &eventsv1alpha1.PlanAdded_SubNarrative{
			Title: s.title, Narrative: s.narrative, DoneWhen: s.done, IntendedDifference: s.intended,
		})
	}
	return r
}

// parseHandoff reads the handoff document text: the sections Epic
// narrative, Background and Sub-narratives at the second heading level, and
// in the last one a sub-narrative for each third-level heading. It keeps and
// ignores other sections. A heading inside a fenced code block is text.
func parseHandoff(text string) *handoff {
	h := &handoff{}
	for _, b := range blocksOf(text) {
		switch {
		case b.section == headingEpic && b.sub == "":
			h.epic += b.body
		case b.section == headingBackground && b.sub == "":
			h.background += b.body
		case b.section == headingSubNarrates && b.sub != "":
			h.subs = append(h.subs, splitSub(b.sub, b.body))
		}
	}
	return h
}

// block is the text under one heading of a handoff document: of the
// second-level heading section, or, in the Sub-narratives section, of the
// third-level heading sub.
type block struct {
	section, sub, body string
}

// blocksOf splits text at its headings, as parseHandoff reads them.
func blocksOf(text string) []block {
	var out []block
	cur := block{}
	var lines []string
	flush := func() {
		cur.body = strings.TrimSpace(strings.Join(lines, "\n"))
		out = append(out, cur)
		lines = nil
	}
	fence := ""
	for line := range strings.SplitSeq(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		fence = fenceAfter(fence, strings.TrimSpace(line))
		if fence == "" {
			if title, ok := strings.CutPrefix(line, "## "); ok {
				flush()
				cur = block{section: strings.TrimSpace(title)}
				continue
			}
			if title, ok := strings.CutPrefix(line, "### "); ok && cur.section == headingSubNarrates {
				flush()
				cur = block{section: cur.section, sub: strings.TrimSpace(title)}
				continue
			}
		}
		lines = append(lines, line)
	}
	flush()
	return out
}

// fenceAfter returns the fence marker of the code block that the line
// leaves the document in, given the marker fence before it, or "" outside a
// code block.
func fenceAfter(fence, line string) string {
	marker := fenceOf(line)
	switch {
	case marker == "":
		return fence
	case fence == "":
		return marker
	case strings.HasPrefix(line, fence):
		return ""
	}
	return fence
}

// fenceOf returns the fence marker that the line starts with, ``` or ~~~,
// or "".
func fenceOf(line string) string {
	for _, m := range []string{"```", "~~~"} {
		if strings.HasPrefix(line, m) {
			return m
		}
	}
	return ""
}

// splitSub splits the body of a sub-narrative into its narrative, the
// paragraph that starts with Done when: and the paragraph that starts with
// Intended difference: (decisions 0323 and 0324). A labeled paragraph ends
// at a blank line or at the other label; every other line is narrative.
func splitSub(title, body string) subNarrative {
	s := subNarrative{title: title}
	var narrative, done, intended []string
	var in *[]string
	for line := range strings.SplitSeq(body, "\n") {
		trimmed := strings.TrimSpace(line)
		if rest, ok := strings.CutPrefix(trimmed, doneWhen); ok {
			in = &done
			trimmed = strings.TrimSpace(rest)
		} else if rest, ok := strings.CutPrefix(trimmed, intendedDifference); ok {
			in = &intended
			trimmed = strings.TrimSpace(rest)
		}
		switch {
		case trimmed == "" && in != nil:
			in = nil
		case in != nil:
			*in = append(*in, trimmed)
		default:
			narrative = append(narrative, line)
		}
	}
	s.narrative = strings.TrimSpace(strings.Join(narrative, "\n"))
	s.done = strings.TrimSpace(strings.Join(done, " "))
	s.intended = strings.TrimSpace(strings.Join(intended, " "))
	return s
}

// missing returns what the document lacks, each as a phrase that names the
// part, or none when the document is complete (requirements HND-001 and
// HND-002).
func (h *handoff) missing() []string {
	var out []string
	if h.epic == "" {
		out = append(out, "the epic narrative (a ## "+headingEpic+" section with text)")
	}
	if h.background == "" {
		out = append(out, "the background (a ## "+headingBackground+" section with text)")
	}
	if len(h.subs) == 0 {
		out = append(out, "the sub-narratives (a ## "+headingSubNarrates+" section with a ### <title> heading for each sub-narrative)")
	}
	for _, s := range h.subs {
		if s.title == "" {
			out = append(out, "a title for a sub-narrative")
			continue
		}
		if s.narrative == "" {
			out = append(out, fmt.Sprintf("the narrative of the sub-narrative %q", s.title))
		}
		if s.done == "" {
			out = append(out, fmt.Sprintf("the rough definition of done of the sub-narrative %q (a %q paragraph)", s.title, doneWhen))
		}
	}
	return out
}

// refineFlags are the flags of f31 refine.
type refineFlags struct {
	track string
	// now returns the time of the hand-over, or is nil for time.Now.
	now func() time.Time
}

// define defines the flags of f31 refine.
func (f *refineFlags) define(fs *flag.FlagSet) {
	fs.StringVar(&f.track, "track", "", "the new track; the file's base name without .md when empty")
}

// refine reads the handoff document that args names, refuses it with the
// reason when it is missing a part, and otherwise appends, as the person, a
// plan.added that keeps the document and adds the refinement plan of a new
// track (requirements HND-002 and HND-003, decision 0337). It commits
// nothing to the repository.
func (f *refineFlags) refine(ctx context.Context, s *Session, args []string, w io.Writer) error {
	file := args[0]
	text, err := os.ReadFile(filepath.Clean(file))
	if err != nil {
		return fmt.Errorf("cannot read the handoff document: %w", err)
	}
	h := parseHandoff(string(text))
	if gaps := h.missing(); len(gaps) > 0 {
		return fmt.Errorf("the handoff document %s is missing %s; nothing was added", file, strings.Join(gaps, "; "))
	}
	track := f.track
	if track == "" {
		track = strings.TrimSuffix(filepath.Base(file), ".md")
	}
	if strings.TrimSpace(track) == "" {
		return errors.New("the track has no name; give one with --track")
	}
	plan := "refine-" + track
	now := time.Now
	if f.now != nil {
		now = f.now
	}
	// The agreement line of each change that the refinement plan writes
	// names the UTC date of the hand-over (decision 0342).
	record := h.record(string(text))
	record.HandedOverOn = now().UTC().Format(time.DateOnly)
	e, err := events.New(&eventsv1alpha1.PlanAdded{Plan: plan, Track: track, Handoff: record}, attributes(s, plan))
	if err := appendAsPerson(ctx, s, e, err); err != nil {
		return fmt.Errorf("cannot add the refinement plan %s: %w", plan, err)
	}
	_, _ = fmt.Fprintf(w, "added the refinement plan %s to the new track %s\n", plan, track)
	return nil
}
