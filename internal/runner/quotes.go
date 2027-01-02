// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package runner

import (
	"context"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"

	eventsv1alpha1 "form31.dev/form31/api/gen/form31/events/v1alpha1"
	harnessv1alpha1 "form31.dev/form31/api/gen/form31/harness/v1alpha1"
	workflowv1alpha1 "form31.dev/form31/api/gen/form31/workflow/v1alpha1"
	"form31.dev/form31/internal/runner/quote"
	"form31.dev/form31/internal/shared"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
)

// quoteRules returns the project's parsers, each module read from the plan's
// base commit, or with no module when the run has no base commit or the
// commit does not hold it (quote-index QIX-003). A base commit that the
// repository lacks is an error that names it, not a commit without the module.
// It reads them once a run.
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

// quoteIndexCommand is the command of form31-quote that the kernel grants every
// judge and every side (quote-index QIX-005); a run whose grant holds it gets
// form31-quote on its PATH.
const quoteIndexCommand = "form31-quote index"

// prepareQuote makes the directory of form31-quote beside the workspace work of
// a run whose grant holds form31-quote, with the project's parsers, the handoff
// document and a checkout of the judged trees, which the run cannot change, so
// that form31-quote shows what the runner resolves the quotes in. It returns
// the read paths that the harness's commands need to run it; the run's PATH
// starts with the directory (quote-index QIX-005, QIX-006). It returns nothing
// for a run not granted form31-quote, and fails when the runner has no program
// for one that is.
func (r *run) prepareQuote(ctx context.Context, work string, trees workspaceTrees) ([]string, error) {
	if !slices.Contains(r.doc.GetCapabilities().GetCommands(), quoteIndexCommand) {
		return nil, nil
	}
	if r.cfg.QuoteProgram == "" {
		return nil, fmt.Errorf("the run is granted form31-quote, and the runner has no form31-quote program")
	}
	rules, err := r.quoteRules(ctx)
	if err != nil {
		return nil, err
	}
	parent := filepath.Dir(work)
	judged := filepath.Join(parent, "quote-tree")
	if err := r.repo.checkout(ctx, trees, judged, filepath.Join(parent, "quote-tree-index")); err != nil {
		return nil, fmt.Errorf("the judged tree of form31-quote could not be checked out: %w", err)
	}
	dir := filepath.Join(parent, "quote")
	setup := quote.Setup{Program: r.cfg.QuoteProgram, Workspace: judged, Handoff: r.doc.GetHandoff().GetDocument(), Rules: rules}
	if err := quote.WriteDir(dir, setup); err != nil {
		return nil, fmt.Errorf("the directory of form31-quote: %w", err)
	}
	r.quoteDir = dir
	program := r.cfg.QuoteProgram
	if resolved, err := filepath.EvalSymlinks(program); err == nil {
		program = resolved
	}
	return []string{dir, judged, filepath.Dir(program)}, nil
}

// withQuotePath returns env with the directory of form31-quote first on its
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
	if r.cfg.parserTime != 0 {
		h.Time = r.cfg.parserTime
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
	span, err := ix.Resolve(unit, last)
	return span, parser, err
}

// fileQuote resolves a quote of a file and writes what it holds into it. A
// quote that does not resolve keeps only its path and units, so that nothing
// the judge typed reads as resolved (judging-evidence EVD-011).
func (c *evidenceCheck) fileQuote(ctx context.Context, q *harnessv1alpha1.Evidence_Quote) {
	q.Text, q.FirstLine, q.LastLine, q.Parser, q.ParserSha256, q.Blob = "", 0, 0, "", "", ""
	if q.GetPath() == quote.HandoffFlag {
		c.problem("%s: %s is not a path in the tree; a handoff quote names the handoff document", shared.QuoteWhat(q), quote.HandoffFlag)
		return
	}
	span, parser, err := c.quotes.resolve(ctx, q.GetPath(), q.GetUnit(), q.GetLastUnit())
	if err != nil {
		c.problem("%s: %v", shared.QuoteWhat(q), err)
		return
	}
	blob, err := c.run.repo.blob(ctx, c.quotes.tree, q.GetPath())
	if err != nil {
		c.problem("%s: %v", shared.QuoteWhat(q), err)
		return
	}
	q.Text, q.FirstLine, q.LastLine = span.Text, lineNumber(span.FirstLine), lineNumber(span.LastLine)
	q.Parser, q.ParserSha256, q.Blob = parser.Name, parser.SHA256(), blob
}

// handoffQuote resolves a quote of the handoff document and writes what it
// holds into it, with the part that holds its text.
func (c *evidenceCheck) handoffQuote(ctx context.Context, unit, last string) (string, harnessv1alpha1.Evidence_HandoffQuote_Part, string, quote.Parser, bool) {
	span, parser, err := c.quotes.resolve(ctx, quote.HandoffFlag, unit, last)
	if err != nil {
		c.problem("%s: %v", shared.HandoffQuoteWhat(unit, last), err)
		return "", 0, "", parser, false
	}
	for _, text := range []string{span.Text, withoutLabel(span.Text)} {
		if part, title, ok := partOf(c.run.doc.GetHandoff(), text); ok {
			return text, part, title, parser, true
		}
	}
	c.problem("%s: it is in no part of the handoff: %q", shared.HandoffQuoteWhat(unit, last), span.Text)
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
		q.Text, q.Part, q.SubNarrative, q.Parser, q.ParserSha256 = "", 0, "", "", ""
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

// citesQuotes reports whether the output msg has a quote to resolve: a quote of
// a file or of the handoff document among its evidence, or a refinement check's
// finding.
func citesQuotes(msg proto.Message, evidence []*harnessv1alpha1.Evidence) bool {
	for _, e := range evidence {
		if e.GetQuote() != nil || e.GetHandoffQuote() != nil {
			return true
		}
	}
	return len(collect[*workflowv1alpha1.RefinementCheckOutput_Quote](msg.ProtoReflect())) > 0
}

// quoteStop cancels the resolution of the quotes when the supervisor asks
// it to stop, as closing an adapter's standard input does.
type quoteStop struct{ cancel context.CancelFunc }

// Close cancels the resolution.
func (q quoteStop) Close() error {
	q.cancel()
	return nil
}

// superviseQuotes resolves the quotes of the output msg under the lease, as a
// rerun of a command runs: heartbeats renew the lease while the parsers run,
// and a cancel, an end or the wall-time limit stops them (judging-evidence
// EVD-010, requirement ELM-001). The limit is the wall time that the budget's
// seconds leave after what has passed since the adapter started; when none is
// left the resolution does not start. It returns how the resolution ended when
// it was stopped, or nil.
func (c *evidenceCheck) superviseQuotes(ctx context.Context, msg proto.Message, evidence []*harnessv1alpha1.Evidence, result *eventsv1alpha1.InvocationResult) (*execution, error) {
	left, ok := c.admit("the quotes could be resolved")
	if !ok {
		return &execution{capped: true}, nil
	}
	if citesQuotes(msg, evidence) {
		c.run.log.note("the runner resolves the quotes of the output (decision 0424)")
	}
	resolving, cancel := context.WithCancel(ctx)
	defer cancel()
	written := make(chan struct{})
	close(written)
	done := make(chan error, 1)
	go func() { done <- c.resolveQuotes(resolving, msg, evidence, result) }()
	ex := c.watch(ctx, &supervisor{stdin: quoteStop{cancel: cancel}, written: written, done: done}, left)
	if ex.stoppedInvocation() {
		return ex, nil
	}
	return nil, ex.waitErr
}
