// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Pumi Authors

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

	"getpumi.dev/pumi/internal/coordinator"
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
	release map[string]chan string
}

func newFake() *fake {
	return &fake{starts: make(chan start, 16), refuse: map[string]string{}, release: map[string]chan string{}}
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

func (f *fake) run(ctx context.Context, p coordinator.Project, env []string, ready func()) error {
	f.mu.Lock()
	refusal := f.refuse[p.Name]
	f.mu.Unlock()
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
	p, err := c.Add(t.Context(), name, clone, filepath.Join(clone, "pumi.txtpb"), env)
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
		if s.project.Clone != "/clones/alpha" || s.project.Config != "/clones/alpha/pumi.txtpb" {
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
	_, err := c.Add(t.Context(), "alpha", "/clones/other", "/clones/other/pumi.txtpb", nil)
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
	if _, err := os.Stat(filepath.Join(dir)); err != nil {
		t.Fatal(err)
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
	f.mu.Lock()
	delete(f.refuse, "bad")
	f.mu.Unlock()
	if again := add(t, c, "bad", "/clones/bad", nil); !again.Running || again.Reason != "" {
		t.Errorf("adding the fixed project returned %+v, want it running", again)
	}
}
