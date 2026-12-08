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
	"math"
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

// The environment variable that gives the shell the command of an evidence,
// so that the arguments of the shell stay constant.
const evidenceCommandEnv = "PUMI_EVIDENCE_COMMAND"

// rerunOutputLimit is the most bytes of the output of a command that the check
// of a side's evidence records, the last ones (arbitration ARB-004).
const rerunOutputLimit = 4000

// checkEvidence checks the evidence of the output of an agent run that
// succeeded, when the output message is a judge's or that of a side of an
// arbitration and the output does not ask for commands, and puts what it found
// in result (decisions 0424 and 0427, requirements EVD-002 to EVD-004 and
// ARB-004). For a side, the quotes are checked in the checkout of the input
// trees, and the commands run in a checkout of the result's tree when it has
// one, so that an experiment on a patched copy runs again, and each rerun is
// recorded. It returns the outcome of the invocation,
// which stays outcome unless a command's rerun ends the invocation as the
// adapter's run would: cancelled or cap reached, with no structured output;
// ended is the error that ends the invocation without a report, and problem
// why it failed.
//
// It checks the input trees out again, as for the adapter's run, into a new
// directory beside the workspace, so that nothing that the judge wrote in its
// workspace is there. The commands run in that checkout, from its root, one
// after another, so that a command sees what an earlier one left. Each runs
// in the runner's environment without the forge's token, as the adapter of an
// agent run does, with the command in PUMI_EVIDENCE_COMMAND (forge-adapter
// FRG-004).
func (r *run) checkEvidence(ctx context.Context, ex *execution, mt protoreflect.MessageType, dir string, outcome eventsv1alpha1.InvocationFinished_Outcome, result *eventsv1alpha1.InvocationResult) (final eventsv1alpha1.InvocationFinished_Outcome, ended, problem error) {
	checked, side := r.checkedOutput(mt, outcome, result)
	if !checked {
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
	c := &evidenceCheck{run: r, work: work, check: &eventsv1alpha1.InvocationResult_EvidenceCheck{}, spent: ex.elapsed, record: side}
	evidence := evidenceOf(msg.ProtoReflect())
	if err := c.kindsAndQuotes(evidence); err != nil {
		return eventsv1alpha1.InvocationFinished_OUTCOME_FAILED, nil, err
	}
	// A side's experiments run on its own result tree, when it has one.
	experiments := ""
	if side {
		experiments = result.GetTree()
	}
	if err := c.moveTo(ctx, trees, experiments, dir); err != nil {
		if ctx.Err() != nil {
			return outcome, ctx.Err(), nil
		}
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

// checkedOutput reports whether the runner checks the evidence of the output of
// result, whose message is mt, and whether it is the output of a side of an
// arbitration: of an agent run that succeeded with a judge's output or a
// side's.
func (r *run) checkedOutput(mt protoreflect.MessageType, outcome eventsv1alpha1.InvocationFinished_Outcome, result *eventsv1alpha1.InvocationResult) (checked, side bool) {
	if outcome != eventsv1alpha1.InvocationFinished_OUTCOME_SUCCEEDED ||
		r.doc.GetComponent().GetKind() != harnessv1alpha1.Component_KIND_AGENT_RUN ||
		mt == nil || result.GetOutput() == "" {
		return false, false
	}
	name := string(mt.Descriptor().FullName())
	side = slices.Contains(shared.ArbitrationSides, name)
	return side || slices.Contains(shared.JudgeOutputs, name), side
}

// moveTo checks the tree input out, with the other trees of trees, into a new
// directory below dir, in which the commands run from then on: a side's own
// result tree, with its experiments (arbitration ARB-004). With no input, the
// commands run where the quotes were checked.
func (c *evidenceCheck) moveTo(ctx context.Context, trees workspaceTrees, input, dir string) error {
	if input == "" {
		return nil
	}
	trees.Input = input
	c.work = filepath.Join(dir, "reruns")
	if err := c.run.repo.checkout(ctx, trees, c.work, filepath.Join(dir, "reruns-index")); err != nil {
		return fmt.Errorf("the result's tree could not be checked out to run the experiments again: %w", err)
	}
	return nil
}

// asksForCommands reports whether the output m lists command requests, which
// makes it a request and not a verdict (decision 0357).
func asksForCommands(m protoreflect.Message) bool {
	fd := m.Descriptor().Fields().ByName("command_requests")
	return fd != nil && m.Get(fd).List().Len() > 0
}

// evidenceOf returns every Evidence that the message m holds, in the order of
// its fields and of their lists. It skips maps: no judge's output holds
// Evidence in one.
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
	// record is set for a side of an arbitration, whose reruns the check
	// records (arbitration ARB-004).
	record bool
}

// tail is a writer that keeps the end of what is written to it.
type tail struct{ kept []byte }

// Write keeps the last bytes of what was written, at least twice the limit of
// a recorded output, so that a credential at the start of the recorded part is
// still whole when it is masked.
func (t *tail) Write(p []byte) (int, error) {
	t.kept = append(t.kept, p...)
	if len(t.kept) > 2*rerunOutputLimit {
		t.kept = append(t.kept[:0], t.kept[len(t.kept)-2*rerunOutputLimit:]...)
	}
	return len(p), nil
}

// output returns the last bytes of the output, with the credentials masked as
// in the log, as text that an event can hold.
func (t *tail) output(log *logBuffer) string {
	masked := log.hide(t.kept)
	if len(masked) > rerunOutputLimit {
		masked = masked[len(masked)-rerunOutputLimit:]
	}
	return strings.ToValidUTF8(string(masked), "?")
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

// kindsAndQuotes counts the evidence, adds a problem when there is none and
// for each evidence that holds no kind or more than one, and checks each quote
// of a file in the checkout and of the handoff document (requirements EVD-002
// and EVD-004).
func (c *evidenceCheck) kindsAndQuotes(evidence []*harnessv1alpha1.Evidence) error {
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
// after the last, and its text, apart from white space, is a part of those
// lines that starts and ends at the edges of words (requirement EVD-002).
func (c *evidenceCheck) quote(root *os.Root, q *harnessv1alpha1.Evidence_Quote) {
	what := shared.QuoteWhat(q)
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
		c.problem("%s", shared.Misquote(q))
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
		var out tail
		ex, status, err := c.rerun(ctx, command, &out)
		if err != nil {
			return nil, err
		}
		if ex.stoppedInvocation() {
			return ex, nil
		}
		if c.record {
			c.recordRerun(cmd, status, out.output(c.run.log))
		}
		if status != int(cmd.GetExitStatus()) {
			c.problem("the command `%s` exited with status %d when run again, not %d as the output gave", command, status, cmd.GetExitStatus())
		}
	}
	return nil, nil
}

// recordRerun adds to the check the rerun of the command of cmd, which exited
// with status and wrote output (arbitration ARB-004).
func (c *evidenceCheck) recordRerun(cmd *harnessv1alpha1.Evidence_Command, status int, output string) {
	rerun := &eventsv1alpha1.InvocationResult_EvidenceCheck_Rerun{
		Command: cmd.GetCommand(), ClaimedExitStatus: cmd.GetExitStatus(), ExitStatus: -1, Output: output,
	}
	// An exit status fits an int32; -1 is that of a process that a signal ended.
	if status >= math.MinInt32 && status <= math.MaxInt32 {
		rerun.ExitStatus = int32(status)
	}
	c.check.Reruns = append(c.check.Reruns, rerun)
}

// stoppedInvocation reports whether the supervision of a process ended the
// invocation: without a report, cancelled or at a cap.
func (ex *execution) stoppedInvocation() bool {
	return ex.ended != nil || ex.cancelled || ex.capped
}

// rerun runs command from the root of the checkout, in its own process group,
// with its output to the log and to out, supervised as the adapter is, and
// returns how it ended and its exit status (requirement EVD-003, decision
// 0424).
func (c *evidenceCheck) rerun(ctx context.Context, command string, out io.Writer) (*execution, int, error) {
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
	cmd.Env = append(r.environ(false), evidenceCommandEnv+"="+command)
	// One writer for both, so that os/exec writes to it from one goroutine.
	output := io.MultiWriter(r.log, out)
	cmd.Stdout, cmd.Stderr, cmd.WaitDelay = output, output, r.cfg.Grace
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
