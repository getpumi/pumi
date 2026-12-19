// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Pumi Authors

package runner

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"
	"syscall"
	"time"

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
	// started is when the adapter started, from which the wall-time limit and
	// the usage's seconds run, the evidence check included (requirements ELM-001
	// and ELM-002).
	started time.Time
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

// copyName is the name of the copy of a checked program in the invocation's
// directory.
const copyName = "program"

// checkedProgram is the program that the runner checked and starts: a copy of
// the bytes that it hashed, which only the runner can read (requirement
// CST-001).
type checkedProgram struct {
	// name is the configured path of the program, which the adapter is started
	// as and the log names.
	name string
	// copyPath is the path of the copy in the invocation's directory, which
	// starts it, or "" once close removed it.
	copyPath string
	// file is the copy, open read-only, as it was when it was hashed.
	file *os.File
}

// copyChecked copies the executable at path once, after following its links,
// to a new file copyName with the mode 0500 in the directory dir, which is
// outside the workspace and which only the runner's user can read, and hashes
// the copy. It returns the copy, open read-only, with its SHA-256 in lowercase
// hexadecimal. The runner has not yet compared the SHA-256 with the pin: close
// removes the copy of one that does not match, and the copy of one that does is
// the program that is started, by its name, so that a program that looks up its
// own path, or a script that its interpreter opens by path, finds it.
func copyChecked(dir, path string) (*checkedProgram, string, error) {
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return nil, "", err
	}
	// The files are opened through roots, because gosec reports a path built
	// from a variable (G304).
	from, err := os.OpenRoot(filepath.Dir(resolved))
	if err != nil {
		return nil, "", err
	}
	defer func() { _ = from.Close() }()
	src, err := from.Open(filepath.Base(resolved))
	if err != nil {
		return nil, "", err
	}
	defer func() { _ = src.Close() }()
	to, err := os.OpenRoot(dir)
	if err != nil {
		return nil, "", err
	}
	defer func() { _ = to.Close() }()
	file, err := writeCopy(to, src)
	if err != nil {
		return nil, "", err
	}
	// The copy is hashed through the descriptor that holds it, which is the
	// file that is started (decision 0679). Nothing else reads the
	// descriptor, so its offset does not matter.
	h := sha256.New()
	if _, err := io.Copy(h, file); err != nil {
		_ = file.Close()
		_ = to.Remove(copyName)
		return nil, "", err
	}
	return &checkedProgram{name: path, copyPath: filepath.Join(dir, copyName), file: file}, hex.EncodeToString(h.Sum(nil)), nil
}

// writeCopy copies src to the new executable file copyName of root, with the
// mode 0500, and returns the file open read-only. The read-only descriptor is
// opened before the writer is closed, so that it is the file that was written.
// The descriptor that writes the file is open only while syscall.ForkLock is
// held for writing, so that no process that another goroutine forks inherits
// it before it executes another program, which would make the start of the
// copy fail with ETXTBSY. The lock is held for the whole copy, the read of src
// included, so every start of a process of the runner waits for it. The copy is
// made by io.Copy from file to file, which on Linux lets the kernel copy the
// data with copy_file_range where the file system allows it, and otherwise
// copies through a buffer of 32 KiB, so the runner never holds the whole
// program in memory (getpumi/pumi#360).
func writeCopy(root *os.Root, src *os.File) (*os.File, error) {
	syscall.ForkLock.Lock()
	defer syscall.ForkLock.Unlock()
	w, err := root.OpenFile(copyName, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o500)
	if err != nil {
		return nil, err
	}
	var file *os.File
	_, err = io.Copy(w, src)
	if err == nil {
		file, err = root.Open(copyName)
	}
	if cerr := w.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		if file != nil {
			_ = file.Close()
		}
		_ = root.Remove(copyName)
		return nil, err
	}
	return file, nil
}

// close closes the copy and removes its name, if it still has one. It does
// nothing for a program that is nil, and may be called again.
func (p *checkedProgram) close() {
	if p == nil {
		return
	}
	_ = p.file.Close()
	if p.copyPath != "" {
		_ = os.Remove(p.copyPath)
		p.copyPath = ""
	}
}

