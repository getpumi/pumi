// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Pumi Authors

package runner

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"
	"time"

	"connectrpc.com/connect/v2"
	eventsv1alpha1 "getpumi.dev/pumi/api/gen/pumi/events/v1alpha1"
	harnessv1alpha1 "getpumi.dev/pumi/api/gen/pumi/harness/v1alpha1"
	runnerv1alpha1 "getpumi.dev/pumi/api/gen/pumi/runner/v1alpha1"
	"getpumi.dev/pumi/internal/shared"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
)

// execution is how one run of the adapter ended.
type execution struct {
	// result is the result that the adapter wrote as the last line of its
	// standard output, and readErr the error that ended the reading of its
	// standard output, or that says it wrote no result (decision 0252).
	result  *harnessv1alpha1.Result
	readErr error
	// waitErr is the error of waiting for the adapter: nil when it exited
	// with status 0.
	waitErr error
	// cancelled reports whether a heartbeat carried a cancel request.
	cancelled bool
	// capped reports whether the runner stopped the adapter at the
	// invocation's wall-time limit (decision 0193).
	capped bool
	// elapsed is the wall time from the start of the adapter until it
	// exited.
	elapsed time.Duration
	// ended is the error that ends the invocation without a report: ctx's
	// error when the runner stopped, or the error of a call of
	// RunnerService while the adapter ran.
	ended error
	// unstarted reports that the runner ended the invocation while it waited
	// before it started the adapter, which never ran.
	unstarted bool
}

// execute starts the adapter at path in the workspace with the harness invocation
// inv as one line on its standard input and supervises it until it exits.
// Its standard error is the log.
func (r *run) execute(ctx context.Context, path string, inv *harnessv1alpha1.Invocation) (*execution, error) {
	line, err := protojson.Marshal(inv)
	if err != nil {
		return nil, fmt.Errorf("the harness invocation could not be written: %w", err)
	}
	stdout := &stdoutReader{usage: r.passUsage}
	cmd := &exec.Cmd{
		Path: path, Args: []string{path}, Dir: inv.GetWorkspace(),
		Env:    r.environ(inv.GetComponent().GetKind() == harnessv1alpha1.Component_KIND_EXTERNAL_ACTION),
		Stdout: stdout, Stderr: r.log,
		// After the adapter exits, Wait waits this long for the copies of
		// its output to end, which a process it started can hold open.
		WaitDelay: r.cfg.Grace,
	}
	ownGroup(cmd)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("the adapter could not start: %w", err)
	}
	started := time.Now()
	// Standard input stays open after the line, until the runner asks the
	// adapter to stop. The write ends when the adapter reads the line or
	// standard input closes.
	written := make(chan struct{})
	go func() {
		defer close(written)
		_, _ = stdin.Write(append(line, '\n'))
	}()
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	s := &supervisor{run: r, process: cmd.Process, stdin: stdin, written: written, done: done}
	s.wall = time.Duration(r.budget.GetSeconds()) * time.Second
	if r.meter != nil {
		s.metered = r.meter.stop
	}
	ex := s.supervise(ctx)
	ex.elapsed = time.Since(started)
	ex.result, ex.readErr = stdout.end()
	// The processes that the adapter started and left behind end with it.
	if err := killGroup(cmd.Process); err != nil {
		r.log.note("the processes that the adapter started could not be killed: %v", err)
	}
	return ex, nil
}

// supervisor sends heartbeats and log batches while the adapter, or a command
// that the runner runs again, runs, and stops it when it must.
type supervisor struct {
	run     *run
	process *os.Process
	stdin   io.Closer
	// written is closed when the write of the invocation line ends.
	written <-chan struct{}
	done    <-chan error
	ex      execution
	// beat and logs tick for heartbeats and log batches until the
	// invocation ends without a report.
	beat, logs *time.Ticker
	beats      <-chan time.Time
	batches    <-chan time.Time
	// kill fires when the grace period after the stop request ends.
	kill <-chan time.Time
	// wall is the wall time left of the budget, or zero when the budget sets
	// none.
	wall time.Duration
	// beatFirst makes the supervisor send a heartbeat at once, so that a
	// cancel that arrived since the last one stops a short command too.
	beatFirst bool
	// beatLast makes the supervisor send a heartbeat when what it supervises
	// ends, unless a cancel or an end came first, so that a cancel that
	// arrived since the last one keeps an adapter from starting after a wait.
	beatLast bool
	// limit fires when the wall time left has passed; nil when there is no
	// limit.
	limit <-chan time.Time
	// metered is closed when the runner's count of the usage figures on
	// the sign-in path says that the run must stop; nil on any other path
	// (decision 0241).
	metered <-chan struct{}
	// available, when set, is called when a heartbeat's response says that
	// the reviews are available, which ends the wait for a read of them.
	available func()
}

