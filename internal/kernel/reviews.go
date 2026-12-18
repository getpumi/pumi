// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Pumi Authors

// The reviews of a plan's pull request (review-comments RVW-001 to RVW-010 and
// RVW-012 to RVW-016): the kernel reads them beside a wait state with
// read_reviews, gives the rejections they and people record to the next
// implementing run, and, after the merge, has the comments that asked for no
// change triaged and posted.

package kernel

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"google.golang.org/protobuf/reflect/protoreflect"

	"getpumi.dev/pumi/api/events"
	cloudeventsv1 "getpumi.dev/pumi/api/gen/io/cloudevents/v1"
	controlplanev1alpha1 "getpumi.dev/pumi/api/gen/pumi/controlplane/v1alpha1"
	eventsv1alpha1 "getpumi.dev/pumi/api/gen/pumi/events/v1alpha1"
	forgev1alpha1 "getpumi.dev/pumi/api/gen/pumi/forge/v1alpha1"
	harnessv1alpha1 "getpumi.dev/pumi/api/gen/pumi/harness/v1alpha1"
	runnerv1alpha1 "getpumi.dev/pumi/api/gen/pumi/runner/v1alpha1"
	workflowv1alpha1 "getpumi.dev/pumi/api/gen/pumi/workflow/v1alpha1"
	"getpumi.dev/pumi/internal/kernel/workflow"
)

// proposalsOutput is the output of the run that proposes follow-ups, and
// reviewsOutput that of a read of the reviews.
const (
	proposalsOutput protoreflect.FullName = "pumi.workflow.v1alpha1.FollowUpProposals"
	reviewsOutput   protoreflect.FullName = "pumi.forge.v1alpha1.Reviews"
)

// reviewState is what the log says of the reviews of a plan's pull request.
type reviewState struct {
	// read is the running read of the reviews, if any, readRequested the id
	// of its invocation.requested, and reported whether it has recorded a
	// rejection, so that it is ending.
	read          string
	readRequested string
	reported      bool
	// readCause is the cause of the next read: the entry into the state, or
	// the end of the read before.
	readCause string
	// rejections are the plan's rejections, by event id in log order, and
	// sentBack the tree that the last of them was of, until an implementing
	// run succeeds.
	rejections []recordedRejection
	sentBack   string
	// comments are the comments to triage of the plan's last read of the
	// reviews after the merge that succeeded, and proposals those of the run
	// that proposed exactly once for each.
	comments  []triageComment
	proposals []*workflowv1alpha1.FollowUpProposals_Proposal
}

// recordedRejection is an approval.recorded that rejects.
type recordedRejection struct {
	event string
	data  *eventsv1alpha1.ApprovalRecorded
}

// triageComment is a comment that asked for no change: a review's body or one
// of its line comments.
type triageComment struct {
	id, author, text, url string
	line                  *eventsv1alpha1.ApprovalRecorded_LineComment
}

// readsReviews reports whether the plan waits in a state that reads the
// reviews.
func (r *planRun) readsReviews(state string) bool {
	return r.states[state].GetWait().GetReadReviews()
}

// planTree is the plan's tree: the newest tree that a result carries, or its
// base tree.
func (r *planRun) planTree() string {
	if r.head != "" {
		return r.head
	}
	return r.tree
}

// wantsRead reports whether the reviews of the plan are read now: it waits in
// a state that reads them and no person's approval of its tree is recorded
// (requirement RVW-001).
func (r *planRun) wantsRead() bool {
	return r.started && r.readsReviews(r.state) && len(r.approvers(r.planTree())) == 0
}

// settleReviews cancels the plan's running read when it is no longer wanted,
// and requests one when it is wanted and none runs (requirement RVW-001).
func (r *planRun) settleReviews(ctx context.Context) error {
	switch {
	case r.review.read != "" && !r.wantsRead() && !r.review.reported:
		return r.cancelRead(ctx)
	case r.review.read == "" && r.wantsRead():
		return r.requestRead(ctx, r.review.readCause)
	}
	return nil
}

// cancelRead appends the cancel of the plan's running read.
func (r *planRun) cancelRead(ctx context.Context) error {
	read := r.review.read
	ev, err := r.event(&eventsv1alpha1.CancelRequested{Invocation: read, Plan: r.plan, RequestedBy: "kernel"}, r.review.readRequested)
	if err != nil {
		return err
	}
	if err := r.append(ctx, []*cloudeventsv1.CloudEvent{ev}); err != nil {
		return err
	}
	r.forgetRead(read)
	return nil
}

