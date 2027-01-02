// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package conformance

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"sync"
	"time"

	harnessv1alpha1 "form31.dev/form31/api/gen/form31/harness/v1alpha1"
	"google.golang.org/protobuf/encoding/protojson"
)

// process is one run of the adapter, which the suite starts and
// supervises as the runner does (decision 0158).
type process struct {
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	stdout *lines
	stderr *tail
	// written is closed when the write of the invocation line ends.
	written chan struct{}
	// done is closed when the adapter has exited and its output has
	// ended; waitErr is then the error of Wait.
	done      chan struct{}
	waitErr   error
	closeOnce sync.Once
	// mu guards reaped, which is set once the adapter was waited for. From
	// then on the system can give its number, which is its group's too, to
	// another process, so nothing may be killed by it (getpumi/pumi#401).
	mu     sync.Mutex
	reaped bool
	// killGroup is the function of that name; a test sees through it when the
	// suite kills.
	killGroup func(*os.Process) error
}

// copies are where a run also copies the whole of the adapter's standard
// output and standard error, for a scenario that must see all of it.
type copies struct{ stdout, stderr io.Writer }

// start starts the adapter at path in dir with env and writes inv as one
// line of protojson on its standard input, which stays open. all, when set,
// also gets everything the adapter writes.
func start(path, dir string, env []string, inv *harnessv1alpha1.Invocation, grace time.Duration, all *copies) (*process, error) {
	line, err := protojson.Marshal(inv)
	if err != nil {
		return nil, fmt.Errorf("the harness invocation could not be written: %w", err)
	}
	p := &process{stdout: &lines{}, stderr: &tail{}, written: make(chan struct{}), done: make(chan struct{})}
	var stdout, stderr io.Writer = p.stdout, p.stderr
	if all != nil {
		stdout, stderr = io.MultiWriter(stdout, all.stdout), io.MultiWriter(stderr, all.stderr)
	}
	p.cmd, p.killGroup = &exec.Cmd{Path: path, Args: []string{path}, Dir: dir, Env: env}, killGroup
	ownGroup(p.cmd)
	if p.stdin, err = p.cmd.StdinPipe(); err != nil {
		return nil, err
	}
	// The suite reads the adapter's output from pipes of its own, because
	// Wait closes those that the command makes, and lets the adapter's number
	// go at the same time.
	output, err := p.startWithOutput(stdout, stderr)
	if err != nil {
		return nil, err
	}
	go func() {
		defer close(p.written)
		_, _ = p.stdin.Write(append(line, '\n'))
	}()
	go func() {
		defer close(p.done)
		defer output.stop()
		p.waitErr = p.wait(output.copied, grace)
	}()
	return p, nil
}

// copying is the copying of the adapter's output to the suite's writers:
// copied is closed when the output has ended, and stop ends the copying also
// when a process that the adapter started still holds the output open.
type copying struct {
	copied chan struct{}
	stop   func()
}

// startWithOutput starts the adapter with its standard output and standard error
// copied to stdout and stderr.
func (p *process) startWithOutput(stdout, stderr io.Writer) (*copying, error) {
	outR, outW, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	errR, errW, err := os.Pipe()
	if err != nil {
		closeAll(outR, outW)
		return nil, err
	}
	p.cmd.Stdout, p.cmd.Stderr = outW, errW
	err = p.cmd.Start()
	closeAll(outW, errW)
	if err != nil {
		closeAll(outR, errR)
		return nil, fmt.Errorf("the adapter %s could not start: %w", p.cmd.Path, err)
	}
	var wg sync.WaitGroup
	wg.Go(func() { _, _ = io.Copy(stdout, outR) })
	wg.Go(func() { _, _ = io.Copy(stderr, errR) })
	copied := make(chan struct{})
	go func() {
		defer close(copied)
		wg.Wait()
	}()
	return &copying{copied: copied, stop: func() {
		closeAll(outR, errR)
		<-copied
	}}, nil
}

// closeAll closes the ends of pipes, whose errors say nothing more.
func closeAll(files ...*os.File) {
	for _, f := range files {
		_ = f.Close()
	}
}

