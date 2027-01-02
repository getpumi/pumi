// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Pumi Authors

package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"google.golang.org/protobuf/encoding/protojson"

	"getpumi.dev/pumi/api/events"
	cloudeventsv1 "getpumi.dev/pumi/api/gen/io/cloudevents/v1"
	eventsv1alpha1 "getpumi.dev/pumi/api/gen/pumi/events/v1alpha1"
	harnessv1alpha1 "getpumi.dev/pumi/api/gen/pumi/harness/v1alpha1"
	"getpumi.dev/pumi/internal/controlplane"
	"getpumi.dev/pumi/internal/controlplane/clocktest"
)

// The tests of the pumi commands run them in this process, on a temporary
// clone with its own embedded log, the clone's git user.email as the person
// and the test binary as the harness adapter (getpumi/pumi#88).

// testAdapterMode, when set, makes the test binary act as a harness adapter
// in that mode, which the runner of pumi run starts for each invocation.
const testAdapterMode = "PUMI_TEST_ADAPTER"

// testAdapterPrefix starts each line the test adapter logs.
const testAdapterPrefix = "test adapter: "

// The test adapter's modes.
const (
	// adapterSucceeds completes with usage under the hard caps.
	adapterSucceeds = "succeeds"
	// adapterOverCaps completes with a cost over the hard caps.
	adapterOverCaps = "over caps"
	// adapterWaits runs until the runner closes its standard input.
	adapterWaits = "waits"
	// adapterLingers runs on after the runner closes its standard input, until
	// the test releases it in the directory that the variable testLinger names.
	adapterLingers = "lingers"
	// adapterCallsThenWaits makes one model call through the gateway and then
	// runs until the runner closes its standard input, so that a heartbeat can
	// carry the gateway's totals of the one call (requirement SPD-001).
	adapterCallsThenWaits = "calls then waits"
	// adapterCallsUntilRefused makes model calls through the gateway until
	// the gateway refuses one, and then completes.
	adapterCallsUntilRefused = "calls until refused"
	// adapterReportsAFile writes outputFileContent to outputFilePath and
	// reports it as an output file.
	adapterReportsAFile = "reports a file"
	// adapterWritesAFile writes writtenFileContent to writtenFilePath, so
	// that its result carries a tree.
	adapterWritesAFile = "writes a file"
	// adapterReportsOutput completes with the structured output that the
	// variable testAdapterOutput holds, in place of the implementation
	// output of the other modes.
	adapterReportsOutput = "reports output"
)

// testLinger is the variable that names the directory of adapterLingers.
const testLinger = "PUMI_TEST_LINGER"

// testAdapterOutput is the variable that holds the structured output of the
// mode adapterReportsOutput, as protojson.
const testAdapterOutput = "PUMI_TEST_ADAPTER_OUTPUT"

// The file of the mode adapterWritesAFile, under a path that a test clone
// made with withWritePaths lets the run write.
const (
	writtenFilePath    = "src/written.txt"
	writtenFileContent = "written by the adapter\n"
)

// The output file of the mode adapterReportsAFile, in a directory that the
// test clone's .gitignore ignores, so that the resulting tree does not
// change a file outside the allowed paths.
const (
	outputFilePath    = "out/report.txt"
	outputFileContent = "the report\n"
)

// testPerson is the git user.email of the test clones.
const testPerson = "person@example.com"

// commandWait is how long a test waits for pumi run to reach a state. A
// passing test waits only as long as pumi run takes, so the limit only bounds
// how long a stuck test waits before it fails. It was 30 seconds until a
// test that waited through 14 invocations took more than 30 seconds in CI's
// test job on the heads of #277 and #278, when each test adapter waited a
// second when it exited (GORACE's atexit_sleep_ms, which make test now sets
// to 0), and 2 minutes until three tests of whole runs took longer in a make
// test beside four busy programs on four processors (getpumi/pumi#401).
const commandWait = 5 * time.Minute

func TestMain(m *testing.M) {
	// The fake of systemctl and the other programs of the install tests is the
	// test binary started through a link of the program's name, as pumi-quote is
	// chosen by its name.
	if code, ok := fakeTool(); ok {
		os.Exit(code)
	}
	// A test starts the service as a process of its own through this mode.
	if len(os.Args) > 1 && os.Args[1] == serviceMode {
		os.Exit(runServiceProcess(os.Args[2:]))
	}
	if mode, ok := os.LookupEnv(testAdapterMode); ok {
		os.Exit(testAdapter(mode))
	}
	// A test binary that a test started with no mode would run every test
	// again, and start more; it stops instead. go test starts it with -test.
	// flags, and the runner starts an adapter with none, so a start with no
	// such flag is a child, whatever environment the test gave it.
	if !slices.ContainsFunc(os.Args[1:], func(a string) bool { return strings.HasPrefix(a, "-test.") }) {
		fmt.Fprintln(os.Stderr, testAdapterPrefix+"started with no mode")
		os.Exit(9)
	}
	// git reads no configuration of the user or the system, in the tests'
	// commands and in pumi's, so the clones' is the only one. The variables
	// are set once here, not by each test, so that the tests run in parallel
	// (decision 0587).
	for name, value := range map[string]string{"GIT_CONFIG_GLOBAL": os.DevNull, "GIT_CONFIG_NOSYSTEM": "1"} {
		if err := os.Setenv(name, value); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	}
	os.Exit(m.Run())
}

