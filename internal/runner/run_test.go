// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Pumi Authors

package runner

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"connectrpc.com/connect/v2"
	eventsv1alpha1 "getpumi.dev/pumi/api/gen/pumi/events/v1alpha1"
	harnessv1alpha1 "getpumi.dev/pumi/api/gen/pumi/harness/v1alpha1"
	runnerv1alpha1 "getpumi.dev/pumi/api/gen/pumi/runner/v1alpha1"
	workflowv1alpha1 "getpumi.dev/pumi/api/gen/pumi/workflow/v1alpha1"
	"getpumi.dev/pumi/internal/runner/quote"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/durationpb"
)

// fakeAdapterMode is the environment variable that makes the test binary
// act as a fake harness adapter in one of the modes of fakeAdapter. The
// runner starts the test binary again as /proc/self/exe, a constant path,
// which works only on Linux.
const fakeAdapterMode = "PUMI_FAKE_ADAPTER"

// fakeAdapterPIDDir is the environment variable that names the directory
// in which the fake adapter writes its process id to the file pid.
const fakeAdapterPIDDir = "PUMI_FAKE_ADAPTER_PID_DIR"

// fakeAdapterPIDDelay is the environment variable that holds how long the fake
// adapter waits after it started before it writes its process id, as a
// duration such as "1500ms": a process that is slow to start, as one is under
// load. It is unset for most tests.
const fakeAdapterPIDDelay = "PUMI_FAKE_ADAPTER_PID_DELAY"

// fakeAdapterPrefix starts each line that the fake adapter writes to its
// standard error.
const fakeAdapterPrefix = "fake adapter: "

// adapterLastLine is the last line that the fake adapter writes to its standard
// error in the mode "success with a last line".
const adapterLastLine = "the last line of the adapter"

func TestMain(m *testing.M) {
	// Started through the link that the runner puts on a judge's PATH, the
	// test binary is pumi-quote, as pumi is.
	if filepath.Base(os.Args[0]) == quote.Name {
		os.Exit(quote.Main(context.Background(), os.Args[0], os.Args[1:], os.Stdout, os.Stderr))
	}
	// go test starts the test binary with -test. flags, and the runner starts
	// an adapter with none, so the test binary started again with none is the
	// fake, whatever environment the test gave it.
	if !startedByGoTest() {
		if err := loadFakeSettings(); err != nil {
			fmt.Fprintln(os.Stderr, fakeAdapterPrefix+"no settings:", err)
			os.Exit(9)
		}
		os.Exit(fakeAdapter(os.Getenv(fakeAdapterMode)))
	}
	code := m.Run()
	removeSharedAdapters()
	os.Exit(code)
}

// testExecutable returns the path of the test binary, which the runner links
// as pumi-quote.
func testExecutable(t *testing.T) string {
	t.Helper()
	path, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return path
}

// startedByGoTest reports whether the test binary was started with a -test.
// flag, as go test always starts it.
func startedByGoTest() bool {
	return slices.ContainsFunc(os.Args[1:], func(a string) bool { return strings.HasPrefix(a, "-test.") })
}

// fakeAdapter acts as a harness adapter in mode and returns its exit
// status. It reads the harness invocation from standard input, logs it and
// its process id to standard error, checks that it runs in the workspace,
// and then does what mode says.
func fakeAdapter(mode string) int {
	if mode == "sleep" {
		if err := writePID(); err != nil {
			return 9
		}
		time.Sleep(time.Hour)
		return 0
	}
	in := bufio.NewReader(os.Stdin)
	line, err := in.ReadString('\n')
	if err != nil {
		fmt.Fprintln(os.Stderr, fakeAdapterPrefix+"no invocation:", err)
		return 9
	}
	inv := &harnessv1alpha1.Invocation{}
	if err := protojson.Unmarshal([]byte(line), inv); err != nil {
		fmt.Fprintln(os.Stderr, fakeAdapterPrefix+"the invocation does not parse:", err)
		return 9
	}
	fmt.Fprintf(os.Stderr, "%spid %d\n", fakeAdapterPrefix, os.Getpid())
	fmt.Fprintf(os.Stderr, "%sstarted as %s\n", fakeAdapterPrefix, os.Args[0])
	fmt.Fprintf(os.Stderr, "%s%s\n", fakeAdapterPrefix, fakeHarnessVersion)
	if err := writeStart(); err != nil {
		fmt.Fprintln(os.Stderr, fakeAdapterPrefix+"the start could not be written:", err)
		return 9
	}
	if d, err := time.ParseDuration(os.Getenv(fakeAdapterPIDDelay)); err == nil {
		time.Sleep(d)
	}
	if err := writePID(); err != nil {
		fmt.Fprintln(os.Stderr, fakeAdapterPrefix+"the process id could not be written:", err)
		return 9
	}
	fmt.Fprintf(os.Stderr, "%sinvocation %s\n", fakeAdapterPrefix, strings.TrimSpace(line))
	if wd, err := os.Getwd(); err != nil || wd != inv.GetWorkspace() {
		fmt.Fprintf(os.Stderr, "%sruns in %s, not the workspace %s\n", fakeAdapterPrefix, wd, inv.GetWorkspace())
		return 9
	}
	done := `{"summary":"done"}`
	usage := &harnessv1alpha1.Usage{Tokens: 10, CostMicrodollars: 20, Seconds: 1}
	switch mode {
	case "success":
		write("internal/runner/b.go", "package runner\n")
		// Long enough for heartbeats and log batches.
		time.Sleep(150 * time.Millisecond)
		return result(&harnessv1alpha1.Result{Status: harnessv1alpha1.Result_STATUS_COMPLETED, Output: done, Usage: usage})
	case executableMode:
		exe, err := os.Executable()
		exists := false
		if err == nil {
			_, serr := os.Stat(exe)
			exists = serr == nil
		}
		fmt.Fprintf(os.Stderr, "%sits executable %s exists %t\n", fakeAdapterPrefix, exe, exists)
		return result(&harnessv1alpha1.Result{Status: harnessv1alpha1.Result_STATUS_COMPLETED, Output: done, Usage: usage})
	case "unchanged":
		return result(&harnessv1alpha1.Result{Status: harnessv1alpha1.Result_STATUS_COMPLETED, Output: done, Usage: usage})
	case "failed":
		return result(&harnessv1alpha1.Result{Status: harnessv1alpha1.Result_STATUS_FAILED, Usage: usage})
	case "no output":
		return result(&harnessv1alpha1.Result{Status: harnessv1alpha1.Result_STATUS_COMPLETED, Usage: usage})
	case "unknown field":
		return result(&harnessv1alpha1.Result{Status: harnessv1alpha1.Result_STATUS_COMPLETED, Output: `{"summary":"done","extra":1}`, Usage: usage})
	case "split credential":
		// The gateway token in two writes, with log batches between them.
		token := inv.GetGateway().GetToken()
		half := len(token) / 2
		fmt.Fprintf(os.Stderr, "%stoken %s", fakeAdapterPrefix, token[:half])
		time.Sleep(200 * time.Millisecond)
		fmt.Fprintf(os.Stderr, "%s end\n", token[half:])
		return result(&harnessv1alpha1.Result{Status: harnessv1alpha1.Result_STATUS_COMPLETED, Output: done, Usage: usage})
	case "limited":
		return result(&harnessv1alpha1.Result{Status: harnessv1alpha1.Result_STATUS_LIMITED, Refusals: testRefusals(), Usage: usage})

	case "refusals":
		return result(&harnessv1alpha1.Result{Status: harnessv1alpha1.Result_STATUS_COMPLETED, Output: done, Refusals: testRefusals(), Usage: usage})
	case "usage then stop":
		// Pass a usage figure, then wait until standard input closes, so
		// that the runner can have read the figure only before the result.
		writeLine(&harnessv1alpha1.Line{Kind: &harnessv1alpha1.Line_Usage{Usage: testFigure()}})
		_, _ = in.ReadString(0)
		fmt.Fprintln(os.Stderr, fakeAdapterPrefix+"standard input closed")
		return result(&harnessv1alpha1.Result{Status: harnessv1alpha1.Result_STATUS_STOPPED, Output: `{"summary":"partial"}`, Usage: usage})
	case "git":
		return gitAdapter(done, usage)
	case "outside":
		write("internal/runner/b.go", "package runner\n")
		write("README.md", "changed outside the paths\n")
		return result(&harnessv1alpha1.Result{Status: harnessv1alpha1.Result_STATUS_COMPLETED, Output: done, Usage: usage})
	case "stopped unasked":
		return result(&harnessv1alpha1.Result{Status: harnessv1alpha1.Result_STATUS_STOPPED, Usage: usage})
	case "stop":
		// Wait until standard input closes, then write what it has.
		write("internal/runner/b.go", "package runner\n")
		_, _ = in.ReadString(0)
		fmt.Fprintln(os.Stderr, fakeAdapterPrefix+"standard input closed")
		return result(&harnessv1alpha1.Result{Status: harnessv1alpha1.Result_STATUS_STOPPED, Output: `{"summary":"partial"}`, Usage: usage})
	case "leave child":
		startChild()
		return result(&harnessv1alpha1.Result{Status: harnessv1alpha1.Result_STATUS_COMPLETED, Output: done, Usage: usage})
	case "ignore stop with child":
		startChild()
		_, _ = in.ReadString(0)
		time.Sleep(time.Hour)
		return 0
	case "spec check":
		// A check program that reports spec.valid; the file it writes is
		// dropped, because the check returns no tree (decision 0282).
		write("internal/runner/cache.txt", "cache\n")
		return result(&harnessv1alpha1.Result{Status: harnessv1alpha1.Result_STATUS_COMPLETED, Output: specCheckOutput})
	case "archive":
		// The archive step: it writes the living spec and returns the
		// tree (decisions 0278 and 0282).
		write("internal/runner/specs/spec.md", "# Spec\n")
		return result(&harnessv1alpha1.Result{Status: harnessv1alpha1.Result_STATUS_COMPLETED, Output: specCheckOutput})
	case "archive outside":
		write("internal/runner/specs/spec.md", "# Spec\n")
		write("README.md", "changed outside the paths\n")
		return result(&harnessv1alpha1.Result{Status: harnessv1alpha1.Result_STATUS_COMPLETED, Output: specCheckOutput})
	case "read base":
		// A check program that reads a file of the base tree from the
		// workspace's .git (decision 0285).
		cmd := exec.CommandContext(context.Background(), "git", "show", "refs/pumi/base:README.md")
		out, err := cmd.CombinedOutput()
		fmt.Fprintf(os.Stderr, "%sthe base's README.md: %q, %v\n", fakeAdapterPrefix, out, err)
		return result(&harnessv1alpha1.Result{Status: harnessv1alpha1.Result_STATUS_COMPLETED, Output: specCheckOutput})
	case "read archived":
		// A check program that reads a file of the archived tree from the
		// workspace's .git (decision 0443).
		cmd := exec.CommandContext(context.Background(), "git", "show", "refs/pumi/archived:README.md")
		out, err := cmd.CombinedOutput()
		fmt.Fprintf(os.Stderr, "%sthe archived tree's README.md: %q, %v\n", fakeAdapterPrefix, out, err)
		return result(&harnessv1alpha1.Result{Status: harnessv1alpha1.Result_STATUS_COMPLETED, Output: specCheckOutput})
	case "ignore stop":
		_, _ = in.ReadString(0)
		fmt.Fprintln(os.Stderr, fakeAdapterPrefix+"standard input closed")
		time.Sleep(time.Hour)
		return 0
	}
	if status, ok := groupedModes(mode, inv, in, done, usage); ok {
		return status
	}
	fmt.Fprintln(os.Stderr, fakeAdapterPrefix+"no mode", mode)
	return 9
}

// groupedModes acts in the modes that have a function of their own: those
// of the sign-in path's usage figures, those of a stopped run's tree, those
// of the forge adapter and the limited run with a fallback, and reports
// whether mode is one of them.
func groupedModes(mode string, inv *harnessv1alpha1.Invocation, in *bufio.Reader, done string, usage *harnessv1alpha1.Usage) (int, bool) {
	if mode == "limited but the fallback" || mode == "limited but the fallback waits" {
		return limitedButTheFallback(mode, in, done, usage), true
	}
	if mode == "judge" {
		return judged(usage), true
	}
	if status, ok := outputFileModes(mode, done, usage); ok {
		return status, true
	}
	if status, ok := resultShapeModes(mode, done, usage); ok {
		return status, true
	}
	if status, ok := figureModes(mode, in, done, usage); ok {
		return status, true
	}
	if status, ok := endingModes(mode, in, done, usage); ok {
		return status, true
	}
	if status, ok := forgeModes(mode, inv, done); ok {
		return status, true
	}
	if status, ok := providerKeyModes(mode, usage); ok {
		return status, true
	}
	return stoppedModes(mode, in, usage)
}

