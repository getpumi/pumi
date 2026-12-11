// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Pumi Authors

package runner

import (
	"context"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	eventsv1alpha1 "getpumi.dev/pumi/api/gen/pumi/events/v1alpha1"
	harnessv1alpha1 "getpumi.dev/pumi/api/gen/pumi/harness/v1alpha1"
	workflowv1alpha1 "getpumi.dev/pumi/api/gen/pumi/workflow/v1alpha1"
	"getpumi.dev/pumi/internal/runner/quote"
	"getpumi.dev/pumi/internal/shared"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
)

// quotedOutput reports whether the run's output is a judge's or a side's,
// whose quotes name units (quote-index QIX-005).
func (r *run) quotedOutput() bool {
	name := r.doc.GetOutputMessage()
	return r.doc.GetComponent().GetKind() == harnessv1alpha1.Component_KIND_AGENT_RUN &&
		(slices.Contains(shared.JudgeOutputs, name) || slices.Contains(shared.ArbitrationSides, name))
}

// quoteRules returns the project's parsers, each module read from the plan's
// base commit, or with no module when the run has no base commit or the
// commit does not hold it (quote-index QIX-003). It reads them once a run.
func (r *run) quoteRules(ctx context.Context) ([]quote.Rule, error) {
	if r.rules != nil || len(r.cfg.QuoteParsers) == 0 {
		return r.rules, nil
	}
	rules := make([]quote.Rule, 0, len(r.cfg.QuoteParsers))
	for _, p := range r.cfg.QuoteParsers {
		parser := quote.Parser{Name: p.Module}
		if base := r.doc.GetBaseCommit(); base != "" {
			data, err := r.repo.file(ctx, base, p.Module)
			if err != nil {
				return nil, err
			}
			parser.Module = data
		}
		rules = append(rules, quote.Rule{Glob: p.Glob, Parser: parser})
	}
	r.rules = rules
	return rules, nil
}

// file returns the content of the file at path in the commit, or nil when
// the commit does not hold a file there. It gives git the name on standard
// input, so that its arguments stay constant.
func (r repository) file(ctx context.Context, commit, path string) ([]byte, error) {
	if !r.isObjectName(commit) {
		return nil, fmt.Errorf("%q is not the name of a commit", commit)
	}
	out, err := r.run(exec.CommandContext(ctx, "git", "cat-file", "--batch"), "", "", []byte(commit+":"+path+"\n"))
	if err != nil {
		return nil, err
	}
	header, rest, _ := strings.Cut(out, "\n")
	fields := strings.Fields(header)
	if len(fields) != 3 || fields[1] != "blob" {
		return nil, nil
	}
	size, err := strconv.Atoi(fields[2])
	if err != nil || size > len(rest) {
		return nil, fmt.Errorf("git cat-file printed %q for %s:%s", header, commit, path)
	}
	return []byte(rest[:size]), nil
}

// blob returns the git blob of the file at path in the tree, or nothing.
func (r repository) blob(ctx context.Context, tree, path string) string {
	out, err := r.run(exec.CommandContext(ctx, "git", "cat-file", "--batch-check"), "", "", []byte(tree+":"+path+"\n"))
	if err != nil {
		return ""
	}
	fields := strings.Fields(out)
	if len(fields) != 3 || fields[1] != "blob" {
		return ""
	}
	return fields[0]
}

// prepareQuote makes the directory of pumi-quote beside the workspace work of
// a judge's run, with the project's parsers and the handoff document, and
// returns its directory, which the run's PATH starts with, and the read paths
// that the harness's commands need to run it (quote-index QIX-005, QIX-006).
// It returns nothing for a run that is not a judge's, or with no program.
func (r *run) prepareQuote(ctx context.Context, work string) ([]string, error) {
	if !r.quotedOutput() || r.cfg.QuoteProgram == "" {
		return nil, nil
	}
	rules, err := r.quoteRules(ctx)
	if err != nil {
		return nil, err
	}
	dir := filepath.Join(filepath.Dir(work), "quote")
	setup := quote.Setup{Program: r.cfg.QuoteProgram, Workspace: work, Handoff: r.doc.GetHandoff().GetDocument(), Rules: rules}
	if err := quote.WriteDir(dir, setup); err != nil {
		return nil, fmt.Errorf("the directory of pumi-quote: %w", err)
	}
	r.quoteDir = dir
	program := r.cfg.QuoteProgram
	if resolved, err := filepath.EvalSymlinks(program); err == nil {
		program = resolved
	}
	return []string{dir, filepath.Dir(program)}, nil
}