// supervise runs until the adapter exits and returns how it ended.
func (s *supervisor) supervise(ctx context.Context) *execution {
	beatNow := s.takeLease()
	defer s.handLeaseBack(ctx)
	s.logs = time.NewTicker(s.run.cfg.LogInterval)
	defer s.logs.Stop()
	s.batches = s.logs.C
	s.applySeen()
	if s.wall > 0 {
		limit := time.NewTimer(s.wall)
		defer limit.Stop()
		s.limit = limit.C
	}
	stopped := ctx.Done()
	if beatNow {
		s.heartbeat(ctx)
	}
	for {
		select {
		case err := <-s.done:
			return s.finish(ctx, err)
		case <-stopped:
			stopped = nil
			s.end(ctx.Err())
		case <-s.beats:
			s.heartbeat(ctx)
		case <-s.batches:
			if err := s.run.sendLog(ctx); err != nil {
				s.failed(err)
			}
		case <-s.limit:
			s.limit = nil
			s.capReached()
		case <-s.metered:
			s.metered = nil
			s.meterStop()
		case <-s.kill:
			s.kill = nil
			// A wait before an adapter starts has no process to kill.
			if s.process == nil {
				continue
			}
			if err := killGroup(s.process); err != nil {
				s.run.log.note("the adapter could not be killed: %v", err)
			}
		}
	}
}

// takeLease takes the renewal of the lease over from the keeper and starts
// the heartbeats of the supervision. The first one is due one interval after
// the claim or the last heartbeat that renewed the lease, so that the time
// before the supervision counts; takeLease reports whether it is due at
// once, as it is for a supervision that beats first.
func (s *supervisor) takeLease() bool {
	s.run.pause()
	s.run.countLease()
	first := time.Until(s.run.nextBeat())
	now := s.beatFirst || first <= 0
	if now {
		first = heartbeatInterval(s.run.timeout)
	}
	s.beat = time.NewTicker(first)
	s.beats = s.beat.C
	return now
}

// handLeaseBack stops the heartbeats of the supervision and hands the
// renewal of the lease back to the keeper, unless the invocation ended.
func (s *supervisor) handLeaseBack(ctx context.Context) {
	s.beat.Stop()
	if s.ex.ended == nil {
		s.run.keep(ctx)
	}
}

// applySeen applies what a heartbeat of the keeper brought before the
// supervision started: a cancel request, and for a supervision that waits
// for the reviews, the word that they are available.
func (s *supervisor) applySeen() {
	if c := s.run.cancelSeen; c != nil {
		s.run.cancelSeen = nil
		s.cancel(c)
	}
	if s.available != nil && s.run.reviewsSeen {
		s.run.reviewsSeen = false
		s.available()
	}
}

// finish records how the adapter's wait ended and, for a supervision that
// beats last, renews the lease once more so that a cancel request sent
// during the wait is seen before anything starts after it.
func (s *supervisor) finish(ctx context.Context, err error) *execution {
	s.ex.waitErr = err
	if s.beatLast && !s.ex.cancelled && s.ex.ended == nil {
		s.heartbeat(ctx)
	}
	return &s.ex
}

// heartbeat renews the lease, stops the adapter when the response carries
// a cancel request, and ends the invocation when the call fails.
func (s *supervisor) heartbeat(ctx context.Context) {
	// The next heartbeat is due one interval after this one, also when
	// this one fails.
	s.beat.Reset(heartbeatInterval(s.run.timeout))
	sent := time.Now()
	res, err := s.run.cfg.Service.Heartbeat(ctx, s.run.heartbeatRequest())
	if err != nil {
		s.failed(fmt.Errorf("runner: a heartbeat of %s: %w", s.run.doc.GetInvocation(), err))
		return
	}
	if s.run.renew(sent, res) {
		s.beat.Reset(heartbeatInterval(s.run.timeout))
	}
	if res.GetReviewsAvailable() && s.available != nil {
		s.available()
	}
	if res.GetCancel() != nil {
		s.cancel(res.GetCancel())
	}
}