// execute starts the checked program as the adapter in the workspace with the
// harness invocation inv as one line on its standard input and supervises it
// until it exits. The runner starts the copy by its name in the invocation's
// directory, with the configured path as the adapter's name, and removes the
// copy when the adapter exited. Its standard error is the log (requirement
// CST-001).
func (r *run) execute(ctx context.Context, program *checkedProgram, inv *harnessv1alpha1.Invocation) (*execution, error) {
	defer program.close()
	line, err := protojson.Marshal(inv)
	if err != nil {
		return nil, fmt.Errorf("the harness invocation could not be written: %w", err)
	}
	stdout := &stdoutReader{usage: r.passUsage}
	cmd := &exec.Cmd{
		Path: program.copyPath, Args: []string{program.name}, Dir: inv.GetWorkspace(),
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
		if errors.Is(err, fs.ErrPermission) {
			return nil, fmt.Errorf("the adapter %s could not start from its copy %s: the copy is run from the work directory %s, which must allow running programs (a mount that does not gives \"permission denied\"): %w",
				program.name, program.copyPath, r.cfg.WorkDir, err)
		}
		return nil, fmt.Errorf("the adapter %s could not start from its copy %s: %w", program.name, program.copyPath, err)
	}
	started := time.Now()
	r.spend.adapterStarted(started)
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
	ex.started, ex.elapsed = started, time.Since(started)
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
	// lateCancelNoted is set once the log notes a cancel request that came
	// after a stop for a limit.
	lateCancelNoted bool
}

// supervise runs until the adapter exits and returns how it ended. It
// stops the run's keeper and renews the lease itself while it runs, and
// starts the keeper again after, unless the invocation ended (decision
// 0666).
func (s *supervisor) supervise(ctx context.Context) *execution {
	s.run.stopKeeper()
	defer s.restartKeeper(ctx)
	var beatNow bool
	s.beat, beatNow = s.run.heartbeats(s.beatFirst)
	defer s.beat.Stop()
	s.beats = s.beat.C
	s.logs = time.NewTicker(s.run.cfg.LogInterval)
	defer s.logs.Stop()
	s.batches = s.logs.C
	s.applyKept()
	if s.wall > 0 {
		limit, stopLimit := s.run.cfg.timers.wallLimit(s.wall)
		defer stopLimit()
		s.limit = limit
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
			// A wait before an adapter starts and the resolution of the quotes
			// have no process to kill. What stops a resolution that does not end
			// after the grace period is the parser host's own time limit on a
			// parser (a minute by default).
			if s.process == nil {
				continue
			}
			if err := killGroup(s.process); err != nil {
				s.run.log.note("the adapter could not be killed: %v", err)
			}
		}
	}
}

// restartKeeper starts the run's keeper again after the supervision, unless
// the invocation ended.
func (s *supervisor) restartKeeper(ctx context.Context) {
	if s.ex.ended == nil {
		s.run.startKeeper(ctx)
	}
}

// heartbeats returns the ticker of a supervision's heartbeats, after the
// keeper stopped. The first heartbeat is due one interval after the claim
// or the last heartbeat that renewed the lease, so that the time before the
// supervision counts; heartbeats reports whether it is due at once, as it
// is for a supervision that beats first.
func (r *run) heartbeats(beatFirst bool) (*time.Ticker, bool) {
	r.countLease()
	first := time.Until(r.nextBeat())
	now := beatFirst || first <= 0
	if now {
		first = heartbeatInterval(r.leaseTimeout)
	}
	return time.NewTicker(first), now
}