// forgetRead takes the cancelled read out of the plan's running reads.
func (r *planRun) forgetRead(read string) {
	r.k.cancelledReads[read] = true
	if r.review.read == read {
		r.review.read, r.review.reported = "", false
	}
}

// requestRead requests a read of the reviews, caused by cause. The read is not
// the state's invocation and fires no transition (requirement RVW-001).
func (r *planRun) requestRead(ctx context.Context, cause string) error {
	if cause == "" {
		cause = r.added
	}
	req, err := r.requestOn(ctx, r.state, &workflowv1alpha1.Invoke{
		Role: workflowv1alpha1.Invoke_ROLE_AGENT, Kind: workflowv1alpha1.Invoke_KIND_EXTERNAL_ACTION,
		Task: workflow.ReadReviewsTask, OutputMessage: string(reviewsOutput),
		ForgeAction: harnessv1alpha1.ForgeAction_KIND_REVIEWS,
	}, cause, r.planTree())
	if err != nil {
		return err
	}
	if err := r.append(ctx, []*cloudeventsv1.CloudEvent{req}); err != nil {
		return err
	}
	// The read counts as requested at once, so that no other invocation takes
	// its number before the kernel reads its invocation.requested.
	var data eventsv1alpha1.InvocationRequested
	if err := unpack(req, &data); err != nil {
		return err
	}
	r.k.countedReads[data.GetInvocation()] = true
	r.requests++
	r.review.read, r.review.readRequested, r.review.reported = data.GetInvocation(), req.GetId(), false
	r.k.invocations[data.GetInvocation()] = r
	return nil
}

// rejectionsOfDocument returns what the document of a read of the reviews
// holds for the runner, set only while the plan waits in a state that reads
// them (requirement RVW-002).
func (r *planRun) rejectionsOfDocument() *runnerv1alpha1.Invocation_Rejections {
	if !r.readsReviews(r.state) {
		return nil
	}
	out := &runnerv1alpha1.Invocation_Rejections{Plan: r.plan}
	for _, a := range r.review.rejections {
		if id := a.data.GetReview(); id != "" && !slices.Contains(out.RecordedReviews, id) {
			out.RecordedReviews = append(out.RecordedReviews, id)
		}
	}
	return out
}

// followRead follows the invocation.requested of a read of the reviews.
func (r *planRun) followRead(invocation, event string) {
	if !r.k.countedReads[invocation] {
		r.k.countedReads[invocation] = true
		r.requests++
	}
	r.k.invocations[invocation] = r
	if !r.k.cancelledReads[invocation] {
		r.review.read, r.review.readRequested, r.review.reported = invocation, event, false
	}
}

// followReadEnd follows the invocation.finished of a read of the reviews.
func (r *planRun) followReadEnd(invocation, event string) {
	if r.review.read == invocation {
		r.review.read, r.review.reported = "", false
		r.review.readCause = event
	}
}

// followRejection records a rejection, once, and notes that the running read
// that recorded it is ending.
func (r *planRun) followRejection(event string, a *eventsv1alpha1.ApprovalRecorded) {
	if a.GetInvocation() != "" && a.GetInvocation() == r.review.read {
		r.review.reported = true
	}
	if !slices.ContainsFunc(r.review.rejections, func(x recordedRejection) bool { return x.event == event }) {
		r.review.rejections = append(r.review.rejections, recordedRejection{event: event, data: a})
	}
	r.review.sentBack = a.GetTree()
}

// lateRejection reports whether a is a rejection that a read of the reviews
// reported after the read's cancel was requested, or while a person's approval
// of its tree stands. It does not count: it neither takes an approval back nor
// sends the plan back (decision 0572). The projection of approved.by in
// internal/controlplane/projections applies the same rule to approvals, and
// shared.Rejections to the fresh attempts that a rejection gives the plan's
// gates (decision 0684).
func (r *planRun) lateRejection(a *eventsv1alpha1.ApprovalRecorded) bool {
	return a.GetInvocation() != "" && a.GetAnswer() == eventsv1alpha1.ApprovalRecorded_ANSWER_REJECTED &&
		(r.k.cancelledReads[a.GetInvocation()] || len(r.approvers(a.GetTree())) > 0)
}

// reportedRejection returns the rejection that e records, when it is one that a
// read of the reviews reported.
func reportedRejection(e *cloudeventsv1.CloudEvent) (*eventsv1alpha1.ApprovalRecorded, bool) {
	var a eventsv1alpha1.ApprovalRecorded
	ok := e.GetType() == events.TypeApprovalRecorded && unpack(e, &a) == nil &&
		a.GetInvocation() != "" && a.GetAnswer() == eventsv1alpha1.ApprovalRecorded_ANSWER_REJECTED
	return &a, ok
}

