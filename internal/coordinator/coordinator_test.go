// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package coordinator_test

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"form31.dev/form31/internal/coordinator"
)

// wait is how long a test waits for something that its own fake start function
// does, so that a defect fails the test instead of hanging it. The product waits
// on no timeout.
const wait = 10 * time.Second

// start is a project that the test's start function was asked to run.
type start struct {
	project coordinator.Project
	env     []string
	// stopped is closed when the project's context is done.
	stopped <-chan struct{}
}

// fake is the test's start function. Each run of a project is sent on starts;
// it calls ready, then blocks until the project's context is done or release
// has a value for the project, and returns the error that fail gives it.
type fake struct {
	starts chan start

	mu      sync.Mutex
	refuse  map[string]string
	busy    map[string]bool
	release map[string]chan string
}

func newFake() *fake {
	return &fake{starts: make(chan start, 16), refuse: map[string]string{}, busy: map[string]bool{}, release: map[string]chan string{}}
}

// releaseOf returns the channel on which the test lets the run of name end with
// an error.
func (f *fake) releaseOf(name string) chan string {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.release[name] == nil {
		f.release[name] = make(chan string, 1)
	}
	return f.release[name]
}

// setRefusal makes each later start of name fail with refusal, or work when it is
// empty.
func (f *fake) setRefusal(name, refusal string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.refuse[name] = refusal
}

// setBusy makes each later start of name fail for now, or work again.
func (f *fake) setBusy(name string, busy bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.busy[name] = busy
}

func (f *fake) run(ctx context.Context, p coordinator.Project, env []string, ready func()) error {
	f.mu.Lock()
	refusal, busy := f.refuse[p.Name], f.busy[p.Name]
	f.mu.Unlock()
	if busy {
		return coordinator.Busy(errors.New("the log is held"))
	}
	if refusal != "" {
		return errors.New(refusal)
	}
	f.starts <- start{project: p, env: env, stopped: ctx.Done()}
	ready()
	select {
	case <-ctx.Done():
		return nil
	case reason := <-f.releaseOf(p.Name):
		return errors.New(reason)
	}
}

// next returns the next project that the start function was asked to run.
func (f *fake) next(t *testing.T) start {
	t.Helper()
	select {
	case s := <-f.starts:
		return s
	case <-time.After(wait):
		t.Fatal("no project was started")
		return start{}
	}
}

// receive returns the next value of c, and fails the test when none comes.
func receive[T any](t *testing.T, c <-chan T) T {
	t.Helper()
	select {
	case v := <-c:
		return v
	case <-time.After(wait):
		t.Fatal("nothing came on the channel")
		panic("unreachable")
	}
}

// running runs c until the test ends or stop is called, and returns stop, which
// waits for Run to return.
func running(t *testing.T, c *coordinator.Coordinator) (stop func()) {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- c.Run(ctx) }()
	select {
	case <-c.Started():
	case <-time.After(wait):
		t.Fatal("Run did not start")
	}
	var once sync.Once
	stop = func() {
		once.Do(func() {
			cancel()
			select {
			case err := <-done:
				if err != nil {
					t.Errorf("Run returned %v after it was stopped, want nil", err)
				}
			case <-time.After(wait):
				t.Error("Run did not return after it was stopped")
			}
		})
	}
	t.Cleanup(stop)
	return stop
}

// add adds the project name of the clone to c and returns what Add returned.
func add(t *testing.T, c *coordinator.Coordinator, name, clone string, env map[string]string) coordinator.Project {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), wait)
	defer cancel()
	p, err := c.Add(ctx, name, clone, filepath.Join(clone, "form31.txtpb"), env)
	if err != nil {
		t.Fatalf("Add(%s): %v", name, err)
	}
	return p
}

// startedNames returns the sorted names of projects that were started.
func startedNames(starts ...start) []string {
	var names []string
	for _, s := range starts {
		names = append(names, s.project.Name)
	}
	slices.Sort(names)
	return names
}