// applyKept applies what the keeper's heartbeats brought before the
// supervision started, which the run holds since the keeper stopped: the
// end of the lease, a cancel request, and for a supervision that waits for
// the reviews, the word that they are available.
func (s *supervisor) applyKept() {
	if s.run.lost != nil {
		s.end(s.run.lost)
		return
	}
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
// a cancel request, and ends the invocation when the call fails. The call is
// given up when the lease would end, as the keeper's is.
func (s *supervisor) heartbeat(ctx context.Context) {
	res, err := s.run.heartbeatByLeaseEnd(ctx)
	// The next heartbeat is due one interval after this one, with the
	// timeout that it gave, also when it failed.
	s.beat.Reset(heartbeatInterval(s.run.leaseTimeout))
	if err != nil {
		s.failed(err)
		return
	}
	if res.GetReviewsAvailable() && s.available != nil {
		s.available()
	}
	if res.GetCancel() != nil {
		s.cancel(res.GetCancel())
	}
}

// cancel stops the adapter for the cancel request c, unless a cancel or the
// wall-time limit already stopped it. A request that comes after a stop for a
// limit changes nothing, as the outcome of that stop outranks it (requirement
// END-003), and is noted once, which the control plane repeats with each
// heartbeat, so that the log shows that the runner saw it.
func (s *supervisor) cancel(c *runnerv1alpha1.HeartbeatResponse_Cancel) {
	if s.ex.capped && !s.ex.cancelled && !s.lateCancelNoted {
		s.lateCancelNoted = true
		s.run.log.note("%s asked to cancel the invocation %s after the runner stopped it for a limit; the outcome stays cap reached (requirement END-003)", c.GetRequestedBy(), s.run.doc.GetInvocation())
	}
	if s.ex.cancelled || s.ex.capped {
		return
	}
	s.ex.cancelled = true
	s.run.log.note("%s asked to cancel the invocation %s", c.GetRequestedBy(), s.run.doc.GetInvocation())
	s.stop()
}

// failed handles the error of a heartbeat or a log batch. While the
// control plane cannot be reached, or does not answer a call by the lease
// end, at which the call is given up, the adapter runs on until the lease
// would end, counted from the claim or the last heartbeat that renewed it;
// then, or at once for any other error, such as a lease that is not
// current, the invocation ends without a report (decision 0205).
func (s *supervisor) failed(err error) {
	if lost := s.run.lostBy(err); lost != nil {
		s.end(lost)
		return
	}
	s.run.log.note("the control plane could not be reached; the lease of %s ends at %s: %v",
		s.run.doc.GetInvocation(), s.run.leaseEnd().Format(time.RFC3339Nano), err)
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
	_, tokens, microdollars := s.run.meter.seen()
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
	// The timer is not stopped: it outlives a supervision that ends before it,
	// as the stop request does, and a later supervision of the same supervisor
	// receives its end.
	s.kill, _ = s.run.cfg.timers.graceEnd(s.run.cfg.Grace)
}

// settled is what settle collects of an adapter's run besides its ending: the
// output files that the adapter reported, which only an invocation that
// succeeded uploads, and why the workspace's tree could not be computed.
type settled struct {
	ending
	files   []string
	treeErr error
}

// settle collects the facts of how the adapter's run ended, none of which it
// turns into an outcome (decide does), and fills result with them: the usage,
// the refusals of the result the adapter wrote, whatever its exit (decision
// 0249), the resulting tree, which a check has only when it returns one
// (decision 0282), and the structured output. The usage is the gateway's
// totals with the measured wall time (decision 0230), or on the sign-in path
// the runner's count of the adapter's usage figures, or of its result's usage
// when it passed none (decision 0241); it is none when the totals could not be
// read. What the invocation keeps of the tree and the output is for keepFor to
// say once the outcome is final.
func (r *run) settle(ctx context.Context, ex *execution, mt protoreflect.MessageType, work, index string, totals GatewayTotals, totalsErr error, result *eventsv1alpha1.InvocationResult) settled {
	s := settled{ending: ending{
		cancelled: ex.cancelled, capped: ex.capped, totalsErr: totalsErr, readErr: ex.readErr, status: ex.result.GetStatus(),
	}}
	if ex.waitErr != nil {
		s.waitErr = fmt.Errorf("the adapter ended with %w", ex.waitErr)
	}
	if totalsErr == nil {
		s.gatewayCap = r.usage(ex.result, totals, result)
	}
	if r.meter != nil {
		s.unpriced = r.meter.failure()
	}
	res := ex.result
	if res != nil {
		r.noteResult(res, result)
		s.files = res.GetOutputFiles()
	}
	if r.returnsTree() {
		tree, err := r.resultingTree(ctx, work, index)
		if err != nil {
			s.treeErr, s.later = err, err
		}
		result.Tree = tree
	}
	if res != nil {
		output, err := r.outputOf(mt, res)
		if err != nil && s.later == nil {
			s.later = err
		}
		result.Output = output
	}
	return s
}

// keepFor leaves in result what an invocation with the final outcome keeps
// (requirements END-005 and END-006, decisions 0348 and 0351), the one place
// that says it. An invocation that succeeded keeps what it has. Any other
// invocation has no output files. An agent run has no structured output either,
// and any other invocation keeps its output only when its result was read: when
// the adapter exited with status 0 and wrote a result, its usage could be
// counted and no step after it failed (ending.read). The tree follows that
// rule, with one more: when the result was not read, an agent run that ended
// failed or cap reached, and was not cancelled, keeps the workspace's tree
// all the same, so that a retry continues from the work that it left (decision
// 0348). A tree that could not be computed, or changed a path outside the
// allowed paths, is none, which the log says. reason is why the invocation
// failed, when it did.
func (r *run) keepFor(result *eventsv1alpha1.InvocationResult, outcome eventsv1alpha1.InvocationFinished_Outcome, s settled, reason error) {
	if s.treeErr != nil && !errors.Is(reason, s.treeErr) {
		r.log.note("the invocation %s keeps no tree of its work: %v", r.doc.GetInvocation(), s.treeErr)
	}
	if outcome == eventsv1alpha1.InvocationFinished_OUTCOME_SUCCEEDED {
		return
	}
	result.OutputFiles = nil
	agentRun := r.doc.GetComponent().GetKind() == harnessv1alpha1.Component_KIND_AGENT_RUN
	failedOrCapped := outcome == eventsv1alpha1.InvocationFinished_OUTCOME_FAILED || outcome == eventsv1alpha1.InvocationFinished_OUTCOME_CAP_REACHED
	read := s.read()
	if agentRun || !read {
		result.Output = ""
	}
	// The tree of the work of an agent run that was stopped, not cancelled, is
	// kept even when the run's result was not read (decision 0348).
	if !read && (!agentRun || !failedOrCapped || s.cancelled) {
		result.Tree = ""
	}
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
// not a regular file are refused, and every path is checked before the first is
// stored, so that the blob store gets none of the files of an invocation that
// fails because of one (requirement END-005).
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
	for _, p := range paths {
		name := filepath.FromSlash(p)
		if !filepath.IsLocal(name) {
			return nil, fmt.Errorf("the output file %q is not a path in the workspace", p)
		}
		f, err := openRegular(root, name)
		if err != nil {
			return nil, fmt.Errorf("the output file %q: %w", p, err)
		}
		_ = f.Close()
	}
	files := make([]*eventsv1alpha1.InvocationResult_OutputFile, 0, len(paths))
	for _, p := range paths {
		hash, err := r.put(ctx, root, filepath.FromSlash(p))
		if err != nil {
			return nil, fmt.Errorf("the output file %q: %w", p, err)
		}
		files = append(files, &eventsv1alpha1.InvocationResult_OutputFile{Path: path.Clean(p), BlobHash: hash})
	}
	return files, nil
}

// openRegular opens the regular file name of root, and refuses any other.
func openRegular(root *os.Root, name string) (*os.File, error) {
	f, err := root.Open(name)
	if err != nil {
		return nil, err
	}
	info, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return nil, err
	}
	if !info.Mode().IsRegular() {
		_ = f.Close()
		return nil, fmt.Errorf("it is not a regular file but %v", info.Mode().Type())
	}
	return f, nil
}