// testAdapter acts as a harness adapter in mode and returns its exit
// status: it reads the harness invocation from standard input, logs a line
// to standard error and does what mode says (decision 0158). Every mode
// but adapterWaits and adapterLingers makes model calls, through the gateway when the
// invocation has one and to the fake provider directly with its usage
// passed as figures on the sign-in path (decisions 0240 and 0241); the fake
// provider answers each with testInputTokens input tokens and as many
// output tokens as the call's max_tokens. The usage that the adapter
// reports in its result is its own figure, which the runner only logs
// (decision 0230).
func testAdapter(mode string) int {
	in := bufio.NewReader(os.Stdin)
	line, err := in.ReadString('\n')
	if err != nil {
		fmt.Fprintln(os.Stderr, testAdapterPrefix+"no invocation:", err)
		return 9
	}
	inv := &harnessv1alpha1.Invocation{}
	if err := protojson.Unmarshal([]byte(line), inv); err != nil {
		fmt.Fprintln(os.Stderr, testAdapterPrefix+"the invocation does not parse:", err)
		return 9
	}
	fmt.Fprintf(os.Stderr, "%sruns %s on the tree %s\n", testAdapterPrefix, inv.GetInvocation(), inv.GetInput().GetTree())
	if status, ok := wholeRuns(mode, inv); ok {
		return status
	}
	usage := &harnessv1alpha1.Usage{Tokens: 10, CostMicrodollars: 20, Seconds: 1}
	var files []string
	output := `{"summary":"Implemented the plan."}`
	// closed is closed when the runner closes standard input, which only
	// the mode adapterCallsUntilRefused watches while it calls.
	closed := make(chan struct{})
	if mode == adapterCallsUntilRefused {
		go func() {
			_, _ = in.ReadString(0)
			close(closed)
		}()
	}
	if !adapterCalls(mode, inv, closed) {
		return 9
	}
	switch mode {
	case adapterSucceeds, adapterCallsUntilRefused:
	case adapterReportsOutput:
		output = os.Getenv(testAdapterOutput)
	case adapterRefines:
		output = refines(inv)
	case adapterReportsAFile:
		if err := os.MkdirAll(filepath.Dir(outputFilePath), 0o750); err != nil {
			panic(err)
		}
		if err := os.WriteFile(outputFilePath, []byte(outputFileContent), 0o600); err != nil {
			panic(err)
		}
		files = []string{outputFilePath}
	case adapterWritesAFile:
		if err := os.MkdirAll(filepath.Dir(writtenFilePath), 0o750); err != nil {
			panic(err)
		}
		if err := os.WriteFile(writtenFilePath, []byte(writtenFileContent), 0o600); err != nil {
			panic(err)
		}
	case adapterOverCaps:
	case adapterLingers:
		return lingers(os.Getenv(testLinger), in)
	case adapterWaits, adapterCallsThenWaits:
		_, _ = in.ReadString('\n')
		fmt.Fprintln(os.Stderr, testAdapterPrefix+"standard input closed")
		return 0
	default:
		fmt.Fprintln(os.Stderr, testAdapterPrefix+"no mode", mode)
		return 9
	}
	out, err := protojson.Marshal(&harnessv1alpha1.Line{Kind: &harnessv1alpha1.Line_Result{Result: &harnessv1alpha1.Result{
		Status: harnessv1alpha1.Result_STATUS_COMPLETED, Output: output, Usage: usage, OutputFiles: files,
	}}})
	if err != nil {
		panic(err)
	}
	fmt.Println(string(out))
	return 0
}

// wholeRuns acts for the runs that have a function of their own: those of the
// modes of a limit and of the first workflow, and the forge adapter's push,
// read of the check results, merge, update, read of the reviews and comment in
// every other mode. It reports whether
// the run of inv is one of them.
func wholeRuns(mode string, inv *harnessv1alpha1.Invocation) (int, bool) {
	switch {
	case mode == adapterStopsAtALimit:
		return stopsAtALimit(inv), true
	case mode == adapterFirstWorkflow:
		return firstWorkflowRun(inv), true
	case inv.GetForge().GetAction().GetKind() == harnessv1alpha1.ForgeAction_KIND_MERGE:
		return completes(mergeOutput(inv)), true
	case inv.GetForge().GetAction().GetKind() == harnessv1alpha1.ForgeAction_KIND_PUSH:
		return completes(pushOutput(inv)), true
	case inv.GetForge().GetAction().GetKind() == harnessv1alpha1.ForgeAction_KIND_CHECK_RESULTS:
		return completes(checkResultsOutput(inv)), true
	case inv.GetForge().GetAction().GetKind() == harnessv1alpha1.ForgeAction_KIND_UPDATE:
		return completes(updateOutput(inv)), true
	case inv.GetForge().GetAction().GetKind() == harnessv1alpha1.ForgeAction_KIND_REVIEWS:
		return completes(reviewsOutput(inv)), true
	case inv.GetForge().GetAction().GetKind() == harnessv1alpha1.ForgeAction_KIND_COMMENT:
		return completes(commentOutput(inv)), true
	}
	return 0, false
}

