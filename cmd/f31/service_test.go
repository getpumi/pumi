// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/http/httptest"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"

	"form31.dev/form31/api/events"
	eventsv1alpha1 "form31.dev/form31/api/gen/form31/events/v1alpha1"
	servicev1alpha1 "form31.dev/form31/api/gen/form31/service/v1alpha1"
	"form31.dev/form31/api/gen/form31/service/v1alpha1/servicev1alpha1connect"
	cloudeventsv1 "form31.dev/form31/api/gen/io/cloudevents/v1"
	"form31.dev/form31/internal/coordinator"
	"form31.dev/form31/internal/gateway"
	"form31.dev/form31/internal/router"
)

// The main tests of the Form 31 service run `f31 start` as a process of its own,
// the test binary started with serviceMode first, which runs execute with the
// arguments after it. The tests reach it over the network, with the address that
// it prints and the token in its token file as a person's client does, through
// `f31 project ...` and the person commands, which execute runs in the test's
// process with FORM31_SERVICE set (decision 0757). Each of them takes seconds,
// because it starts the service and the test adapter as processes and takes a
// plan through the first workflow to its wait for approval.

// serviceMode is the first argument that makes the test binary run as form31.
const serviceMode = "--as-form31"

// testBinary is the running test binary on Linux, the one supported development
// platform (decision 0087). It is a constant, because gosec reports a command
// built from a variable (G204).
const testBinary = "/proc/self/exe"

// testToolName is a tool that only a terminal's PATH holds, which the test
// adapter looks for.
const testToolName = "form31-test-tool"

// testHold is the variable that makes the test adapter's implementing run wait,
// after its model call, until the runner closes its standard input.
const testHold = "FORM31_TEST_HOLD"