// outputFileModes acts in the modes that name output files, and reports
// whether mode is one of them.
func outputFileModes(mode, done string, usage *harnessv1alpha1.Usage) (int, bool) {
	switch mode {
	case "output files":
		write("internal/runner/report.txt", "report\n")
		write("internal/runner/notes/b.txt", "notes\n")
		return resultOK(&harnessv1alpha1.Result{Status: harnessv1alpha1.Result_STATUS_COMPLETED, Output: done,
			OutputFiles: []string{"internal/runner/report.txt", "internal/runner/./notes/b.txt"}, Usage: usage})
	case "output file good then missing":
		write("internal/runner/report.txt", "report\n")
		return resultOK(&harnessv1alpha1.Result{Status: harnessv1alpha1.Result_STATUS_COMPLETED, Output: done,
			OutputFiles: []string{"internal/runner/report.txt", "internal/runner/never.txt"}, Usage: usage})
	case "output files outside the paths":
		write("internal/runner/report.txt", "report\n")
		write("README.md", "changed outside the paths\n")
		return resultOK(&harnessv1alpha1.Result{Status: harnessv1alpha1.Result_STATUS_COMPLETED, Output: done, OutputFiles: []string{"internal/runner/report.txt"}, Usage: usage})
	case "output file absolute":
		return resultOK(&harnessv1alpha1.Result{Status: harnessv1alpha1.Result_STATUS_COMPLETED, Output: done,
			OutputFiles: []string{filepath.Join(os.Getenv(fakeAdapterPIDDir), "pid")}, Usage: usage})
	case "output file above":
		return resultOK(&harnessv1alpha1.Result{Status: harnessv1alpha1.Result_STATUS_COMPLETED, Output: done, OutputFiles: []string{"../index"}, Usage: usage})
	case "output file link":
		if err := os.Symlink(filepath.Join(os.Getenv(fakeAdapterPIDDir), "pid"), "internal/runner/link"); err != nil {
			panic(err)
		}
		return resultOK(&harnessv1alpha1.Result{Status: harnessv1alpha1.Result_STATUS_COMPLETED, Output: done, OutputFiles: []string{"internal/runner/link"}, Usage: usage})
	case "output file missing":
		return resultOK(&harnessv1alpha1.Result{Status: harnessv1alpha1.Result_STATUS_COMPLETED, Output: done, OutputFiles: []string{"internal/runner/never.txt"}, Usage: usage})
	case "output file directory":
		return resultOK(&harnessv1alpha1.Result{Status: harnessv1alpha1.Result_STATUS_COMPLETED, Output: done, OutputFiles: []string{"internal/runner"}, Usage: usage})
	case "output file empty":
		return resultOK(&harnessv1alpha1.Result{Status: harnessv1alpha1.Result_STATUS_COMPLETED, Output: done, OutputFiles: []string{""}, Usage: usage})
	}
	return 0, false
}

// resultShapeModes acts in the modes that write a result the runner must
// refuse or count in a particular way, and reports whether mode is one of
// them.
func resultShapeModes(mode, done string, usage *harnessv1alpha1.Usage) (int, bool) {
	switch mode {
	case "usage after the result":
		result(&harnessv1alpha1.Result{Status: harnessv1alpha1.Result_STATUS_COMPLETED, Output: done, Usage: usage})
		writeLine(&harnessv1alpha1.Line{Kind: &harnessv1alpha1.Line_Usage{Usage: testFigure()}})
		return 0, true
	case "two results":
		result(&harnessv1alpha1.Result{Status: harnessv1alpha1.Result_STATUS_COMPLETED, Output: done, Usage: usage})
		return resultOK(&harnessv1alpha1.Result{Status: harnessv1alpha1.Result_STATUS_COMPLETED, Output: done, Usage: usage})
	case "bare result":
		// The result without a Line around it, as before decision 0252.
		out, err := protojson.Marshal(&harnessv1alpha1.Result{Status: harnessv1alpha1.Result_STATUS_COMPLETED, Output: done, Usage: usage})
		if err != nil {
			panic(err)
		}
		fmt.Println(string(out))
		return 0, true
	case "empty line":
		writeLine(&harnessv1alpha1.Line{})
		return resultOK(&harnessv1alpha1.Result{Status: harnessv1alpha1.Result_STATUS_COMPLETED, Output: done, Usage: usage})
	case "not json":
		fmt.Println("this is not a result")
		return 0, true
	case "no result":
		return 0, true
	case "exit 3":
		result(&harnessv1alpha1.Result{Status: harnessv1alpha1.Result_STATUS_COMPLETED, Output: done, Usage: usage})
		return 3, true
	}
	return 0, false
}

// figureModes acts in the modes of the sign-in path, which pass usage
// figures, and reports whether mode is one of them (decision 0241).
func figureModes(mode string, in *bufio.Reader, done string, usage *harnessv1alpha1.Usage) (int, bool) {
	switch mode {
	case "figures":
		// Two usage figures, then the result, whose own usage the runner
		// does not count when figures came (decision 0241).
		writeLine(&harnessv1alpha1.Line{Kind: &harnessv1alpha1.Line_Usage{Usage: testFigure()}})
		writeLine(&harnessv1alpha1.Line{Kind: &harnessv1alpha1.Line_Usage{Usage: testFigure()}})
		return resultOK(&harnessv1alpha1.Result{Status: harnessv1alpha1.Result_STATUS_COMPLETED, Output: done, Usage: usage})
	case "figures then waits":
		// Two usage figures, then wait until standard input closes, so that a
		// heartbeat can carry the runner's count of the two before the run ends
		// (requirement SPD-001).
		writeLine(&harnessv1alpha1.Line{Kind: &harnessv1alpha1.Line_Usage{Usage: testFigure()}})
		writeLine(&harnessv1alpha1.Line{Kind: &harnessv1alpha1.Line_Usage{Usage: testFigure()}})
		_, _ = in.ReadString(0)
		fmt.Fprintln(os.Stderr, fakeAdapterPrefix+"standard input closed")
		return resultOK(&harnessv1alpha1.Result{Status: harnessv1alpha1.Result_STATUS_STOPPED, Output: `{"summary":"partial"}`, Usage: usage})
	case "figures until stopped":
		// A usage figure every few milliseconds until standard input
		// closes, as a harness that keeps calling the model does.
		closed := make(chan struct{})
		go func() {
			_, _ = in.ReadString(0)
			close(closed)
		}()
		for start := time.Now(); time.Since(start) < figureLimit; {
			select {
			case <-closed:
				fmt.Fprintln(os.Stderr, fakeAdapterPrefix+"standard input closed")
				return resultOK(&harnessv1alpha1.Result{Status: harnessv1alpha1.Result_STATUS_STOPPED, Output: `{"summary":"partial"}`, Usage: usage})
			case <-time.After(5 * time.Millisecond):
				writeLine(&harnessv1alpha1.Line{Kind: &harnessv1alpha1.Line_Usage{Usage: testFigure()}})
			}
		}
		fmt.Fprintln(os.Stderr, fakeAdapterPrefix+"nobody stopped me")
		return resultOK(&harnessv1alpha1.Result{Status: harnessv1alpha1.Result_STATUS_COMPLETED, Output: done, Usage: usage})
	case "unlisted figure":
		figure := testFigure()
		figure.Model = unlistedModel
		writeLine(&harnessv1alpha1.Line{Kind: &harnessv1alpha1.Line_Usage{Usage: figure}})
		_, _ = in.ReadString(0)
		fmt.Fprintln(os.Stderr, fakeAdapterPrefix+"standard input closed")
		return resultOK(&harnessv1alpha1.Result{Status: harnessv1alpha1.Result_STATUS_STOPPED, Usage: usage})
	}
	return 0, false
}

// limitedButTheFallback acts in the mode "limited but the fallback": the
// provider's limit stops the run of every adapter but the fallback
// adapter, after it wrote a file, and the fallback adapter completes
// (decision 0246). In the mode "limited but the fallback waits" the fallback
// adapter waits until standard input closes, so that heartbeats of its run can
// carry its usage so far (requirement SPD-001).
func limitedButTheFallback(mode string, in *bufio.Reader, done string, usage *harnessv1alpha1.Usage) int {
	if filepath.Base(os.Args[0]) != fallbackAdapterFile {
		write("internal/runner/primary.go", "package runner\n")
		return result(&harnessv1alpha1.Result{Status: harnessv1alpha1.Result_STATUS_LIMITED, Usage: usage})
	}
	if mode == "limited but the fallback waits" {
		write("internal/runner/b.go", "package runner\n")
		_, _ = in.ReadString(0)
		fmt.Fprintln(os.Stderr, fakeAdapterPrefix+"standard input closed")
		return result(&harnessv1alpha1.Result{Status: harnessv1alpha1.Result_STATUS_STOPPED, Output: `{"summary":"partial"}`, Usage: usage})
	}
	write("internal/runner/b.go", "package runner\n")
	return result(&harnessv1alpha1.Result{Status: harnessv1alpha1.Result_STATUS_COMPLETED, Output: done, Usage: usage})
}

// afterTheStop is the line that the fake adapter logs when it did what its mode
// says after the runner asked it to stop.
const afterTheStop = "done after the stop"

// endingModes acts in the modes of the tests of how an invocation ends, which
// wait for standard input to close and then end in a way that the outcome must
// not depend on, and reports whether mode is one of them (requirements
// END-003 and END-004).
func endingModes(mode string, in *bufio.Reader, done string, usage *harnessv1alpha1.Usage) (int, bool) {
	closed := func() {
		_, _ = in.ReadString(0)
		fmt.Fprintln(os.Stderr, fakeAdapterPrefix+"standard input closed")
	}
	unlisted := func() {
		figure := testFigure()
		figure.Model = unlistedModel
		writeLine(&harnessv1alpha1.Line{Kind: &harnessv1alpha1.Line_Usage{Usage: figure}})
	}
	switch mode {
	case "success with a last line":
		fmt.Fprintln(os.Stderr, fakeAdapterPrefix+adapterLastLine)
		return resultOK(&harnessv1alpha1.Result{Status: harnessv1alpha1.Result_STATUS_COMPLETED, Output: done, Usage: usage})
	case "unlisted figure then exit 1":
		unlisted()
		closed()
		return 1, true
	case "unlisted figure then ignore stop":
		unlisted()
		closed()
		time.Sleep(time.Hour)
		return 0, true
	case "unlisted figure then refusals":
		unlisted()
		closed()
		return resultOK(&harnessv1alpha1.Result{Status: harnessv1alpha1.Result_STATUS_STOPPED, Refusals: testRefusals(), Usage: usage})
	case "stop then exit 1":
		closed()
		return 1, true
	case "stop then figures":
		// After the stop: figures that reach the token cap of the budget, then
		// wait for the kill.
		closed()
		for range 6 {
			writeLine(&harnessv1alpha1.Line{Kind: &harnessv1alpha1.Line_Usage{Usage: testFigure()}})
		}
		fmt.Fprintln(os.Stderr, fakeAdapterPrefix+afterTheStop)
		time.Sleep(time.Hour)
		return 0, true
	case "stop then an unlisted figure":
		closed()
		unlisted()
		fmt.Fprintln(os.Stderr, fakeAdapterPrefix+afterTheStop)
		time.Sleep(time.Hour)
		return 0, true
	case "stop then refusals":
		closed()
		return resultOK(&harnessv1alpha1.Result{Status: harnessv1alpha1.Result_STATUS_STOPPED, Refusals: testRefusals(), Usage: usage})
	case "failed with refusals then exit 1":
		result(&harnessv1alpha1.Result{Status: harnessv1alpha1.Result_STATUS_FAILED, Refusals: testRefusals(), Usage: usage})
		return 1, true
	}
	return 0, false
}

// resultOK writes r as result does and returns its status and true.
func resultOK(r *harnessv1alpha1.Result) (int, bool) {
	return result(r), true
}

// writeStart writes the time at which the fake adapter started, in
// nanoseconds since the epoch, to the file start in the directory that
// fakeAdapterPIDDir names, before the delay of its process id. A test that
// asks when the wall-time limit of 4 s ends reads it. It writes the file as
// writePID does.
func writeStart() error {
	root, err := os.OpenRoot(os.Getenv(fakeAdapterPIDDir))
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	if err := root.WriteFile("start.new", []byte(strconv.FormatInt(time.Now().UnixNano(), 10)), 0o600); err != nil {
		return err
	}
	return root.Rename("start.new", "start")
}

