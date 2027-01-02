// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package runner

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	eventsv1alpha1 "form31.dev/form31/api/gen/form31/events/v1alpha1"
)

// fakeAdapterName is the name of the fixture's adapter, which runs its
// model role, frontier, and the checks (decisions 0245 and 0253).
const fakeAdapterName = "fake"

// fakeHarnessVersion is the version of its harness that the fake adapter
// writes to its standard error, which is the log (decision 0245).
const fakeHarnessVersion = "fake harness 1.2.3"

// selfHash is the SHA-256 of the test binary, which is the fake adapter,
// in lowercase hexadecimal.
var selfHash = sync.OnceValues(func() (string, error) {
	b, err := os.ReadFile("/proc/self/exe")
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:]), nil
})

// fakeAdapterHash returns the SHA-256 of the test binary.
func fakeAdapterHash(t *testing.T) string {
	t.Helper()
	h, err := selfHash()
	if err != nil {
		t.Fatal(err)
	}
	return h
}

// sharedAdapters are the copies of the test binary that copyAdapter made, by
// name, in one directory that TestMain removes when the tests end.
var sharedAdapters = struct {
	sync.Mutex
	dir   string
	paths map[string]sharedCopy
}{paths: map[string]sharedCopy{}}

// sharedCopy is the result of the one copy of a name: the path, or the error
// that the copy failed with, which every later caller of the name gets.
type sharedCopy struct {
	path string
	err  error
}

// copyAdapter returns the path of an executable file named name that is a copy
// of the test binary, so that a test has a second adapter that the log can tell
// apart by its path. The binary is copied once for each name in a run of the
// test binary, and every test that only starts the copy gets the same path
// (requirement GRD-012). A test that rewrites or replaces its adapter uses
// ownAdapterCopy.
func copyAdapter(t *testing.T, name string) string {
	t.Helper()
	sharedAdapters.Lock()
	defer sharedAdapters.Unlock()
	c, ok := sharedAdapters.paths[name]
	if !ok {
		c.path, c.err = makeSharedCopy(name)
		sharedAdapters.paths[name] = c
	}
	if c.err != nil {
		t.Fatal(c.err)
	}
	return c.path
}

// makeSharedCopy copies the test binary to a file named name in a directory of
// its own in the shared directory. The caller holds the lock of sharedAdapters.
func makeSharedCopy(name string) (string, error) {
	if sharedAdapters.dir == "" {
		dir, err := os.MkdirTemp("", "runner-adapters-")
		if err != nil {
			return "", err
		}
		sharedAdapters.dir = dir
	}
	dir := filepath.Join(sharedAdapters.dir, name)
	if err := os.Mkdir(dir, 0o700); err != nil {
		return "", err
	}
	return writeTestBinary(dir, name)
}

// removeSharedAdapters removes the copies that copyAdapter made.
func removeSharedAdapters() {
	sharedAdapters.Lock()
	defer sharedAdapters.Unlock()
	if sharedAdapters.dir != "" {
		_ = os.RemoveAll(sharedAdapters.dir)
	}
}

// ownAdapterCopy copies the test binary to an executable file named name in a
// directory of the test's own and returns its path, for a test that rewrites or
// replaces the file, which no other test may see.
func ownAdapterCopy(t *testing.T, name string) string {
	t.Helper()
	return copyTestBinary(t, t.TempDir(), name)
}

// copyTestBinary copies the test binary to an executable file named name in the
// directory dir and returns its path.
func copyTestBinary(t *testing.T, dir, name string) string {
	t.Helper()
	path, err := writeTestBinary(dir, name)
	if err != nil {
		t.Fatal(err)
	}
	return path
}

// writeTestBinary is copyTestBinary that returns its error.
func writeTestBinary(dir, name string) (string, error) {
	src, err := os.ReadFile("/proc/self/exe")
	if err != nil {
		return "", err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return "", err
	}
	defer func() { _ = root.Close() }()
	if err := root.WriteFile(name, src, 0o700); err != nil {
		return "", err
	}
	return filepath.Join(dir, name), nil
}