// cancel stops the adapter for the cancel request c, unless a cancel or the
// wall-time limit already stopped it.
func (s *supervisor) cancel(c *runnerv1alpha1.HeartbeatResponse_Cancel) {
	if s.ex.cancelled || s.ex.capped {
		return
	}
	s.ex.cancelled = true
	s.run.log.note("%s asked to cancel the invocation %s", c.GetRequestedBy(), s.run.doc.GetInvocation())
	s.stop()
}

// failed handles the error of a heartbeat or a log batch. While the
// control plane cannot be reached, the adapter runs on until the lease
// would end, counted from the claim or the last heartbeat that renewed it;
// then, or at once for any other error, such as a lease that is not
// current, the invocation ends without a report (decision 0205).
func (s *supervisor) failed(err error) {
	if connect.CodeOf(err) != connect.CodeUnavailable {
		s.end(err)
		return
	}
	leaseEnd := s.run.leaseEnd()
	if !time.Now().Before(leaseEnd) {
		s.end(fmt.Errorf("runner: the lease of %s ended at %s while the control plane could not be reached: %w",
			s.run.doc.GetInvocation(), leaseEnd.Format(time.RFC3339Nano), err))
		return
	}
	s.run.log.note("the control plane could not be reached; the lease of %s ends at %s: %v",
		s.run.doc.GetInvocation(), leaseEnd.Format(time.RFC3339Nano), err)
}

// capReached stops the adapter when the wall time reaches the budget's
// seconds, unless a cancel already stopped it (decision 0193).
func (s *supervisor) capReached() {
	if s.ex.cancelled || s.ex.capped {
		return
	}
	s.ex.capped = true
	s.run.log.note("the invocation %s reached its wall-time limit of %d s", s.run.doc.GetInvocation(), s.run.budget.GetSeconds())
	s.stop()
}

// meterStop stops the adapter when the runner's count of its usage figures
// reaches the token or cost cap, which is cap reached unless a cancel or
// the wall-time limit already stopped it, or when a figure cannot be
// priced, which fails the invocation (decision 0241).
func (s *supervisor) meterStop() {
	if err := s.run.meter.failure(); err != nil {
		s.run.log.note("the runner stops the adapter of %s: %v", s.run.doc.GetInvocation(), err)
		s.stop()
		return
	}
	if s.ex.cancelled || s.ex.capped {
		return
	}
	s.ex.capped = true
	tokens, microdollars := s.run.meter.current()
	s.run.log.note("the invocation %s reached its token or cost cap with %d tokens and %d microdollars that the runner counted from the adapter's usage figures (decision 0241)",
		s.run.doc.GetInvocation(), tokens, microdollars)
	s.stop()
}

// end ends the invocation without a report, with err: it stops the
// heartbeats and log batches and the adapter.
func (s *supervisor) end(err error) {
	if s.ex.ended == nil {
		s.ex.ended = err
	}
	s.beats, s.batches = nil, nil
	s.stop()
}

// stop asks the adapter to stop by closing its standard input, and starts
// the grace period, after which the runner kills it and the processes it
// started (decisions 0035 and 0158). Standard input closes after the invocation line is written, so
// that the adapter always gets the invocation; an adapter that does not
// read it is killed after the grace period, which ends the write.
func (s *supervisor) stop() {
	if s.kill != nil {
		return
	}
	go func() {
		<-s.written
		_ = s.stdin.Close()
	}()
	s.kill = time.After(s.run.cfg.Grace)
}

// heartbeatInterval is the time between heartbeats for the lease timeout:
// a third of it, so that two heartbeats can fail before the lease ends.
func heartbeatInterval(timeout time.Duration) time.Duration {
	if d := timeout / 3; d > 0 {
		return d
	}
	return time.Second
}