// writePID writes the process id to the file pid in the directory that
// fakeAdapterPIDDir names, or to the file child for a process that the
// fake adapter started. It writes the id to another name first and renames
// the file, because the tests wait until the file exists and then read it:
// on a busy machine they read a file that held no id yet.
func writePID() error {
	root, err := os.OpenRoot(os.Getenv(fakeAdapterPIDDir))
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	name := "pid"
	if os.Getenv(fakeAdapterMode) == "sleep" {
		name = "child"
	}
	if err := root.WriteFile(name+".new", []byte(strconv.Itoa(os.Getpid())), 0o600); err != nil {
		return err
	}
	return root.Rename(name+".new", name)
}

// startChild starts the test binary again in the mode sleep, a process
// that outlives the fake adapter unless it is killed, and waits until it
// wrote its process id.
func startChild() {
	cmd := exec.CommandContext(context.Background(), "/proc/self/exe")
	cmd.Env = append(os.Environ(), fakeAdapterMode+"=sleep")
	if err := cmd.Start(); err != nil {
		panic(err)
	}
	root, err := os.OpenRoot(os.Getenv(fakeAdapterPIDDir))
	if err != nil {
		panic(err)
	}
	defer func() { _ = root.Close() }()
	for {
		if _, err := root.Stat("child"); err == nil {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// gitAdapter checks that git status in the workspace shows no changes,
// writes a file and checks that git diff shows it, commits it, writes a
// hook and a nested repository, and returns the exit status.
func gitAdapter(done string, usage *harnessv1alpha1.Usage) int {
	ctx := context.Background()
	run := func(cmd *exec.Cmd, dir string) string {
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=Agent", "GIT_AUTHOR_EMAIL=agent@example.com",
			"GIT_COMMITTER_NAME=Agent", "GIT_COMMITTER_EMAIL=agent@example.com")
		out, err := cmd.CombinedOutput()
		if err != nil {
			fmt.Fprintf(os.Stderr, "%s%q: %v\n%s", fakeAdapterPrefix, cmd.Args, err, out)
			os.Exit(9)
		}
		return string(out)
	}
	if got := run(exec.CommandContext(ctx, "git", "status", "--porcelain", "--untracked-files=all"), "."); got != "" {
		fmt.Fprintf(os.Stderr, "%sgit status shows %q before any change\n", fakeAdapterPrefix, got)
		return 9
	}
	write("internal/runner/a.go", "package runner // changed\n")
	if got := run(exec.CommandContext(ctx, "git", "diff", "--name-only"), "."); got != "internal/runner/a.go\n" {
		fmt.Fprintf(os.Stderr, "%sgit diff shows %q\n", fakeAdapterPrefix, got)
		return 9
	}
	run(exec.CommandContext(ctx, "git", "commit", "--quiet", "--all", "--message=agent"), ".")
	run(exec.CommandContext(ctx, "git", "branch", "agent-branch"), ".")
	// A hook that the runner ran would get the runner's environment.
	write(".git/hooks/post-index-change", "#!/bin/sh\ntouch \"$"+fakeAdapterPIDDir+"/hook ran\"\n")
	root, err := os.OpenRoot(".")
	if err != nil {
		panic(err)
	}
	defer func() { _ = root.Close() }()
	if err := root.Chmod(".git/hooks/post-index-change", 0o700); err != nil {
		panic(err)
	}
	write("internal/runner/lib/x.go", "package lib\n")
	run(exec.CommandContext(ctx, "git", "init", "--quiet"), "internal/runner/lib")
	run(exec.CommandContext(ctx, "git", "add", "--all"), "internal/runner/lib")
	run(exec.CommandContext(ctx, "git", "commit", "--quiet", "--message=nested"), "internal/runner/lib")
	return result(&harnessv1alpha1.Result{Status: harnessv1alpha1.Result_STATUS_COMPLETED, Output: done, Usage: usage})
}

// write writes content to the file name of the fake adapter's workspace.
func write(name, content string) {
	if err := os.MkdirAll(filepath.Dir(name), 0o750); err != nil {
		panic(err)
	}
	if err := os.WriteFile(name, []byte(content), 0o600); err != nil {
		panic(err)
	}
}

// result writes r to standard output as the last line and returns exit
// status 0.
func result(r *harnessv1alpha1.Result) int {
	writeLine(&harnessv1alpha1.Line{Kind: &harnessv1alpha1.Line_Result{Result: r}})
	return 0
}

// writeLine writes l to standard output as one line of protojson.
func writeLine(l *harnessv1alpha1.Line) {
	out, err := protojson.Marshal(l)
	if err != nil {
		panic(err)
	}
	fmt.Println(string(out))
}

// testRefusals are the refusals the fake adapter reports: one of each
// kind of what was asked.
func testRefusals() []*harnessv1alpha1.Refusal {
	return []*harnessv1alpha1.Refusal{
		{Tool: harnessv1alpha1.Capabilities_TOOL_KIND_EDIT, Asked: &harnessv1alpha1.Refusal_Path{Path: "README.md"}},
		{Tool: harnessv1alpha1.Capabilities_TOOL_KIND_RUN_COMMANDS, Asked: &harnessv1alpha1.Refusal_Command{Command: "GOFLAGS=-x go test ./..."}},
		{Tool: harnessv1alpha1.Capabilities_TOOL_KIND_WEB, Asked: &harnessv1alpha1.Refusal_Host{Host: "example.com"}},
	}
}

// testFigure is the usage figure the fake adapter passes during the run.
func testFigure() *harnessv1alpha1.UsageFigure {
	return &harnessv1alpha1.UsageFigure{
		Model: "claude-sonnet-5-5", InputTokens: 3, FiveMinuteCacheWriteTokens: 5, OneHourCacheWriteTokens: 7,
		CacheReadTokens: 11, OutputTokens: 13, WebSearches: 2, Speed: "fast", InferenceGeo: "us",
	}
}

// fakeService is a RunnerService that hands out one invocation and records
// the calls.
type fakeService struct {
	mu sync.Mutex
	// claim is the response of the first Claim; later claims get none.
	claim *runnerv1alpha1.ClaimResponse
	// cancelAt is the heartbeat whose response carries a cancel request,
	// counted from 1; zero for none.
	cancelAt int
	// cancelWhen, when set, makes the response of every heartbeat for which
	// it reports true carry a cancel request.
	cancelWhen func() bool
	// availableWhen, when set, makes the response of every heartbeat for
	// which it reports true say that the reviews are available.
	availableWhen func() bool
	// heartbeatErr is the error of every Heartbeat when set.
	heartbeatErr error
	// logFailures is how many of the first SendLog calls fail because the
	// control plane cannot be reached.
	logFailures int
	// leaseTimeout is the lease timeout that each heartbeat gives;
	// testLeaseTimeout when zero.
	leaseTimeout time.Duration
	heartbeats   int
	// usages are the usage so far that each heartbeat carried, in order, nil
	// for a heartbeat that carried none (requirement SPD-001).
	usages []*eventsv1alpha1.InvocationResult_Usage
	logs   []byte
	// batches are the log batches sent, one entry for each.
	batches []string
	reports []*runnerv1alpha1.ReportRequest
	// onClaim, when set, runs when the runner claims the invocation.
	onClaim func()
	// onHeartbeat, when set, runs at the start of each heartbeat with its
	// context, and an error it returns is the heartbeat's.
	onHeartbeat func(context.Context) error
	// onReport, when set, runs at the start of each report.
	onReport func()
	// onSendLog, when set, runs at the start of each SendLog with its
	// context, and an error it returns is the call's.
	onSendLog func(context.Context) error
	// onClaimAgain, when set, runs when the runner claims after the one
	// invocation was handed out.
	onClaimAgain func()
}

func (f *fakeService) Claim(_ context.Context, req *runnerv1alpha1.ClaimRequest) (*runnerv1alpha1.ClaimResponse, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.onClaim != nil && f.claim != nil {
		f.onClaim()
	}
	if f.onClaimAgain != nil && f.claim == nil {
		f.onClaimAgain()
	}
	if len(req.GetProtocolVersions()) == 0 {
		return nil, errors.New("the claim names no protocol version")
	}
	res := f.claim
	f.claim = nil
	if res == nil {
		return &runnerv1alpha1.ClaimResponse{ProtocolVersion: req.GetProtocolVersions()[0]}, nil
	}
	return res, nil
}

func (f *fakeService) Heartbeat(ctx context.Context, req *runnerv1alpha1.HeartbeatRequest) (*runnerv1alpha1.HeartbeatResponse, error) {
	if f.onHeartbeat != nil {
		if err := f.onHeartbeat(ctx); err != nil {
			return nil, err
		}
	}
	// A real control plane cannot answer a call after its deadline, so the
	// fake renews no lease then, also when its hook made it wait
	// (getpumi/pumi#343).
	if err := endedCall(ctx); err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if req.GetInvocation() != "plan-1/1" || req.GetLeaseNumber() != 4 {
		return nil, fmt.Errorf("a heartbeat of %s with the lease %d", req.GetInvocation(), req.GetLeaseNumber())
	}
	f.heartbeats++
	f.usages = append(f.usages, proto.CloneOf(req.GetUsage()))
	if f.heartbeatErr != nil {
		return nil, f.heartbeatErr
	}
	timeout := f.leaseTimeout
	if timeout == 0 {
		timeout = testLeaseTimeout
	}
	res := &runnerv1alpha1.HeartbeatResponse{LeaseTimeout: durationpb.New(timeout)}
	if f.heartbeats == f.cancelAt || (f.cancelWhen != nil && f.cancelWhen()) {
		res.Cancel = &runnerv1alpha1.HeartbeatResponse_Cancel{RequestedBy: "/person/michael"}
	}
	res.ReviewsAvailable = f.availableWhen != nil && f.availableWhen()
	return res, nil
}

// endedCall returns the error with which a call over HTTP fails when its
// context ended before the answer, or nil while it has not.
func endedCall(ctx context.Context) error {
	err := ctx.Err()
	if err == nil {
		return nil
	}
	code := connect.CodeCanceled
	if errors.Is(err, context.DeadlineExceeded) {
		code = connect.CodeDeadlineExceeded
	}
	return connect.NewError(code, err.Error())
}

func (f *fakeService) Report(_ context.Context, req *runnerv1alpha1.ReportRequest) (*runnerv1alpha1.ReportResponse, error) {
	if f.onReport != nil {
		f.onReport()
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reports = append(f.reports, req)
	return &runnerv1alpha1.ReportResponse{}, nil
}

func (f *fakeService) SendLog(ctx context.Context, req *runnerv1alpha1.SendLogRequest) (*runnerv1alpha1.SendLogResponse, error) {
	if f.onSendLog != nil {
		if err := f.onSendLog(ctx); err != nil {
			return nil, err
		}
	}
	// Nor can it keep a batch's lines after the call's deadline
	// (getpumi/pumi#380).
	if err := endedCall(ctx); err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if req.GetInvocation() != "plan-1/1" || req.GetLeaseNumber() != 4 {
		return nil, fmt.Errorf("a log batch of %s with the lease %d", req.GetInvocation(), req.GetLeaseNumber())
	}
	if f.logFailures > 0 {
		f.logFailures--
		return nil, unreachable
	}
	f.logs = append(f.logs, req.GetOutput()...)
	f.batches = append(f.batches, string(req.GetOutput()))
	return &runnerv1alpha1.SendLogResponse{}, nil
}

// fakeBlobs is the blob store of the runner's tenant in the tests: it
// keeps each blob in memory, or fails every Put with err when it is set.
type fakeBlobs struct {
	mu    sync.Mutex
	blobs map[string]string
	err   error
	// onPut, when set, runs at the start of each Put, as a blob store that
	// is slow to store a blob.
	onPut func()
}

func (b *fakeBlobs) Put(_ context.Context, content io.Reader) (string, error) {
	if b.onPut != nil {
		b.onPut()
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.err != nil {
		return "", b.err
	}
	data, err := io.ReadAll(content)
	if err != nil {
		return "", err
	}
	hash := blobHash(string(data))
	if b.blobs == nil {
		b.blobs = map[string]string{}
	}
	b.blobs[hash] = string(data)
	return hash, nil
}

// stored returns the blobs stored so far.
func (b *fakeBlobs) stored() map[string]string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return maps.Clone(b.blobs)
}

// outputBlobs returns the blobs stored so far, without the log of the
// report.
func (f *fixture) outputBlobs(report *runnerv1alpha1.ReportRequest) map[string]string {
	stored := f.blobs.stored()
	delete(stored, report.GetResult().GetLogBlobHash())
	return stored
}

// blobHash returns the blob hash of content: "sha256:" and its SHA-256.
func blobHash(content string) string {
	sum := sha256.Sum256([]byte(content))
	return "sha256:" + hex.EncodeToString(sum[:])
}

// report returns the one report, failing the test when there is not
// exactly one.
func (f *fakeService) report(t *testing.T) *runnerv1alpha1.ReportRequest {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.reports) != 1 {
		t.Fatalf("the runner made %d reports, want 1; the log is\n%s", len(f.reports), f.logs)
	}
	return f.reports[0]
}

// log returns the log output sent so far.
func (f *fakeService) log() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return string(f.logs)
}

// testLeaseTimeout is the lease timeout of the fake service, short so
// that the runner sends heartbeats during a test, and long enough that a
// heartbeat answers before its deadline, the lease end, under the load of the
// other tests: the fake refuses a heartbeat after its deadline
// (getpumi/pumi#343). With 30 ms, about a hundred tests lost their lease so
// when six runs of the package ran at once on one CPU, with 300 ms a few, and
// with 1 s three did in CI, and with 3 s one did, where the runner sent
// heartbeats more than 2 s late under the load of the other packages' tests.
const testLeaseTimeout = 10 * time.Second

// fixture is a repository, a fake service that hands out one invocation
// of its tree and the configuration of a runner for them.
type fixture struct {
	repo    *testRepo
	service *fakeService
	blobs   *fakeBlobs
	gateway *fakeGateway
	// doc is the invocation document that the fake service hands out.
	doc *runnerv1alpha1.Invocation
	cfg Config
	// pidDir is the directory in which the fake adapter writes its
	// process id.
	pidDir string
}

// newFixture returns a fixture whose adapter runs in mode.
func newFixture(t *testing.T, mode string) *fixture {
	t.Helper()
	setFake(t, fakeAdapterMode, mode)
	pidDir := t.TempDir()
	setFake(t, fakeAdapterPIDDir, pidDir)
	// The fake's settings are above the work directory, which the tests
	// check is left empty.
	top := t.TempDir()
	placeFake(t, top)
	workDir := filepath.Join(top, "work")
	if err := os.Mkdir(workDir, 0o750); err != nil {
		t.Fatal(err)
	}
	repo := newTestRepo(t)
	doc := &runnerv1alpha1.Invocation{
		Invocation:     "plan-1/1",
		IdempotencyKey: "plan-1/1",
		Component:      &harnessv1alpha1.Component{Kind: harnessv1alpha1.Component_KIND_AGENT_RUN, Name: "fake", Version: "1"},
		Input:          &harnessv1alpha1.Input{Repo: "example/repo", Tree: repo.tree, Task: "Add b.go."},
		Role:           harnessv1alpha1.Role_ROLE_AGENT,
		Capabilities: &harnessv1alpha1.Capabilities{
			WritePaths: []string{"internal/runner/**"},
			Network:    &harnessv1alpha1.Capabilities_Network{Access: harnessv1alpha1.Capabilities_Network_ACCESS_GATEWAY},
			Tools:      []harnessv1alpha1.Capabilities_ToolKind{harnessv1alpha1.Capabilities_TOOL_KIND_EDIT},
		},
		Budget:            &harnessv1alpha1.Usage{Tokens: 50_000, CostMicrodollars: 70_000},
		OutputMessage:     "pumi.workflow.v1alpha1.ImplementationOutput",
		CredentialHandles: []string{"handle-never-sent"},
		ModelRole:         "frontier",
	}
	service := &fakeService{claim: &runnerv1alpha1.ClaimResponse{
		ProtocolVersion: &runnerv1alpha1.ProtocolVersion{Major: 1},
		Invocation:      doc,
		LeaseNumber:     4,
		LeaseTimeout:    durationpb.New(testLeaseTimeout),
	}}
	blobs := &fakeBlobs{}
	gateway := &fakeGateway{totals: GatewayTotals{Tokens: gatewayTokens, CostMicrodollars: gatewayCost}}
	return &fixture{repo: repo, service: service, blobs: blobs, gateway: gateway, doc: doc, pidDir: pidDir, cfg: Config{
		Service: service,
		Blobs:   blobs,
		Gateway: gateway,
		Adapters: map[string]Adapter{
			fakeAdapterName: {Path: "/proc/self/exe", SHA256: fakeAdapterHash(t)},
		},
		Roles:      map[string]string{"frontier": fakeAdapterName},
		Repository: repo.dir,
		WorkDir:    workDir,
		// Long enough for an adapter that stops on its own to start, which
		// takes a while with the race detector.
		Grace:       10 * time.Second,
		LogInterval: 20 * time.Millisecond,
	}}
}

// cancelOnceWritten makes the heartbeats carry a cancel request once the
// fake adapter wrote the file name to its process id directory. A test
// whose grace period is short waits for the adapter so: under the load of
// the other tests the adapter can start late, and a cancel at a fixed
// heartbeat would let the runner kill the adapter before it wrote its
// process id.
func (f *fixture) cancelOnceWritten(name string) {
	f.service.cancelWhen = func() bool {
		_, err := os.Stat(filepath.Join(f.pidDir, name))
		return err == nil
	}
}

// cancelOnceLogged makes the heartbeats carry a cancel request once the log
// that the service holds says text. The service holds its lock when it calls
// the hook, so the hook reads the log directly.
func (f *fixture) cancelOnceLogged(text string) {
	f.service.cancelWhen = func() bool {
		return strings.Contains(string(f.service.logs), text)
	}
}

// runOne runs one invocation and fails the test unless the runner claimed
// one and returned no error.
func (f *fixture) runOne(t *testing.T) *runnerv1alpha1.ReportRequest {
	t.Helper()
	ran, err := RunOne(t.Context(), f.cfg)
	if err != nil || !ran {
		t.Fatalf("RunOne = %v, %v; want true, nil; the log is\n%s", ran, err, f.service.log())
	}
	return f.service.report(t)
}

// changed returns the paths that tree changes from the fixture's tree.
func (f *fixture) changed(t *testing.T, tree string) []string {
	t.Helper()
	g, err := openRepository(t.Context(), f.repo.dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	paths, err := g.changed(t.Context(), f.repo.tree, tree)
	if err != nil {
		t.Fatal(err)
	}
	return paths
}

// sentInvocation returns the harness invocation that the fake adapter
// logged.
func sentInvocation(t *testing.T, log string) *harnessv1alpha1.Invocation {
	t.Helper()
	for line := range strings.Lines(log) {
		if rest, ok := strings.CutPrefix(line, fakeAdapterPrefix+"invocation "); ok {
			inv := &harnessv1alpha1.Invocation{}
			if err := protojson.Unmarshal([]byte(rest), inv); err != nil {
				t.Fatal(err)
			}
			return inv
		}
	}
	t.Fatalf("the adapter logged no invocation; the log is\n%s", log)
	return nil
}

// checkEmpty fails the test when the directory dir has any entries.
func checkEmpty(t *testing.T, dir string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Errorf("%s still holds %v", dir, entries)
	}
}

// TestASuccessfulInvocation takes over five seconds, because the fake adapter
// runs longer than a heartbeat interval of the fixture's lease, a third of
// 10 s, so that a heartbeat comes while it runs also when the runner is slow
// under load.
func TestASuccessfulInvocation(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "success")
	setFake(t, fakeAdapterPIDDelay, "5s")
	report := f.runOne(t)
	if report.GetInvocation() != "plan-1/1" || report.GetLeaseNumber() != 4 {
		t.Errorf("the report is of %s with the lease %d, want plan-1/1 with 4", report.GetInvocation(), report.GetLeaseNumber())
	}
	if report.GetOutcome() != eventsv1alpha1.InvocationFinished_OUTCOME_SUCCEEDED {
		t.Errorf("the outcome is %v, want succeeded; the log is\n%s", report.GetOutcome(), f.service.log())
	}
	result := report.GetResult()
	if got := f.changed(t, result.GetTree()); len(got) != 1 || got[0] != "internal/runner/b.go" {
		t.Errorf("the resulting tree changes %q, want internal/runner/b.go", got)
	}
	out := &workflowv1alpha1.ImplementationOutput{}
	if err := protojson.Unmarshal([]byte(result.GetOutput()), out); err != nil || out.GetSummary() != "done" {
		t.Errorf("the output %q parses to %v, %v; want the summary done", result.GetOutput(), out, err)
	}
	if u := result.GetUsage(); u.GetTokens() != gatewayTokens || u.GetCostMicrodollars() != gatewayCost || u.GetSeconds() < 1 {
		t.Errorf("the usage is %v, want the gateway's totals and the measured seconds (decision 0230)", u)
	}
	if f.service.heartbeats == 0 {
		t.Error("the runner sent no heartbeat while the adapter ran")
	}
	checkEmpty(t, f.cfg.WorkDir)
}

