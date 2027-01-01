// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Pumi Authors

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

	harnessv1alpha1 "getpumi.dev/pumi/api/gen/pumi/harness/v1alpha1"
)

// startScript starts the script name of testdata in place of an adapter, in dir,
// with grace.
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
	<-ended.done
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

// TestWhatAnAdapterLeftBehindEndsWithIt: a process that the adapter started and
// that runs on after it is killed when the adapter has exited and its output
// has ended, as the runner kills it.
func TestWhatAnAdapterLeftBehindEndsWithIt(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	p := startScript(t, "leaves-a-process.sh", dir, time.Minute)
	<-p.done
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
	<-p.done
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
