// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"

	factsv1alpha1 "form31.dev/form31/api/gen/form31/facts/v1alpha1"
	harnessv1alpha1 "form31.dev/form31/api/gen/form31/harness/v1alpha1"
	workflowv1alpha1 "form31.dev/form31/api/gen/form31/workflow/v1alpha1"
	"form31.dev/form31/internal/shared"
)

// tailLines is how many of the last lines of a failing command's output its
// finding holds, and tailBytes how much of the end of the output the program
// keeps to read them from.
const (
	tailLines = 40
	tailBytes = 256 << 10
)

// waitDelay is how long a cancelled check command's Wait waits, after the
// shell has exited, for the copies of its output to end, which a process the
// command started can hold open.
const waitDelay = 2 * time.Second

// commandVariable is the environment variable that holds the check command
// for the shell, so that the arguments of the shell stay constant.
const commandVariable = "FORM31_CHECK_COMMAND"

// report returns the output of the checking stage with paths.protected for
// the input's base tree and tree and the finding that names the protected
// paths, and verify.passed not yet passed.
func report(in *harnessv1alpha1.Input, protected []string) *workflowv1alpha1.CheckingOutput {
	out := &workflowv1alpha1.CheckingOutput{
		VerifyPassed:   &factsv1alpha1.VerifyPassed{Tree: in.GetTree(), GateVersion: shared.Version()},
		PathsProtected: &factsv1alpha1.PathsProtected{BaseTree: in.GetBaseTree(), HeadTree: in.GetTree(), Value: protected},
	}
	if len(protected) > 0 {
		quoted := make([]string, len(protected))
		for i, p := range protected {
			quoted[i] = "`" + p + "`"
		}
		out.Findings = append(out.Findings, "The change touches protected paths, which no change may touch: "+strings.Join(quoted, ", "))
	}
	return out
}

// verify runs the check commands in order in the workspace dir through sh,
// with their output going to the log, stops at the first that fails, and sets
// verify.passed of out: true only when there is at least one command and each
// exits with status 0. It adds a finding for the failure, or for having no
// command (basic-checks BAS-001). When ctx ends, the command that runs is
// killed, without the processes it started, which stay in the program's
// process group for the runner to kill, and its Wait waits wait for the
// copies of its output to end.
func verify(ctx context.Context, dir string, commands []string, wait time.Duration, log io.Writer, out *workflowv1alpha1.CheckingOutput) {
	if len(commands) == 0 {
		logf(log, "the project has no check commands")
		out.Findings = append(out.Findings, "The project has no check commands, so nothing shows that its tests pass.")
		return
	}
	for _, command := range commands {
		logf(log, "running %s", command)
		var tail tailWriter
		// The shell's arguments are constants, and the command is in the
		// environment (gosec G204).
		cmd := exec.CommandContext(ctx, "sh", "-c", `eval "$`+commandVariable+`"`)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), commandVariable+"="+command)
		cmd.Stdout = io.MultiWriter(log, &tail)
		cmd.Stderr = cmd.Stdout
		cmd.WaitDelay = wait
		if err := cmd.Run(); err != nil {
			out.Findings = append(out.Findings, failure(command, err, tail.lastLines(tailLines)))
			logf(log, "%s failed: %v", command, err)
			return
		}
	}
	out.VerifyPassed.Value = true
}

// logf writes a line of the program's log, which has no way to report that
// writing it failed.
func logf(log io.Writer, format string, a ...any) {
	_, _ = fmt.Fprintf(log, "form31-checks: "+format+"\n", a...)
}

// failure returns the finding for the check command that ended with err and
// printed output, whose last lines it holds.
func failure(command string, err error, output string) string {
	how := fmt.Sprintf("could not run: %v", err)
	if exit := (*exec.ExitError)(nil); errors.As(err, &exit) {
		how = fmt.Sprintf("exited with status %d", exit.ExitCode())
		if exit.ExitCode() < 0 {
			how = "was stopped: " + exit.String()
		}
	}
	finding := fmt.Sprintf("The check command `%s` %s", command, how)
	if output == "" {
		return finding + " and printed nothing."
	}
	return finding + "; the last lines of its output:\n" + output
}

// tailWriter keeps the end of what is written to it.
type tailWriter struct {
	data []byte
}

// Write keeps the last tailBytes bytes of what has been written.
func (t *tailWriter) Write(p []byte) (int, error) {
	t.data = append(t.data, p...)
	if len(t.data) > tailBytes {
		t.data = t.data[len(t.data)-tailBytes:]
	}
	return len(p), nil
}

// lastLines returns the last n lines of what has been written, without the
// end of the last line.
func (t *tailWriter) lastLines(n int) string {
	text := strings.TrimRight(string(t.data), "\n")
	lines := strings.Split(text, "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}