// judge checks how the adapter's run ended and fills result: the usage,
// the resulting tree, which a check has only when it returns one
// (decision 0282), and the structured output. The usage is the gateway's
// totals with the measured wall time (decision 0230), or on the sign-in
// path the runner's count of the adapter's usage figures, or of its
// result's usage when it passed none (decision 0241). It returns the
// outcome, with the reason when the invocation failed. A failed
// invocation's result holds at most the usage and the refusals that the
// harness reported (decision 0249). An agent run that ends failed or cap
// reached, and was not cancelled, also keeps the workspace's tree, so that
// a retry continues from the work that it left, unless the tree cannot be
// computed or changed a path outside the allowed paths; it has no
// structured output (decisions 0348 and 0351). Only an invocation that
// succeeded has output files.
func (r *run) judge(ctx context.Context, ex *execution, mt protoreflect.MessageType, work, index string, totals GatewayTotals, result *eventsv1alpha1.InvocationResult) (eventsv1alpha1.InvocationFinished_Outcome, error) {
	outcome, err := r.settle(ctx, ex, mt, work, index, totals, result)
	if err != nil {
		// A tree that failed the confinement check is not computed again.
		var te *treeError
		if !errors.As(err, &te) {
			r.keepTreeOfFailedRun(ctx, ex, outcome, work, index, result)
		}
	}
	return outcome, err
}

// treeError is the error of a resulting tree that could not be computed or
// that changed a path outside the allowed paths.
type treeError struct{ err error }

func (e *treeError) Error() string { return e.err.Error() }
func (e *treeError) Unwrap() error { return e.err }

// keepTreeOfFailedRun puts the workspace's tree in result when the
// invocation is an agent run that ended failed or cap reached and was not
// cancelled: the work that it left, which the retry continues (decision
// 0348). When the tree cannot be computed, or changed a path outside the
// allowed paths, the outcome stays and the log says why there is no tree.
func (r *run) keepTreeOfFailedRun(ctx context.Context, ex *execution, outcome eventsv1alpha1.InvocationFinished_Outcome, work, index string, result *eventsv1alpha1.InvocationResult) {
	if ex.cancelled || !r.failedAgentRun(outcome) {
		return
	}
	tree, err := r.resultingTree(ctx, work, index)
	if err != nil {
		r.log.note("the invocation %s keeps no tree of its work: %v", r.doc.GetInvocation(), err)
		return
	}
	result.Tree = tree
}

// failedAgentRun reports whether the invocation is an agent run and outcome
// is failed or cap reached.
func (r *run) failedAgentRun(outcome eventsv1alpha1.InvocationFinished_Outcome) bool {
	return r.doc.GetComponent().GetKind() == harnessv1alpha1.Component_KIND_AGENT_RUN &&
		(outcome == eventsv1alpha1.InvocationFinished_OUTCOME_FAILED || outcome == eventsv1alpha1.InvocationFinished_OUTCOME_CAP_REACHED)
}

// settle is judge except for the tree that an agent run keeps when a step
// after its tree fails.
func (r *run) settle(ctx context.Context, ex *execution, mt protoreflect.MessageType, work, index string, totals GatewayTotals, result *eventsv1alpha1.InvocationResult) (eventsv1alpha1.InvocationFinished_Outcome, error) {
	res, resErr := resultOf(ex)
	capReached, failed := r.usage(ex, res, totals, result)
	if resErr != nil {
		return failed, resErr
	}
	if r.meter != nil {
		if err := r.meter.failure(); err != nil {
			return eventsv1alpha1.InvocationFinished_OUTCOME_FAILED, err
		}
	}
	r.noteResult(res, result)
	var tree string
	if r.returnsTree() {
		var err error
		if tree, err = r.resultingTree(ctx, work, index); err != nil {
			return failed, &treeError{err}
		}
	}
	output, err := r.outputOf(mt, res)
	if err != nil {
		return failed, err
	}
	outcome, err := outcomeOf(res.GetStatus(), ex.cancelled || ex.capped)
	if err != nil {
		return failed, err
	}
	if capReached {
		outcome = eventsv1alpha1.InvocationFinished_OUTCOME_CAP_REACHED
	}
	// The output files are uploaded last, and only for an invocation that
	// succeeded, so that the blob store gets none of an invocation that
	// failed, reached a cap or was cancelled (decision 0351).
	var files []*eventsv1alpha1.InvocationResult_OutputFile
	if outcome == eventsv1alpha1.InvocationFinished_OUTCOME_SUCCEEDED {
		if files, err = r.upload(ctx, work, res.GetOutputFiles()); err != nil {
			return failed, err
		}
	}
	if r.failedAgentRun(outcome) {
		output = ""
	}
	result.Tree, result.Output, result.OutputFiles = tree, output, files
	return outcome, nil
}