// completes writes the result of a completed run with output and returns the
// exit status 0.
func completes(output string) int {
	out, err := protojson.Marshal(&harnessv1alpha1.Line{Kind: &harnessv1alpha1.Line_Result{Result: &harnessv1alpha1.Result{
		Status: harnessv1alpha1.Result_STATUS_COMPLETED, Output: output,
	}}})
	if err != nil {
		panic(err)
	}
	fmt.Println(string(out))
	return 0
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

// commandClone is a temporary clone with a configuration file of pumi.
type commandClone struct {
	t      *testing.T
	dir    string
	config string
	// provider is the fake provider that the gateway of its pumi run sends
	// calls to.
	provider *provider
}

// newCommandClone returns a clone whose git user.email is testPerson, with
// a configuration file for the workflow of internal/kernel/testdata named
// workflow, and makes the test binary the adapter in mode, in the API key
// mode, so that its calls go through the gateway. git reads no
// configuration of the user or the system, so the clone's is the only one.
func newCommandClone(t *testing.T, workflow, mode string) *commandClone {
	t.Helper()
	setenv(t, testKeyEnv, testProviderKey)
	return newCommandCloneWith(t, workflow, mode, testModels(t, apiKeyMode))
}

// testProviderKey is the API key in the variable testKeyEnv of a test
// clone in the API key mode.
const testProviderKey = "sk-ant-the-adopters-key"

// The credential modes of the test adapter's entry, in text format
// (decision 0240).
const (
	signInMode = `credential_mode: CREDENTIAL_MODE_SIGN_IN`
	apiKeyMode = `credential_mode: CREDENTIAL_MODE_API_KEY api_key_env: "` + testKeyEnv + `"`
)

// testAdapterName is the name of the test adapter in the model
// configuration of a test clone.
const testAdapterName = "test"

// testAdapterHash returns the SHA-256 of the test binary, which is the
// test adapter. It hashes the binary once for every test of the package,
// because each clone's configuration names it (decision 0585).
func testAdapterHash(t *testing.T) string {
	t.Helper()
	hash, err := adapterHash()
	if err != nil {
		t.Fatal(err)
	}
	return hash
}

// adapterHash is the SHA-256 of the test binary, read once.
var adapterHash = sync.OnceValues(func() (string, error) {
	b, err := os.ReadFile("/proc/self/exe")
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:]), nil
})

// adapterEntry returns the entry of the adapters of a model configuration,
// in text format, that names the executable path with the SHA-256 of the
// test binary, in the credential mode mode.
func adapterEntry(t *testing.T, name, path, mode string) string {
	t.Helper()
	return fmt.Sprintf(`adapters { key: %q value { executable: %q sha256: %q %s } }`, name, path, testAdapterHash(t), mode)
}

// testModels returns the model configuration of a test clone, in text
// format: the test adapter in the credential mode mode runs the model role
// of the workflows of internal/kernel/testdata, implementer, on testModel,
// which falls back to testFallback on the same adapter (decisions 0233 and
// 0245).
func testModels(t *testing.T, mode string) string {
	t.Helper()
	return adapterEntry(t, testAdapterName, "/proc/self/exe", mode) + ` ` + testRole(testAdapterName)
}

// testRole returns the role entries of a model configuration, in text
// format, that run implementer and the refinement workflow's
// refinement-checker and planner on testModel of adapter, falling back to
// testFallback on the same adapter.
func testRole(adapter string) string {
	return fmt.Sprintf(`roles { key: "implementer" value { adapter: %q model: %q fallback { adapter: %q model: %q } } } `, adapter, testModel, adapter, testFallback) +
		fmt.Sprintf(`roles { key: "refinement-checker" value { adapter: %q model: %q fallback { adapter: %q model: %q } } } `, adapter, testModel, adapter, testFallback) +
		fmt.Sprintf(`roles { key: "planner" value { adapter: %q model: %q fallback { adapter: %q model: %q } } }`, adapter, testModel, adapter, testFallback)
}

