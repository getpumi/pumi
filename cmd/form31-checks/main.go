// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

// Command form31-checks is the check program of the component checks (decision
// 0272): it runs the project's check commands and reports which protected
// paths the plan's tree changed (decision 0376) and which changed paths are
// outside the plan's declared paths (plan-scope SCP-001). Its second task,
// check-dco, reports whether the plan's head commit, which the kernel gives it
// in the input's head_commit, is signed off by a person (merge gates MRG-003).
//
// The runner starts it as one process per invocation, writes a
// form31.harness.v1alpha1.Invocation as one line of protojson to its standard
// input, and reads one line from its standard output, a Line that holds the
// Result, whose output is the protojson of a CheckingOutput. Standard error
// is the log. The kernel gives it the project's check commands, its
// protected paths, the plan's declared paths and the archived change in the
// input's project_checks
// (decisions 0377 and 0378).
//
// Standard input stays open after the invocation line, and the runner closes
// it to ask the program to stop (decision 0158). The program then cancels the
// check command that runs, which kills its shell, and writes what it has with
// the status stopped. The commands run in the program's own process group: the
// program does not give them one of their own, because the runner kills the
// program's process group when the program exits or its grace period ends,
// and that is what ends the processes that a command started and left
// behind.
package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"slices"
	"time"

	"google.golang.org/protobuf/encoding/protojson"

	factsv1alpha1 "form31.dev/form31/api/gen/form31/facts/v1alpha1"
	harnessv1alpha1 "form31.dev/form31/api/gen/form31/harness/v1alpha1"
	"form31.dev/form31/internal/shared"
)

// errStopped is the cause of the context when standard input closes, which
// asks the program to stop.
var errStopped = errors.New("standard input closed")

// oneByte reads one byte at a time, so that reading the invocation's line
// does not take what follows it from standard input.
type oneByte struct{ r io.Reader }

func (o *oneByte) Read(p []byte) (int, error) {
	if len(p) > 1 {
		p = p[:1]
	}
	return o.r.Read(p)
}

// The task ids of the program (decision 0297): run-checks runs the project's
// checks, and check-dco reports whether the plan's head commit is signed off
// (merge gates MRG-003).
const (
	taskRunChecks = "run-checks"
	taskCheckDCO  = "check-dco"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	err := run(ctx, waitDelay, os.Args[1:], os.Stdin, os.Stdout, os.Stderr)
	stop()
	if err != nil {
		logf(os.Stderr, "%v", err)
		os.Exit(1)
	}
}

// run runs the program with the arguments args. With --version it writes its
// name and version to stdout. Otherwise it reads one invocation line from
// stdin, runs the checks of its task in the invocation's workspace, and
// writes the result as one line to stdout and its log to stderr. When stdin
// closes after the line, it stops the checks and writes what it has with the
// status stopped. A cancelled check command's Wait waits wait for the copies
// of its output to end. It returns an error, and writes no result, only when
// the line cannot be read.
func run(ctx context.Context, wait time.Duration, args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	if len(args) == 1 && args[0] == "--version" {
		return shared.WriteVersion(stdout, "form31-checks")
	}
	if len(args) > 0 {
		return errors.New("usage: form31-checks [--version]")
	}
	line, err := bufio.NewReader(&oneByte{stdin}).ReadBytes('\n')
	if err != nil && (!errors.Is(err, io.EOF) || len(line) == 0) {
		return fmt.Errorf("cannot read the invocation: %w", err)
	}
	var inv harnessv1alpha1.Invocation
	if err := protojson.Unmarshal(line, &inv); err != nil {
		return fmt.Errorf("the invocation does not parse: %w", err)
	}
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	go func() {
		// The runner closes standard input to ask the program to stop.
		_, _ = io.Copy(io.Discard, stdin)
		cancel(errStopped)
	}()
	result := execute(ctx, &inv, wait, stderr)
	if errors.Is(context.Cause(ctx), errStopped) {
		result.Status = harnessv1alpha1.Result_STATUS_STOPPED
	}
	out, err := protojson.Marshal(&harnessv1alpha1.Line{Kind: &harnessv1alpha1.Line_Result{Result: result}})
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(stdout, "%s\n", out)
	return err
}

// execute runs the task of the invocation and returns its result. A task it
// cannot run, an input that lacks what the task needs and a workspace that is
// not the input's give the status failed, and the reason goes to the log.
func execute(ctx context.Context, inv *harnessv1alpha1.Invocation, wait time.Duration, log io.Writer) *harnessv1alpha1.Result {
	failed := func(format string, a ...any) *harnessv1alpha1.Result {
		logf(log, format, a...)
		return &harnessv1alpha1.Result{Status: harnessv1alpha1.Result_STATUS_FAILED}
	}
	in := inv.GetInput()
	switch {
	case in.GetTask() == taskCheckDCO:
		return checkDCO(ctx, in, log)
	case in.GetTask() != taskRunChecks:
		return failed("the task %q is neither %q nor %q, the tasks of the program", in.GetTask(), taskRunChecks, taskCheckDCO)
	case in.GetBaseTree() == "":
		return failed("the input has no base tree, which the protected paths are compared with")
	case in.GetTree() == "":
		return failed("the input has no tree")
	case inv.GetWorkspace() == "":
		return failed("the invocation has no workspace")
	}
	pc := in.GetProjectChecks()
	changes, err := changedPaths(ctx, inv.GetWorkspace(), in.GetBaseTree(), in.GetTree())
	if err != nil {
		return failed("%v", err)
	}
	// A change that a person's tree for the plan's tasks for a person made is
	// neither a protected change nor outside the declared paths (decision
	// 0470, requirement PRS-005).
	byPerson := leftOutByPerson(changes, pc.GetPersonChanges())
	notByPerson := slices.DeleteFunc(slices.Clone(changes), func(c shared.DiffTreeChange) bool { return byPerson[c.Path] })
	protected, err := protectedPaths(notByPerson, pc.GetProtectedPaths(), pc.GetArchivedChange())
	if err != nil {
		return failed("the protected paths: %v", err)
	}
	outside, unreadable := outsidePaths(notByPerson, pc.GetDeclaredPaths(), pc.GetChange(), pc.GetArchivedChange())
	out := report(in, protected)
	for _, f := range unreadable {
		logf(log, "%s", f)
	}
	out.Findings = append(out.Findings, unreadable...)
	out.PathsOutside = &factsv1alpha1.PathsOutside{Plan: pc.GetChange(), BaseTree: in.GetBaseTree(), HeadTree: in.GetTree(), Value: outside}
	// An implementation that changes nothing outside the plan's change does not
	// pass, whatever the commands say (model-judgment JDG-011).
	if changesNothing(changes, pc.GetChange(), pc.GetArchivedChange()) {
		logf(log, "the implementation changes nothing outside the plan's change; no check command runs")
		out.Findings = append(out.Findings, nothingFinding)
	} else {
		verify(ctx, inv.GetWorkspace(), pc.GetCheckCommands(), wait, log, out)
	}
	text, err := protojson.Marshal(out)
	if err != nil {
		return failed("cannot write the output: %v", err)
	}
	return &harnessv1alpha1.Result{Status: harnessv1alpha1.Result_STATUS_COMPLETED, Output: string(text)}
}