func TestTheAdapterGetsTheHarnessInvocation(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "success")
	f.runOne(t)
	inv := sentInvocation(t, f.service.log())
	if !filepath.IsAbs(inv.GetWorkspace()) || filepath.Dir(filepath.Dir(inv.GetWorkspace())) != f.cfg.WorkDir {
		t.Errorf("the workspace is %s, want a new directory in %s", inv.GetWorkspace(), f.cfg.WorkDir)
	}
	if inv.GetInput().GetTree() != f.repo.tree || inv.GetInput().GetTask() != "Add b.go." {
		t.Errorf("the input is %v", inv.GetInput())
	}
	schema := inv.GetOutputSchema()
	if schema.GetMessage() != "pumi.workflow.v1alpha1.ImplementationOutput" || !strings.Contains(schema.GetJsonSchema(), `"summary"`) {
		t.Errorf("the output schema is %v, want ImplementationOutput's", schema)
	}
	if g := inv.GetGateway(); g.GetBaseUrl() != fakeGatewayURL || g.GetToken() != maskedCredential || g.GetKeepsSignIn() {
		t.Errorf("the gateway is %v, want the fake gateway's URL, the masked token and no sign-in kept", g)
	}
	if strings.Contains(f.service.log(), "handle-never-sent") {
		t.Error("the adapter got a credential handle")
	}
}

func TestTheLogComesFromStandardError(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "success")
	f.runOne(t)
	if log := f.service.log(); !strings.Contains(log, fakeAdapterPrefix+"pid ") {
		t.Errorf("the log does not hold the adapter's standard error; it is\n%s", log)
	}
}

// syncBuffer is a bytes.Buffer that is safe for concurrent use.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// TestTheLogIsWrittenToTheOutput: the runner also writes the log, the
// adapter's standard error and its own lines, to Config.Output, each line
// after the invocation's id, so that pumi run prints it (getpumi/pumi#88).
func TestTheLogIsWrittenToTheOutput(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "exit 3")
	var out syncBuffer
	f.cfg.Output = &out
	f.runOne(t)
	got := out.String()
	for _, want := range []string{"plan-1/1: " + fakeAdapterPrefix + "pid ", "plan-1/1: " + runnerPrefix} {
		if !strings.Contains(got, want) {
			t.Errorf("the output does not hold a line starting with %q; it is\n%s", want, got)
		}
	}
	for line := range strings.SplitSeq(strings.TrimSuffix(got, "\n"), "\n") {
		if !strings.HasPrefix(line, "plan-1/1: ") {
			t.Errorf("the output line %q does not start with the invocation", line)
		}
	}
}

func TestAnUnchangedWorkspaceGivesNoTree(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "unchanged")
	report := f.runOne(t)
	if report.GetOutcome() != eventsv1alpha1.InvocationFinished_OUTCOME_SUCCEEDED || report.GetResult().GetTree() != "" {
		t.Errorf("the outcome is %v with the tree %q, want succeeded with none (decision 0162)",
			report.GetOutcome(), report.GetResult().GetTree())
	}
}

func TestAFailedRun(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "failed")
	report := f.runOne(t)
	if report.GetOutcome() != eventsv1alpha1.InvocationFinished_OUTCOME_FAILED {
		t.Errorf("the outcome is %v, want failed", report.GetOutcome())
	}
	if report.GetResult().GetUsage().GetTokens() != gatewayTokens {
		t.Errorf("the usage is %v, want the gateway's totals", report.GetResult().GetUsage())
	}
}

