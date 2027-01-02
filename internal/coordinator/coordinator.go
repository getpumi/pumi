// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

// Package coordinator keeps the projects that the Form 31 service runs and starts
// each one in its own goroutine, as f31 run runs a clone (requirement SVC-001,
// decision 0706). A project is a clone, its configuration file and its
// environment, which the service keeps in its data directory: one directory per
// project, holding its record and its environment file, which only the person
// may read (requirement SVC-004, decision 0762).
//
// The coordinator holds no workflow logic and imports no component and no
// third-party module. The function that runs one project, which cmd/f31 gives
// it, is the only part that knows what running a clone is, and the router
// reaches the coordinator only through an interface that the router declares
// (requirement SVC-002).
package coordinator

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

// Project is a project that the coordinator keeps, with whether it runs and,
// when it does not, why (requirement SVC-005).
type Project struct {
	// Name is the project's name, unique among the projects.
	Name string
	// Clone is the clone's directory.
	Clone string
	// Config is the configuration file's path.
	Config string
	// Running is whether the project's run goes on.
	Running bool
	// Reason is why the project does not run, or empty while it runs, starts for
	// the first time or stops. A further try keeps the reason until the project
	// runs.
	Reason string
	// RetryAt is when the coordinator tries a project that stopped with an error
	// again, or zero when it does not try it by itself.
	RetryAt time.Time
}

// Start runs the project p until ctx is done, with env as the variables that
// the person gave it, KEY=VALUE, and returns nil then. It calls ready once the
// project runs, and returns an error at once, without calling ready, when it
// cannot start; an error that it returns later says why the run ended, and the
// coordinator runs the project again after a wait. An error of Busy says that the
// project cannot start only for now.
type Start func(ctx context.Context, p Project, env []string, ready func()) error

// busy is an error that another process causes and that passes.
type busy struct{ error }

// Busy returns err as the error of a start that failed only for now, because
// another process holds the clone's log, so that the coordinator tries the
// project again as after a run that ended with an error.
func Busy(err error) error { return busy{err} }

// The waits before the coordinator runs a project again that stopped with an
// error: the first one, the longest one, and how long a run goes on for the
// waits to start from the first one again (requirement SVC-005).
const (
	firstWait   = 5 * time.Second
	longestWait = 5 * time.Minute
	steadyRun   = 10 * time.Minute
)

// Clock is the time that the coordinator waits by.
type Clock interface {
	// Now returns the time now.
	Now() time.Time
	// After returns a channel that gets the time once d has passed.
	After(d time.Duration) <-chan time.Time
}

// realClock is the computer's own clock.
type realClock struct{}

func (realClock) Now() time.Time                         { return time.Now() }
func (realClock) After(d time.Duration) <-chan time.Time { return time.After(d) }

// Option changes a new coordinator.
type Option func(*Coordinator)

// WithClock makes the coordinator wait by clock in place of the computer's own
// clock.
func WithClock(clock Clock) Option {
	return func(c *Coordinator) { c.clock = clock }
}

// WithReport makes the coordinator call report each time that the project name
// does not start or stops running because of err, also one that cannot be read.
func WithReport(report func(name string, err error)) Option {
	return func(c *Coordinator) { c.report = report }
}

// namePattern is what a project's name may be, because the name is also the
// name of the project's directory.
var namePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

// entry is a project that the coordinator keeps, whether it runs or not.
type entry struct {
	rec record
	env []string
	// unreadable is why the project's directory cannot be read, or nil.
	unreadable error
	cancel     context.CancelFunc
	// done is closed when the coordinator neither runs the project nor tries it
	// again, and tried once the project runs or its first start failed.
	done, tried chan struct{}
	triedOnce   sync.Once
	running     bool
	reason      string
	retryAt     time.Time
}

// Coordinator keeps the projects of one data directory.
type Coordinator struct {
	dir   string
	start Start
	clock Clock
	// report is called with why a project does not run.
	report func(name string, err error)

	// addMu serializes Add, so that a project is stopped and started again
	// without another Add between.
	addMu sync.Mutex

	// mu guards spawn, projects and the fields of each entry that its goroutine
	// sets.
	mu sync.Mutex
	// spawn starts an entry in the context of Run. It is nil while Run does not
	// run or stops, so that nothing starts after Run began to wait for the rest.
	spawn    func(*entry) error
	projects map[string]*entry
	wg       sync.WaitGroup

	// started is closed once Run has started the kept projects.
	started     chan struct{}
	startedOnce sync.Once
}