// gatherRejections records every rejection of the report that holds the
// rejection e, which the log has after it, so that the task of the run that
// the first of them leads to holds them all (requirement RVW-007). It relies on
// the control plane appending a runner's report in one append, all or none,
// with the reported events in the runner's order between the result and the
// end (controlplane.runnerHandler.Report), and on the runner reporting only
// rejections for a read of the reviews (runner.recordReviews): so the read's
// rejections are adjacent, and the first other event ends them.
func (r *planRun) gatherRejections(ctx context.Context, e *cloudeventsv1.CloudEvent) error {
	first, ok := reportedRejection(e)
	if !ok || r.lateRejection(first) {
		return nil
	}
	after := r.k.positionOf[e.GetId()]
	for {
		res, err := r.k.cfg.Client.Query(ctx, &controlplanev1alpha1.QueryRequest{After: after, Limit: 16})
		if err != nil {
			return fmt.Errorf("cannot read the report of the read %s: %w", first.GetInvocation(), err)
		}
		if len(res.GetEvents()) == 0 {
			return nil
		}
		for _, entry := range res.GetEvents() {
			after = entry.GetPosition()
			if !r.gatherRejection(entry.GetEvent(), first.GetInvocation()) {
				return nil
			}
		}
	}
}

// gatherRejection records e when it is a rejection that the read reported and
// counts (decision 0572), and reports whether e is one that the read reported.
func (r *planRun) gatherRejection(e *cloudeventsv1.CloudEvent, read string) bool {
	a, ok := reportedRejection(e)
	if !ok || a.GetInvocation() != read {
		return false
	}
	if !r.lateRejection(a) {
		r.followRejection(e.GetId(), a)
	}
	return true
}

// rejectionsSection returns the section on the rejections of the tree that the
// plan was sent back from, or "" when there is none (requirement RVW-007).
func (r *planRun) rejectionsSection() string {
	if r.review.sentBack == "" {
		return ""
	}
	var b strings.Builder
	b.WriteString("## Rejections\n\nThe tree of this plan was rejected. Address each comment below.\n")
	for _, x := range r.review.rejections {
		a := x.data
		if a.GetTree() != r.review.sentBack {
			continue
		}
		fmt.Fprintf(&b, "\n### Rejected by %s\n", a.GetPerson())
		if a.GetComment() != "" {
			b.WriteString("\n" + quoteOf(a.GetComment()) + "\n")
		}
		for _, c := range a.GetLineComments() {
			b.WriteString("\n" + lineCommentText(c) + "\n" + quoteOf(c.GetBody()) + "\n")
		}
	}
	return b.String()
}

// lineCommentText names the path and line or lines of c, followed by the text
// of the lines in a block whose fence no run of backticks in it closes.
func lineCommentText(c *eventsv1alpha1.ApprovalRecorded_LineComment) string {
	where := fmt.Sprintf("line %d", c.GetLine())
	if c.GetStartLine() > 0 && c.GetStartLine() != c.GetLine() {
		where = fmt.Sprintf("lines %d to %d", c.GetStartLine(), c.GetLine())
	}
	fence := "```"
	for strings.Contains(c.GetLines(), fence) {
		fence += "`"
	}
	return fmt.Sprintf("On `%s`, %s:\n\n%s\n%s\n%s\n", c.GetPath(), where, fence, strings.TrimRight(c.GetLines(), "\n"), fence)
}

// quoteOf quotes text as Markdown.
func quoteOf(text string) string {
	return "> " + strings.ReplaceAll(strings.TrimRight(text, "\n"), "\n", "\n> ")
}

// commentsOf returns the comments to triage of the reviews out: the body, when
// not empty, and each line comment of every review that is not dismissed and
// that no rejection of the plan names (requirement RVW-009).
func (r *planRun) commentsOf(out *forgev1alpha1.Reviews) []triageComment {
	recorded := map[string]bool{}
	for _, x := range r.review.rejections {
		recorded[x.data.GetReview()] = true
	}
	var comments []triageComment
	used := map[string]bool{}
	add := func(c triageComment) {
		// A review and a line comment are numbered apart by the forge.
		for used[c.id] {
			c.id += "-2"
		}
		used[c.id] = true
		comments = append(comments, c)
	}
	for _, review := range out.GetReviews() {
		if review.GetState() == forgev1alpha1.Reviews_Review_STATE_DISMISSED || recorded[review.GetId()] {
			continue
		}
		if strings.TrimSpace(review.GetBody()) != "" {
			add(triageComment{id: review.GetId(), author: review.GetLogin(), text: review.GetBody(), url: review.GetUrl()})
		}
		for _, c := range review.GetComments() {
			add(triageComment{id: c.GetId(), author: c.GetAuthor(), text: c.GetBody(), url: review.GetUrl(), line: c})
		}
	}
	return comments
}