// Verifies: GRD-010
func TestAnInvalidResultFailsTheInvocation(t *testing.T) {
	t.Parallel()
	// The runner's line that gives each mode's own reason.
	const noLine = "does not parse as a pumi.harness.v1alpha1.Line"
	const afterResult = "after its result, which must be the last line"
	for mode, reason := range map[string]string{
		"not json":               noLine,
		"no result":              "the adapter wrote no result",
		"exit 3":                 "exit status 3",
		"unknown field":          "the structured output does not parse as pumi.workflow.v1alpha1.ImplementationOutput",
		"no output":              "the adapter completed without the structured output",
		"stopped unasked":        "the adapter stopped, but the runner did not ask it to",
		"usage after the result": afterResult,
		"two results":            afterResult,
		"bare result":            noLine,
		"empty line":             "holds neither a usage figure nor the result",
	} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t, mode)
			report := f.runOne(t)
			if report.GetOutcome() != eventsv1alpha1.InvocationFinished_OUTCOME_FAILED {
				t.Errorf("the outcome is %v, want failed", report.GetOutcome())
			}
			if r := report.GetResult(); r.GetTree() != "" || r.GetOutput() != "" {
				t.Errorf("the result holds the tree %q and the output %q, want neither", r.GetTree(), r.GetOutput())
			}
			if line := runnerFailureLine(f.service.log()); !strings.Contains(line, reason) {
				t.Errorf("the runner's line that says why the invocation failed is %q, want one that says %q", line, reason)
			}
		})
	}
}

// runnerFailureLine returns the line of log in which the runner says that the
// invocation failed, or "" when it has none.
func runnerFailureLine(log string) string {
	for line := range strings.Lines(log) {
		if strings.HasPrefix(line, runnerPrefix) && strings.Contains(line, " failed: ") {
			return strings.TrimSpace(line)
		}
	}
	return ""
}

func TestOutputFilesAreUploaded(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "output files")
	report := f.runOne(t)
	if report.GetOutcome() != eventsv1alpha1.InvocationFinished_OUTCOME_SUCCEEDED {
		t.Fatalf("the outcome is %v, want succeeded; the log is\n%s", report.GetOutcome(), f.service.log())
	}
	want := []*eventsv1alpha1.InvocationResult_OutputFile{
		{Path: "internal/runner/report.txt", BlobHash: blobHash("report\n")},
		{Path: "internal/runner/notes/b.txt", BlobHash: blobHash("notes\n")},
	}
	got := report.GetResult().GetOutputFiles()
	if len(got) != len(want) {
		t.Fatalf("the output files are %v, want %v", got, want)
	}
	for i := range want {
		if !proto.Equal(got[i], want[i]) {
			t.Errorf("output file %d is %v, want %v", i, got[i], want[i])
		}
	}
	stored := f.outputBlobs(report)
	if stored[blobHash("report\n")] != "report\n" || stored[blobHash("notes\n")] != "notes\n" || len(stored) != 2 {
		t.Errorf("the blob store holds %q, want the two files", stored)
	}
}

// changesAFile reports whether the fake adapter in the mode of an output file
// that is bad changes a file in its workspace.
func changesAFile(mode string) bool {
	return mode == "output file link" || mode == "output file good then missing"
}

// TestABadOutputFileFailsTheInvocation: an output file that cannot be stored
// fails the invocation, whatever the files before it, which the blob store does
// not get either.
//
// Verifies: END-005
func TestABadOutputFileFailsTheInvocation(t *testing.T) {
	t.Parallel()
	for mode, named := range map[string]string{
		"output file absolute":  `/pid" is not a path in the workspace`,
		"output file above":     `"../index" is not a path in the workspace`,
		"output file link":      `"internal/runner/link": openat internal/runner/link: path escapes from parent`,
		"output file missing":   `"internal/runner/never.txt": openat internal/runner/never.txt: no such file or directory`,
		"output file directory": `"internal/runner": it is not a regular file`,
		"output file empty":     `"" is not a path in the workspace`,
		// A good file before the bad one is stored by none.
		"output file good then missing": `"internal/runner/never.txt": openat internal/runner/never.txt: no such file or directory`,
	} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t, mode)
			report := f.runOne(t)
			if report.GetOutcome() != eventsv1alpha1.InvocationFinished_OUTCOME_FAILED {
				t.Errorf("the outcome is %v, want failed", report.GetOutcome())
			}
			// A failed agent run that changed a file keeps the workspace's
			// tree (decision 0348), whose link and good file are the only
			// changes of the modes that make one.
			if r := report.GetResult(); (r.GetTree() != "") != changesAFile(mode) || r.GetOutput() != "" || len(r.GetOutputFiles()) != 0 {
				t.Errorf("the result holds the tree %q, the output %q and the output files %v, want the tree only for a mode that changed a file", r.GetTree(), r.GetOutput(), r.GetOutputFiles())
			}
			if stored := f.outputBlobs(report); len(stored) != 0 {
				t.Errorf("the runner stored %q besides the log, want nothing", stored)
			}
			if log := f.service.log(); !strings.Contains(log, runnerPrefix) || !strings.Contains(log, named) {
				t.Errorf("the log does not name %s as the reason the invocation failed; it is\n%s", named, log)
			}
		})
	}
}

func TestAFailedUploadFailsTheInvocation(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "output files")
	f.blobs.err = errors.New("the disk is full")
	report := f.runOne(t)
	if report.GetOutcome() != eventsv1alpha1.InvocationFinished_OUTCOME_FAILED {
		t.Errorf("the outcome is %v, want failed", report.GetOutcome())
	}
	// The tree is the workspace's: the agent run wrote its output files
	// there (decision 0348).
	if r := report.GetResult(); len(r.GetOutputFiles()) != 0 || r.GetTree() == "" {
		t.Errorf("the result holds the output files %v and the tree %q, want no output files and the workspace's tree", r.GetOutputFiles(), r.GetTree())
	}
	if log := f.service.log(); !strings.Contains(log, "the disk is full") {
		t.Errorf("the log does not give the store's error; it is\n%s", log)
	}
}

func TestOutputFilesOfAnInvocationThatFailsAreNotUploaded(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "output files outside the paths")
	report := f.runOne(t)
	if report.GetOutcome() != eventsv1alpha1.InvocationFinished_OUTCOME_FAILED {
		t.Errorf("the outcome is %v, want failed (decision 0159)", report.GetOutcome())
	}
	if stored := f.outputBlobs(report); len(stored) != 0 {
		t.Errorf("the runner stored %q besides the log for an invocation that failed, want nothing", stored)
	}
}

func TestTheAgentUsesTheWorkspaceGit(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "git")
	refs := f.repo.run(exec.CommandContext(t.Context(), "git", "for-each-ref"))
	report := f.runOne(t)
	// The agent wrote and committed in .git, outside the allowed paths,
	// which the confinement check ignores (decision 0247).
	if report.GetOutcome() != eventsv1alpha1.InvocationFinished_OUTCOME_SUCCEEDED {
		t.Fatalf("the outcome is %v, want succeeded; the log is\n%s", report.GetOutcome(), f.service.log())
	}
	tree := report.GetResult().GetTree()
	if got, want := f.changed(t, tree), []string{"internal/runner/a.go", "internal/runner/lib/x.go"}; !slices.Equal(got, want) {
		t.Errorf("the resulting tree changes %q, want %q", got, want)
	}
	g, err := openRepository(t.Context(), f.repo.dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	checkNoGit(t, g, tree)
	if after := f.repo.run(exec.CommandContext(t.Context(), "git", "for-each-ref")); after != refs {
		t.Errorf("the refs of the project's repository were\n%s\nand are now\n%s", refs, after)
	}
	if _, err := os.Stat(filepath.Join(f.pidDir, "hook ran")); !os.IsNotExist(err) {
		t.Errorf("the hook the agent wrote ran: %v", err)
	}
}

func TestAWriteOutsideThePathsFailsTheInvocation(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "outside")
	report := f.runOne(t)
	if report.GetOutcome() != eventsv1alpha1.InvocationFinished_OUTCOME_FAILED {
		t.Errorf("the outcome is %v, want failed (decision 0159)", report.GetOutcome())
	}
	if r := report.GetResult(); r.GetTree() != "" || r.GetOutput() != "" {
		t.Errorf("the result holds the tree %q and the output %q, want neither", r.GetTree(), r.GetOutput())
	}
	if log := f.service.log(); !strings.Contains(log, "README.md") {
		t.Errorf("the log does not name the path outside; it is\n%s", log)
	}
}

func TestATreeTheRepositoryDoesNotHaveFailsTheInvocation(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "success")
	f.service.claim.Invocation.Input.Tree = "0123456789abcdef0123456789abcdef01234567"
	report := f.runOne(t)
	if report.GetOutcome() != eventsv1alpha1.InvocationFinished_OUTCOME_FAILED {
		t.Errorf("the outcome is %v, want failed", report.GetOutcome())
	}
	if strings.Contains(f.service.log(), fakeAdapterPrefix) {
		t.Error("the runner started the adapter without a workspace")
	}
}

// Verifies: END-005
func TestACancelStopsTheAdapter(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "stop")
	f.service.cancelAt = 2
	report := f.runOne(t)
	if report.GetOutcome() != eventsv1alpha1.InvocationFinished_OUTCOME_CANCELLED {
		t.Errorf("the outcome is %v, want cancelled (decision 0035); the log is\n%s", report.GetOutcome(), f.service.log())
	}
	if !strings.Contains(f.service.log(), fakeAdapterPrefix+"standard input closed") {
		t.Errorf("the adapter did not see standard input close; the log is\n%s", f.service.log())
	}
	// A cancelled agent run carries no structured output (requirement END-005).
	if out := report.GetResult().GetOutput(); out != "" {
		t.Errorf("the output is %q, want none; the log is\n%s", out, f.service.log())
	}
	if got := f.changed(t, report.GetResult().GetTree()); len(got) != 1 {
		t.Errorf("the resulting tree changes %q, want the partial change", got)
	}
}

func TestAnAdapterThatDoesNotStopIsKilledAfterTheGracePeriod(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "ignore stop")
	f.cancelOnceWritten("pid")
	// The adapter runs after it saw standard input close, until the end of the
	// grace period, which the test fires through the seam.
	report := f.runOneKilledAfter(t, fakeAdapterPrefix+"standard input closed")
	if report.GetOutcome() != eventsv1alpha1.InvocationFinished_OUTCOME_CANCELLED {
		t.Errorf("the outcome is %v, want cancelled", report.GetOutcome())
	}
	f.checkGone(t)
}

func TestProcessesTheAdapterStartedAreKilled(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		mode    string
		outcome eventsv1alpha1.InvocationFinished_Outcome
	}{
		{"leave child", eventsv1alpha1.InvocationFinished_OUTCOME_SUCCEEDED},
		{"ignore stop with child", eventsv1alpha1.InvocationFinished_OUTCOME_CANCELLED},
	} {
		t.Run(c.mode, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t, c.mode)
			run := f.runOne
			if c.outcome == eventsv1alpha1.InvocationFinished_OUTCOME_CANCELLED {
				f.cancelOnceWritten("child")
				run = func(t *testing.T) *runnerv1alpha1.ReportRequest {
					return f.runOneKilledAfter(t, "asked to cancel the invocation")
				}
			}
			if report := run(t); report.GetOutcome() != c.outcome {
				t.Errorf("the outcome is %v, want %v; the log is\n%s", report.GetOutcome(), c.outcome, f.service.log())
			}
			f.checkGone(t)
		})
	}
}

// TestStoppingTheRunnerBeforeTheAdapterStartsReportsNothing: when the
// runner stops after the claim, while it checks the input tree out, the
// invocation is not reported as failed; like a stop while the adapter runs,
// it ends without a report (decision 0182).
func TestStoppingTheRunnerBeforeTheAdapterStartsReportsNothing(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "success")
	ctx, cancel := context.WithCancel(t.Context())
	f.service.onClaim = cancel
	ran, err := RunOne(ctx, f.cfg)
	if !ran || !errors.Is(err, context.Canceled) {
		t.Errorf("RunOne = %v, %v; want true and the context's error", ran, err)
	}
	if len(f.service.reports) != 0 {
		t.Errorf("the runner reported %v; a runner that stops reports nothing (decision 0182)", f.service.reports)
	}
	f.checkNotStarted(t)
	if _, stillOpen := f.gateway.state(); stillOpen {
		t.Error("the gateway token is still open")
	}
	checkEmpty(t, f.cfg.WorkDir)
}