// noteResult puts the refusals of the adapter's result res in result and
// notes them, the provider's limit and the adapter's own usage in the log.
// The refusals stay in the result whatever the outcome, because they can
// say why the run failed (decision 0249).
func (r *run) noteResult(res *harnessv1alpha1.Result, result *eventsv1alpha1.InvocationResult) {
	if refusals := res.GetRefusals(); len(refusals) > 0 {
		result.Refusals = cloneRefusals(refusals)
		r.maskRefusals(result.Refusals)
		r.log.note("the harness refused: %s (decision 0249)", shared.Refusals(refusals))
	}
	if res.GetStatus() == harnessv1alpha1.Result_STATUS_LIMITED {
		r.log.note("the provider's usage or rate limit stopped the run of %s (decision 0249)", r.doc.GetInvocation())
	}
	r.noteAdapterUsage(res.GetUsage())
}

// upload stores each of the output files paths, relative to the workspace
// work and separated by slashes, in the blob store, and returns them with
// their hashes, each path cleaned (decision 0160). A path that is not
// local to the workspace, a link that leads out of it and a path that is
// not a regular file are refused.
func (r *run) upload(ctx context.Context, work string, paths []string) ([]*eventsv1alpha1.InvocationResult_OutputFile, error) {
	if len(paths) == 0 {
		return nil, nil
	}
	// The root refuses a path, a link included, that leads out of the
	// workspace.
	root, err := os.OpenRoot(work)
	if err != nil {
		return nil, fmt.Errorf("the workspace could not be opened for the output files: %w", err)
	}
	defer func() { _ = root.Close() }()
	files := make([]*eventsv1alpha1.InvocationResult_OutputFile, 0, len(paths))
	for _, p := range paths {
		name := filepath.FromSlash(p)
		if !filepath.IsLocal(name) {
			return nil, fmt.Errorf("the output file %q is not a path in the workspace", p)
		}
		hash, err := r.put(ctx, root, name)
		if err != nil {
			return nil, fmt.Errorf("the output file %q: %w", p, err)
		}
		files = append(files, &eventsv1alpha1.InvocationResult_OutputFile{Path: path.Clean(p), BlobHash: hash})
	}
	return files, nil
}

// put stores the regular file name of root in the blob store and returns
// its hash.
func (r *run) put(ctx context.Context, root *os.Root, name string) (string, error) {
	f, err := root.Open(name)
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("it is not a regular file but %v", info.Mode().Type())
	}
	hash, err := r.cfg.Blobs.Put(ctx, f)
	if err != nil {
		return "", fmt.Errorf("the blob store: %w", err)
	}
	return hash, nil
}

// resultOf returns the adapter's result, which the runner read from its
// standard output with unknown fields refused. A non-zero exit status, a
// missing result, a line that does not parse and a line after the result
// are errors (decisions 0158 and 0252).
func resultOf(ex *execution) (*harnessv1alpha1.Result, error) {
	if ex.waitErr != nil {
		return nil, fmt.Errorf("the adapter ended with %w", ex.waitErr)
	}
	if ex.readErr != nil {
		return nil, ex.readErr
	}
	return ex.result, nil
}

// cloneRefusals returns a copy of refusals, so that the result shares
// nothing with the adapter's.
func cloneRefusals(refusals []*harnessv1alpha1.Refusal) []*harnessv1alpha1.Refusal {
	out := make([]*harnessv1alpha1.Refusal, len(refusals))
	for i, r := range refusals {
		out[i] = proto.CloneOf(r)
	}
	return out
}