// followComments takes the comments to triage of a read after the merge that
// succeeded.
func (r *planRun) followComments(invocation string) {
	var out forgev1alpha1.Reviews
	r.review.comments = nil
	r.review.proposals = nil
	if parseOutput(r.k.results[invocation], &out, "reviews") == nil {
		r.review.comments = r.commentsOf(&out)
	}
}

// skipsTriage reports whether t is skipped for the result of the plan's last
// invocation, a read of the reviews: a transition marked triage unless there is
// a comment to triage, and, when there is one, every other transition on the
// result but escalate (requirement RVW-009). It reads the comments that
// followComments took from the read's result when the kernel followed its
// invocation.finished, before the result's transitions fire.
func (r *planRun) skipsTriage(t workflow.Transition) bool {
	if !t.Triage && (t.Trigger != workflow.Result || t.Action == escalate) {
		return false
	}
	if r.k.documents[r.invocation].GetForgeAction().GetKind() != harnessv1alpha1.ForgeAction_KIND_REVIEWS {
		return false
	}
	return (len(r.review.comments) > 0) != t.Triage
}

// proposalsOf returns the proposals of the result of the invocation, and
// whether they propose exactly once for each comment to triage and for no
// other, each with a reason, and an issue or a documentation change also with
// the title and the text that the posted comment shows (requirement RVW-010).
func (r *planRun) proposalsOf(invocation string) ([]*workflowv1alpha1.FollowUpProposals_Proposal, bool) {
	var out workflowv1alpha1.FollowUpProposals
	if parseOutput(r.k.results[invocation], &out, "follow-up proposals") != nil || len(out.GetProposals()) != len(r.review.comments) {
		return nil, false
	}
	for _, c := range r.review.comments {
		n := 0
		for _, p := range out.GetProposals() {
			if p.GetComment() == c.id && complete(p) {
				n++
			}
		}
		if n != 1 {
			return nil, false
		}
	}
	return out.GetProposals(), true
}

// complete reports whether the proposal p has a kind and a reason, and, for an
// issue or a documentation change, a title and a text.
func complete(p *workflowv1alpha1.FollowUpProposals_Proposal) bool {
	if strings.TrimSpace(p.GetReason()) == "" {
		return false
	}
	switch p.GetKind() {
	case workflowv1alpha1.FollowUpProposals_Proposal_KIND_NOTHING:
		return true
	case workflowv1alpha1.FollowUpProposals_Proposal_KIND_ISSUE, workflowv1alpha1.FollowUpProposals_Proposal_KIND_DOCUMENTATION:
		return strings.TrimSpace(p.GetTitle()) != "" && strings.TrimSpace(p.GetText()) != ""
	case workflowv1alpha1.FollowUpProposals_Proposal_KIND_UNSPECIFIED:
	}
	return false
}

// enterReviews makes the entry into the state, by the transition.fired cause,
// the cause of the next read of the reviews, when the state reads them.
func (r *planRun) enterReviews(state, cause string) {
	if r.readsReviews(state) {
		r.review.readCause = cause
	}
}

// proposalsQuestion returns what the question of an escalation says of a
// proposing run's output that did not propose for each comment, or "".
func (r *planRun) proposalsQuestion(trigger string) string {
	if trigger != string(workflow.Failed) || r.k.results[r.invocation].GetOutput() == "" ||
		protoreflect.FullName(r.k.documents[r.invocation].GetOutputMessage()) != proposalsOutput {
		return ""
	}
	return " Its output does not propose exactly once for each comment to triage (review-comments RVW-010)."
}

// reviewCommentsSection returns, after a blank line, the section of the task of
// the run of a state with review_comments, which lists each comment to triage,
// and "" for any other state (requirement RVW-010).
func (r *planRun) reviewCommentsSection(inv *workflowv1alpha1.Invoke) string {
	if !inv.GetReviewComments() {
		return ""
	}
	var b strings.Builder
	b.WriteString("\n## Comments to triage\n")
	for _, c := range r.review.comments {
		fmt.Fprintf(&b, "\n### Comment %s by %s\n", c.id, c.author)
		if c.line != nil {
			b.WriteString("\n" + lineCommentText(c.line))
		}
		b.WriteString("\n" + quoteOf(c.text) + "\n")
	}
	return b.String()
}