// Verifies: SVC-001
func TestTheProjectsAreKept(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	first := newFake()
	c := coordinator.New(dir, first.run)
	stop := running(t, c)
	add(t, c, "alpha", "/clones/alpha", map[string]string{"TOKEN": "a-secret", "PATH": "/tools"})
	add(t, c, "beta", "/clones/beta", nil)
	first.next(t)
	first.next(t)
	stop()

	second := newFake()
	again := coordinator.New(dir, second.run)
	running(t, again)
	started := []start{second.next(t), second.next(t)}
	if got := startedNames(started...); !slices.Equal(got, []string{"alpha", "beta"}) {
		t.Fatalf("a new coordinator on the directory started %q, want alpha and beta with no project added", got)
	}
	for _, s := range started {
		if s.project.Name != "alpha" {
			continue
		}
		if s.project.Clone != "/clones/alpha" || s.project.Config != "/clones/alpha/form31.txtpb" {
			t.Errorf("alpha started with %+v, want its clone and configuration file", s.project)
		}
		if !slices.Contains(s.env, "TOKEN=a-secret") || !slices.Contains(s.env, "PATH=/tools") {
			t.Errorf("alpha started with the environment %d entries long, want its TOKEN and PATH", len(s.env))
		}
	}
	if got := again.List(); len(got) != 2 || !got[0].Running || !got[1].Running {
		t.Errorf("the list is %+v, want two projects that run", got)
	}
}