// usage sets the usage of result: the gateway's totals, or on the sign-in
// path the runner's count, with the measured wall time. It returns whether
// the outcome is cap reached, and the outcome of the invocation if it
// fails: cancelled, cap reached or failed.
func (r *run) usage(ex *execution, res *harnessv1alpha1.Result, totals GatewayTotals, result *eventsv1alpha1.InvocationResult) (bool, eventsv1alpha1.InvocationFinished_Outcome) {
	if r.meter != nil {
		totals = r.signInTotals(res)
	} else if totals.CapReached {
		r.log.note("the model gateway refused a call of %s at its token or cost cap (decision 0228)", r.doc.GetInvocation())
	}
	result.Usage = &eventsv1alpha1.InvocationResult_Usage{
		Tokens: totals.Tokens, CostMicrodollars: totals.CostMicrodollars,
		Seconds: int64((ex.elapsed + time.Second - 1) / time.Second),
	}
	// A cancel outranks a cap: the person asked to stop the run.
	capReached := !ex.cancelled && (ex.capped || totals.CapReached)
	switch {
	case ex.cancelled:
		return capReached, eventsv1alpha1.InvocationFinished_OUTCOME_CANCELLED
	case capReached:
		return capReached, eventsv1alpha1.InvocationFinished_OUTCOME_CAP_REACHED
	}
	return capReached, eventsv1alpha1.InvocationFinished_OUTCOME_FAILED
}

// signInTotals returns the usage of an agent run on the sign-in path: the
// runner's count of the usage figures, or the usage of the result res when
// the adapter passed none. It checks the caps on that usage, which for an
// adapter that passed no figures is when the run ends (decision 0241).
func (r *run) signInTotals(res *harnessv1alpha1.Result) GatewayTotals {
	c := r.meter.count(res)
	if c.figures == 0 && c.capReached {
		r.log.note("the usage of %s reached its token or cost cap when the run ended, with %d tokens and %d microdollars (decision 0241)",
			r.doc.GetInvocation(), c.tokens, c.microdollars)
	}
	return GatewayTotals{Tokens: c.tokens, CostMicrodollars: c.microdollars, CapReached: c.capReached}
}

// noteAdapterUsage writes the usage that the adapter reported in its
// result to the log, and says which usage the result holds instead.
func (r *run) noteAdapterUsage(u *harnessv1alpha1.Usage) {
	if u == nil {
		return
	}
	why := "the usage is the model gateway's totals (decision 0230)"
	if r.meter != nil {
		why = "the usage is the runner's count of its usage figures (decision 0241)"
		if c := r.meter.count(nil); c.figures == 0 {
			why = "it passed no usage figures, so the usage is the result's and the caps are checked when the run ends (decision 0241)"
		}
	}
	r.log.note("the adapter reported %d tokens, %d microdollars and %d s; %s", u.GetTokens(), u.GetCostMicrodollars(), u.GetSeconds(), why)
}

// passUsage writes a usage figure that the adapter passed while it ran to
// the log, and on the sign-in path counts it (decision 0241).
func (r *run) passUsage(u *harnessv1alpha1.UsageFigure) {
	r.logUsage(u)
	if r.meter != nil {
		r.meter.add(u)
	}
}

// logUsage writes a usage figure that the adapter passed while it ran to
// the log (decision 0241).
func (r *run) logUsage(u *harnessv1alpha1.UsageFigure) {
	var extra strings.Builder
	if u.GetSpeed() != "" {
		fmt.Fprintf(&extra, ", speed %s", u.GetSpeed())
	}
	if u.GetInferenceGeo() != "" {
		fmt.Fprintf(&extra, ", inference geography %s", u.GetInferenceGeo())
	}
	r.log.note("the adapter passed the usage of a call to %s: %d input, %d five-minute cache write, %d one-hour cache write, %d cache read and %d output tokens, %d web searches%s",
		u.GetModel(), u.GetInputTokens(), u.GetFiveMinuteCacheWriteTokens(), u.GetOneHourCacheWriteTokens(),
		u.GetCacheReadTokens(), u.GetOutputTokens(), u.GetWebSearches(), extra.String())
}

