// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Pumi Authors

package runner

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	eventsv1alpha1 "getpumi.dev/pumi/api/gen/pumi/events/v1alpha1"
	harnessv1alpha1 "getpumi.dev/pumi/api/gen/pumi/harness/v1alpha1"
	"getpumi.dev/pumi/internal/shared"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/reflect/protoreflect"
)

// evidenceName is the full name of the message of one proof of a point.
var evidenceName = (&harnessv1alpha1.Evidence{}).ProtoReflect().Descriptor().FullName()

// The environment variable that gives the shell the command of an evidence,
// so that the arguments of the shell stay constant.
const evidenceCommandEnv = "PUMI_EVIDENCE_COMMAND"

// checkEvidence checks the evidence of the output of an agent run that
// succeeded, when the output message holds Evidence and the output does not
// ask for commands, and puts what it found in result (decision 0424,
// requirements EVD-002 to EVD-004). It returns the outcome of the invocation,
// which stays outcome unless a command's rerun ends the invocation as the
// adapter's run would: cancelled or cap reached, with no structured output;
// ended is the error that ends the invocation without a report, and problem
// why it failed.
//
// It checks the input trees out again, as for the adapter's run, into a new
// directory beside the workspace, so that nothing that the judge wrote in its
// workspace is there. The commands run in that checkout, from its root, one
// after another, so that a command sees what an earlier one left. Each runs
// in the runner's environment, as the adapter does, with the command in
// PUMI_EVIDENCE_COMMAND.
func (r *run) checkEvidence(ctx context.Context, ex *execution, mt protoreflect.MessageType, dir string, outcome eventsv1alpha1.InvocationFinished_Outcome, result *eventsv1alpha1.InvocationResult) (eventsv1alpha1.InvocationFinished_Outcome, error, error) {
	if outcome != eventsv1alpha1.InvocationFinished_OUTCOME_SUCCEEDED ||
		r.doc.GetComponent().GetKind() != harnessv1alpha1.Component_KIND_AGENT_RUN ||
		mt == nil || result.GetOutput() == "" || !holdsEvidence(mt.Descriptor(), map[protoreflect.FullName]bool{}) {
		return outcome, nil, nil
	}
	msg := mt.New().Interface()
	if err := protojson.Unmarshal([]byte(result.GetOutput()), msg); err != nil {
		return eventsv1alpha1.InvocationFinished_OUTCOME_FAILED, nil, fmt.Errorf("the output could not be read for its evidence: %w", err)
	}
	if asksForCommands(msg.ProtoReflect()) {
		return outcome, nil, nil
	}
	work := filepath.Join(dir, "evidence")
	trees := workspaceTrees{Input: r.doc.GetInput().GetTree(), Base: r.doc.GetInput().GetBaseTree(), Archived: r.doc.GetArchivedTree()}
	if err := r.repo.checkout(ctx, trees, work, filepath.Join(dir, "evidence-index")); err != nil {
		if ctx.Err() != nil {
			return outcome, ctx.Err(), nil
		}
		return eventsv1alpha1.InvocationFinished_OUTCOME_FAILED, nil, fmt.Errorf("the input tree could not be checked out to check the evidence: %w", err)
	}
	c := &evidenceCheck{run: r, work: work, check: &eventsv1alpha1.InvocationResult_EvidenceCheck{}, spent: ex.elapsed}
	evidence := evidenceOf(msg.ProtoReflect())
	if err := c.quotes(evidence); err != nil {
		return eventsv1alpha1.InvocationFinished_OUTCOME_FAILED, nil, err
	}
	stopped, err := c.commands(ctx, evidence)
	switch {
	case err != nil:
		return eventsv1alpha1.InvocationFinished_OUTCOME_FAILED, nil, err
	case stopped != nil && stopped.ended != nil:
		return outcome, stopped.ended, nil
	case stopped != nil:
		// As for the adapter, an invocation that does not succeed has no
		// output files, and one that reached a cap no structured output.
		result.OutputFiles = nil
		if stopped.cancelled {
			return eventsv1alpha1.InvocationFinished_OUTCOME_CANCELLED, nil, nil
		}
		result.Output = ""
		return eventsv1alpha1.InvocationFinished_OUTCOME_CAP_REACHED, nil, nil
	}
	result.EvidenceCheck = c.check
	r.log.note("the runner checked the evidence of the output: %d quotes and %d commands, %d problems (decision 0424)",
		c.check.GetQuotes(), c.check.GetCommands(), len(c.check.GetProblems()))
	return outcome, nil, nil
}