// A project directory that Form 31 was stopped in the middle of writing, or that
// cannot be read, keeps no other project from running.
//
// Verifies: SVC-001
// Verifies: SVC-005
func TestAProjectThatCannotBeReadLeavesTheOthers(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	first := newFake()
	c := coordinator.New(dir, first.run)
	stop := running(t, c)
	for _, name := range []string{"good", "broken", "half"} {
		add(t, c, name, "/clones/"+name, nil)
		first.next(t)
	}
	stop()
	if err := os.WriteFile(filepath.Join(dir, "projects", "broken", "project.json"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	// keep writes the record last, so a stop before it leaves a directory
	// without one: a project that was never added.
	if err := os.Remove(filepath.Join(dir, "projects", "half", "project.json")); err != nil {
		t.Fatal(err)
	}

	second := newFake()
	reported := make(chan string, 1)
	again := coordinator.New(dir, second.run, coordinator.WithReport(func(name string, err error) { reported <- name + ": " + err.Error() }))
	running(t, again)
	if got := second.next(t).project.Name; got != "good" {
		t.Errorf("the new coordinator started %q, want good", got)
	}
	listed := waitEnded(t, again, "broken", "the record of the project broken")
	if _, found := listed["half"]; found || len(listed) != 2 {
		t.Errorf("the list is %+v, want good and broken", listed)
	}
	if got := receive(t, reported); !strings.HasPrefix(got, "broken: the record of the project broken") {
		t.Errorf("the coordinator reported %q, want why the project broken does not run", got)
	}
	if p := add(t, again, "broken", "/clones/broken", nil); !p.Running {
		t.Errorf("adding the broken project again returned %+v, want it running", p)
	}
}

// Verifies: SVC-003
func TestAddingAgainReplacesTheProject(t *testing.T) {
	t.Parallel()
	f := newFake()
	c := coordinator.New(t.TempDir(), f.run)
	running(t, c)
	add(t, c, "alpha", "/clones/alpha", map[string]string{"TOKEN": "one"})
	old := f.next(t)
	add(t, c, "alpha", "/clones/alpha", map[string]string{"TOKEN": "two"})
	select {
	case <-old.stopped:
	case <-time.After(wait):
		t.Fatal("adding the clone again did not stop its first run")
	}
	renewed := f.next(t)
	if !slices.Contains(renewed.env, "TOKEN=two") || slices.Contains(renewed.env, "TOKEN=one") {
		t.Errorf("the project started again with another environment than the new one")
	}
	if got := c.List(); len(got) != 1 || got[0].Name != "alpha" || !got[0].Running {
		t.Errorf("the list is %+v, want alpha once, running", got)
	}
	_, err := c.Add(t.Context(), "alpha", "/clones/other", "/clones/other/form31.txtpb", nil)
	if err == nil || !strings.Contains(err.Error(), "alpha") || !strings.Contains(err.Error(), "/clones/alpha") {
		t.Errorf("adding another clone under the name returned %v, want an error naming the project and its clone", err)
	}
	if got := c.List(); len(got) != 1 || got[0].Clone != "/clones/alpha" {
		t.Errorf("the list after the refusal is %+v, want it unchanged", got)
	}
}

// Verifies: SVC-004
func TestTheEnvironmentIsOnlyThePersons(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	f := newFake()
	c := coordinator.New(dir, f.run)
	running(t, c)
	add(t, c, "alpha", "/clones/alpha", map[string]string{"TOKEN": "a-secret"})
	found := false
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || path == dir {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		switch {
		case d.IsDir() && info.Mode().Perm() != 0o700:
			t.Errorf("the directory %s has the mode %v, want 0700", path, info.Mode().Perm())
		case d.Name() == "environment":
			found = true
			if info.Mode().Perm() != 0o600 {
				t.Errorf("the environment file has the mode %v, want 0600", info.Mode().Perm())
			}
		case !d.IsDir() && info.Mode().Perm()&0o077 != 0:
			t.Errorf("the file %s has the mode %v, which another user may read", path, info.Mode().Perm())
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if !found {
		t.Error("the project has no environment file")
	}
}

// waitEnded waits until the list shows the project name as not running with a
// reason that holds reason, and returns the list by name.
func waitEnded(t *testing.T, c *coordinator.Coordinator, name, reason string) map[string]coordinator.Project {
	t.Helper()
	deadline := time.Now().Add(wait)
	for {
		listed := map[string]coordinator.Project{}
		for _, p := range c.List() {
			listed[p.Name] = p
		}
		if p := listed[name]; !p.Running && strings.Contains(p.Reason, reason) {
			return listed
		}
		if time.Now().After(deadline) {
			t.Fatalf("the project %s is still listed as %+v", name, listed[name])
		}
		time.Sleep(time.Millisecond)
	}
}

// Verifies: SVC-005
func TestAProjectThatCannotStartLeavesTheOthers(t *testing.T) {
	t.Parallel()
	f := newFake()
	f.refuse["bad"] = "the configuration names a model role that it neither lists nor defaults"
	c := coordinator.New(t.TempDir(), f.run)
	running(t, c)
	add(t, c, "good", "/clones/good", nil)
	f.next(t)
	add(t, c, "late", "/clones/late", nil)
	f.next(t)
	bad := add(t, c, "bad", "/clones/bad", nil)
	if bad.Running || !strings.Contains(bad.Reason, "model role") {
		t.Errorf("Add of the refused project returned %+v, want it not running with the refusal", bad)
	}
	// A run that ends with an error later leaves the others too.
	f.releaseOf("late") <- "the adapter exited with status 2"
	listed := waitEnded(t, c, "late", "status 2")
	if !listed["good"].Running {
		t.Errorf("the other project does not run: %+v", listed["good"])
	}
	if listed["bad"].Running || !strings.Contains(listed["bad"].Reason, "model role") {
		t.Errorf("the refused project is %+v, want it not running with the refusal", listed["bad"])
	}
	// Adding the refused project again tries it again.
	f.setRefusal("bad", "")
	if again := add(t, c, "bad", "/clones/bad", nil); !again.Running || again.Reason != "" {
		t.Errorf("adding the fixed project returned %+v, want it running", again)
	}
}

// testClock is the coordinator's clock of a test: it stands still until the test
// moves it, and each wait asked of it is sent on waits and ends when the test
// fires it.
type testClock struct {
	waits chan testWait

	mu  sync.Mutex
	now time.Time
}

// testWait is a wait asked of a testClock.
type testWait struct {
	d    time.Duration
	fire chan time.Time
}

func newTestClock() *testClock {
	return &testClock{waits: make(chan testWait, 16), now: time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)}
}

func (c *testClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *testClock) After(d time.Duration) <-chan time.Time {
	w := testWait{d: d, fire: make(chan time.Time, 1)}
	c.waits <- w
	return w.fire
}

// move moves the clock on by d.
func (c *testClock) move(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

// next returns the next wait asked of the clock.
func (c *testClock) next(t *testing.T) testWait {
	t.Helper()
	select {
	case w := <-c.waits:
		return w
	case <-time.After(wait):
		t.Fatal("no wait was asked of the clock")
		return testWait{}
	}
}

// none fails the test when a wait was asked of the clock.
func (c *testClock) none(t *testing.T) {
	t.Helper()
	select {
	case w := <-c.waits:
		t.Errorf("a wait of %v was asked of the clock, want none", w.d)
	default:
	}
}

// stopWithError ends the run of the project late of c with an error, and fails
// the test unless the list then shows the error and the time of the next try and
// the project good runs on. It returns the wait asked of clock.
func stopWithError(t *testing.T, c *coordinator.Coordinator, f *fake, clock *testClock) testWait {
	t.Helper()
	f.releaseOf("late") <- "the adapter exited with status 2"
	w := clock.next(t)
	listed := waitEnded(t, c, "late", "status 2")
	if at := clock.Now().Add(w.d); !listed["late"].RetryAt.Equal(at) {
		t.Errorf("the list says that the project is tried again at %v, want %v", listed["late"].RetryAt, at)
	}
	if !listed["good"].Running {
		t.Errorf("the other project does not run: %+v", listed["good"])
	}
	return w
}

// Verifies: SVC-005
func TestAStoppedProjectIsStartedAgain(t *testing.T) {
	t.Parallel()
	f, clock := newFake(), newTestClock()
	c := coordinator.New(t.TempDir(), f.run, coordinator.WithClock(clock))
	running(t, c)
	add(t, c, "good", "/clones/good", nil)
	f.next(t)
	add(t, c, "late", "/clones/late", map[string]string{"TOKEN": "a-secret"})
	f.next(t)

	for _, want := range []time.Duration{5, 10, 20, 40, 80, 160, 300, 300} {
		w := stopWithError(t, c, f, clock)
		if w.d != want*time.Second {
			t.Fatalf("the wait is %v, want %v", w.d, want*time.Second)
		}
		w.fire <- clock.Now()
		if s := f.next(t); s.project.Name != "late" || !slices.Contains(s.env, "TOKEN=a-secret") {
			t.Fatalf("the wait started %+v, want the stopped project with its environment", s.project)
		}
		if p := waitRunning(t, c, "late"); p.Reason != "" || !p.RetryAt.IsZero() {
			t.Errorf("the project that runs again is listed as %+v, want no reason and no time", p)
		}
	}

	// A run just short of 10 minutes keeps the longest wait, and one of 10
	// minutes starts the waits again.
	for _, run := range []struct{ lasts, wait time.Duration }{
		{10*time.Minute - time.Second, 5 * time.Minute}, {10 * time.Minute, 5 * time.Second}, {0, 10 * time.Second},
	} {
		clock.move(run.lasts)
		w := stopWithError(t, c, f, clock)
		if w.d != run.wait {
			t.Errorf("the wait after a run of %v is %v, want %v", run.lasts, w.d, run.wait)
		}
		w.fire <- clock.Now()
		f.next(t)
		waitRunning(t, c, "late")
	}
}

// waitRunning waits until the list shows the project name as running, and
// returns it.
func waitRunning(t *testing.T, c *coordinator.Coordinator, name string) coordinator.Project {
	t.Helper()
	deadline := time.Now().Add(wait)
	for {
		for _, p := range c.List() {
			if p.Name == name && p.Running {
				return p
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("the project %s does not run: %+v", name, c.List())
		}
		time.Sleep(time.Millisecond)
	}
}

// Verifies: SVC-005
func TestARefusedProjectIsNotTriedAgain(t *testing.T) {
	t.Parallel()
	f, clock := newFake(), newTestClock()
	f.refuse["bad"] = "the configuration names a model role that it neither lists nor defaults"
	dir := t.TempDir()
	c := coordinator.New(dir, f.run, coordinator.WithClock(clock))
	stop := running(t, c)
	if p := add(t, c, "bad", "/clones/bad", nil); p.Running || !p.RetryAt.IsZero() {
		t.Errorf("Add of the refused project returned %+v, want it not running with no time", p)
	}

	// A project that ran and is refused when it is tried again waits for the
	// person too.
	add(t, c, "late", "/clones/late", nil)
	f.next(t)
	f.releaseOf("late") <- "the adapter exited with status 2"
	w := clock.next(t)
	f.setRefusal("late", "the configuration does not parse")
	w.fire <- clock.Now()
	if p := waitEnded(t, c, "late", "does not parse")["late"]; !p.RetryAt.IsZero() {
		t.Errorf("the refused project is %+v, want no time when it is tried again", p)
	}

	// A new Run tries each again. Once the first one returned, no project asks for
	// a wait any more.
	stop()
	clock.none(t)
	f.setRefusal("bad", "")
	f.setRefusal("late", "")
	running(t, coordinator.New(dir, f.run, coordinator.WithClock(clock)))
	if got := startedNames(f.next(t), f.next(t)); !slices.Equal(got, []string{"bad", "late"}) {
		t.Errorf("a new Run started %q, want bad and late", got)
	}
}

// Verifies: SVC-005
func TestAProjectThatEndsWithNoErrorIsNotTriedAgain(t *testing.T) {
	t.Parallel()
	clock := newTestClock()
	c := coordinator.New(t.TempDir(), func(_ context.Context, _ coordinator.Project, _ []string, ready func()) error {
		ready()
		return nil
	}, coordinator.WithClock(clock))
	stop := running(t, c)
	add(t, c, "done", "/clones/done", nil)
	if p := waitEnded(t, c, "done", "the project's run ended")["done"]; !p.RetryAt.IsZero() {
		t.Errorf("the project is %+v, want no time when it is tried again", p)
	}
	stop()
	clock.none(t)
}

// Verifies: SVC-003
// Verifies: SVC-005
func TestAddingAgainEndsTheWait(t *testing.T) {
	t.Parallel()
	f, clock := newFake(), newTestClock()
	c := coordinator.New(t.TempDir(), f.run, coordinator.WithClock(clock))
	stop := running(t, c)
	add(t, c, "late", "/clones/late", nil)
	f.next(t)
	for _, want := range []time.Duration{5 * time.Second, 10 * time.Second} {
		f.releaseOf("late") <- "the adapter exited with status 2"
		w := clock.next(t)
		if w.d != want {
			t.Errorf("the wait is %v, want %v", w.d, want)
		}
		if want == 5*time.Second {
			w.fire <- clock.Now()
			f.next(t)
		}
	}
	// The project waits for 10 seconds: adding it again starts it at once.
	if p := add(t, c, "late", "/clones/late", nil); !p.Running || !p.RetryAt.IsZero() {
		t.Errorf("adding the waiting project again returned %+v, want it running", p)
	}
	f.next(t)
	f.releaseOf("late") <- "the adapter exited with status 2"
	if w := clock.next(t); w.d != 5*time.Second {
		t.Errorf("the wait after the project was added again is %v, want 5s", w.d)
	}
	// Run returns although the project waits: stop fails the test otherwise.
	stop()
}

// A start that fails only for now, because another process holds the clone's log,
// is tried again, also when it is the first one.
//
// Verifies: SVC-005
func TestAProjectWhoseLogIsHeldIsTriedAgain(t *testing.T) {
	t.Parallel()
	f, clock := newFake(), newTestClock()
	c := coordinator.New(t.TempDir(), f.run, coordinator.WithClock(clock))
	running(t, c)
	f.setBusy("held", true)
	if p := add(t, c, "held", "/clones/held", nil); p.Running || !strings.Contains(p.Reason, "the log is held") {
		t.Errorf("Add of the held project returned %+v, want it not running because its log is held", p)
	}
	w := clock.next(t)
	if p := waitEnded(t, c, "held", "the log is held")["held"]; w.d != 5*time.Second || !p.RetryAt.Equal(clock.Now().Add(w.d)) {
		t.Errorf("the held project is %+v after a wait of %v, want it tried again after 5s", p, w.d)
	}
	f.setBusy("held", false)
	w.fire <- clock.Now()
	f.next(t)
	waitRunning(t, c, "held")
}

// Verifies: SVC-003
func TestAProjectIsKeptUnderTheRightName(t *testing.T) {
	t.Parallel()
	f := newFake()
	dir := t.TempDir()
	c := coordinator.New(dir, f.run)
	running(t, c)
	if p := add(t, c, "", "/clones/alpha", nil); p.Name != "alpha" {
		t.Errorf("a clone added with no name is the project %q, want its directory name", p.Name)
	}
	add(t, c, "named", "/clones/beta", nil)
	if p := add(t, c, "", "/clones/beta", nil); p.Name != "named" {
		t.Errorf("a clone added again with no name is the project %q, want the name that it is kept under", p.Name)
	}
	for _, tc := range []struct{ name, clone, config, want string }{
		{"other", "/clones/beta", "/c", "is kept as the project named"},
		{"../outside", "/clones/x", "/c", "is no name for a project"},
		{"", "/", "/c", "is no name for a project"},
		{"x", "clones/x", "/c", "absolute paths"},
		{"x", "/clones/x", "", "absolute paths"},
	} {
		if _, err := c.Add(t.Context(), tc.name, tc.clone, tc.config, nil); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("Add(%q, %q, %q) = %v, want an error with %q", tc.name, tc.clone, tc.config, err, tc.want)
		}
	}
	if got := c.List(); len(got) != 2 {
		t.Errorf("the list is %+v, want the two projects", got)
	}
}

// Verifies: SVC-003
// Verifies: SVC-005
func TestAProjectWhoseFilesCannotBeWrittenRunsOn(t *testing.T) {
	t.Parallel()
	f := newFake()
	dir := t.TempDir()
	c := coordinator.New(dir, f.run)
	running(t, c)
	add(t, c, "alpha", "/clones/alpha", nil)
	old := f.next(t)
	// A directory with something in it in the place of the file that is written first.
	if err := os.MkdirAll(filepath.Join(dir, "projects", "alpha", "environment.tmp", "full"), 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Add(t.Context(), "alpha", "/clones/alpha", "/clones/alpha/new.txtpb", nil); err == nil {
		t.Fatal("Add succeeded although the project's files cannot be written")
	}
	select {
	case <-old.stopped:
		t.Error("the project that could not be replaced was stopped")
	default:
	}
	if got := c.List(); len(got) != 1 || !got[0].Running || got[0].Config != "/clones/alpha/form31.txtpb" {
		t.Errorf("the list is %+v, want the old project running", got)
	}
}

// A project whose environment cannot be read keeps its name and its clone.
//
// Verifies: SVC-003
// Verifies: SVC-005
func TestAProjectThatCannotBeReadKeepsItsName(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	first := newFake()
	c := coordinator.New(dir, first.run)
	stop := running(t, c)
	add(t, c, "alpha", "/clones/alpha", nil)
	stop()
	if err := os.WriteFile(filepath.Join(dir, "projects", "alpha", "environment"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	c = coordinator.New(dir, newFake().run)
	running(t, c)
	if p := waitEnded(t, c, "alpha", "the environment of the project alpha")["alpha"]; p.Clone != "/clones/alpha" {
		t.Errorf("the project is %+v, want its clone", p)
	}
	if _, err := c.Add(t.Context(), "alpha", "/clones/other", "/c", nil); err == nil || !strings.Contains(err.Error(), "/clones/alpha") {
		t.Errorf("adding another clone under the name returned %v, want an error naming the project's clone", err)
	}
}

// An Add that waits for the old run to end while the service stops starts
// nothing.
//
// Verifies: SVC-001
func TestAnAddDuringTheStopStartsNothing(t *testing.T) {
	t.Parallel()
	release := make(chan struct{})
	stopping := make(chan struct{}, 2)
	starts := make(chan struct{}, 2)
	c := coordinator.New(t.TempDir(), func(ctx context.Context, _ coordinator.Project, _ []string, ready func()) error {
		starts <- struct{}{}
		ready()
		<-ctx.Done()
		stopping <- struct{}{}
		<-release
		return nil
	})
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- c.Run(ctx) }()
	<-c.Started()
	add(t, c, "alpha", "/clones/alpha", nil)
	receive(t, starts)
	added := make(chan error, 1)
	go func() {
		_, err := c.Add(t.Context(), "alpha", "/clones/alpha", "/clones/alpha/form31.txtpb", nil)
		added <- err
	}()
	// The Add has stopped the old run and waits for it.
	receive(t, stopping)
	cancel()
	close(release)
	if err := receive(t, added); err == nil || !strings.Contains(err.Error(), "stopping") {
		t.Errorf("the Add during the stop returned %v, want that the service is stopping", err)
	}
	if err := receive(t, done); err != nil {
		t.Errorf("Run returned %v, want nil", err)
	}
	if len(starts) != 0 {
		t.Error("the project was started while the service stopped")
	}
}