// New returns the coordinator of the projects in the data directory dir, which
// start runs, changed by opts. It runs nothing until Run.
func New(dir string, start Start, opts ...Option) *Coordinator {
	c := &Coordinator{dir: dir, start: start, clock: realClock{}, report: func(string, error) {}, projects: map[string]*entry{}, started: make(chan struct{})}
	for _, opt := range opts {
		opt(c)
	}
	return c
}

// Started returns a channel that is closed once Run has started every project
// that the data directory keeps, from when Add works.
func (c *Coordinator) Started() <-chan struct{} {
	return c.started
}

// Run starts every project that the data directory keeps, each in its own
// goroutine and context, and returns nil once ctx is done and every project's
// run has ended (requirement SVC-001). A project that cannot start leaves the
// others (requirement SVC-005).
func (c *Coordinator) Run(ctx context.Context) error {
	kept, err := c.load()
	if err != nil {
		return err
	}
	c.mu.Lock()
	if c.spawn != nil {
		c.mu.Unlock()
		return errors.New("the coordinator already runs")
	}
	c.spawn = func(r *entry) error {
		if ctx.Err() != nil {
			return errNotRunning
		}
		c.launch(ctx, r)
		return nil
	}
	for _, r := range kept {
		c.launch(ctx, r)
	}
	c.mu.Unlock()
	c.startedOnce.Do(func() { close(c.started) })

	<-ctx.Done()
	c.mu.Lock()
	c.spawn = nil
	for _, r := range c.projects {
		r.cancel()
	}
	c.mu.Unlock()
	c.wg.Wait()
	return nil
}

// launch starts r in its own goroutine, with a context that ends with base, the
// coordinator's own. The caller holds mu.
func (c *Coordinator) launch(base context.Context, r *entry) {
	var ctx context.Context
	ctx, r.cancel = context.WithCancel(base)
	r.done, r.tried = make(chan struct{}), make(chan struct{})
	c.projects[r.rec.Name] = r
	c.wg.Add(1)
	go func() {
		defer c.wg.Done()
		defer close(r.done)
		c.keepRunning(ctx, r)
	}()
}

// keepRunning runs the project of r, and runs it again after each run that ended
// with an error once it ran, and after a start that failed only for now: after
// firstWait, then twice as long each time up to longestWait, and after firstWait
// again once a run went on for steadyRun. It returns when ctx is done, when the project cannot start, which the person has
// to put right, and when a run ends with no error (requirement SVC-005, decision
// 0766).
func (c *Coordinator) keepRunning(ctx context.Context, r *entry) {
	for next := firstWait; ; next = min(2*next, longestWait) {
		lasted, again := c.runOnce(ctx, r)
		if !again {
			return
		}
		if lasted >= steadyRun {
			next = firstWait
		}
		c.mu.Lock()
		r.retryAt = c.clock.Now().Add(next)
		c.mu.Unlock()
		select {
		case <-c.clock.After(next):
		case <-ctx.Done():
			return
		}
	}
}