// mention matches an @mention of a login or a team that is not inside a word
// or an email address: GitHub notifies the person or team it names.
var mention = regexp.MustCompile(`(^|[^\w@./-])@([A-Za-z0-9][A-Za-z0-9-]*(?:/[A-Za-z0-9_-]+)?)`)

// quietMentions puts each @mention of text outside its code spans in a code
// span, where GitHub notifies nobody, so that the comment Pumi posts with the
// person's token pings no one (requirement RVW-015, decision 0574). Text
// inside a code span, a run of backticks to the next run of the same length,
// stays as it is; a run that no run closes is escaped, so that it cannot pair
// with an added span.
func quietMentions(text string) string {
	var out strings.Builder
	for text != "" {
		open := strings.IndexByte(text, '`')
		if open < 0 {
			open = len(text)
		}
		quiet := mention.ReplaceAllString(text[:open], "${1}`@${2}`")
		text = text[open:]
		// Backticks that touch join into one run, which ends or opens a span
		// elsewhere, so an added span keeps a space from the ones beside it.
		if strings.HasPrefix(quiet, "`") && strings.HasSuffix(out.String(), "`") {
			out.WriteByte(' ')
		}
		out.WriteString(quiet)
		if strings.HasSuffix(quiet, "`") && text != "" {
			out.WriteByte(' ')
		}
		ticks := backtickRun(text)
		end := spanEnd(text, ticks)
		if end == ticks && end > 0 {
			out.WriteString(strings.Repeat("\\`", ticks))
		} else {
			out.WriteString(text[:end])
		}
		text = text[end:]
	}
	return out.String()
}

// backtickRun returns the number of backticks that text starts with.
func backtickRun(text string) int {
	return len(text) - len(strings.TrimLeft(text, "`"))
}

// spanEnd returns where the code span that text starts with, opened by a run
// of n backticks, ends: after the next run of exactly n backticks, or, when no
// run closes it, after the opening run, which is then plain backticks.
func spanEnd(text string, n int) int {
	for i := n; i < len(text); {
		if text[i] != '`' {
			i++
			continue
		}
		run := backtickRun(text[i:])
		if run == n {
			return i + run
		}
		i += run
	}
	return n
}

// followUpsBody returns the body of the comment that posts the proposals. Its
// first line names the plan, by which the forge adapter finds an earlier
// comment (requirement RVW-016). It mentions nobody (requirement RVW-015,
// decision 0574).
func (r *planRun) followUpsBody() string {
	var b strings.Builder
	fmt.Fprintf(&b, "Proposed follow-ups of the plan %s\n\nPumi files nothing: a person decides what to file.\n", r.plan)
	for _, c := range r.review.comments {
		fmt.Fprintf(&b, "\n### Comment %s by `%s`\n\n%s\n", c.id, c.author, quoteOf(c.text))
		if c.url != "" {
			fmt.Fprintf(&b, "\n[The comment](%s)\n", c.url)
		}
		for _, p := range r.review.proposals {
			if p.GetComment() == c.id {
				b.WriteString("\n" + proposalText(p) + "\n")
			}
		}
	}
	return quietMentions(b.String())
}

// proposalText says what is proposed and why.
func proposalText(p *workflowv1alpha1.FollowUpProposals_Proposal) string {
	what := ""
	switch p.GetKind() {
	case workflowv1alpha1.FollowUpProposals_Proposal_KIND_ISSUE:
		what = "Proposed issue"
	case workflowv1alpha1.FollowUpProposals_Proposal_KIND_DOCUMENTATION:
		what = "Proposed documentation change"
	case workflowv1alpha1.FollowUpProposals_Proposal_KIND_NOTHING, workflowv1alpha1.FollowUpProposals_Proposal_KIND_UNSPECIFIED:
		return "Nothing is proposed: " + p.GetReason()
	}
	return fmt.Sprintf("%s, for a person to file: **%s**\n\n%s\n\nWhy: %s", what, oneLine(p.GetTitle()), p.GetText(), p.GetReason())
}

// recoverRead requests the plan's read again when it is in doubt, without
// asking whether it happened (requirement RVW-001).
func (r *planRun) recoverRead(ctx context.Context) error {
	read := r.review.read
	if read == "" || r.k.finished[read] || !r.k.ended[read] {
		return nil
	}
	cause := r.review.readRequested
	r.forgetRead(read)
	if !r.wantsRead() {
		return nil
	}
	return r.requestRead(ctx, cause)
}