// startedPath returns the path that the fake adapter says it was started
// as, from the log.
func startedPath(t *testing.T, log string) string {
	t.Helper()
	for line := range strings.SplitSeq(log, "\n") {
		if p, ok := strings.CutPrefix(line, fakeAdapterPrefix+"started as "); ok {
			return p
		}
	}
	t.Fatalf("the log does not say which adapter started; it is\n%s", log)
	return ""
}

// TestTheModelRolePicksTheAdapter: two model roles on two adapters; an
// agent run starts the adapter of its model role, and the runner opens it
// with the gateway for that adapter (decision 0245). The adapter is started as
// its configured path, though the runner starts a copy of it.
//
// Verifies: CST-001
func TestTheModelRolePicksTheAdapter(t *testing.T) {
	t.Parallel()
	second := copyAdapter(t, "second-adapter")
	for _, tc := range []struct{ role, adapter, path string }{
		{"frontier", fakeAdapterName, "/proc/self/exe"},
		{"review", "second", second},
	} {
		t.Run(tc.role, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t, "success")
			f.cfg.Adapters["second"] = Adapter{Path: second, SHA256: fakeAdapterHash(t)}
			f.cfg.Roles["review"] = "second"
			f.service.claim.Invocation.ModelRole = tc.role
			f.checkPicked(t, tc.role, tc.adapter, tc.path)
		})
	}
}

// checkPicked runs the fixture's invocation, which has the model role
// role, and checks that the runner started the adapter named adapter at
// path and opened the gateway for it.
func (f *fixture) checkPicked(t *testing.T, role, adapter, path string) {
	t.Helper()
	report := f.runOne(t)
	log := f.service.log()
	if report.GetOutcome() != eventsv1alpha1.InvocationFinished_OUTCOME_SUCCEEDED {
		t.Fatalf("the outcome is %v, want succeeded; the log is\n%s", report.GetOutcome(), log)
	}
	if got := startedPath(t, log); got != path {
		t.Errorf("the runner started %s, want %s", got, path)
	}
	if !strings.Contains(log, runnerPrefix+"the adapter "+adapter+" (") {
		t.Errorf("the log does not name the adapter %s; it is\n%s", adapter, log)
	}
	if got := f.gateway.adapters(); !slices.Equal(got, []string{adapter}) {
		t.Errorf("the runner opened the gateway for the adapters %q, want %s", got, adapter)
	}
	if inv := sentInvocation(t, log); inv.GetModelRole() != role {
		t.Errorf("the harness invocation has the model role %q, want %s", inv.GetModelRole(), role)
	}
}

// TestTheCredentialModeIsPerAdapter: an agent run whose adapter is in the
// API key mode goes through the gateway, and one whose adapter is in the
// sign-in mode has no gateway but its role's models, beside it in the same
// configuration (decisions 0240 and 0254).
func TestTheCredentialModeIsPerAdapter(t *testing.T) {
	t.Parallel()
	second := copyAdapter(t, "second-adapter")
	for _, tc := range []struct {
		role   string
		signIn bool
	}{{"frontier", false}, {"review", true}} {
		t.Run(tc.role, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t, "success")
			f.cfg.Adapters["second"] = Adapter{Path: second, SHA256: fakeAdapterHash(t), SignIn: true}
			f.cfg.Roles["review"] = "second"
			f.cfg.Price = testPrice
			f.cfg.Models = map[string]Models{"review": {Model: signInModel}}
			f.service.claim.Invocation.ModelRole = tc.role
			f.runOne(t)
			inv := sentInvocation(t, f.service.log())
			if (inv.Gateway == nil) != tc.signIn || (inv.GetModel() == signInModel) != tc.signIn {
				t.Errorf("the adapter got the gateway %v and the model %q; want the gateway only in the API key mode and the model only in the sign-in mode", inv.GetGateway(), inv.GetModel())
			}
			if opened, _ := f.gateway.state(); (len(opened) == 0) != tc.signIn {
				t.Errorf("the runner opened %q with the gateway", opened)
			}
		})
	}
}