func TestStoppingTheRunnerStopsTheAdapterWithoutAReport(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"stop", "ignore stop"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t, mode)
			grace := newFiredByTest()
			f.cfg.timers.grace = grace.make
			ctx, cancel := context.WithCancel(t.Context())
			done := make(chan struct{})
			go func() {
				defer close(done)
				waitFor(t, func() bool { return strings.Contains(f.service.log(), fakeAdapterPrefix+"invocation") })
				cancel()
				// The adapter that does not stop is killed when the grace
				// period ends, which the test fires.
				grace.fire(t)
			}()
			ran, err := RunOne(ctx, f.cfg)
			<-done
			if !ran || !errors.Is(err, context.Canceled) {
				t.Errorf("RunOne = %v, %v; want true and the context's error", ran, err)
			}
			if len(f.service.reports) != 0 {
				t.Errorf("the runner reported %v; a runner that stops reports nothing (decision 0182)", f.service.reports)
			}
			f.checkGone(t)
			checkEmpty(t, f.cfg.WorkDir)
		})
	}
}

func TestLosingTheLeaseStopsTheAdapterWithoutAReport(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "stop")
	// The lease is lost once the adapter runs; a lease lost before it starts
	// starts no adapter (TestALeaseLostWhileTheRunnerPreparesStartsNoAdapter).
	f.service.onHeartbeat = func(context.Context) error {
		if exists(filepath.Join(f.pidDir, "pid")) {
			return connect.NewError(connect.CodeAborted, "the lease is not current")
		}
		return nil
	}
	ran, err := RunOne(t.Context(), f.cfg)
	if !ran || err == nil || !strings.Contains(err.Error(), "the lease is not current") {
		t.Errorf("RunOne = %v, %v; want true and the heartbeat's error", ran, err)
	}
	if len(f.service.reports) != 0 {
		t.Errorf("the runner reported %v after it lost the lease", f.service.reports)
	}
	f.checkGone(t)
}

// unreachable is the error of a call of RunnerService that cannot reach
// the control plane.
var unreachable = connect.NewError(connect.CodeUnavailable, "the control plane cannot be reached")

// withLimit gives the fixture's invocation a budget with the wall-time
// limit seconds, and tokens and cost that the adapter's own figures are
// not.
func (f *fixture) withLimit(seconds int64) {
	f.service.claim.Invocation.Budget = &harnessv1alpha1.Usage{Tokens: 50_000, CostMicrodollars: 70_000, Seconds: seconds}
}

// elapsed reports the wall time of RunOne.
func (f *fixture) timedRunOne(t *testing.T) (*runnerv1alpha1.ReportRequest, time.Duration) {
	t.Helper()
	start := time.Now()
	report := f.runOne(t)
	return report, time.Since(start)
}

// TestTheWallTimeLimitStopsTheAdapter takes over a second, because the rule is
// the wall-time limit of a process, and 1 s is the shortest limit a budget
// gives (decisions 0583 and 0586). It is the test that shows that the runner's
// own timer is the time package's: it sets no seam and checks the real time.
func TestTheWallTimeLimitStopsTheAdapter(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "stop")
	f.withLimit(1)
	report, elapsed := f.timedRunOne(t)
	if report.GetOutcome() != eventsv1alpha1.InvocationFinished_OUTCOME_CAP_REACHED {
		t.Errorf("the outcome is %v, want cap reached (decision 0193); the log is\n%s", report.GetOutcome(), f.service.log())
	}
	if elapsed < time.Second {
		t.Errorf("the runner stopped the adapter after %v, before the limit of 1s", elapsed)
	}
	if !strings.Contains(f.service.log(), fakeAdapterPrefix+"standard input closed") {
		t.Errorf("the adapter did not see standard input close; the log is\n%s", f.service.log())
	}
	if !strings.Contains(f.service.log(), runnerPrefix) || !strings.Contains(f.service.log(), "wall-time limit") {
		t.Errorf("the log does not say that the invocation reached its wall-time limit; it is\n%s", f.service.log())
	}
	// The tokens and cost are the gateway's totals; the seconds are the
	// measured wall time (decisions 0204 and 0230).
	u := report.GetResult().GetUsage()
	if u.GetTokens() != gatewayTokens || u.GetCostMicrodollars() != gatewayCost {
		t.Errorf("the usage is %v, want the gateway's tokens and cost", u)
	}
	if u.GetSeconds() < 1 || u.GetSeconds() > int64(elapsed/time.Second)+1 {
		t.Errorf("the usage has %d seconds, want the measured wall time, %v", u.GetSeconds(), elapsed)
	}
	if got := f.changed(t, report.GetResult().GetTree()); len(got) != 1 {
		t.Errorf("the resulting tree changes %q, want the partial change", got)
	}
}

// TestAnAdapterKilledAtTheLimitCountsTheGatewaysTotals: an adapter that ignores
// the stop at the wall-time limit and is killed when the grace period ends has
// the gateway's totals in its usage. Its subject is the totals, not the time, so
// the test fires the limit once the adapter wrote its process id and the end of
// the grace period after the supervisor took the limit, through the seam of
// timers.go; the real wall time of the limit is that of
// TestTheWallTimeLimitStopsTheAdapter.
func TestAnAdapterKilledAtTheLimitCountsTheGatewaysTotals(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "ignore stop")
	f.withLimit(3_600)
	wall, grace := newFiredByTest(), newFiredByTest()
	f.cfg.timers = timers{wall: wall.make, grace: grace.make}
	report := f.runOneDriven(t, func() {
		fireTheLimitThenTheGrace(t, wall, grace, func() bool { return exists(filepath.Join(f.pidDir, "pid")) })
	})
	if report.GetOutcome() != eventsv1alpha1.InvocationFinished_OUTCOME_CAP_REACHED {
		t.Errorf("the outcome is %v, want cap reached; the log is\n%s", report.GetOutcome(), f.service.log())
	}
	// The adapter wrote no result, but the gateway counted its calls
	// (decision 0204).
	u := report.GetResult().GetUsage()
	if u.GetTokens() != gatewayTokens || u.GetCostMicrodollars() != gatewayCost {
		t.Errorf("the usage is %v, want the gateway's totals", u)
	}
	if u.GetSeconds() < 1 {
		t.Errorf("the usage has %d seconds, want the measured wall time", u.GetSeconds())
	}
	f.checkGone(t)
}

func TestAnAdapterDoneBeforeTheLimitSucceeds(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "success")
	f.withLimit(3_600)
	report := f.runOne(t)
	if report.GetOutcome() != eventsv1alpha1.InvocationFinished_OUTCOME_SUCCEEDED {
		t.Errorf("the outcome is %v, want succeeded; the log is\n%s", report.GetOutcome(), f.service.log())
	}
	if u := report.GetResult().GetUsage(); u.GetTokens() != gatewayTokens || u.GetCostMicrodollars() != gatewayCost || u.GetSeconds() < 1 {
		t.Errorf("the usage is %v, want the gateway's totals and the measured seconds", u)
	}
}

// TestTheLimitHoldsWhileHeartbeatsFail takes about five seconds, because the
// rule is the wall-time limit of a process while its heartbeats fail. The
// heartbeat that renews the lease after the gateway opened, which the runner
// does before it starts the adapter, comes at most 1 s after the open and
// renews it for 7.5 s, so the lease outlasts the limit of 4 s and the stop that
// follows it, and the time the runner takes to prepare the workspace under the
// load of the other tests, during which the keeper renews the lease (decision
// 0666), cannot end it before the limit; the next heartbeat, at most 3.5 s
// after the open, fails before the limit, which counts from the start of the
// adapter's process, however late the adapter writes its process id (decisions
// 0205, 0583 and 0586).
func TestTheLimitHoldsWhileHeartbeatsFail(t *testing.T) {
	t.Parallel()
	checkTheLimitHoldsWhileHeartbeatsFail(t, "")
}

// TestTheLimitHoldsWhileHeartbeatsFailAndTheAdapterIsSlowToStart is the test
// above for an adapter that writes its process id 1.5 s after it started, as
// one does under the load of CI. The time the adapter takes to write it does
// not move the failing heartbeat after the limit.
func TestTheLimitHoldsWhileHeartbeatsFailAndTheAdapterIsSlowToStart(t *testing.T) {
	t.Parallel()
	checkTheLimitHoldsWhileHeartbeatsFail(t, "1500ms")
}

func checkTheLimitHoldsWhileHeartbeatsFail(t *testing.T, pidDelay string) {
	t.Helper()
	f := newFixture(t, "stop")
	if pidDelay != "" {
		setFake(t, fakeAdapterPIDDelay, pidDelay)
	}
	failed := f.failHeartbeatsAfterTheGatewayOpens(t, limitLease)
	f.withLimit(4)
	report, elapsed := f.timedRunOne(t)
	if report.GetOutcome() != eventsv1alpha1.InvocationFinished_OUTCOME_CAP_REACHED {
		t.Errorf("the outcome is %v, want cap reached; the log is\n%s", report.GetOutcome(), f.service.log())
	}
	if elapsed < 4*time.Second {
		t.Errorf("the runner stopped the adapter after %v, before the limit of 4s", elapsed)
	}
	if failed.within(4*time.Second) == 0 {
		t.Errorf("no heartbeat failed while the adapter ran, before its limit of 4s; they failed at %v", failed.offsets)
	}
}

// limitLease is the lease that the heartbeat after the gateway's open gives
// in the tests of the wall-time limit of 4 s while heartbeats fail: long
// enough to outlast the limit and the stop after it, and short enough that a
// heartbeat, a third of it later, fails before the limit.
const limitLease = 7500 * time.Millisecond

// TestTheLimitHoldsWhenAHeartbeatIsSlowAtTheStart takes about nine seconds, for
// the reason TestTheLimitHoldsWhileHeartbeatsFail does and because the runner
// waits for a heartbeat that takes a second before it opens the gateway. Each
// heartbeat that enters the fake before the fake adapter wrote its process id
// takes a second, as one can under the load of CI, and gives the lease
// slowLease, as the claim does, so the keeper sends them one after another,
// each answered before its deadline, the lease end, which the fake honors
// (getpumi/pumi#343), and the one it sends as the runner starts the adapter
// finds the process id when it reaches the fake. The runner counts the lease that a heartbeat renews from when it was
// sent, so the heartbeat that renews the lease once the adapter started must be
// one that was sent after it started, or the lease ends before the limit
// (getpumi/pumi#362).
func TestTheLimitHoldsWhenAHeartbeatIsSlowAtTheStart(t *testing.T) {
	t.Parallel()
	checkTheLimitHoldsWhenAHeartbeatIsSlowAtTheStart(t, "")
}

// TestTheLimitHoldsWhenAHeartbeatIsSlowAtTheStartAndTheAdapterIsSlowToStart is
// the test above for an adapter that writes its process id 1.5 s after it
// started.
func TestTheLimitHoldsWhenAHeartbeatIsSlowAtTheStartAndTheAdapterIsSlowToStart(t *testing.T) {
	t.Parallel()
	checkTheLimitHoldsWhenAHeartbeatIsSlowAtTheStart(t, "1500ms")
}

func checkTheLimitHoldsWhenAHeartbeatIsSlowAtTheStart(t *testing.T, pidDelay string) {
	t.Helper()
	f := newFixture(t, "stop")
	if pidDelay != "" {
		setFake(t, fakeAdapterPIDDelay, pidDelay)
	}
	// The keeper sends heartbeats one after another from the first.
	f.gateway.onOpen = func() { f.service.awaitHeartbeats(1) }
	failed := f.failHeartbeatsAfterTheGatewayOpens(t, limitLease)
	// The helper gave the claim startLease; the slow heartbeats need
	// slowLease from the claim on.
	f.service.claim.LeaseTimeout = durationpb.New(slowLease)
	started := f.adapterStarted(t)
	fail := f.service.onHeartbeat
	f.service.onHeartbeat = func(ctx context.Context) error {
		// Until the renewal gave the long lease: a heartbeat that fails
		// after it fails at once, as the test of the limit needs.
		if !started() && f.service.timeout() < limitLease {
			f.service.setLeaseTimeout(slowLease)
			time.Sleep(time.Second)
		}
		return fail(ctx)
	}
	f.withLimit(4)
	report, elapsed := f.timedRunOne(t)
	if report.GetOutcome() != eventsv1alpha1.InvocationFinished_OUTCOME_CAP_REACHED {
		t.Errorf("the outcome is %v, want cap reached; the log is\n%s", report.GetOutcome(), f.service.log())
	}
	if elapsed < 4*time.Second {
		t.Errorf("the runner stopped the adapter after %v, before the limit of 4s", elapsed)
	}
	if failed.within(4*time.Second) == 0 {
		t.Errorf("no heartbeat failed while the adapter ran, before its limit of 4s; they failed at %v", failed.offsets)
	}
}