// runOnce runs the project of r once, and keeps why it does not run any more. It
// returns how long the project ran and whether the coordinator tries it again:
// when it ended with an error, after it ran or for now, while ctx goes on.
func (c *Coordinator) runOnce(ctx context.Context, r *entry) (lasted time.Duration, again bool) {
	var since time.Time
	ready := func() {
		c.mu.Lock()
		defer c.mu.Unlock()
		if r.running {
			return
		}
		r.running, r.reason, since = true, "", c.clock.Now()
		r.triedOnce.Do(func() { close(r.tried) })
	}
	c.mu.Lock()
	r.retryAt = time.Time{}
	c.mu.Unlock()
	err := r.unreadable
	if err == nil {
		err = c.start(ctx, Project{Name: r.rec.Name, Clone: r.rec.Clone, Config: r.rec.Config}, r.env, ready)
	}
	if err != nil && ctx.Err() == nil {
		c.report(r.rec.Name, err)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	ran := r.running
	r.running = false
	if ran {
		lasted = c.clock.Now().Sub(since)
	}
	switch {
	case err != nil:
		r.reason = err.Error()
	case ctx.Err() == nil:
		r.reason = "the project's run ended"
	}
	r.triedOnce.Do(func() { close(r.tried) })
	var forNow busy
	return lasted, err != nil && (ran || errors.As(err, &forNow)) && ctx.Err() == nil
}

// Add keeps the clone, with its configuration file and environment, under name,
// and starts it, and returns the project once it runs or its start failed
// (requirement SVC-003). An empty name stands for the name that the clone is kept
// under, or for the clone's directory name. The same clone added again replaces
// its file and environment, and stops and starts its run again; another clone
// under a name in use is refused, naming the project that holds the name. A
// project that cannot start is kept, and Add returns it with its reason. The
// coordinator must be running.
func (c *Coordinator) Add(ctx context.Context, name, clone, config string, environment map[string]string) (Project, error) {
	c.addMu.Lock()
	defer c.addMu.Unlock()
	if !filepath.IsAbs(clone) || !filepath.IsAbs(config) {
		return Project{}, fmt.Errorf("a project needs the absolute paths of its clone and its configuration file, not %q and %q", clone, config)
	}
	name, old, err := c.admit(name, clone)
	if err != nil {
		return Project{}, err
	}
	r := &entry{rec: record{Name: name, Clone: clone, Config: config}, env: environ(environment)}
	// The files first: when they cannot be written, the old run goes on.
	if err := c.keep(r, environment); err != nil {
		return Project{}, err
	}
	if old != nil {
		old.cancel()
		<-old.done
	}
	if err := c.startEntry(r); err != nil {
		return Project{}, err
	}
	select {
	case <-r.tried:
	case <-ctx.Done():
		return Project{}, ctx.Err()
	}
	return c.snapshot(r), nil
}

// errNotRunning is the error of an Add while Run does not run or stops.
var errNotRunning = errors.New("the service does not run or is stopping")

// startEntry starts r in the context of Run, unless Run stopped since Add
// admitted it.
func (c *Coordinator) startEntry(r *entry) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.spawn == nil {
		return errNotRunning
	}
	return c.spawn(r)
}

// admit returns the name that the clone is kept under when it is added as name,
// and the entry that it replaces, or nil. It fails when Run does not run, when
// the name is none for a project, when another clone holds the name, and when the
// clone is kept under another name.
func (c *Coordinator) admit(name, clone string) (string, *entry, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.spawn == nil {
		return "", nil, errNotRunning
	}
	for _, other := range c.projects {
		if other.rec.Clone != clone {
			continue
		}
		if name != "" && name != other.rec.Name {
			return "", nil, fmt.Errorf("the clone %s is kept as the project %s", clone, other.rec.Name)
		}
		name = other.rec.Name
	}
	if name == "" {
		name = filepath.Base(clone)
	}
	if !namePattern.MatchString(name) {
		return "", nil, fmt.Errorf("%q is no name for a project: use letters, digits, '.', '_' and '-'", name)
	}
	old := c.projects[name]
	// A record that cannot be read names no clone, so any clone may replace it.
	if old != nil && old.rec.Clone != clone && old.rec.Clone != "" {
		return "", nil, fmt.Errorf("the project %s holds the name: its clone is %s", name, old.rec.Clone)
	}
	return name, old, nil
}

// snapshot returns the project of r.
func (c *Coordinator) snapshot(r *entry) Project {
	c.mu.Lock()
	defer c.mu.Unlock()
	return r.project()
}

// project returns the project of r. The caller holds mu.
func (r *entry) project() Project {
	return Project{Name: r.rec.Name, Clone: r.rec.Clone, Config: r.rec.Config, Running: r.running, Reason: r.reason, RetryAt: r.retryAt}
}

// List returns the projects, sorted by name, each with whether it runs, why
// not and when it is tried again (requirement SVC-005).
func (c *Coordinator) List() []Project {
	c.mu.Lock()
	out := make([]Project, 0, len(c.projects))
	for _, r := range c.projects {
		out = append(out, r.project())
	}
	c.mu.Unlock()
	sort.Slice(out, func(i, j int) bool { return strings.Compare(out[i].Name, out[j].Name) < 0 })
	return out
}