// newCommandCloneWith returns the clone of newCommandClone with models,
// text format, as the model configuration of its configuration file, and
// serves the fake provider that the gateway of its pumi run sends calls
// to.
func newCommandCloneWith(t *testing.T, workflow, mode, models string) *commandClone {
	t.Helper()
	p := fakeProvider(t)
	setenv(t, testAdapterMode, mode)
	// The test adapter is also the forge adapter of the clone, whose token
	// the test sets.
	setenv(t, testForgeVariable, "test-forge-value")
	dir := newClone(t)
	git(t, dir, exec.CommandContext(t.Context(), "git", "config", "user.email", testPerson))
	wf, err := filepath.Abs(filepath.Join(workflowsDir, workflow, "workflow.txtpb"))
	if err != nil {
		t.Fatal(err)
	}
	config := filepath.Join(t.TempDir(), "pumi.txtpb")
	writeFile(t, filepath.Dir(config), filepath.Base(config), fmt.Sprintf(`# The configuration of the test clone.
workflow: %q
trunk: "main"
base {
  component { name: "test-adapter" version: "1" }
  input { repo: "case" }
  capabilities { network { access: ACCESS_GATEWAY } }
  budget { seconds: 600 cost_microdollars: 5000000 }
}
project { name: "case" }
settings {
  parallelism: 1
  max_attempts { key: "in-doubt" value: 1 }
  max_attempts { key: "refinementCheck" value: 2 }
}
models { %s }
%s%s`, wf, models, forgeSection(t), grantsText(t, wf, gatewayCapabilities)))
	return &commandClone{t: t, dir: dir, config: config, provider: p}
}

// pumi runs the pumi command with args in the clone and returns its
// standard output.
func (c *commandClone) pumi(args ...string) (string, error) {
	c.t.Helper()
	var out bytes.Buffer
	err := execute(c.t.Context(), c.environ(), c.dir, args, &out, &out)
	return out.String(), err
}