// TestAnUnreachableControlPlaneStopsTheAdapterWhenTheLeaseEnds takes over two
// seconds, because the rule is a lease that ends in real time while its
// heartbeats fail. The heartbeats succeed until the one after the first that
// finds the adapter started, which renews the lease for 2 s from when it was
// sent, so the time the runner takes to prepare the workspace under the load
// of the other tests, during which the keeper renews the lease (decision 0666),
// cannot end the lease before the adapter starts; 2 s leaves room for two
// failed heartbeats, every third of it (decisions 0583 and 0586).
func TestAnUnreachableControlPlaneStopsTheAdapterWhenTheLeaseEnds(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "stop")
	const lease = 2 * time.Second
	failed := f.failHeartbeatsAfterTheAdapterStarts(t, lease)
	start := time.Now()
	ran, err := RunOne(t.Context(), f.cfg)
	if !ran || err == nil || !strings.Contains(err.Error(), "lease") {
		t.Errorf("RunOne = %v, %v; want true and an error that says the lease ended", ran, err)
	}
	if elapsed := time.Since(start); elapsed < lease {
		t.Errorf("the runner stopped the adapter after %v, before the lease of %v ended (decision 0205)", elapsed, lease)
	}
	if n := failed.count(); n < 2 {
		t.Errorf("%d heartbeats failed before the runner stopped, want it to go on after the first failed", n)
	}
	if len(f.service.reports) != 0 {
		t.Errorf("the runner reported %v after the lease ended", f.service.reports)
	}
	f.checkGone(t)
}

// slowLease is the lease that the claim and the slow heartbeats give in the
// tests of a heartbeat that is slow at the start. A heartbeat that takes a
// second is sent when the one before it returns, a second after that one was
// sent, so its deadline, the lease end that the one before renewed, must be
// more than two seconds after the one before was sent.
const slowLease = 3 * time.Second

// startLease is the lease that the claim and the heartbeats give in the tests
// of failHeartbeatsAfterTheAdapterStarts until the heartbeat that renews the
// lease after the adapter started: heartbeats come every 0.5 s, so the one
// that finds the adapter started comes at most 0.5 s after it started, and the
// one that renews the lease 0.5 s after that.
const startLease = 1500 * time.Millisecond

// failHeartbeatsAfterTheAdapterStarts makes the fake service's heartbeats
// succeed until one has succeeded that was sent after the fake adapter wrote
// its process id, which renews the lease for lease, and makes every later one
// fail as a control plane that cannot be reached. A heartbeat that finds the
// process id is not that one, because the runner may have sent it before the
// adapter started, and counts the lease that it renews from when it was sent
// (getpumi/pumi#362); the runner sends each heartbeat after the last one
// returned, so the next one is. It sets the fake service's onHeartbeat, and
// the claim's lease and every lease before that renewal to startLease. The
// heartbeats while the runner prepares the run, which the keeper sends
// (decision 0666), so renew the lease however long the preparation takes on a
// busy machine. It returns the count of heartbeats that failed.
func (f *fixture) failHeartbeatsAfterTheAdapterStarts(t *testing.T, lease time.Duration) *heartbeatFailures {
	t.Helper()
	return f.failHeartbeatsAfter(t, lease, f.adapterStarted(t))
}

// failHeartbeatsAfterTheGatewayOpens is failHeartbeatsAfterTheAdapterStarts
// for the tests of the wall-time limit, which count the time from the start of
// the adapter's process, and so would depend on how long the adapter takes to
// write its process id: the heartbeats start to fail a fixed time after the
// runner opened the gateway, which it does before it starts the adapter, so
// the process starts no earlier. The one that renews the lease is the one
// after the first that finds the gateway open, which comes at most 0.5 s
// after it, as every heartbeat does, and the first that fails 2.5 s after the
// renewal, a third of limitLease, so at most about 3.5 s after the gateway
// opened, which is before the limit of 4 s that counts from the adapter's
// start, however late the adapter writes its process id. The lease of 7.5 s
// that the renewal gives was sent after the gateway opened, so it ends at least
// 7.5 s after, which is 3.5 s after the limit, to stop the adapter, and report,
// when the adapter starts within a few moments of the open. An onOpen hook that
// the fixture has is kept, so a test sets it before it calls this.
func (f *fixture) failHeartbeatsAfterTheGatewayOpens(t *testing.T, lease time.Duration) *heartbeatFailures {
	t.Helper()
	var opened atomic.Bool
	hook := f.gateway.onOpen
	f.gateway.onOpen = func() {
		if hook != nil {
			hook()
		}
		opened.Store(true)
	}
	return f.failHeartbeatsAfter(t, lease, opened.Load)
}

// failHeartbeatsAfter is the common part of the two: the heartbeats succeed
// with startLease until one finds started true, one more succeeds with lease,
// and every later one fails.
func (f *fixture) failHeartbeatsAfter(t *testing.T, lease time.Duration, started func() bool) *heartbeatFailures {
	t.Helper()
	f.service.claim.LeaseTimeout = durationpb.New(startLease)
	f.service.setLeaseTimeout(startLease)
	var seen, renewedOnce atomic.Bool
	failed := &heartbeatFailures{since: f.adapterStartTime(t)}
	f.service.onHeartbeat = func(context.Context) error {
		if !seen.Load() {
			seen.Store(started())
			return nil
		}
		if renewedOnce.CompareAndSwap(false, true) {
			f.service.setLeaseTimeout(lease)
			return nil
		}
		failed.add()
		return unreachable
	}
	return failed
}

// heartbeatFailures records when the fake service's heartbeats failed, as the
// time since the fake adapter started, which is also when its wall-time limit
// starts to count (give or take the time the runner takes to start it).
type heartbeatFailures struct {
	// since returns the time at which the fake adapter started, and false
	// while it has not.
	since func() (time.Time, bool)

	mu      sync.Mutex
	offsets []time.Duration
}

// add records a failed heartbeat now. One that fails before the adapter
// started has a negative offset.
func (h *heartbeatFailures) add() {
	offset := -time.Nanosecond
	if start, ok := h.since(); ok {
		offset = time.Since(start)
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.offsets = append(h.offsets, offset)
}

// count returns how many heartbeats failed.
func (h *heartbeatFailures) count() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.offsets)
}

// within returns how many heartbeats failed after the adapter started and
// before it had run for limit: the failures that show that the wall-time limit
// holds while heartbeats fail. One that comes after the limit has stopped the
// adapter shows nothing.
func (h *heartbeatFailures) within(limit time.Duration) int {
	h.mu.Lock()
	defer h.mu.Unlock()
	n := 0
	for _, d := range h.offsets {
		if d >= 0 && d < limit {
			n++
		}
	}
	return n
}

// adapterStartTime returns a function that returns the time at which the fake
// adapter of the fixture started, from the file start that it writes first,
// and false while it has not written it.
func (f *fixture) adapterStartTime(t *testing.T) func() (time.Time, bool) {
	t.Helper()
	pids := openRoot(t, f.pidDir)
	return func() (time.Time, bool) {
		data, err := pids.ReadFile("start")
		if err != nil {
			return time.Time{}, false
		}
		nanos, err := strconv.ParseInt(string(data), 10, 64)
		if err != nil {
			return time.Time{}, false
		}
		return time.Unix(0, nanos), true
	}
}

// adapterStarted returns a function that reports whether the fake adapter of
// the fixture has written its process id.
func (f *fixture) adapterStarted(t *testing.T) func() bool {
	t.Helper()
	pids := openRoot(t, f.pidDir)
	return func() bool {
		_, err := pids.Stat("pid")
		return err == nil
	}
}

// timeout returns the lease that the fake service's heartbeats give now.
func (f *fakeService) timeout() time.Duration {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.leaseTimeout
}

// setLeaseTimeout sets the lease that the fake service's heartbeats give from
// the next one on.
func (f *fakeService) setLeaseTimeout(d time.Duration) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.leaseTimeout = d
}

func TestALogBatchThatCannotBeSentGoesAgain(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "success")
	f.service.claim.LeaseTimeout = durationpb.New(time.Minute)
	f.service.leaseTimeout = time.Minute
	f.service.logFailures = 1
	report := f.runOne(t)
	if report.GetOutcome() != eventsv1alpha1.InvocationFinished_OUTCOME_SUCCEEDED {
		t.Errorf("the outcome is %v, want succeeded; the log is\n%s", report.GetOutcome(), f.service.log())
	}
	if log := f.service.log(); !strings.Contains(log, fakeAdapterPrefix+"pid ") || !strings.Contains(log, fakeAdapterPrefix+"invocation ") {
		t.Errorf("the log lost the batch that could not be sent; it is\n%s", log)
	}
}

// lastBatchFails returns a fixture whose lease holds for a minute and whose log
// is one batch, the last, which the control plane refuses with err once the
// adapter exited.
func lastBatchFails(t *testing.T, err error) *fixture {
	t.Helper()
	f := newFixture(t, "success with a last line")
	f.service.claim.LeaseTimeout = durationpb.New(time.Minute)
	f.service.leaseTimeout = time.Minute
	f.cfg.LogInterval = time.Hour
	var exited atomic.Bool
	f.gateway.onClose = func() { exited.Store(true) }
	f.service.onSendLog = func(context.Context) error {
		if exited.Load() {
			return err
		}
		return nil
	}
	return f
}

// TestALogBatchAtTheReportThatCannotBeSent: a batch that cannot reach the
// control plane while the lease holds does not drop the result, which is
// reported with the hash of the full log, which holds the batch's lines and the
// note that the batch could not be sent; a batch that says that the lease is
// not current ends the invocation with no report.
//
// Verifies: END-002
func TestALogBatchAtTheReportThatCannotBeSent(t *testing.T) {
	t.Parallel()
	t.Run("unreachable while the lease holds", func(t *testing.T) {
		t.Parallel()
		f := lastBatchFails(t, unreachable)
		ran, err := RunOne(t.Context(), f.cfg)
		if !ran || err != nil {
			t.Fatalf("RunOne = %v, %v; want true, nil", ran, err)
		}
		report := f.service.report(t)
		if report.GetOutcome() != eventsv1alpha1.InvocationFinished_OUTCOME_SUCCEEDED {
			t.Errorf("the outcome is %v, want succeeded", report.GetOutcome())
		}
		hash := report.GetResult().GetLogBlobHash()
		log := f.blobs.stored()[hash]
		if hash == "" || !strings.Contains(log, fakeAdapterPrefix+adapterLastLine+"\n") {
			t.Errorf("the blob %q does not hold the adapter's last line %q", hash, adapterLastLine)
		}
		// The note says where the batch's lines are, so it is in the stored
		// log, where a reader gets it, and not in a batch that went nowhere.
		if note := runnerPrefix + "the control plane could not be reached for the last log batch"; !strings.Contains(log, note) {
			t.Errorf("the stored log does not hold %q", note)
		}
	})
	t.Run("the lease is not current", func(t *testing.T) {
		t.Parallel()
		f := lastBatchFails(t, connect.NewError(connect.CodeAborted, "the lease is not current"))
		ran, err := RunOne(t.Context(), f.cfg)
		if !ran || err == nil || !strings.Contains(err.Error(), "the lease is not current") {
			t.Errorf("RunOne = %v, %v; want true and the batch's error", ran, err)
		}
		if len(f.service.reports) != 0 {
			t.Errorf("the runner reported %v, want nothing", f.service.reports)
		}
	})
}

// TestRunGoesOnAfterALogBatchAtTheReportCannotBeSent: Run reports the
// invocation and claims again, and ends with the context's error.
//
// Verifies: END-002
func TestRunGoesOnAfterALogBatchAtTheReportCannotBeSent(t *testing.T) {
	t.Parallel()
	f := lastBatchFails(t, unreachable)
	ctx, cancel := context.WithCancel(t.Context())
	f.service.onClaimAgain = cancel
	if err := Run(ctx, f.cfg); !errors.Is(err, context.Canceled) {
		t.Errorf("Run = %v, want the context's error", err)
	}
	f.service.report(t)
}