// withQuotePath returns env with the directory of pumi-quote first on its
// PATH, when the run has one.
func (r *run) withQuotePath(env []string) []string {
	if r.quoteDir == "" {
		return env
	}
	path := r.quoteDir
	out := slices.DeleteFunc(slices.Clone(env), func(kv string) bool {
		if v, ok := strings.CutPrefix(kv, "PATH="); ok {
			if v != "" {
				path += string(os.PathListSeparator) + v
			}
			return true
		}
		return false
	})
	return append(out, "PATH="+path)
}

// collect returns every message of type T that m holds, in the order of its
// fields and of their lists. It skips maps: no judge's output holds one.
func collect[T proto.Message](m protoreflect.Message) []T {
	if t, ok := m.Interface().(T); ok {
		return []T{t}
	}
	var all []T
	fields := m.Descriptor().Fields()
	for i := range fields.Len() {
		fd := fields.Get(i)
		switch {
		case fd.Message() == nil || fd.IsMap() || !m.Has(fd):
		case fd.IsList():
			list := m.Get(fd).List()
			for j := range list.Len() {
				all = append(all, collect[T](list.Get(j).Message())...)
			}
		default:
			all = append(all, collect[T](m.Get(fd).Message())...)
		}
	}
	return all
}

// resolver resolves the quotes of one output in a checkout of the judged
// tree (judging-evidence EVD-010 and EVD-011).
type resolver struct {
	run     *run
	host    *quote.Host
	parsers quote.Parsers
	work    string
	tree    string
	indexes map[string]*quote.Index
	errs    map[string]error
}

// newResolver returns a resolver of the checkout work of the tree.
func (r *run) newResolver(ctx context.Context, work, tree string) (*resolver, error) {
	rules, err := r.quoteRules(ctx)
	if err != nil {
		return nil, err
	}
	h, err := quote.NewHost(ctx)
	if err != nil {
		return nil, err
	}
	return &resolver{run: r, host: h, parsers: quote.NewParsers(rules), work: work, tree: tree,
		indexes: map[string]*quote.Index{}, errs: map[string]error{}}, nil
}

// close closes the resolver's host.
func (rs *resolver) close(ctx context.Context) { _ = rs.host.Close(context.WithoutCancel(ctx)) }

// index returns the index of the file at path, or of the handoff document for
// quote.HandoffFlag, once for each.
func (rs *resolver) index(ctx context.Context, path string) (*quote.Index, quote.Parser, error) {
	var data []byte
	var parser quote.Parser
	var err error
	if path == quote.HandoffFlag {
		data, parser = []byte(rs.run.doc.GetHandoff().GetDocument()), quote.Builtin("markdown")
	} else {
		parser = rs.parsers.For(path)
		data, err = quote.ReadTreeFile(rs.work, path)
	}
	if ix, ok := rs.indexes[path]; ok {
		return ix, parser, nil
	}
	if e, ok := rs.errs[path]; ok {
		return nil, parser, e
	}
	if err == nil {
		var ix *quote.Index
		if ix, err = rs.host.Index(ctx, parser, data); err == nil {
			rs.indexes[path] = ix
			return ix, parser, nil
		}
	}
	rs.errs[path] = err
	return nil, parser, err
}

// resolve returns the span of the unit, or of the run to last, in the file at
// path, the parser that indexed it, and why it does not resolve.
func (rs *resolver) resolve(ctx context.Context, path, unit, last string) (quote.Span, quote.Parser, error) {
	ix, parser, err := rs.index(ctx, path)
	if err != nil {
		return quote.Span{}, parser, err
	}
	if unit == "" {
		return quote.Span{}, parser, fmt.Errorf("the quote names no unit")
	}
	span, err := ix.Resolve(unit, last)
	return span, parser, err
}

// fileQuote resolves a quote of a file and writes what it holds into it.
func (c *evidenceCheck) fileQuote(ctx context.Context, q *harnessv1alpha1.Evidence_Quote) {
	span, parser, err := c.quotes.resolve(ctx, q.GetPath(), q.GetUnit(), q.GetLastUnit())
	if err != nil {
		c.problem("%s: %v", shared.QuoteWhat(q), err)
		return
	}
	q.Text, q.FirstLine, q.LastLine = span.Text, lineNumber(span.FirstLine), lineNumber(span.LastLine)
	q.Parser, q.ParserSha256 = parser.Name, parser.SHA256()
	q.Blob = c.run.repo.blob(ctx, c.quotes.tree, q.GetPath())
}