// holdsEvidence reports whether a message of the descriptor md can hold an
// Evidence, in a field of its own or of a message it holds.
func holdsEvidence(md protoreflect.MessageDescriptor, seen map[protoreflect.FullName]bool) bool {
	if md.FullName() == evidenceName {
		return true
	}
	if seen[md.FullName()] {
		return false
	}
	seen[md.FullName()] = true
	for i := range md.Fields().Len() {
		if m := md.Fields().Get(i).Message(); m != nil && holdsEvidence(m, seen) {
			return true
		}
	}
	return false
}

// asksForCommands reports whether the output m lists command requests, which
// makes it a request and not a verdict (decision 0357).
func asksForCommands(m protoreflect.Message) bool {
	fd := m.Descriptor().Fields().ByName("command_requests")
	return fd != nil && m.Get(fd).List().Len() > 0
}

// evidenceOf returns every Evidence that the message m holds, in the order of
// its fields and of their lists.
func evidenceOf(m protoreflect.Message) []*harnessv1alpha1.Evidence {
	if e, ok := m.Interface().(*harnessv1alpha1.Evidence); ok {
		return []*harnessv1alpha1.Evidence{e}
	}
	var all []*harnessv1alpha1.Evidence
	fields := m.Descriptor().Fields()
	for i := range fields.Len() {
		fd := fields.Get(i)
		switch {
		case fd.Message() == nil || fd.IsMap() || !m.Has(fd):
		case fd.IsList():
			list := m.Get(fd).List()
			for j := range list.Len() {
				all = append(all, evidenceOf(list.Get(j).Message())...)
			}
		default:
			all = append(all, evidenceOf(m.Get(fd).Message())...)
		}
	}
	return all
}

// evidenceCheck checks the evidence of one output in the checkout work.
type evidenceCheck struct {
	run   *run
	work  string
	check *eventsv1alpha1.InvocationResult_EvidenceCheck
	// spent is the wall time of the adapter's run and of the commands run
	// again, which counts against the wall-time limit.
	spent time.Duration
}

// problem adds a problem to the check.
func (c *evidenceCheck) problem(format string, args ...any) {
	c.check.Problems = append(c.check.Problems, fmt.Sprintf(format, args...))
}

// kinds returns how many of the fields of e are set.
func kinds(e *harnessv1alpha1.Evidence) int {
	n := 0
	for _, set := range []bool{e.GetQuote() != nil, e.GetCommand() != nil, e.GetHandoffQuote() != nil} {
		if set {
			n++
		}
	}
	return n
}

// quotes counts the evidence, adds a problem when there is none and for each
// evidence that holds no kind or more than one, and checks each quote of a
// file in the checkout and of the handoff document (requirements EVD-002 and
// EVD-004).
func (c *evidenceCheck) quotes(evidence []*harnessv1alpha1.Evidence) error {
	if len(evidence) == 0 {
		c.problem("the output cites no evidence")
		return nil
	}
	root, err := os.OpenRoot(c.work)
	if err != nil {
		return fmt.Errorf("the checkout for the evidence could not be opened: %w", err)
	}
	defer func() { _ = root.Close() }()
	for _, e := range evidence {
		switch n := kinds(e); {
		case n == 0:
			c.problem("an evidence holds no quote, command or handoff quote")
		case n > 1:
			c.problem("an evidence holds more than one of a quote, a command and a handoff quote: %s", protojson.MarshalOptions{}.Format(e))
		case e.GetQuote() != nil:
			c.check.Quotes++
			c.quote(root, e.GetQuote())
		case e.GetHandoffQuote() != nil:
			c.check.Quotes++
			c.handoffQuote(e.GetHandoffQuote())
		default:
			c.check.Commands++
		}
	}
	return nil
}

// quote adds a problem when the quote q does not hold in the checkout: its
// path names a file there, its first and last line exist with the first not
// after the last, and its text, apart from white space, is a run of
// consecutive words of those lines (requirement EVD-002).
func (c *evidenceCheck) quote(root *os.Root, q *harnessv1alpha1.Evidence_Quote) {
	what := fmt.Sprintf("the quote of %s lines %d-%d", q.GetPath(), q.GetFirstLine(), q.GetLastLine())
	lines, err := linesOf(root, q.GetPath())
	if err != nil {
		c.problem("%s names no file of the tree: %v", what, err)
		return
	}
	first, last := int(q.GetFirstLine()), int(q.GetLastLine())
	switch {
	case first < 1 || first > last || last > len(lines):
		c.problem("%s names lines that are not there; the file has %d", what, len(lines))
	case !shared.HoldsWords(strings.Join(lines[first-1:last], "\n"), q.GetText()):
		c.problem("%s is not on those lines: %q", what, q.GetText())
	}
}