// must runs the pumi command with args and fails the test when it fails.
func (c *commandClone) must(args ...string) string {
	c.t.Helper()
	out, err := c.pumi(args...)
	if err != nil {
		c.t.Fatalf("pumi %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return out
}

// running is a pumi run in the background.
type running struct {
	out    *syncBuffer
	cancel context.CancelFunc
	done   chan error
}

// start starts pumi run with the clone's configuration file, and waits
// until it serves the socket: until pumi status, which is given no
// configuration file, works.
func (c *commandClone) start() *running {
	c.t.Helper()
	return c.startIn(c.environ())
}

// startIn starts pumi run as start does, in the environment env, which the
// other commands of the test do not get.
func (c *commandClone) startIn(env environment) *running {
	c.t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	r := &running{out: &syncBuffer{}, cancel: cancel, done: make(chan error, 1)}
	go func() {
		r.done <- execute(ctx, env, c.dir, []string{"run", "--config", c.config}, r.out, r.out)
	}()
	c.t.Cleanup(func() { r.stop(c.t) })
	c.waitServed(r)
	return r
}

// stopped reports whether the run has stopped, and with which error, which it
// leaves for the next reader.
func (r *running) stopped() (bool, error) {
	select {
	case err := <-r.done:
		r.done <- err
		return true, err
	default:
		return false, nil
	}
}

// waitServed waits until the pumi run r serves the socket.
func (c *commandClone) waitServed(r *running) {
	c.t.Helper()
	deadline := time.Now().Add(commandWait)
	for {
		if _, err := c.pumi("status"); err == nil {
			return
		}
		if stopped, err := r.stopped(); stopped {
			c.t.Fatalf("pumi run stopped with %v before it served the socket; its output:\n%s", err, r.out.String())
		}
		if time.Now().After(deadline) {
			c.t.Fatalf("pumi run did not serve the socket within %s; its output:\n%s", commandWait, r.out.String())
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// stop stops pumi run, as Ctrl-C does, and fails the test unless it
// stopped without an error.
func (r *running) stop(t *testing.T) {
	t.Helper()
	if r.cancel == nil {
		return
	}
	r.cancel()
	r.cancel = nil
	if err := <-r.done; err != nil {
		t.Errorf("pumi run stopped with %v; its output:\n%s", err, r.out.String())
	}
}

// statusRow is one plan's line of pumi status.
type statusRow struct {
	track, state, wait, escalation string
}

// cellOf returns the text of line from the column that starts at from up to the
// column that starts at to, which is -1 for the last, without the padding of
// the table.
func cellOf(line string, from, to int) string {
	if from >= len(line) {
		return ""
	}
	if to < 0 || to > len(line) {
		to = len(line)
	}
	return strings.Join(strings.Fields(line[from:to]), " ")
}

// status runs pumi status with args and returns its rows by plan.
func (c *commandClone) status(args ...string) map[string]statusRow {
	c.t.Helper()
	out := c.must(append([]string{"status"}, args...)...)
	// The plans' table ends at the first empty line, before the model roles
	// that are on their fallback (decision 0246).
	table, _, _ := strings.Cut(out, "\n\n")
	lines := strings.Split(strings.TrimSuffix(table, "\n"), "\n")
	if len(lines) == 0 || !strings.HasPrefix(lines[0], "PLAN") {
		c.t.Fatalf("pumi status wrote no header:\n%s", out)
	}
	// The wait and the escalation are cells of more than one word, so they are
	// cut at the columns that the header starts.
	waitAt, escalationAt := strings.Index(lines[0], "WAIT"), strings.Index(lines[0], "ESCALATION")
	if waitAt < 0 || escalationAt < waitAt {
		c.t.Fatalf("pumi status wrote the header %q, want the columns WAIT and ESCALATION", lines[0])
	}
	rows := map[string]statusRow{}
	for _, line := range lines[1:] {
		f := strings.Fields(line)
		if len(f) < 3 {
			c.t.Fatalf("pumi status wrote the line %q, want a plan, a track and a state", line)
		}
		rows[f[0]] = statusRow{
			track: f[1], state: f[2], wait: cellOf(line, waitAt, escalationAt), escalation: cellOf(line, escalationAt, -1),
		}
	}
	return rows
}

// waitState waits until pumi status shows plan in state.
func (c *commandClone) waitState(r *running, plan, state string) statusRow {
	c.t.Helper()
	deadline := time.Now().Add(commandWait)
	for {
		row := c.status("--config", c.config)[plan]
		if row.state == state {
			return row
		}
		if time.Now().After(deadline) {
			c.t.Fatalf("pumi status shows %s in %q after %s, want %q; the output of pumi run:\n%s",
				plan, row.state, commandWait, state, r.out.String())
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// log returns the events of the clone's log, read from its file.
func (c *commandClone) log() []*cloudeventsv1.CloudEvent {
	c.t.Helper()
	return readLog(c.t, shownRun{Repository: c.dir})
}

// ofType returns the events of evs of type typ.
func ofType(evs []*cloudeventsv1.CloudEvent, typ string) []*cloudeventsv1.CloudEvent {
	var out []*cloudeventsv1.CloudEvent
	for _, e := range evs {
		if e.GetType() == typ {
			out = append(out, e)
		}
	}
	return out
}

// waitEvent waits until the clone's log has an event of type typ, and
// returns the last one.
func (c *commandClone) waitEvent(r *running, typ string) *cloudeventsv1.CloudEvent {
	c.t.Helper()
	deadline := time.Now().Add(commandWait)
	for {
		if evs := ofType(c.log(), typ); len(evs) > 0 {
			return evs[len(evs)-1]
		}
		if time.Now().After(deadline) {
			c.t.Fatalf("the log has no %s after %s; the output of pumi run:\n%s", typ, commandWait, r.out.String())
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// waitOutput waits until pumi run printed text, and fails the test when it
// stopped before it did.
func (c *commandClone) waitOutput(r *running, text string) {
	c.t.Helper()
	for deadline := time.Now().Add(commandWait); ; time.Sleep(50 * time.Millisecond) {
		// Asked before the output is read, which then holds all that a run that
		// stopped printed.
		stopped, err := r.stopped()
		if strings.Contains(r.out.String(), text) {
			return
		}
		if stopped {
			c.t.Fatalf("pumi run stopped with %v before it printed %q; its output:\n%s", err, text, r.out.String())
		}
		if time.Now().After(deadline) {
			c.t.Fatalf("pumi run did not print %q within %s; its output:\n%s", text, commandWait, r.out.String())
		}
	}
}

func TestVersionWritesNameAndVersion(t *testing.T) {
	t.Parallel()
	var out bytes.Buffer
	if err := execute(t.Context(), environmentOf(t), t.TempDir(), []string{"version"}, &out, &out); err != nil {
		t.Fatalf("pumi version: %v", err)
	}
	if got := out.String(); !strings.HasPrefix(got, "pumi ") || !strings.HasSuffix(got, "\n") {
		t.Errorf("pumi version wrote %q, want a line starting with %q", got, "pumi ")
	}
}

func TestAnUnknownCommandFails(t *testing.T) {
	t.Parallel()
	var out bytes.Buffer
	if err := execute(t.Context(), environmentOf(t), t.TempDir(), []string{"frobnicate"}, &out, &out); err == nil {
		t.Errorf("pumi frobnicate succeeded, want an error; it wrote\n%s", out.String())
	}
}

// TestRunRunsThePlansAndPrintsTheRunnersOutput: pumi run wires the kernel,
// the embedded control plane and the in-process runner on the clone's log;
// pumi add, through its socket, adds two plans of a track, and both run to
// merged from the trunk's tree, printing the adapter's lines. After the run
// stops, pumi status opens the log itself with the configuration file.
func TestRunRunsThePlansAndPrintsTheRunnersOutput(t *testing.T) {
	t.Parallel()
	c := newCommandClone(t, "tracks", adapterSucceeds)
	trunk := gitOutput(t, c.dir, exec.CommandContext(t.Context(), "git", "rev-parse", "main^{tree}"))
	r := c.start()
	if out := c.must("add", "--track", "a", "a1"); !strings.Contains(out, "a1") {
		t.Errorf("pumi add wrote %q, want a line that names the plan", out)
	}
	c.must("add", "--track", "a", "--depends-on", "a1", "a2")
	c.waitState(r, "a1", "merged")
	c.waitState(r, "a2", "merged")
	for _, inv := range []string{"a1/1", "a2/1"} {
		if want := inv + ": " + testAdapterPrefix + "runs " + inv + " on the tree " + trunk; !strings.Contains(r.out.String(), want) {
			t.Errorf("the output of pumi run has no line %q; it is\n%s", want, r.out.String())
		}
	}
	r.stop(t)
	rows := c.status("--config", c.config)
	if rows["a1"] != (statusRow{track: "a", state: "merged"}) || rows["a2"] != (statusRow{track: "a", state: "merged"}) {
		t.Errorf("pumi status after the run shows %v, want a1 and a2 merged in the track a", rows)
	}
	for _, e := range ofType(c.log(), events.TypePlanAdded) {
		if e.GetSource() != "/person/"+testPerson {
			t.Errorf("the plan.added %s has the source %q, want the person's /person/%s", e.GetId(), e.GetSource(), testPerson)
		}
	}
}

// TestRunStoresTheOutputFilesInTheBlobStore: the runner of pumi run
// uploads the file that the adapter reports to the local blob store, at
// pumi/blobs/local/<sha256> in the clone's common git directory, and the
// invocation's result records its path and hash (decision 0232).
func TestRunStoresTheOutputFilesInTheBlobStore(t *testing.T) {
	t.Parallel()
	c := newCommandClone(t, "tracks", adapterReportsAFile)
	writeFile(t, c.dir, ".gitignore", "/out/\n")
	git(t, c.dir, exec.CommandContext(t.Context(), "git", "add", ".gitignore"))
	git(t, c.dir, exec.CommandContext(t.Context(), "git", "commit", "--quiet", "--message=ignore out"))
	r := c.start()
	c.must("add", "--track", "a", "a1")
	c.waitState(r, "a1", "merged")
	r.stop(t)
	results := ofType(c.log(), events.TypeInvocationResult)
	if len(results) != 1 {
		t.Fatalf("the log has %d invocation.result events, want 1", len(results))
	}
	result := dataOf(t, results[0], &eventsv1alpha1.InvocationResult{})
	sum := sha256.Sum256([]byte(outputFileContent))
	name := hex.EncodeToString(sum[:])
	files := result.GetOutputFiles()
	if len(files) != 1 || files[0].GetPath() != outputFilePath || files[0].GetBlobHash() != "sha256:"+name {
		t.Fatalf("the result's output files are %v, want %s with sha256:%s", files, outputFilePath, name)
	}
	root, err := os.OpenRoot(filepath.Join(c.dir, ".git", "pumi"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close() }()
	content, err := root.ReadFile(filepath.Join("blobs", "local", name))
	if err != nil || string(content) != outputFileContent {
		t.Errorf("pumi/blobs/local/%s holds %q, %v; want the output file's content", name, content, err)
	}
}

// TestCommandsWithNoRunOpenTheLog: with no pumi run, a command opens the
// clone's log with the configuration file, and without one it fails; the
// next pumi run runs what the commands appended.
func TestCommandsWithNoRunOpenTheLog(t *testing.T) {
	t.Parallel()
	c := newCommandClone(t, "tracks", adapterSucceeds)
	if out, err := c.pumi("status"); err == nil || !strings.Contains(out+err.Error(), "--config") {
		t.Errorf("pumi status with no run and no configuration file = %q, %v; want an error that names --config", out, err)
	}
	c.must("add", "--config", c.config, "--track", "a", "a1")
	c.must("add", "--config", c.config, "--track", "b", "b1")
	if rows := c.status("--config", c.config); rows["a1"] != (statusRow{track: "a", state: "waiting"}) {
		t.Errorf("pumi status shows a1 as %v, want waiting in the track a", rows["a1"])
	}
	if out, err := c.pumi("add", "--config", c.config, "--track", "a", "--depends-on", "b1", "a2"); err == nil {
		t.Errorf("pumi add of a plan that depends on a plan of another track succeeded: %q", out)
	}
	c.must("cancel", "--config", c.config, "b1")
	r := c.start()
	c.waitState(r, "b1", "cancelled")
	c.waitState(r, "a1", "merged")
}

// TestAnAgentSlowToStopIsALostRun: pumi run is stopped while an agent runs, and
// the agent takes longer to stop than its lease lasts. The lease does not expire
// while pumi run stops, so the next pumi run expires it as one whose process
// ended, and the plan's run again is a lost run, which uses no attempt (decision
// 0761). The Pumi service stops a project in the same way when it is added
// again.
//
// Verifies: SVC-008
func TestAnAgentSlowToStopIsALostRun(t *testing.T) {
	t.Parallel()
	c := newCommandClone(t, "tracks", adapterLingers)
	linger, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = linger.Close() })
	setenv(t, testLinger, linger.Name())
	clock := clocktest.New()
	r := c.startWith(func(plane *controlplane.Config) { plane.Clock = clock })
	c.must("add", "--track", "a", "a1")
	if !waitForFile(linger, lingerRunning) {
		t.Fatalf("the agent did not start; the output of pumi run:\n%s", r.out.String())
	}
	r.cancel()
	if !waitForFile(linger, lingerStopping) {
		t.Fatalf("the agent was not told to stop; the output of pumi run:\n%s", r.out.String())
	}
	clock.Advance(controlplane.DefaultLeaseTimeout)
	if err := linger.WriteFile(lingerRelease, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	r.stop(t)
	if expired := ofType(c.log(), events.TypeLeaseExpired); len(expired) != 0 {
		t.Fatalf("the log has %d lease.expired events while pumi run stopped, want none", len(expired))
	}
	again := c.start()
	c.waitFired(again, "implementing", 1)
	expired, lost, unmarked := lostRunOf(t, c)
	if len(expired) != 1 || len(lost) != 1 || len(unmarked) != 0 {
		t.Errorf("the log has %d marked lease.expired, %d transitions with lost_run and %d without, want 1, 1 and 0", len(expired), len(lost), len(unmarked))
	}
}

// The files of the directory that testLinger names: the adapter writes the first
// when it runs and the second when its standard input closes, and the test
// writes the third to let it end.
const (
	lingerRunning  = "running"
	lingerStopping = "stopping"
	lingerRelease  = "release"
)

// lingers waits until in, the adapter's standard input, closes, and returns
// the exit status 0 once lingerRelease is in dir.
func lingers(dir string, in *bufio.Reader) int {
	root, err := os.OpenRoot(dir)
	if err != nil {
		panic(err)
	}
	defer func() { _ = root.Close() }()
	if err := root.WriteFile(lingerRunning, nil, 0o600); err != nil {
		panic(err)
	}
	_, _ = in.ReadString('\n')
	if err := root.WriteFile(lingerStopping, nil, 0o600); err != nil {
		panic(err)
	}
	waitForFile(root, lingerRelease)
	return 0
}

// waitForFile waits until root holds the file name, and reports whether it does
// within commandWait.
func waitForFile(root *os.Root, name string) bool {
	for deadline := time.Now().Add(commandWait); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		if _, err := root.Stat(name); err == nil {
			return true
		}
	}
	return false
}

// startBeating starts pumi run as startWith does, with a heartbeat each tenth
// of a second and a lease of an hour, for a test that waits for a heartbeat to
// carry something to the runner or to the log. A test that sets the lease short
// instead, so that its third is short, fails on a slow computer, where a
// heartbeat waits for the log's disk until the lease ends (getpumi/pumi#401).
func (c *commandClone) startBeating() *running {
	c.t.Helper()
	return c.startOpts(runOptions{holder: "pumi run", heartbeatInterval: 100 * time.Millisecond},
		func(plane *controlplane.Config) { plane.LeaseTimeout = time.Hour })
}

// TestCancelARunningPlan: pumi cancel cancels a plan as the person while
// its agent run runs; the plan is cancelled at once, and the runner stops
// the adapter and reports the outcome cancelled (decision 0192).
//
// It takes a few seconds, because it starts pumi run and the fake adapter as a
// process (decisions 0583 and 0586).
func TestCancelARunningPlan(t *testing.T) {
	t.Parallel()
	c := newCommandClone(t, "tracks", adapterWaits)
	// The runner learns of the cancel from a heartbeat's response.
	r := c.startBeating()
	c.must("add", "--track", "a", "a1")
	// The adapter runs, so the cancel has to stop it: one that came while the
	// runner prepares the run would not show that.
	c.waitOutput(r, testAdapterPrefix+"runs a1/1 on the tree")
	if row := c.status("--config", c.config)["a1"]; row.state != "implementing" {
		t.Errorf("pumi status shows a1 in %q while it runs, want implementing", row.state)
	}
	c.must("cancel", "a1")
	c.waitState(r, "a1", "cancelled")
	finished := dataOf(t, c.waitEvent(r, events.TypeInvocationFinished), &eventsv1alpha1.InvocationFinished{})
	if finished.GetOutcome() != eventsv1alpha1.InvocationFinished_OUTCOME_CANCELLED {
		t.Errorf("the invocation finished with %v, want cancelled", finished.GetOutcome())
	}
	c.waitOutput(r, testAdapterPrefix+"standard input closed")
	var asked *eventsv1alpha1.CancelRequested
	for _, e := range ofType(c.log(), events.TypeCancelRequested) {
		if e.GetSource() == "/person/"+testPerson {
			asked = dataOf(t, e, &eventsv1alpha1.CancelRequested{})
		}
	}
	if asked.GetPlan() != "a1" || asked.GetRequestedBy() != testPerson {
		t.Errorf("the person's cancel.requested is %v, want one of a1 requested by %s", asked, testPerson)
	}
}

// TestCancelOfAPlanThatWasNotAddedFails: pumi cancel names a plan of the
// log.
func TestCancelOfAPlanThatWasNotAddedFails(t *testing.T) {
	t.Parallel()
	c := newCommandClone(t, "tracks", adapterSucceeds)
	if out, err := c.pumi("cancel", "--config", c.config, "nope"); err == nil {
		t.Errorf("pumi cancel of a plan that was not added succeeded: %q", out)
	}
	if evs := ofType(c.log(), events.TypeCancelRequested); len(evs) != 0 {
		t.Errorf("the log has %d cancel.requested events, want none", len(evs))
	}
}

// TestAnswerAnEscalation: pumi status shows the question of a plan's open
// escalation, and pumi answer resolves it as the person; the answer's
// resume is denied over the caps, so the plan escalates again.
func TestAnswerAnEscalation(t *testing.T) {
	t.Parallel()
	c := newCommandClone(t, "spike", adapterOverCaps)
	r := c.start()
	if out, err := c.pumi("answer", "plan-a", "Go", "on."); err == nil {
		t.Errorf("pumi answer of a plan that was not added succeeded: %q", out)
	}
	c.must("add", "--track", "main", "plan-a")
	row := c.waitState(r, "plan-a", "implementing-escalated")
	raised := c.waitEvent(r, events.TypeEscalationRaised)
	question := dataOf(t, raised, &eventsv1alpha1.EscalationRaised{}).GetQuestion()
	if row.escalation != strings.Join(strings.Fields(question), " ") {
		t.Errorf("pumi status shows the escalation %q, want its question %q", row.escalation, question)
	}
	// The advance was denied by invariant.caps, so pumi status shows the cause
	// cap reached and the time it started (requirement WAI-005).
	// Verifies: WAI-005
	if !strings.HasPrefix(row.wait, "cap reached since 20") {
		t.Errorf("pumi status shows the wait %q, want the cause cap reached and its time", row.wait)
	}
	c.must("answer", "plan-a", "Go", "on.")
	resolved := dataOf(t, c.waitEvent(r, events.TypeEscalationResolved), &eventsv1alpha1.EscalationResolved{})
	want := &eventsv1alpha1.EscalationResolved{Escalation: raised.GetId(), Person: testPerson, Answer: "Go on."}
	if resolved.GetEscalation() != want.GetEscalation() || resolved.GetPerson() != want.GetPerson() || resolved.GetAnswer() != want.GetAnswer() {
		t.Errorf("the escalation.resolved is %v, want %v", resolved, want)
	}
	deadline := time.Now().Add(commandWait)
	for len(ofType(c.log(), events.TypeEscalationRaised)) < 2 {
		if time.Now().After(deadline) {
			t.Fatalf("the plan did not escalate again after the answer; the output of pumi run:\n%s", r.out.String())
		}
		time.Sleep(50 * time.Millisecond)
	}
	if row := c.status("--config", c.config)["plan-a"]; row.escalation == "" {
		t.Errorf("pumi status shows no open escalation of plan-a after it escalated again")
	}
}

// TestACloneWithNoUserEmailRefusesThePersonsCommands: the person is the
// clone's git user.email, and a clone without one refuses the commands
// that act as a person (decision 0208).
func TestACloneWithNoUserEmailRefusesThePersonsCommands(t *testing.T) {
	t.Parallel()
	c := newCommandClone(t, "tracks", adapterSucceeds)
	git(t, c.dir, exec.CommandContext(t.Context(), "git", "config", "--unset", "user.email"))
	for _, args := range [][]string{
		{"add", "--config", c.config, "--track", "a", "a1"},
		{"run", "--config", c.config},
	} {
		out, err := c.pumi(args...)
		if err == nil || !strings.Contains(err.Error(), "user.email") {
			t.Errorf("pumi %s = %q, %v; want an error that names user.email", strings.Join(args, " "), out, err)
		}
	}
	if _, err := os.Stat(filepath.Join(c.dir, ".git", "pumi", "log.jsonl")); err == nil {
		if evs := c.log(); len(evs) != 0 {
			t.Errorf("the log has %d events, want none", len(evs))
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
}

// TestPumiRunExpiresTheLeasesOfTheLastRunAtStart: pumi run stops while its
// runner holds the lease of an agent run, and the next pumi run appends the
// lease's expiry when it starts, not when the lease timeout of 30 s ends
// (decision 0588).
func TestPumiRunExpiresTheLeasesOfTheLastRunAtStart(t *testing.T) {
	t.Parallel()
	c := newCommandClone(t, "tracks", adapterWaits)
	r := c.start()
	c.must("add", "--track", "a", "a1")
	c.waitEvent(r, events.TypeInvocationStarted)
	r.stop(t)
	if expired := ofType(c.log(), events.TypeLeaseExpired); len(expired) != 0 {
		t.Fatalf("the log has %d lease.expired events before pumi run starts again, want none", len(expired))
	}
	started := time.Now()
	again := c.start()
	c.waitEvent(again, events.TypeLeaseExpired)
	if waited := time.Since(started); waited >= controlplane.DefaultLeaseTimeout {
		t.Errorf("the lease of the last run expired %v after pumi run started, want at once", waited)
	}
}