// runServiceProcess runs f31 with args in the environment of this process, with
// the fake provider that testProviderEnv names, and returns its exit status.
func runServiceProcess(args []string) int {
	for name, value := range map[string]string{"GIT_CONFIG_GLOBAL": os.DevNull, "GIT_CONFIG_NOSYSTEM": "1"} {
		if err := os.Setenv(name, value); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	env := processEnvironment()
	env.providers = maps.Clone(providerURLs)
	if url := os.Getenv(testProviderEnv); url != "" {
		env.providers[gateway.MessagesAPI] = url
	}
	if err := execute(ctx, env, ".", args, os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return 0
}

// service is an `f31 start` process.
type service struct {
	t       *testing.T
	state   string
	cmd     *exec.Cmd
	out     *syncBuffer
	address string
	done    chan error
}

// serviceEnviron returns the environment of a service process of the test t
// whose state is in state: the test's own, with the test adapter's mode and the
// fake provider, and neither the forge's token nor the provider's key, which a
// project's own environment gives (requirement SVC-004).
func serviceEnviron(t *testing.T, state string, extra ...string) []string {
	t.Helper()
	vars := slices.DeleteFunc(environmentOf(t).vars, func(entry string) bool {
		name, _, _ := strings.Cut(entry, "=")
		return name == testForgeVariable || name == testKeyEnv || name == "XDG_STATE_HOME" || name == "FORM31_SERVICE"
	})
	return append(append(vars, "XDG_STATE_HOME="+state), extra...)
}

// launchService starts `f31 start` on a free port with the state directory state
// and the environment env, and waits until it prints its address.
func launchService(t *testing.T, state string, env []string) *service {
	t.Helper()
	s := &service{t: t, state: state, out: &syncBuffer{}, done: make(chan error, 1)}
	s.cmd = exec.CommandContext(context.WithoutCancel(t.Context()), testBinary, serviceMode, "start", "--listen", "127.0.0.1:0")
	s.cmd.Env = env
	s.cmd.Stdout, s.cmd.Stderr = s.out, s.out
	s.cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := s.cmd.Start(); err != nil {
		t.Fatal(err)
	}
	go func() { s.done <- s.cmd.Wait() }()
	t.Cleanup(func() { s.kill() })
	listens := regexp.MustCompile(`f31 service listens on (127\.0\.0\.1:\d+)`)
	deadline := time.Now().Add(commandWait)
	for {
		if m := listens.FindStringSubmatch(s.out.String()); m != nil {
			s.address = m[1]
			return s
		}
		select {
		case err := <-s.done:
			s.done <- err
			t.Fatalf("f31 start ended with %v before it printed its address; its output:\n%s", err, s.out.String())
		default:
		}
		if time.Now().After(deadline) {
			t.Fatalf("f31 start printed no address within %s; its output:\n%s", commandWait, s.out.String())
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// stop sends SIGTERM and fails the test unless the process exits with status 0.
func (s *service) stop() {
	s.t.Helper()
	if err := s.cmd.Process.Signal(syscall.SIGTERM); err != nil {
		s.t.Fatal(err)
	}
	select {
	case err := <-s.done:
		if err != nil {
			s.t.Errorf("f31 start ended with %v after SIGTERM, want status 0; its output:\n%s", err, s.out.String())
		}
	case <-time.After(commandWait):
		s.t.Fatalf("f31 start did not end after SIGTERM; its output:\n%s", s.out.String())
	}
	s.done <- nil
}

// kill kills the service's process alone with SIGKILL, and waits for it.
func (s *service) kill() {
	_ = s.cmd.Process.Kill()
	select {
	case err := <-s.done:
		s.done <- err
	case <-time.After(commandWait):
	}
}

// killAll kills the service's process group and every process below it, as the
// restart of the computer ends them.
func (s *service) killAll() {
	s.t.Helper()
	pids := descendants(s.cmd.Process.Pid)
	_ = syscall.Kill(-s.cmd.Process.Pid, syscall.SIGKILL)
	for _, pid := range pids {
		_ = syscall.Kill(pid, syscall.SIGKILL)
	}
	s.kill()
}

// processParent returns the parent's process id of the process that /proc/<name>
// describes.
func processParent(proc *os.Root, name string) (int, bool) {
	b, err := proc.ReadFile(name + "/stat")
	if err != nil {
		return 0, false
	}
	// The fields after the command, which is in parentheses and may hold any
	// character: the state and the parent's id.
	fields := strings.Fields(string(b[bytes.LastIndexByte(b, ')')+1:]))
	if len(fields) < 2 {
		return 0, false
	}
	ppid, err := strconv.Atoi(fields[1])
	return ppid, err == nil
}

// descendants returns the process ids of every process below pid, read from
// /proc.
func descendants(pid int) []int {
	proc, err := os.OpenRoot("/proc")
	if err != nil {
		return nil
	}
	defer func() { _ = proc.Close() }()
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return nil
	}
	parents := map[int]int{}
	for _, e := range entries {
		if n, err := strconv.Atoi(e.Name()); err == nil {
			if ppid, ok := processParent(proc, e.Name()); ok {
				parents[n] = ppid
			}
		}
	}
	var out []int
	frontier := []int{pid}
	for len(frontier) > 0 {
		next := frontier[0]
		frontier = frontier[1:]
		for child, parent := range parents {
			if parent == next {
				out = append(out, child)
				frontier = append(frontier, child)
			}
		}
	}
	return out
}

// environ returns the environment of a command that reaches the service: the
// test's, with the service's address and state directory, so that the command
// finds the token.
func (s *service) environ() environment {
	s.t.Helper()
	e := environmentOf(s.t)
	e.vars = append(slices.DeleteFunc(e.vars, func(entry string) bool {
		name, _, _ := strings.Cut(entry, "=")
		return name == "XDG_STATE_HOME" || name == "FORM31_SERVICE"
	}), "XDG_STATE_HOME="+s.state, "FORM31_SERVICE="+s.address)
	return e
}

// f31 runs the f31 command args in dir, as a person's terminal does, with the
// service's address.
func (s *service) form31(dir string, args ...string) (string, error) {
	s.t.Helper()
	var out bytes.Buffer
	err := execute(s.t.Context(), s.environ(), dir, args, &out, &out)
	return out.String(), err
}

// add adds the clone c to the service as the project name with its
// configuration file and fails the test when it fails.
func (s *service) add(c *commandClone, name string) string {
	s.t.Helper()
	out, err := s.form31(c.dir, "project", "add", "--config", c.config, "--name", name)
	if err != nil {
		s.t.Fatalf("f31 project add %s: %v\n%s\nthe service's output:\n%s", name, err, out, s.out.String())
	}
	return out
}

// listed returns the lines of f31 project list.
func (s *service) listed() string {
	s.t.Helper()
	out, err := s.form31(".", "project", "list")
	if err != nil {
		s.t.Fatalf("f31 project list: %v\n%s", err, out)
	}
	return out
}

// alive fails the test when the service ended, with its output, so that no wait
// goes on for it.
func (s *service) alive() {
	s.t.Helper()
	select {
	case err := <-s.done:
		s.done <- err
		s.t.Fatalf("f31 start ended with %v; its output:\n%s", err, s.out.String())
	default:
	}
}

// waitListed waits until the list shows the project name in the state, running or
// not running, and returns its line.
func (s *service) waitListed(name, state string) string {
	s.t.Helper()
	deadline := time.Now().Add(commandWait)
	for {
		s.alive()
		list := s.listed()
		for line := range strings.Lines(list) {
			if strings.HasPrefix(line, name+"\t"+state+"\t") {
				return line
			}
		}
		if time.Now().After(deadline) {
			s.t.Fatalf("f31 project list does not show %s as %s after %s:\n%s", name, state, commandWait, list)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// waitApproval waits until the plan a1 of the clone c waits for approval,
// through the socket of the clone's log.
func (s *service) waitApproval(c *commandClone) {
	s.t.Helper()
	deadline := time.Now().Add(commandWait)
	for {
		s.alive()
		if out, err := c.form31("status"); err == nil && strings.Contains(out, "awaiting-approval") {
			return
		}
		if time.Now().After(deadline) {
			status, _ := c.form31("status")
			s.t.Fatalf("the plan a1 of %s does not await approval after %s; f31 status:\n%s\nthe log: %s\nthe output of the service:\n%s",
				c.dir, commandWait, status, eventTypes(c.log()), s.out.String())
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// eventTypes returns the types of evs, without their common prefix.
func eventTypes(evs []*cloudeventsv1.CloudEvent) string {
	var kinds []string
	for _, e := range evs {
		kinds = append(kinds, strings.TrimPrefix(e.GetType(), "dev.form31."))
	}
	return strings.Join(kinds, " ")
}

// newServiceClones returns n clones of the first workflow with the test
// adapter's forge section, each with its own configuration file.
func newServiceClones(t *testing.T, n int) []*commandClone {
	t.Helper()
	// The terminal of the person who adds the projects holds the forge's token.
	setenv(t, testForgeVariable, "test-forge-value")
	var out []*commandClone
	for range n {
		c := newMergingClone(t, forgeSection(t))
		git(t, c.dir, exec.CommandContext(t.Context(), "git", "config", "user.name", "Test Person"))
		out = append(out, c)
	}
	return out
}

// Verifies: SVC-001
func TestTheServiceRunsEveryProject(t *testing.T) {
	t.Parallel()
	clones := newServiceClones(t, 2)
	state := t.TempDir()
	s := launchService(t, state, serviceEnviron(t, state))
	s.add(clones[0], "alpha")
	s.add(clones[1], "beta")
	for _, c := range clones {
		c.must("add", "--track", "a", "--signoff", "a1")
	}
	for _, c := range clones {
		s.waitApproval(c)
	}
	s.stop()
	// Each clone's log is free: a command opens it with the configuration file.
	for _, c := range clones {
		if row := c.status("--config", c.config)["a1"]; row.state != "awaiting-approval" {
			t.Errorf("after the service stopped, f31 status shows a1 in %q, want awaiting-approval", row.state)
		}
	}
	again := launchService(t, state, serviceEnviron(t, state))
	for _, name := range []string{"alpha", "beta"} {
		again.waitListed(name, "running")
	}
	again.stop()
}

// Verifies: SVC-003
func TestAProjectIsAddedAndListed(t *testing.T) {
	t.Parallel()
	clones := newServiceClones(t, 2)
	state := t.TempDir()
	s := launchService(t, state, serviceEnviron(t, state))
	if out := s.add(clones[0], "alpha"); !strings.Contains(out, "alpha") {
		t.Errorf("f31 project add wrote %q, want the project's name", out)
	}
	s.waitListed("alpha", "running")
	clones[0].must("add", "--track", "a", "a1")
	s.waitApproval(clones[0])

	// Added again after the variable that the configuration names changed.
	setenv(t, testForgeVariable, "the-new-value")
	s.add(clones[0], "alpha")
	if list := s.listed(); strings.Count(list, "alpha\t") != 1 {
		t.Errorf("the list holds the project %d times, want once:\n%s", strings.Count(list, "alpha\t"), list)
	}
	s.waitListed("alpha", "running")

	checkTheNamesOfClones(t, s, clones)

	// Another clone under the name in use is refused.
	out, err := s.form31(t.TempDir(), "project", "add", "--config", clones[1].config, "--name", "alpha")
	if err == nil || !strings.Contains(out+err.Error(), "alpha") {
		t.Errorf("f31 project add of another clone under the name returned %v, %q; want a failure that names the project", err, out)
	}
	if list := s.listed(); strings.Count(list, "\n") != 2 {
		t.Errorf("the list after the refusal is %q, want the two projects", list)
	}

	// No service listens.
	s.stop()
	for _, args := range [][]string{{"project", "list"}, {"project", "add", "--config", clones[0].config, "--name", "alpha"}} {
		out, err = s.form31(clones[0].dir, args...)
		if err == nil || !strings.Contains(out+err.Error(), "no Form 31 service runs") || !strings.Contains(out+err.Error(), "f31 start") {
			t.Errorf("f31 %s with no service = %v, %q; want that no Form 31 service runs and that f31 start starts one", args, err, out)
		}
	}
}

// checkTheNamesOfClones adds clones[0], which the service keeps as alpha, without a
// name, from its directory and through a link, and clones[1] from elsewhere.
func checkTheNamesOfClones(t *testing.T, s *service, clones []*commandClone) {
	t.Helper()
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(clones[0].dir, link); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		dir   string
		clone *commandClone
		args  []string
		name  string
	}{
		{clones[0].dir, clones[0], nil, "alpha"},
		{link, clones[0], nil, "alpha"},
		{".", clones[1], []string{clones[1].dir}, filepath.Base(clones[1].dir)},
	} {
		out, err := s.form31(tc.dir, append([]string{"project", "add", "--config", tc.clone.config}, tc.args...)...)
		if err != nil || !strings.HasPrefix(out, tc.name+"\trunning\t"+tc.clone.dir) {
			t.Errorf("f31 project add in %s with %q = %v, %q; want the project %s running", tc.dir, tc.args, err, out, tc.name)
		}
	}
}

// toolDirectory returns a directory that holds an executable file named
// testToolName.
func toolDirectory(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close() }()
	if err := root.WriteFile(testToolName, []byte("#!/bin/sh\nexit 0\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	return dir
}

// Verifies: SVC-004
func TestAProjectGetsItsOwnEnvironment(t *testing.T) {
	t.Parallel()
	const secret = "the-forge-secret-of-a-project"
	c := newServiceClones(t, 1)[0]
	setenv(t, testForgeVariable, secret)
	tools := toolDirectory(t)
	setenv(t, "PATH", tools+string(os.PathListSeparator)+getenv(t, "PATH"))
	// The service starts with neither the token nor the tool's directory.
	state := t.TempDir()
	env := serviceEnviron(t, state)
	env = slices.DeleteFunc(env, func(entry string) bool {
		return strings.HasPrefix(entry, testForgeVariable+"=") || strings.HasPrefix(entry, "PATH=")
	})
	env = append(env, "PATH="+os.Getenv("PATH"))
	s := launchService(t, state, env)
	checkRefusedForAMissingVariable(t, s, c)

	// Every process of the project is watched for the token on its command line.
	stopWatching, offenders := watchCommandLines(s.cmd.Process.Pid, secret)
	added := s.add(c, "own")
	c.must("add", "--track", "a", "--signoff", "a1")
	s.waitApproval(c)
	stopWatching()
	if got := offenders(); len(got) != 0 {
		t.Errorf("the forge's token is on the command line of %q", got)
	}
	if strings.Contains(added, secret) {
		t.Errorf("the output of f31 project add holds the token")
	}
	checkProjectOutput(t, s.out.String(), secret)
	s.stop()
}

// checkRefusedForAMissingVariable fails the test unless f31 project add from a
// terminal that lacks the forge's token variable fails naming it, and the
// service keeps no project and no file for it.
func checkRefusedForAMissingVariable(t *testing.T, s *service, c *commandClone) {
	t.Helper()
	for _, variable := range []string{testForgeVariable, "PATH"} {
		missing := s.environ()
		missing.vars = slices.DeleteFunc(missing.vars, func(entry string) bool { return strings.HasPrefix(entry, variable+"=") })
		var out bytes.Buffer
		err := execute(t.Context(), missing, c.dir, []string{"project", "add", "--config", c.config, "--name", "lacking"}, &out, &out)
		if err == nil || !strings.Contains(err.Error(), "lacks "+variable) {
			t.Errorf("f31 project add with the variable unset = %v, %q; want a failure that names %s", err, out.String(), variable)
		}
	}
	if list := s.listed(); strings.Contains(list, "lacking") {
		t.Errorf("the list holds the refused project:\n%s", list)
	}
	if entries, _ := os.ReadDir(filepath.Join(s.state, "form31", "projects")); len(entries) != 0 {
		t.Errorf("the service keeps %d files for the refused project", len(entries))
	}
}

// checkProjectOutput fails the test unless the output of a service that ran a
// project shows that only the forge adapter had the token, no line holds its
// value, and every program found the tool of the terminal's PATH.
func checkProjectOutput(t *testing.T, output, secret string) {
	t.Helper()
	for _, line := range strings.Split(output, "\n") {
		if strings.Contains(line, secret) {
			t.Errorf("the service's output holds the token on the line %q", line)
		}
		if strings.Contains(line, "KIND_AGENT_RUN") && strings.Contains(line, "holds the forge's token true") {
			t.Errorf("an agent run holds the forge's token: %q", line)
		}
	}
	if !strings.Contains(output, "holds the forge's token true") {
		t.Errorf("the forge adapter did not get the token; the service's output:\n%s", output)
	}
	if !strings.Contains(output, "the tool "+testToolName+" is found true") || strings.Contains(output, "the tool "+testToolName+" is found false") {
		t.Errorf("a program of the project did not find the tool of the terminal's PATH; the service's output:\n%s", output)
	}
}

// watchCommandLines reads, until stop is called, the command line of the
// process pid and of each process below it, and collects the commands that
// hold value.
func watchCommandLines(pid int, value string) (stop func(), offenders func() []string) {
	var mu sync.Mutex
	var found []string
	quit, done := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		for {
			for _, p := range append([]int{pid}, descendants(pid)...) {
				b, err := os.ReadFile(filepath.Join("/proc", strconv.Itoa(p), "cmdline"))
				if err == nil && bytes.Contains(b, []byte(value)) {
					mu.Lock()
					found = append(found, strings.ReplaceAll(string(b), "\x00", " "))
					mu.Unlock()
				}
			}
			select {
			case <-quit:
				return
			case <-time.After(5 * time.Millisecond):
			}
		}
	}()
	return func() { close(quit); <-done }, func() []string {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(found)
	}
}

// Verifies: SVC-005
func TestARefusedProjectLeavesTheOthers(t *testing.T) {
	t.Parallel()
	clones := newServiceClones(t, 2)
	// The third project's configuration names a model role that it neither lists
	// nor defaults: the models section has the adapter and no role.
	bad := newCommandCloneWith(t, "tracks", adapterSucceeds, adapterEntry(t, testAdapterName, "/proc/self/exe", signInMode))
	state := t.TempDir()
	s := launchService(t, state, serviceEnviron(t, state))
	s.add(clones[0], "alpha")
	s.add(clones[1], "beta")
	out, err := s.form31(bad.dir, "project", "add", "--config", bad.config, "--name", "bad")
	if err == nil || !strings.Contains(out+err.Error(), "role") {
		t.Errorf("f31 project add of the refused project = %v, %q; want a failure that reports the refusal", err, out)
	}
	line := s.waitListed("bad", "not running")
	if !strings.Contains(line, "role") {
		t.Errorf("the list shows the refused project as %q, want the refusal", line)
	}
	s.waitListed("alpha", "running")
	s.waitListed("beta", "running")

	// The person fixes the configuration and adds the project again.
	fixed := newCommandCloneWith(t, "tracks", adapterSucceeds, testModels(t, signInMode))
	writeFile(t, filepath.Dir(bad.config), filepath.Base(bad.config), string(readFile(t, filepath.Dir(fixed.config), filepath.Base(fixed.config))))
	s.add(bad, "bad")
	s.waitListed("bad", "running")
}

// Verifies: SVC-005
func TestTheListSaysWhenAProjectIsTriedAgain(t *testing.T) {
	t.Parallel()
	p := &servicev1alpha1.Project{Name: "alpha", Clone: "/clones/alpha", Reason: "the adapter exited\nwith status 2"}
	if got, want := projectLine(p), "alpha\tnot running\t/clones/alpha\tthe adapter exited with status 2"; got != want {
		t.Errorf("the line with no time is %q, want %q", got, want)
	}
	at := time.Date(2026, 12, 30, 12, 0, 5, 0, time.UTC)
	p.RetryAt = timestamppb.New(at)
	line := projectLine(p)
	_, after, found := strings.Cut(line, "the adapter exited with status 2; tried again at ")
	got, err := time.Parse(time.RFC3339, after)
	if !found || err != nil || !got.Equal(at) {
		t.Errorf("the line is %q, want the reason and then the time %s", line, at.Format(time.RFC3339))
	}
	if !routerProject(coordinator.Project{RetryAt: at}).RetryAt.Equal(at) {
		t.Errorf("the router's project lacks the time of the coordinator's")
	}
}

// Verifies: SVC-001
// Verifies: SVC-007
func TestWhereTheServiceAndItsDataAre(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		vars []string
		want string
	}{
		{[]string{"HOME=/home/p"}, "/home/p/.local/state/form31"},
		{[]string{"HOME=/home/p", "XDG_STATE_HOME=/state"}, "/state/form31"},
		{nil, ""},
		{[]string{"HOME=/home/p", "XDG_STATE_HOME=state"}, ""},
	} {
		if got, err := dataDir(environment{vars: tc.vars}); got != tc.want || (err == nil) != (tc.want != "") {
			t.Errorf("the data directory with %q is %q, %v; want %q", tc.vars, got, err, tc.want)
		}
	}
	if got := serviceAddress(environment{}); got != "127.0.0.1:7346" {
		t.Errorf("the commands look for the service at %q, want 127.0.0.1:7346", got)
	}
}

// Verifies: SVC-003
// Verifies: SVC-007
func TestACommandSaysWhyItReachesNoService(t *testing.T) {
	t.Parallel()
	state := t.TempDir()
	address := httptestService(t)
	list := func(vars ...string) error {
		var out bytes.Buffer
		return execute(t.Context(), environment{vars: append([]string{"XDG_STATE_HOME=" + state}, vars...)}, ".", []string{"project", "list"}, &out, &out)
	}
	// No service ever ran, so there is no token.
	if err := list(); err == nil || !strings.Contains(err.Error(), "no Form 31 service runs") {
		t.Errorf("f31 project list where no service ran = %v, want that no Form 31 service runs", err)
	}
	if err := list("FORM31_SERVICE=" + address); err == nil || !strings.Contains(err.Error(), "runs with other data") {
		t.Errorf("f31 project list with no token of a service that runs = %v, want that it runs with other data", err)
	}
	writeFile(t, state, filepath.Join("form31", "token"), "the-token-of-other-data\n")
	if err := list("FORM31_SERVICE=" + address); err == nil || !strings.Contains(err.Error(), filepath.Join(state, "form31")) || strings.Contains(err.Error(), "the-token") {
		t.Errorf("f31 project list with another token = %v, want an error that names the data directory and no token", err)
	}
	if err := list("FORM31_SERVICE=192.0.2.1:7346"); err == nil || !strings.Contains(err.Error(), "only on the computer itself") {
		t.Errorf("f31 project list with a service on another computer = %v, want a refusal", err)
	}
}

// httptestService serves the API of a service with a token of its own, and
// returns its address.
func httptestService(t *testing.T) string {
	t.Helper()
	server := httptest.NewServer(router.New(nil, "the-token"))
	t.Cleanup(server.Close)
	return strings.TrimPrefix(server.URL, "http://")
}

// Verifies: SVC-004
func TestAProjectGetsOnlyTheVariablesThatItsConfigurationNames(t *testing.T) {
	t.Parallel()
	c := newMergingClone(t, forgeSection(t))
	kept := []string{"PATH=/tools", testForgeVariable + "=a-token", "OLD_KEY=an-old-key"}
	service := environment{vars: []string{"PATH=/usr/bin", "HOME=/home/p"}}
	if got, want := projectEnvironment(service, c.config, kept).vars, []string{"HOME=/home/p", kept[0], kept[1]}; !slices.Equal(got, want) {
		t.Errorf("the project gets %q, want %q", got, want)
	}
	if got, want := projectEnvironment(service, filepath.Join(c.dir, "none"), kept).vars, []string{"HOME=/home/p", kept[0]}; !slices.Equal(got, want) {
		t.Errorf("a project whose configuration cannot be read gets %q, want %q", got, want)
	}
}

// Verifies: SVC-006
func TestTodaysCommandsWorkOnAServedClone(t *testing.T) {
	t.Parallel()
	clones := newServiceClones(t, 2)
	state := t.TempDir()
	s := launchService(t, state, serviceEnviron(t, state))
	s.add(clones[0], "alpha")
	c := clones[0]
	// Neither command is given the configuration file: they reach the control
	// plane of the project through the socket of its log.
	c.must("add", "--track", "a", "--signoff", "a1")
	s.waitApproval(c)
	if rows := c.status(); rows["a1"].state != "awaiting-approval" {
		t.Errorf("f31 status shows a1 in %q, want awaiting-approval", rows["a1"].state)
	}
	// f31 run on the clone says who holds its log.
	var out bytes.Buffer
	ctx, cancel := context.WithTimeout(t.Context(), commandWait)
	defer cancel()
	err := execute(ctx, c.environ(), c.dir, []string{"run", "--config", c.config}, &out, &out)
	pid := strconv.Itoa(s.cmd.Process.Pid)
	if err == nil || !strings.Contains(err.Error(), "the Form 31 service") || !strings.Contains(err.Error(), pid) {
		t.Errorf("f31 run on a served clone = %v, want a failure that names the Form 31 service and process %s", err, pid)
	}
	// A clone that f31 run holds is listed as not running.
	held := clones[1]
	r := held.start()
	if out, err := s.form31(held.dir, "project", "add", "--config", held.config, "--name", "beta"); err == nil || !strings.Contains(err.Error(), "f31 run") {
		t.Errorf("f31 project add of a clone that f31 run holds = %v, %q; want a failure that names f31 run", err, out)
	}
	line := s.waitListed("beta", "not running")
	if !strings.Contains(line, "f31 run") || !strings.Contains(line, strconv.Itoa(os.Getpid())) {
		t.Errorf("the list shows the clone that f31 run holds as %q, want f31 run and process %d", line, os.Getpid())
	}
	if !strings.Contains(line, "tried again at") {
		t.Errorf("the list shows the held clone as %q, want when it is tried again", line)
	}
	if !strings.Contains(s.out.String(), "[beta] the project does not run: ") {
		t.Errorf("the service's output does not say why the project beta does not run:\n%s", s.out.String())
	}
	r.stop(t)
}

// Verifies: SVC-007
func TestOnlyThePersonReachesTheService(t *testing.T) {
	t.Parallel()
	state := t.TempDir()
	s := launchService(t, state, serviceEnviron(t, state))
	// A call with no token or with another one.
	for name, token := range map[string]string{"no token": "", "another token": "not-the-token"} {
		client := servicev1alpha1connect.NewProjectServiceClient(router.Client(s.address, token))
		if _, err := client.ListProjects(t.Context(), &servicev1alpha1.ListProjectsRequest{}); !router.Unauthenticated(err) {
			t.Errorf("a list with %s returned %v, want the code unauthenticated", name, err)
		}
	}
	// The question whether it runs needs none, and tells nothing of projects.
	health := servicev1alpha1connect.NewHealthServiceClient(router.Client(s.address, ""))
	if res, err := health.Running(t.Context(), &servicev1alpha1.RunningRequest{}); err != nil || !res.GetRunning() {
		t.Errorf("the question whether it runs = %v, %v; want that it runs", res, err)
	}
	// Another address.
	var out bytes.Buffer
	err := execute(t.Context(), s.environ(), ".", []string{"start", "--listen", "0.0.0.0:7346"}, &out, &out)
	if err == nil || !strings.Contains(err.Error(), "only on the computer itself") {
		t.Errorf("f31 start --listen 0.0.0.0:7346 = %v, want a failure that says that it listens only on the computer itself", err)
	}
	// The token is kept over a kill and a start.
	tokenPath := filepath.Join(state, "form31", "token")
	before := string(readFile(t, filepath.Dir(tokenPath), "token"))
	s.kill()
	again := launchService(t, state, serviceEnviron(t, state))
	after := string(readFile(t, filepath.Dir(tokenPath), "token"))
	if before != after {
		t.Errorf("the token file after a kill and a start holds %q, want the same token", after)
	}
	if info, err := os.Stat(tokenPath); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("the token file is %v, %v; want the mode 0600", info, err)
	}
	client := servicev1alpha1connect.NewProjectServiceClient(router.Client(again.address, strings.TrimSpace(after)))
	if _, err := client.ListProjects(t.Context(), &servicev1alpha1.ListProjectsRequest{}); err != nil {
		t.Errorf("a list with the kept token returned %v", err)
	}
}

// lostRunOf returns the lease.expired events of the log of c that say that the
// process ended, and the transitions that run a lost agent run again.
func lostRunOf(t *testing.T, c *commandClone) (expired []*eventsv1alpha1.LeaseExpired, again, unmarked []*eventsv1alpha1.TransitionFired) {
	t.Helper()
	for _, e := range c.log() {
		switch e.GetType() {
		case events.TypeLeaseExpired:
			if l := dataOf(t, e, &eventsv1alpha1.LeaseExpired{}); l.GetProcessEnded() {
				expired = append(expired, l)
			}
		case events.TypeTransitionFired:
			f := dataOf(t, e, &eventsv1alpha1.TransitionFired{})
			switch {
			case f.GetLostRun():
				again = append(again, f)
			case f.GetTrigger() == "in-doubt" || f.GetTrigger() == "failed":
				unmarked = append(unmarked, f)
			}
		}
	}
	return expired, again, unmarked
}

// recordedTokens returns the tokens of the last usage.recorded of each
// invocation of the log of c.
func recordedTokens(t *testing.T, c *commandClone) map[string]int64 {
	t.Helper()
	out := map[string]int64{}
	for _, e := range c.log() {
		if e.GetType() == events.TypeUsageRecorded {
			u := dataOf(t, e, &eventsv1alpha1.UsageRecorded{})
			out[u.GetInvocation()] = u.GetUsage().GetTokens()
		}
	}
	return out
}

// checkLostRunContinued fails the test unless the plan a1 of c ran its
// implementing again after the kill with no person command and no attempt, and
// f31 report counts the lost run's recorded tokens.
func checkLostRunContinued(t *testing.T, c *commandClone, s *service) {
	t.Helper()
	s.waitApproval(c)
	expired, again, unmarked := lostRunOf(t, c)
	if len(expired) != 1 || len(again) != 1 || again[0].GetTrigger() != "in-doubt" {
		t.Fatalf("the log has %d marked lease.expired and %d transitions with lost_run, want 1 and 1 on in-doubt", len(expired), len(again))
	}
	if len(unmarked) != 0 {
		t.Errorf("the log has %d transitions on in-doubt or failed with no lost_run, want none: %v", len(unmarked), unmarked)
	}
	recorded := recordedTokens(t, c)
	var lost int64
	for _, tokens := range recorded {
		lost = max(lost, tokens)
	}
	if lost == 0 {
		t.Fatalf("no usage was recorded for the lost run: %v", recorded)
	}
	report := c.must("report", "--config", c.config)
	if want := fmt.Sprintf("last recorded spend %d tokens", lost); !strings.Contains(report, want) {
		t.Errorf("f31 report does not list the lost run as cut off with %q:\n%s", want, report)
	}
	for _, line := range strings.Split(report, "\n") {
		if strings.Contains(line, "attempts:") && regexp.MustCompile(`\b[2-9]\b`).MatchString(strings.SplitN(line, "attempts:", 2)[1]) {
			t.Errorf("f31 report counts more than one attempt of a gate: %q", line)
		}
	}
}

// holdingEnviron returns the environment of a service whose implementing run
// waits after one model call, and whose temporary files are in the directory
// work.
func holdingEnviron(t *testing.T, state, work string) []string {
	t.Helper()
	return serviceEnviron(t, state, testHold+"=1", "TMPDIR="+work)
}

// Verifies: SVC-009, SVC-008, SPD-003
func TestARunContinuesAfterAKill(t *testing.T) {
	t.Parallel()
	c := newServiceClones(t, 1)[0]
	state := t.TempDir()
	s := launchService(t, state, holdingEnviron(t, state, t.TempDir()))
	s.add(c, "alpha")
	c.must("add", "--track", "a", "--signoff", "a1")
	s.waitRecorded(c)
	// Only the service's process is killed; its adapter ends when its standard
	// input closes.
	s.kill()
	again := launchService(t, state, serviceEnviron(t, state))
	again.waitListed("alpha", "running")
	checkLostRunContinued(t, c, again)
	again.stop()
}

// Verifies: SVC-009
func TestARunContinuesAfterARestart(t *testing.T) {
	t.Parallel()
	c := newServiceClones(t, 1)[0]
	state, work := t.TempDir(), t.TempDir()
	s := launchService(t, state, holdingEnviron(t, state, work))
	s.add(c, "alpha")
	c.must("add", "--track", "a", "--signoff", "a1")
	s.waitRecorded(c)
	// Every process of the service and its adapters is killed, and the
	// service's temporary work directory, which TMPDIR puts in work, is removed.
	s.killAll()
	made, err := os.ReadDir(work)
	if err != nil || len(made) == 0 {
		t.Fatalf("the service made no work directory in %s: %v", work, err)
	}
	for _, e := range made {
		if err := os.RemoveAll(filepath.Join(work, e.Name())); err != nil {
			t.Fatal(err)
		}
	}
	again := launchService(t, state, serviceEnviron(t, state))
	again.waitListed("alpha", "running")
	checkLostRunContinued(t, c, again)
	again.stop()
}

// implementingRuns returns the invocations of evs that run the implementing
// state.
func implementingRuns(t *testing.T, evs []*cloudeventsv1.CloudEvent) map[string]bool {
	t.Helper()
	out := map[string]bool{}
	for _, e := range ofType(evs, events.TypeInvocationRequested) {
		doc, err := events.Document(dataOf(t, e, &eventsv1alpha1.InvocationRequested{}))
		if err != nil {
			t.Fatal(err)
		}
		if doc.GetOutputMessage() == "form31.workflow.v1alpha1.ImplementationOutput" {
			out[doc.GetInvocation()] = true
		}
	}
	return out
}

// waitRecorded waits until the log of c has committed a usage.recorded of an
// implementing run, which waits after its call through the gateway. A line that
// the log's head does not commit yet does not count, because a start after a
// kill drops it.
func (s *service) waitRecorded(c *commandClone) {
	t := s.t
	t.Helper()
	deadline := time.Now().Add(commandWait)
	for {
		s.alive()
		evs := c.committedLog()
		implementing := implementingRuns(t, evs)
		for _, e := range ofType(evs, events.TypeUsageRecorded) {
			if implementing[dataOf(t, e, &eventsv1alpha1.UsageRecorded{}).GetInvocation()] {
				return
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("no usage was recorded within %s", commandWait)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// committedLog returns the events of the log of c that its head commits. It reads
// the head first, so the log that it reads holds at least those events.
func (c *commandClone) committedLog() []*cloudeventsv1.CloudEvent {
	c.t.Helper()
	_, headPath := logFiles(c.dir)
	b := readIfThere(c.t, headPath)
	if len(b) == 0 {
		return nil
	}
	var head struct {
		Position int `json:"position"`
	}
	if err := json.Unmarshal(b, &head); err != nil {
		c.t.Fatalf("%s: %v", headPath, err)
	}
	evs := c.log()
	if len(evs) < head.Position {
		c.t.Fatalf("the log has %d events, while its head commits %d", len(evs), head.Position)
	}
	return evs[:head.Position]
}

func TestTheCommittedLogLeavesOutALineAfterTheHead(t *testing.T) {
	t.Parallel()
	c := &commandClone{t: t, dir: t.TempDir()}
	if got := c.committedLog(); len(got) != 0 {
		t.Errorf("a clone with no log has %d committed events, want none", len(got))
	}
	logPath, headPath := logFiles(c.dir)
	if err := os.MkdirAll(filepath.Dir(logPath), 0o700); err != nil {
		t.Fatal(err)
	}
	for path, content := range map[string]string{
		logPath:  `{"id":"event-1"}` + "\n" + `{"id":"event-2"}` + "\n",
		headPath: `{"position":1,"hash":"sha256:0"}`,
	} {
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if got := c.committedLog(); len(got) != 1 || got[0].GetId() != "event-1" {
		t.Errorf("the committed events are %v, want event-1 alone", got)
	}
}
