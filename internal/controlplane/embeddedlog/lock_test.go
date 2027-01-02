// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package embeddedlog

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
)

// helperDir names the environment variable that makes
// TestOpenInAnotherProcess open the log of the clone it names.
const helperDir = "FORM31_EMBEDDEDLOG_HELPER_DIR"

// testBinary is the running test binary on Linux, the one supported
// development platform (decision 0087). It is a constant, because gosec
// reports a command built from a variable such as os.Args[0] (G204).
const testBinary = "/proc/self/exe"

// TestOpenInAnotherProcess is the second process of
// TestASecondProcessCannotOpenTheLog. It does nothing unless helperDir is
// set. It prints what Open returned and exits with status 3 when Open fails.
func TestOpenInAnotherProcess(t *testing.T) {
	t.Parallel()
	dir := os.Getenv(helperDir)
	if dir == "" {
		t.Skip("run only by TestASecondProcessCannotOpenTheLog")
	}
	l, err := Open(t.Context(), dir)
	if err != nil {
		fmt.Println(err)
		os.Exit(3)
	}
	_ = l.Close()
	fmt.Println("opened")
}

func TestASecondProcessCannotOpenTheLog(t *testing.T) {
	t.Parallel()
	dir := newClone(t)
	l := open(t, dir)

	cmd := exec.CommandContext(t.Context(), testBinary, "-test.run=^TestOpenInAnotherProcess$", "-test.count=1")
	cmd.Env = append(os.Environ(), helperDir+"="+dir)
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	err := cmd.Run()
	if code := cmd.ProcessState.ExitCode(); code != 3 {
		t.Fatalf("the second process exited with status %d (%v), want 3:\n%s", code, err, out.String())
	}
	if !strings.Contains(out.String(), "in use") {
		t.Errorf("the second process said %q, want a message that the log is in use", out.String())
	}

	closeLog(t, l)
	out.Reset()
	cmd = exec.CommandContext(t.Context(), testBinary, "-test.run=^TestOpenInAnotherProcess$", "-test.count=1")
	cmd.Env = append(os.Environ(), helperDir+"="+dir)
	cmd.Stdout, cmd.Stderr = &out, &out
	if err := cmd.Run(); err != nil || !strings.Contains(out.String(), "opened") {
		t.Errorf("after Close the second process got %v:\n%s", err, out.String())
	}
}

// TestARefusedOpenNamesTheHolder: an Open that the lock refuses names what holds
// the log and its process id, also in another process, and the record is replaced
// when the next process takes the lock (decision 0190).
//
// Verifies: SVC-006
func TestARefusedOpenNamesTheHolder(t *testing.T) {
	t.Parallel()
	dir := newClone(t)
	l, err := Open(t.Context(), dir, Holder("the Form 31 service"))
	if err != nil {
		t.Fatal(err)
	}
	holder := fmt.Sprintf("the Form 31 service, process %d", os.Getpid())
	cmd := exec.CommandContext(t.Context(), testBinary, "-test.run=^TestOpenInAnotherProcess$", "-test.count=1")
	cmd.Env = append(os.Environ(), helperDir+"="+dir)
	if out, err := cmd.CombinedOutput(); err == nil || !strings.Contains(string(out), holder) {
		t.Errorf("the second process got %v, %q; want a refusal that names %q", err, out, holder)
	}
	closeLog(t, l)

	next, err := Open(t.Context(), dir, Holder("f31 run"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = next.Close() })
	_, err = Open(t.Context(), dir)
	if holder = fmt.Sprintf("f31 run, process %d", os.Getpid()); err == nil || !strings.Contains(err.Error(), holder) || !errors.Is(err, ErrHeld) {
		t.Errorf("the next refused Open returned %v, want ErrHeld that names %q", err, holder)
	}
}

func TestASecondOpenInTheSameProcessFails(t *testing.T) {
	t.Parallel()
	dir := newClone(t)
	open(t, dir)
	l, err := Open(t.Context(), dir)
	if err == nil {
		_ = l.Close()
		t.Fatal("a second Open of the same log succeeded")
	}
	if !strings.Contains(err.Error(), "in use") {
		t.Errorf("the second Open returned %q, want a message that the log is in use", err)
	}
}