// TestAModelRoleWithNoAdapterFailsTheInvocation: an agent run whose model
// role the runner has no adapter for fails before any adapter starts.
func TestAModelRoleWithNoAdapterFailsTheInvocation(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "success")
	f.service.claim.Invocation.ModelRole = "unknown"
	report := f.runOne(t)
	if report.GetOutcome() != eventsv1alpha1.InvocationFinished_OUTCOME_FAILED {
		t.Errorf("the outcome is %v, want failed", report.GetOutcome())
	}
	if log := f.service.log(); !strings.Contains(log, `model role "unknown"`) {
		t.Errorf("the log does not name the model role; it is\n%s", log)
	}
	f.checkNotStarted(t)
}

// TestAnAdapterWhoseHashDiffersIsRefused: before it starts an adapter, the
// runner checks the executable's SHA-256 and refuses one that does not
// match, with an error that names the adapter and both hashes; it opens no
// gateway and starts nothing (decision 0245).
//
// Verifies: CST-001
func TestAnAdapterWhoseHashDiffersIsRefused(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "success")
	pinned := strings.Repeat("0", 64)
	f.cfg.Adapters[fakeAdapterName] = Adapter{Path: "/proc/self/exe", SHA256: pinned}
	report := f.runOne(t)
	if report.GetOutcome() != eventsv1alpha1.InvocationFinished_OUTCOME_FAILED {
		t.Errorf("the outcome is %v, want failed", report.GetOutcome())
	}
	log := f.service.log()
	for _, want := range []string{"adapter " + fakeAdapterName, pinned, fakeAdapterHash(t)} {
		if !strings.Contains(log, want) {
			t.Errorf("the log does not hold %q; it is\n%s", want, log)
		}
	}
	f.checkNotStarted(t)
	if opened, _ := f.gateway.state(); len(opened) > 0 {
		t.Errorf("the runner opened %q with the gateway, want nothing", opened)
	}
}

// TestTheLogNamesTheAdapterAndItsHarnessVersion: the runner writes the
// adapter's name, path and SHA-256 to the log before it starts it, and the
// harness version that the adapter writes to its standard error is in the
// log (decision 0245).
func TestTheLogNamesTheAdapterAndItsHarnessVersion(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "success")
	f.runOne(t)
	log := f.service.log()
	want := runnerPrefix + "the adapter " + fakeAdapterName + " (/proc/self/exe, SHA-256 " + fakeAdapterHash(t) + ") runs the invocation plan-1/1"
	for _, w := range []string{want, fakeAdapterPrefix + fakeHarnessVersion} {
		if !strings.Contains(log, w) {
			t.Errorf("the log does not hold %q; it is\n%s", w, log)
		}
	}
}

// TestRemoteModeRefusesASignInAdapter: in remote mode the runner refuses a
// configuration with an adapter in the sign-in mode, before it claims
// anything (decision 0240).
func TestRemoteModeRefusesASignInAdapter(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "success")
	f.cfg.Adapters["mine"] = Adapter{Path: "/proc/self/exe", SHA256: fakeAdapterHash(t), SignIn: true}
	f.cfg.Remote = true
	ran, err := RunOne(t.Context(), f.cfg)
	if err == nil || !strings.Contains(err.Error(), `"mine"`) || !strings.Contains(err.Error(), "remote mode") {
		t.Errorf("RunOne = %v, %v; want an error that names the adapter mine and remote mode", ran, err)
	}
	if f.service.claim == nil {
		t.Error("the runner claimed the invocation, want no claim")
	}
	f.cfg.Adapters["mine"] = Adapter{Path: "/proc/self/exe", SHA256: fakeAdapterHash(t)}
	if ran, err := RunOne(t.Context(), f.cfg); err != nil || !ran {
		t.Errorf("RunOne with no adapter in the sign-in mode = %v, %v; want true, nil", ran, err)
	}
}