// handoffQuote resolves a quote of the handoff document and writes what it
// holds into it, with the part that holds its text.
func (c *evidenceCheck) handoffQuote(ctx context.Context, unit, last string) (string, harnessv1alpha1.Evidence_HandoffQuote_Part, string, quote.Parser, bool) {
	span, parser, err := c.quotes.resolve(ctx, quote.HandoffFlag, unit, last)
	if err != nil {
		c.problem("the quote of the handoff document %s: %v", shared.QuoteUnits(unit, last), err)
		return "", 0, "", parser, false
	}
	for _, text := range []string{span.Text, withoutLabel(span.Text)} {
		if part, title, ok := partOf(c.run.doc.GetHandoff(), text); ok {
			return text, part, title, parser, true
		}
	}
	c.problem("the quote of the handoff document %s is in no part of it: %q", shared.QuoteUnits(unit, last), span.Text)
	return "", 0, "", parser, false
}

// withoutLabel returns text without a leading Done when: or Intended
// difference: label, which the handoff's parts leave out.
func withoutLabel(text string) string {
	for _, label := range []string{"Done when:", "Intended difference:"} {
		if rest, ok := strings.CutPrefix(strings.TrimSpace(text), label); ok {
			return strings.TrimSpace(rest)
		}
	}
	return text
}

// partOf returns the first part of the handoff document that holds text, and
// the title of its sub-narrative.
func partOf(handoff *eventsv1alpha1.PlanAdded_Handoff, text string) (harnessv1alpha1.Evidence_HandoffQuote_Part, string, bool) {
	type place struct {
		part  harnessv1alpha1.Evidence_HandoffQuote_Part
		title string
	}
	places := []place{{harnessv1alpha1.Evidence_HandoffQuote_PART_EPIC_NARRATIVE, ""}, {harnessv1alpha1.Evidence_HandoffQuote_PART_BACKGROUND, ""}}
	for _, s := range handoff.GetSubNarratives() {
		places = append(places, place{harnessv1alpha1.Evidence_HandoffQuote_PART_SUB_NARRATIVE, s.GetTitle()},
			place{harnessv1alpha1.Evidence_HandoffQuote_PART_DONE_WHEN, s.GetTitle()},
			place{harnessv1alpha1.Evidence_HandoffQuote_PART_INTENDED_DIFFERENCE, s.GetTitle()})
	}
	for _, p := range places {
		for _, part := range shared.HandoffParts(handoff, p.part, p.title) {
			if shared.HoldsWords(part, text) {
				return p.part, p.title, true
			}
		}
	}
	return 0, "", false
}

// findingQuotes resolves the quotes of a refinement check's findings
// (refinement-check NCK-007).
func (c *evidenceCheck) findingQuotes(ctx context.Context, quotes []*workflowv1alpha1.RefinementCheckOutput_Quote) {
	for _, q := range quotes {
		c.check.Quotes++
		text, part, title, parser, ok := c.handoffQuote(ctx, q.GetUnit(), q.GetLastUnit())
		if !ok {
			continue
		}
		q.Text, q.Part, q.SubNarrative = text, workflowv1alpha1.RefinementCheckOutput_Quote_Part(part), title
		q.Parser, q.ParserSha256 = parser.Name, parser.SHA256()
	}
}

// lineNumber returns the line n as the int32 of a quote, or the largest int32
// for a line past it, which no file that a parser indexes has.
func lineNumber(n int) int32 {
	if n < 0 || n > math.MaxInt32 {
		return math.MaxInt32
	}
	return int32(n)
}

// resolveQuotes checks the kinds of the evidence, resolves every quote of the
// output msg, of a file or of the handoff document, a refinement check's
// findings included, and writes the output with what each quote resolved to
// into the result (judging-evidence EVD-010 and EVD-011).
func (c *evidenceCheck) resolveQuotes(ctx context.Context, msg proto.Message, evidence []*harnessv1alpha1.Evidence, result *eventsv1alpha1.InvocationResult) error {
	c.kindsAndQuotes(ctx, evidence)
	c.findingQuotes(ctx, collect[*workflowv1alpha1.RefinementCheckOutput_Quote](msg.ProtoReflect()))
	resolved, err := protojson.Marshal(msg)
	if err != nil {
		return fmt.Errorf("the output with its resolved quotes could not be written: %w", err)
	}
	result.Output = string(resolved)
	return nil
}