// parseOutput parses the structured output of res strictly into a new
// message of the type mt, so that an unknown field fails, and returns its
// protojson (decision 0160). A completed run must have an output when the
// document names a message, and no run may have one when it names none.
func parseOutput(mt protoreflect.MessageType, res *harnessv1alpha1.Result) (string, error) {
	out := res.GetOutput()
	switch {
	case mt == nil && out != "":
		return "", errors.New("the adapter wrote a structured output, but the invocation names no output message")
	case mt == nil:
		return "", nil
	case out == "" && res.GetStatus() == harnessv1alpha1.Result_STATUS_COMPLETED:
		return "", fmt.Errorf("the adapter completed without the structured output %s", mt.Descriptor().FullName())
	case out == "":
		return "", nil
	}
	msg := mt.New().Interface()
	if err := protojson.Unmarshal([]byte(out), msg); err != nil {
		return "", fmt.Errorf("the structured output does not parse as %s: %w", mt.Descriptor().FullName(), err)
	}
	parsed, err := protojson.Marshal(msg)
	if err != nil {
		return "", err
	}
	return string(parsed), nil
}

// outcomeOf returns the outcome of a run that ended with status, when the
// runner asked the adapter to stop or not. A run that the runner asked to
// stop on a cancel is cancelled whatever its status (decision 0035); the
// caller makes one stopped at its wall-time limit cap reached.
func outcomeOf(status harnessv1alpha1.Result_Status, stopped bool) (eventsv1alpha1.InvocationFinished_Outcome, error) {
	switch {
	case status == harnessv1alpha1.Result_STATUS_UNSPECIFIED:
		return 0, errors.New("the adapter's result has no status")
	case stopped:
		return eventsv1alpha1.InvocationFinished_OUTCOME_CANCELLED, nil
	case status == harnessv1alpha1.Result_STATUS_COMPLETED:
		return eventsv1alpha1.InvocationFinished_OUTCOME_SUCCEEDED, nil
	case status == harnessv1alpha1.Result_STATUS_FAILED:
		return eventsv1alpha1.InvocationFinished_OUTCOME_FAILED, nil
	case status == harnessv1alpha1.Result_STATUS_LIMITED:
		// The run fails with the limit as its reason (decision 0249).
		return eventsv1alpha1.InvocationFinished_OUTCOME_FAILED, nil
	case status == harnessv1alpha1.Result_STATUS_STOPPED:
		return 0, errors.New("the adapter stopped, but the runner did not ask it to")
	}
	return 0, fmt.Errorf("the adapter's result has the status %v", status)
}

// returnsTree reports whether the invocation's result carries the
// workspace's tree: every invocation but a check, and a check whose
// document says it does, as the archive step's does. The runner drops the
// file changes of any other check (decisions 0278 and 0282).
func (r *run) returnsTree() bool {
	return r.doc.GetComponent().GetKind() != harnessv1alpha1.Component_KIND_CHECK || r.doc.GetReturnsTree()
}

// resultingTree computes the tree of the workspace and fails when it
// changes a file outside the allowed paths (decision 0159). It returns ""
// when the tree is the input tree, because the invocation changed no code
// (decision 0162).
func (r *run) resultingTree(ctx context.Context, work, index string) (string, error) {
	input := r.doc.GetInput().GetTree()
	tree, err := r.repo.writeTree(ctx, work, index)
	if err != nil {
		return "", fmt.Errorf("the resulting tree could not be computed: %w", err)
	}
	paths, err := r.repo.changed(ctx, input, tree)
	if err != nil {
		return "", err
	}
	globs := r.doc.GetCapabilities().GetWritePaths()
	out, err := outside(paths, globs)
	if err != nil {
		return "", err
	}
	if len(out) > 0 {
		return "", fmt.Errorf("the adapter wrote %q, outside the allowed paths %q (decision 0159)", out, globs)
	}
	// Once plan review has passed the plan, no agent run writes the
	// requirements of its change; a check, such as the archive step, is not
	// affected (decision 0328).
	if r.doc.GetComponent().GetKind() != harnessv1alpha1.Component_KIND_CHECK {
		fixed := r.doc.GetFixedPaths()
		hit, err := within(paths, fixed)
		if err != nil {
			return "", err
		}
		if len(hit) > 0 {
			return "", fmt.Errorf("the adapter wrote %q, which plan review fixed with the paths %q (decision 0328)", hit, fixed)
		}
	}
	if tree == input {
		return "", nil
	}
	return tree, nil
}