// wait waits for the adapter to exit and then up to grace for its output to
// end, which copied says and which a process that the adapter started can hold
// open. It then kills what the adapter left behind in its group, and only then
// waits for the adapter itself, which lets its number go. It returns the error
// of that wait, or exec.ErrWaitDelay when the adapter exited with status 0 and
// its output did not end.
//
// Where the suite cannot wait for an exit without letting the number go, it
// waits for the adapter first and leaves what it left behind. A kill can then
// still go by the number for the moment between that wait and reaped.
func (p *process) wait(copied <-chan struct{}, grace time.Duration) error {
	holdsNumber := awaitExit(p.cmd.Process)
	var err error
	if !holdsNumber {
		err = p.cmd.Wait()
		p.mu.Lock()
		p.reaped = true
		p.mu.Unlock()
	}
	timer := time.NewTimer(grace)
	defer timer.Stop()
	heldOpen := false
	select {
	case <-copied:
	case <-timer.C:
		heldOpen = true
	}
	if holdsNumber {
		p.mu.Lock()
		_ = p.killGroup(p.cmd.Process)
		err = p.cmd.Wait()
		p.reaped = true
		p.mu.Unlock()
	}
	if err == nil && heldOpen {
		return exec.ErrWaitDelay
	}
	return err
}

// closeStdin asks the adapter to stop, once the invocation line is
// written.
func (p *process) closeStdin() {
	p.closeOnce.Do(func() {
		go func() {
			<-p.written
			_ = p.stdin.Close()
		}()
	})
}

// waitFor waits up to d for the adapter to exit and reports whether it
// did.
func (p *process) waitFor(d time.Duration) bool {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-p.done:
		return true
	case <-timer.C:
		return false
	}
}

// kill kills the adapter and the processes it started, and waits for the
// adapter. Once the adapter was waited for, it kills nothing.
func (p *process) kill() {
	p.mu.Lock()
	if !p.reaped {
		_ = p.killGroup(p.cmd.Process)
	}
	p.mu.Unlock()
	<-p.done
}

// outcome is how a run of the adapter ended.
type outcome struct {
	// exitErr is the error of waiting for the adapter: nil when it exited
	// with status 0.
	exitErr error
	// figures are the usage figures, in order, and result the result.
	figures []*harnessv1alpha1.UsageFigure
	result  *harnessv1alpha1.Result
	// protocolErr is the first line that broke the protocol of decision
	// 0252, or the missing result.
	protocolErr error
	// stderr is the end of the adapter's standard error, its log.
	stderr string
}

// outcome returns how the run ended. The adapter must have exited.
func (p *process) outcome() *outcome {
	<-p.done
	o := &outcome{exitErr: p.waitErr, stderr: p.stderr.String()}
	o.figures, o.result, o.protocolErr = p.stdout.end()
	return o
}

// lines reads the adapter's standard output as the runner does: lines,
// each the protojson of a form31.harness.v1alpha1.Line, usage figures and then the
// result as the last line (decision 0252). The first line that breaks the
// protocol ends the reading.
type lines struct {
	mu      sync.Mutex
	partial []byte
	number  int
	figures []*harnessv1alpha1.UsageFigure
	result  *harnessv1alpha1.Result
	err     error
}

func (l *lines) Write(b []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.partial = append(l.partial, b...)
	for {
		i := bytes.IndexByte(l.partial, '\n')
		if i < 0 {
			return len(b), nil
		}
		l.read(l.partial[:i])
		l.partial = l.partial[i+1:]
	}
}

// end reads a last line that has no newline and returns what was read.
func (l *lines) end() ([]*harnessv1alpha1.UsageFigure, *harnessv1alpha1.Result, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.partial) > 0 {
		l.read(l.partial)
		l.partial = nil
	}
	if l.err == nil && l.result == nil {
		l.err = errors.New("the adapter wrote no result")
	}
	return l.figures, l.result, l.err
}

// read reads one line; a line of white space only is skipped.
func (l *lines) read(text []byte) {
	l.number++
	if l.err != nil || len(bytes.TrimSpace(text)) == 0 {
		return
	}
	line := &harnessv1alpha1.Line{}
	if err := protojson.Unmarshal(text, line); err != nil {
		l.err = fmt.Errorf("the line %d of the adapter's standard output does not parse as a form31.harness.v1alpha1.Line: %w", l.number, err)
		return
	}
	switch {
	case l.result != nil:
		l.err = fmt.Errorf("the adapter wrote the line %d of its standard output after its result, which must be the last line", l.number)
	case line.GetResult() != nil:
		l.result = line.GetResult()
	case line.GetUsage() != nil:
		l.figures = append(l.figures, line.GetUsage())
	default:
		l.err = fmt.Errorf("the line %d of the adapter's standard output holds neither a usage figure nor the result", l.number)
	}
}

// tailSize is how much of the adapter's log the suite keeps.
const tailSize = 64 << 10

// tail keeps the end of what is written to it.
type tail struct {
	mu  sync.Mutex
	buf []byte
}

func (t *tail) Write(b []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.buf = append(t.buf, b...)
	if len(t.buf) > tailSize {
		t.buf = t.buf[len(t.buf)-tailSize:]
	}
	return len(b), nil
}

func (t *tail) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return string(t.buf)
}