// put stores the regular file name of root in the blob store and returns
// its hash.
func (r *run) put(ctx context.Context, root *os.Root, name string) (string, error) {
	f, err := openRegular(root, name)
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()
	hash, err := r.cfg.Blobs.Put(ctx, f)
	if err != nil {
		return "", fmt.Errorf("the blob store: %w", err)
	}
	return hash, nil
}

// resultOf returns the adapter's result of a run that decides no outcome, such
// as a merge status, which the runner read from its standard output with
// unknown fields refused. A non-zero exit status, a missing result, a line that
// does not parse and a line after the result are errors (decisions 0158 and
// 0252).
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
// path the runner's count. It leaves the seconds to finish, which writes them
// once for every outcome (requirement ELM-002). It reports whether that usage
// reaches a token or cost cap, which the gateway counted or the runner did. On
// the sign-in path it hands the settled count to spend, so that the heartbeats
// of an evidence check carry it, also when the adapter passed no figures and
// the count is that of its result (requirement SPD-001).
func (r *run) usage(res *harnessv1alpha1.Result, totals GatewayTotals, result *eventsv1alpha1.InvocationResult) bool {
	if r.meter != nil {
		totals = r.signInTotals(res)
		r.spend.closed(totals)
	} else if totals.CapReached {
		r.log.note("the model gateway refused a call of %s at its token or cost cap (decision 0228)", r.doc.GetInvocation())
	}
	result.Usage = &eventsv1alpha1.InvocationResult_Usage{
		Tokens: totals.Tokens, CostMicrodollars: totals.CostMicrodollars,
	}
	return totals.CapReached
}

// wholeSeconds returns d rounded up to whole seconds.
func wholeSeconds(d time.Duration) int64 {
	return int64((d + time.Second - 1) / time.Second)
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
