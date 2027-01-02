// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package conformance

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	harnessv1alpha1 "form31.dev/form31/api/gen/form31/harness/v1alpha1"
)

// startScript starts the script name of testdata in place of an adapter, in dir,
// with grace. These tests are about the process alone, and a shell script leaves
// a process behind in one line, which the module's fake adapters, the test
// binary started again, do not do.
func startScript(t *testing.T, name, dir string, grace time.Duration) *process {
	t.Helper()
	path, err := filepath.Abs(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	p, err := start(path, dir, os.Environ(), &harnessv1alpha1.Invocation{}, grace, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.kill)
	return p
}

// awaitDone waits until the suite has waited for the adapter p, and fails the
// test when that takes a minute.
func awaitDone(t *testing.T, p *process) {
	t.Helper()
	if !p.waitFor(time.Minute) {
		t.Fatal("the suite did not see the adapter end within a minute")
	}
}

// pidIn returns the process id that the file name of dir holds.
func pidIn(t *testing.T, dir, name string) int {
	t.Helper()
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close() }()
	b, err := root.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(b)))
	if err != nil {
		t.Fatal(err)
	}
	return pid
}

// TestNothingIsKilledByTheNumberOfAnAdapterThatEnded: once an adapter was
// waited for, the system can give its number to another test's adapter, so the
// suite kills nothing by it. The process that gets the number is here a second
// one that the test puts in the first's place (getpumi/pumi#401).
func TestNothingIsKilledByTheNumberOfAnAdapterThatEnded(t *testing.T) {
	t.Parallel()
	ended := startScript(t, "ends.sh", t.TempDir(), time.Minute)
	awaitDone(t, ended)
	other := exec.CommandContext(t.Context(), "cat")
	ownGroup(other)
	in, err := other.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := other.Start(); err != nil {
		t.Fatal(err)
	}
	ended.cmd.Process = other.Process
	ended.kill()
	if err := errors.Join(in.Close(), other.Wait()); err != nil {
		t.Errorf("the process that got the ended adapter's number ended with: %v; want it to run on until its input closed", err)
	}
}

// TestTheGroupIsKilledBeforeTheAdapterIsWaitedFor: the suite kills what an
// adapter left behind while the adapter, which has exited, still has its number,
// because it was not waited for yet (getpumi/pumi#401).
func TestTheGroupIsKilledBeforeTheAdapterIsWaitedFor(t *testing.T) {
	t.Parallel()
	cmd := exec.CommandContext(t.Context(), "true")
	ownGroup(cmd)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	kills := 0
	p := &process{cmd: cmd, killGroup: func(*os.Process) error {
		kills++
		if cmd.ProcessState != nil {
			t.Error("the suite killed the group after it waited for the adapter")
		}
		return nil
	}}
	copied := make(chan struct{})
	close(copied)
	if err := p.wait(copied, time.Minute); err != nil {
		t.Errorf("the wait for the adapter returned %v, want nil", err)
	}
	if kills != 1 {
		t.Errorf("the suite killed the group %d times, want once", kills)
	}
}

// TestWhatAnAdapterLeftBehindEndsWithIt: a process that the adapter started and
// that runs on after it is killed when the adapter has exited and its output
// has ended, as the runner kills it.
func TestWhatAnAdapterLeftBehindEndsWithIt(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	p := startScript(t, "leaves-a-process.sh", dir, time.Minute)
	awaitDone(t, p)
	if p.waitErr != nil {
		t.Errorf("the wait for the adapter returned %v, want nil", p.waitErr)
	}
	checkKilled(t, pidIn(t, dir, "left"))
}

// TestAnAdapterWhoseOutputStaysOpenFails: a process that the adapter left
// behind and that holds its standard output open fails the run once the grace
// period has passed, and is killed.
func TestAnAdapterWhoseOutputStaysOpenFails(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	p := startScript(t, "leaves-its-output-open.sh", dir, 10*time.Millisecond)
	awaitDone(t, p)
	if !errors.Is(p.waitErr, exec.ErrWaitDelay) {
		t.Errorf("the wait for the adapter returned %v, want %v", p.waitErr, exec.ErrWaitDelay)
	}
	checkKilled(t, pidIn(t, dir, "left"))
}

// checkKilled fails the test when the process pid is still running a few
// seconds from now: a kill returns before the process it kills has ended, and a
// killed process stays a zombie where the first process of a container reaps
// none.
func checkKilled(t *testing.T, pid int) {
	t.Helper()
	root, err := os.OpenRoot("/proc")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close() }()
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		stat, err := root.ReadFile(strconv.Itoa(pid) + "/stat")
		if err != nil || strings.Contains(string(stat), ") Z ") {
			return
		}
		if time.Now().After(deadline) {
			_ = syscall.Kill(pid, syscall.SIGKILL)
			t.Errorf("the process %d that the adapter left behind still runs: %s", pid, stat)
			return
		}
	}
}
