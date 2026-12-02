// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Pumi Authors

// Command pumi-checks is the check program of the component checks (decision
// 0272): it runs the project's check commands and reports which protected
// paths the plan's tree changed (decision 0376).
//
// The runner starts it as one process per invocation, writes a
// pumi.harness.v1alpha1.Invocation as one line of protojson to its standard
// input, and reads one line from its standard output, a Line that holds the
// Result, whose output is the protojson of a CheckingOutput. Standard error
// is the log. The kernel gives it the project's check commands, its
// protected paths and the archived change in the input's project_checks.
package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"

	"google.golang.org/protobuf/encoding/protojson"

	harnessv1alpha1 "getpumi.dev/pumi/api/gen/pumi/harness/v1alpha1"
	"getpumi.dev/pumi/internal/shared"
)

// taskRunChecks is the one task of the program: its task id (decision 0297).
const taskRunChecks = "run-checks"

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	err := run(ctx, os.Args[1:], os.Stdin, os.Stdout, os.Stderr)
	stop()
	if err != nil {
		logf(os.Stderr, "%v", err)
		os.Exit(1)
	}
}

// run runs the program with the arguments args. With --version it writes its
// name and version to stdout. Otherwise it reads one invocation line from
// stdin, runs the checks of its task in the invocation's workspace, and
// writes the result as one line to stdout and its log to stderr. It returns
// an error, and writes no result, only when the line cannot be read.
func run(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	if len(args) == 1 && args[0] == "--version" {
		return shared.WriteVersion(stdout, "pumi-checks")
	}
	if len(args) > 0 {
		return errors.New("usage: pumi-checks [--version]")
	}
	line, err := bufio.NewReader(stdin).ReadBytes('\n')
	if err != nil && (!errors.Is(err, io.EOF) || len(line) == 0) {
		return fmt.Errorf("cannot read the invocation: %w", err)
	}
	var inv harnessv1alpha1.Invocation
	if err := protojson.Unmarshal(line, &inv); err != nil {
		return fmt.Errorf("the invocation does not parse: %w", err)
	}
	out, err := protojson.Marshal(&harnessv1alpha1.Line{Kind: &harnessv1alpha1.Line_Result{Result: execute(ctx, &inv, stderr)}})
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(stdout, "%s\n", out)
	return err
}

// execute runs the task of the invocation and returns its result. A task it
// cannot run, an input that lacks what the task needs and a workspace that is
// not the input's give the status failed, and the reason goes to the log.
func execute(ctx context.Context, inv *harnessv1alpha1.Invocation, log io.Writer) *harnessv1alpha1.Result {
	failed := func(format string, a ...any) *harnessv1alpha1.Result {
		logf(log, format, a...)
		return &harnessv1alpha1.Result{Status: harnessv1alpha1.Result_STATUS_FAILED}
	}
	in := inv.GetInput()
	switch {
	case in.GetTask() != taskRunChecks:
		return failed("the task %q is not %q, the only task of the program", in.GetTask(), taskRunChecks)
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
	protected, err := protectedPaths(changes, pc.GetProtectedPaths(), pc.GetArchivedChange())
	if err != nil {
		return failed("%v", err)
	}
	out := report(in, protected)
	verify(ctx, inv.GetWorkspace(), pc.GetCheckCommands(), log, out)
	text, err := protojson.Marshal(out)
	if err != nil {
		return failed("cannot write the output: %v", err)
	}
	return &harnessv1alpha1.Result{Status: harnessv1alpha1.Result_STATUS_COMPLETED, Output: string(text)}
}