// linesOf returns the lines of the file at path of the checkout root, which
// is a path of the tree: local, and with no .git in it. The root refuses a
// link that leads out of the checkout.
func linesOf(root *os.Root, path string) ([]string, error) {
	name := filepath.FromSlash(path)
	if !filepath.IsLocal(name) || slices.ContainsFunc(strings.Split(path, "/"), func(s string) bool { return strings.EqualFold(s, ".git") }) {
		return nil, errors.New("it is not a path in the tree")
	}
	info, err := root.Stat(name)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("it is not a regular file but %v", info.Mode().Type()&fs.ModeType)
	}
	f, err := root.Open(name)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	data, err := io.ReadAll(f)
	if err != nil {
		return nil, err
	}
	if len(data) == 0 {
		return nil, nil
	}
	return strings.Split(string(bytes.TrimSuffix(data, []byte("\n"))), "\n"), nil
}

// handoffQuote adds a problem when the quote q is not found in the part of
// the run's handoff document that it names (requirement EVD-002).
func (c *evidenceCheck) handoffQuote(q *harnessv1alpha1.Evidence_HandoffQuote) {
	for _, part := range shared.HandoffParts(c.run.doc.GetHandoff(), q.GetPart(), q.GetSubNarrative()) {
		if shared.HoldsWords(part, q.GetText()) {
			return
		}
	}
	c.problem("the handoff quote %q is not in the part %v %s of the run's handoff document", q.GetText(), q.GetPart(), q.GetSubNarrative())
}

// commands runs each command of the evidence again, in order, and adds a
// problem for each that may not run or whose exit status differs from the one
// the judge gave (requirement EVD-003). It returns how the run that ended the
// invocation ended, or nil when none did.
func (c *evidenceCheck) commands(ctx context.Context, evidence []*harnessv1alpha1.Evidence) (*execution, error) {
	granted := c.run.doc.GetCapabilities().GetCommands()
	for _, e := range evidence {
		cmd := e.GetCommand()
		if cmd == nil || kinds(e) != 1 {
			continue
		}
		command := cmd.GetCommand()
		if !shared.SimpleCommand(command) || !shared.CommandWithin(command, granted) {
			c.problem("the command `%s` was not run again: it is not one simple command within the commands the run was granted", command)
			continue
		}
		ex, status, err := c.rerun(ctx, command)
		if err != nil {
			return nil, err
		}
		if ex.stoppedInvocation() {
			return ex, nil
		}
		if status != int(cmd.GetExitStatus()) {
			c.problem("the command `%s` exited with status %d when run again, not %d as the judge gave", command, status, cmd.GetExitStatus())
		}
	}
	return nil, nil
}

// stoppedInvocation reports whether the supervision of a process ended the
// invocation: without a report, cancelled or at a cap.
func (ex *execution) stoppedInvocation() bool {
	return ex.ended != nil || ex.cancelled || ex.capped
}

// rerun runs command from the root of the checkout, in its own process group,
// with its output to the log, supervised as the adapter is, and returns how it
// ended and its exit status (requirement EVD-003, decision 0424).
func (c *evidenceCheck) rerun(ctx context.Context, command string) (*execution, int, error) {
	r := c.run
	var left time.Duration
	if seconds := r.budget.GetSeconds(); seconds > 0 {
		if left = time.Duration(seconds)*time.Second - c.spent; left <= 0 {
			r.log.note("the invocation %s reached its wall-time limit of %d s before the command `%s` could run again", r.doc.GetInvocation(), seconds, command)
			return &execution{capped: true}, 0, nil
		}
	}
	r.log.note("the runner runs the command `%s` again (decision 0424)", command)
	// The supervisor stops the command, not the context, as for the adapter.
	cmd := exec.CommandContext(context.WithoutCancel(ctx), "sh", "-c", `eval "$PUMI_EVIDENCE_COMMAND"`)
	cmd.Dir = c.work
	cmd.Env = append(os.Environ(), evidenceCommandEnv+"="+command)
	cmd.Stdout, cmd.Stderr, cmd.WaitDelay = r.log, r.log, r.cfg.Grace
	ownGroup(cmd)
	if err := cmd.Start(); err != nil {
		return nil, 0, fmt.Errorf("the command `%s` could not be run again: %w", command, err)
	}
	started := time.Now()
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	written := make(chan struct{})
	close(written)
	// The command has no standard input to close, so a stop ends with the kill
	// after the grace period.
	s := &supervisor{run: r, process: cmd.Process, stdin: io.NopCloser(strings.NewReader("")), written: written, done: done, wall: left, beatFirst: true}
	ex := s.supervise(ctx)
	c.spent += time.Since(started)
	if err := killGroup(cmd.Process); err != nil {
		r.log.note("the processes that the command `%s` started could not be killed: %v", command, err)
	}
	status := cmd.ProcessState.ExitCode()
	r.log.note("the command `%s` exited with status %d", command, status)
	return ex, status, nil
}