// TestEachExitPathOfTheAdapterGivesItsOutcome fires the wall-time limit and the
// end of the grace period of each row through the seam of timers.go, so that it
// waits for neither (requirement GRD-012).
//
// Each row shows a fact that reaches decide through the supervisor, with its
// reason in the log; decide's own precedence is in outcome_test.go, and the
// other exits of an adapter are in the tests of the results they give
// (TestAnInvalidResultFailsTheInvocation), of the gateway's cap and of the
// provider's limit. The tests of the sign-in path, which END-003 also names, are
// in signin_test.go.
//
// The row "a cancel after the wall-time limit" is also the evidence of GRD-005:
// the limit passes first, and the cancel that follows leaves cap reached.
//
// Verifies: END-003, GRD-005
func TestEachExitPathOfTheAdapterGivesItsOutcome(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, mode string
		// setup returns the line of the log after which the end of the grace
		// period fires, or none.
		setup func(f *fixture) (killAfter string)
		want  eventsv1alpha1.InvocationFinished_Outcome
		// logs are what the log holds: the reason, and for a cancel that
		// arrives after the runner stopped the adapter, that the runner saw it.
		logs []string
	}{
		{"a cancel with the adapter killed", "ignore stop", func(f *fixture) string {
			f.cancelOnceWritten("pid")
			return fakeAdapterPrefix + "standard input closed"
		}, cancelled, []string{"asked to cancel the invocation"}},
		{"the wall-time limit with an exit with status 1", "stop then exit 1", func(f *fixture) string {
			f.withLimitPassedAtOnce()
			return ""
		}, capped, []string{"wall-time limit"}},
		{"a cancel after the wall-time limit", "ignore stop", func(f *fixture) string {
			f.withLimitPassedAtOnce()
			f.cancelOnceLogged("wall-time limit")
			return "asked to cancel the invocation"
		}, capped, []string{"wall-time limit", "asked to cancel the invocation"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t, c.mode)
			killAfter := c.setup(f)
			var report *runnerv1alpha1.ReportRequest
			if killAfter == "" {
				report = f.runOne(t)
			} else {
				report = f.runOneKilledAfter(t, killAfter)
			}
			if report.GetOutcome() != c.want {
				t.Errorf("the outcome is %v, want %v; the log is\n%s", report.GetOutcome(), c.want, f.service.log())
			}
			for _, want := range c.logs {
				if log := f.service.log(); !strings.Contains(log, want) {
					t.Errorf("the log does not hold %q; it is\n%s", want, log)
				}
			}
		})
	}
}

// runnerLines returns the lines of log that the runner wrote, which are short.
func runnerLines(log string) string {
	var lines []string
	for line := range strings.Lines(log) {
		if strings.HasPrefix(line, runnerPrefix) {
			lines = append(lines, line)
		}
	}
	return strings.Join(lines, "")
}

// logHolds returns a function that reports whether the log that the service
// holds says text.
func (f *fixture) logHolds(text string) func() bool {
	return func() bool { return strings.Contains(f.service.log(), text) }
}

// runOneDriven runs one invocation while drive runs in its own goroutine, which
// fires the timers of the run through the seam of timers.go, and waits for it.
func (f *fixture) runOneDriven(t *testing.T, drive func()) *runnerv1alpha1.ReportRequest {
	t.Helper()
	done := make(chan struct{})
	go func() {
		defer close(done)
		drive()
	}()
	report := f.runOne(t)
	<-done
	return report
}

// TestALimitAfterACancelLeavesTheRunCancelled: a cancel that stopped the adapter
// before the wall-time limit passed leaves the outcome cancelled, and the runner
// ignores the limit, which the log shows by not holding a note of it. The
// other order, the limit and then a cancel, is a row of
// TestEachExitPathOfTheAdapterGivesItsOutcome. The test fires the timers
// through the seam, the limit after the adapter saw the stop, and the end of
// the grace period after the supervisor took the limit.
//
// Verifies: GRD-005
func TestALimitAfterACancelLeavesTheRunCancelled(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "ignore stop")
	f.withLimit(3_600)
	wall, grace := newFiredByTest(), newFiredByTest()
	f.cfg.timers = timers{wall: wall.make, grace: grace.make}
	f.cancelOnceWritten("pid")
	report := f.runOneDriven(t, func() {
		fireTheLimitThenTheGrace(t, wall, grace, f.logHolds(fakeAdapterPrefix+"standard input closed"))
	})
	if report.GetOutcome() != eventsv1alpha1.InvocationFinished_OUTCOME_CANCELLED {
		t.Errorf("the outcome is %v, want cancelled; the runner's lines are\n%s", report.GetOutcome(), runnerLines(f.service.log()))
	}
	if log := f.service.log(); strings.Contains(log, "reached its wall-time limit") {
		t.Errorf("the log says that the invocation reached its wall-time limit, which came after the cancel; the runner's lines are\n%s", runnerLines(log))
	}
}

// TestTheRefusalsStayWhateverTheOutcome passes the wall-time limit of its last
// row through the seam of timers.go, so that it waits for nothing.
//
// The refusals of a result that the runner read are in the invocation's result,
// whichever way the invocation ended.
//
// Verifies: END-004
func TestTheRefusalsStayWhateverTheOutcome(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, mode string
		setup      func(f *fixture)
		want       eventsv1alpha1.InvocationFinished_Outcome
	}{
		{"an unpriced figure on the sign-in path", "unlisted figure then refusals", (*fixture).signIn, eventsv1alpha1.InvocationFinished_OUTCOME_FAILED},
		{"a failed result and an exit with status 1", "failed with refusals then exit 1", func(*fixture) {}, eventsv1alpha1.InvocationFinished_OUTCOME_FAILED},
		{"a stopped result at the wall-time limit", "stop then refusals", (*fixture).withLimitPassedAtOnce, eventsv1alpha1.InvocationFinished_OUTCOME_CAP_REACHED},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t, c.mode)
			c.setup(f)
			report := f.runOne(t)
			if report.GetOutcome() != c.want {
				t.Errorf("the outcome is %v, want %v; the log is\n%s", report.GetOutcome(), c.want, f.service.log())
			}
			got, want := report.GetResult().GetRefusals(), testRefusals()
			if len(got) != len(want) {
				t.Fatalf("the result holds the refusals %v, want %v", got, want)
			}
			for i := range want {
				if !proto.Equal(got[i], want[i]) {
					t.Errorf("refusal %d is %v, want %v", i, got[i], want[i])
				}
			}
		})
	}
}

func TestNoInvocationToClaim(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "success")
	f.service.claim = nil
	ran, err := RunOne(t.Context(), f.cfg)
	if ran || err != nil {
		t.Errorf("RunOne = %v, %v; want false, nil", ran, err)
	}
}

func TestRunRunsInvocationsUntilStopped(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "success")
	ctx, cancel := context.WithCancel(t.Context())
	errs := make(chan error, 1)
	go func() { errs <- Run(ctx, f.cfg) }()
	waitFor(t, func() bool {
		f.service.mu.Lock()
		defer f.service.mu.Unlock()
		return len(f.service.reports) > 0
	})
	cancel()
	if err := <-errs; !errors.Is(err, context.Canceled) {
		t.Errorf("Run = %v, want the context's error", err)
	}
}

func TestABadConfigIsRefused(t *testing.T) {
	t.Parallel()
	for name, change := range map[string]func(*Config){
		"no service": func(c *Config) { c.Service = nil },
		"a relative adapter": func(c *Config) {
			c.Adapters[fakeAdapterName] = Adapter{Path: "adapter", SHA256: c.Adapters[fakeAdapterName].SHA256}
		},
		"no adapters":                  func(c *Config) { c.Adapters = nil },
		"an adapter with no SHA-256":   func(c *Config) { c.Adapters[fakeAdapterName] = Adapter{Path: "/proc/self/exe"} },
		"a role on an unknown adapter": func(c *Config) { c.Roles["frontier"] = "unknown" },
		"no repository":                func(c *Config) { c.Repository = "" },
		"no work directory":            func(c *Config) { c.WorkDir = "" },
		"no blob store":                func(c *Config) { c.Blobs = nil },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t, "success")
			change(&f.cfg)
			if ran, err := RunOne(t.Context(), f.cfg); err == nil {
				t.Errorf("RunOne = %v, nil; want an error", ran)
			}
		})
	}
}

// Verifies: GRD-003
func TestAPinThatIsNotLowercaseHexadecimalIsRefused(t *testing.T) {
	t.Parallel()
	good := strings.Repeat("a", 64)
	for name, tc := range map[string]struct {
		change func(*Config)
		want   string
	}{
		"an uppercase digit in an adapter's": {func(c *Config) {
			c.Adapters[fakeAdapterName] = Adapter{Path: "/proc/self/exe", SHA256: strings.Repeat("a", 63) + "A"}
		}, fakeAdapterName},
		"a g in a check program's": {func(c *Config) {
			c.Checks["probe"] = Check{Path: "/proc/self/exe", SHA256: strings.Repeat("a", 63) + "g"}
		}, "probe"},
		"an uppercase digit in the forge adapter's": {func(c *Config) {
			c.Forge = &Forge{Path: "/proc/self/exe", SHA256: "F" + good[1:]}
		}, "forge adapter"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t, "success")
			if f.cfg.Checks == nil {
				f.cfg.Checks = map[string]Check{}
			}
			tc.change(&f.cfg)
			_, err := RunOne(t.Context(), f.cfg)
			if err == nil || !strings.Contains(err.Error(), tc.want) || !strings.Contains(err.Error(), "lowercase hexadecimal") {
				t.Errorf("RunOne error = %v, want one that names %q and the lowercase hexadecimal rule", err, tc.want)
			}
		})
	}
}

// waitFor waits until done reports true, for at most ten seconds, and
// fails the test when it does not.
func waitFor(t *testing.T, done func() bool) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); !done(); {
		if time.Now().After(deadline) {
			t.Error("waited ten seconds in vain")
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// checkGone fails the test when the process whose id the fake adapter
// wrote still runs, or the process it started, when it started one.
func (f *fixture) checkGone(t *testing.T) {
	t.Helper()
	pids := openRoot(t, f.pidDir)
	if _, err := pids.Stat("pid"); err != nil {
		t.Fatalf("the adapter wrote no process id: %v; the log is\n%s", err, f.service.log())
	}
	for _, name := range []string{"pid", "child"} {
		pid, err := pids.ReadFile(name)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		if running(t, string(pid)) {
			t.Errorf("the process %s, whose id the fake adapter wrote to %s, still runs", pid, name)
		}
	}
}

// running reports whether the process pid still runs and has not been
// killed: it exists, is not a zombie, which a container's first process
// may never reap, is not exiting and has no SIGKILL pending. kill(2)
// returns before the process it kills acts on SIGKILL, so a process that
// the runner killed can still be in the state R for a while, with the
// signal pending; under load that took more than 100 ms.
func running(t *testing.T, pid string) bool {
	t.Helper()
	proc := openRoot(t, "/proc")
	stat, err := proc.ReadFile(pid + "/stat")
	if os.IsNotExist(err) {
		return false
	}
	if err != nil {
		t.Fatal(err)
	}
	// The state follows the command name, which is in parentheses, and the
	// flags are the seventh field from the state.
	_, rest, ok := strings.Cut(string(stat), ") ")
	fields := strings.Fields(rest)
	if !ok || len(fields) < 7 {
		t.Fatalf("/proc/%s/stat is %q", pid, stat)
	}
	flags, err := strconv.ParseUint(fields[6], 10, 64)
	if err != nil {
		t.Fatalf("the flags of /proc/%s/stat: %v", pid, err)
	}
	if fields[0] == "Z" || flags&pfExiting != 0 {
		return false
	}
	status, err := proc.ReadFile(pid + "/status")
	if os.IsNotExist(err) {
		return false
	}
	if err != nil {
		t.Fatal(err)
	}
	return !killPending(t, pid, string(status))
}

// pfExiting is the flag PF_EXITING of /proc/<pid>/stat: the process is
// exiting.
const pfExiting = 0x4

// killPending reports whether status, the content of /proc/<pid>/status,
// shows SIGKILL pending for the thread (SigPnd) or the process (ShdPnd).
// Each is a hexadecimal mask in which signal n is bit n-1.
func killPending(t *testing.T, pid, status string) bool {
	t.Helper()
	for line := range strings.Lines(status) {
		name, value, ok := strings.Cut(strings.TrimSpace(line), ":")
		if !ok || (name != "SigPnd" && name != "ShdPnd") {
			continue
		}
		mask, err := strconv.ParseUint(strings.TrimSpace(value), 16, 64)
		if err != nil {
			t.Fatalf("the %s of /proc/%s/status: %v", name, pid, err)
		}
		if mask&(1<<(uint(syscall.SIGKILL)-1)) != 0 {
			return true
		}
	}
	return false
}
