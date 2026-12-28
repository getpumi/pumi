// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Pumi Authors

// Package coordinator keeps the projects that the Pumi service runs and starts
// each one in its own goroutine, as pumi run runs a clone (requirement SVC-001,
// decision 0706). A project is a clone, its configuration file and its
// environment, which the service keeps in its data directory: one directory per
// project, holding its record and its environment file, which only the person
// may read (requirement SVC-004, decision 0762).
//
// The coordinator holds no workflow logic and imports no component and no
// third-party module. The function that runs one project, which cmd/pumi gives
// it, is the only part that knows what running a clone is, and the router
// reaches the coordinator only through an interface that the router declares
// (requirement SVC-002).
package coordinator

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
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
	// Reason is why the project does not run, or empty.
	Reason string
}

// Start runs the project p until ctx is done, with env as the variables that
// the person gave it, KEY=VALUE, and returns nil then. It calls ready once the
// project runs, and returns an error at once, without calling ready, when it
// cannot start; an error that it returns later says why the run ended.
type Start func(ctx context.Context, p Project, env []string, ready func()) error

// record is the content of a project's record file.
type record struct {
	Name   string `json:"name"`
	Clone  string `json:"clone"`
	Config string `json:"config"`
}

// The names of the files of a project's directory, and of the directory of the
// projects in the data directory.
const (
	projectsDir     = "projects"
	recordFile      = "project.json"
	environmentFile = "environment"
)

// namePattern is what a project's name may be, because the name is also the
// name of the project's directory.
var namePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

// run is one run of a project: its context, whether it runs and why not.
type run struct {
	rec     record
	env     []string
	cancel  context.CancelFunc
	done    chan struct{}
	ready   chan struct{}
	running bool
	reason  string
}

// Coordinator keeps the projects of one data directory.
type Coordinator struct {
	dir   string
	start Start

	// addMu serializes Add, so that a project is stopped and started again
	// without another Add between.
	addMu sync.Mutex

	// mu guards ctx, projects and the fields of each run that its goroutine
	// sets.
	mu  sync.Mutex
	ctx context.Context
	// spawn starts a run in the context of Run; it is set with ctx.
	spawn    func(*run)
	projects map[string]*run
	wg       sync.WaitGroup

	// started is closed once Run has started the kept projects.
	started     chan struct{}
	startedOnce sync.Once
}

// New returns the coordinator of the projects in the data directory dir, which
// start runs. It runs nothing until Run.
func New(dir string, start Start) *Coordinator {
	return &Coordinator{dir: dir, start: start, projects: map[string]*run{}, started: make(chan struct{})}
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
	if c.ctx != nil {
		c.mu.Unlock()
		return errors.New("the coordinator already runs")
	}
	c.ctx = ctx
	c.spawn = func(r *run) { c.launch(ctx, r) }
	for _, r := range kept {
		c.spawn(r)
	}
	c.mu.Unlock()
	c.startedOnce.Do(func() { close(c.started) })

	<-ctx.Done()
	c.mu.Lock()
	for _, r := range c.projects {
		r.cancel()
	}
	c.mu.Unlock()
	c.wg.Wait()
	c.mu.Lock()
	c.ctx = nil
	c.mu.Unlock()
	return nil
}

// load reads the projects that the data directory keeps, sorted by name.
func (c *Coordinator) load() ([]*run, error) {
	if err := os.MkdirAll(c.dir, 0o700); err != nil {
		return nil, fmt.Errorf("creating the data directory: %w", err)
	}
	root, err := os.OpenRoot(c.dir)
	if err != nil {
		return nil, fmt.Errorf("opening the data directory: %w", err)
	}
	defer func() { _ = root.Close() }()
	entries, err := fs.ReadDir(root.FS(), ".")
	if err != nil {
		return nil, fmt.Errorf("reading the data directory: %w", err)
	}
	if !slices.ContainsFunc(entries, func(e fs.DirEntry) bool { return e.Name() == projectsDir }) {
		return nil, nil
	}
	dirs, err := fs.ReadDir(root.FS(), projectsDir)
	if err != nil {
		return nil, fmt.Errorf("reading the projects: %w", err)
	}
	var out []*run
	for _, d := range dirs {
		if !d.IsDir() {
			continue
		}
		r, err := readProject(root, d.Name())
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, nil
}

// readProject reads the record and the environment of the project that the
// directory name of root holds.
func readProject(root *os.Root, name string) (*run, error) {
	b, err := root.ReadFile(filepath.Join(projectsDir, name, recordFile))
	if err != nil {
		return nil, fmt.Errorf("reading the project %s: %w", name, err)
	}
	var rec record
	if err := json.Unmarshal(b, &rec); err != nil {
		return nil, fmt.Errorf("the record of the project %s: %w", name, err)
	}
	b, err = root.ReadFile(filepath.Join(projectsDir, name, environmentFile))
	if err != nil {
		return nil, fmt.Errorf("reading the environment of the project %s: %w", name, err)
	}
	var vars map[string]string
	if err := json.Unmarshal(b, &vars); err != nil {
		return nil, fmt.Errorf("the environment of the project %s: %w", name, err)
	}
	return &run{rec: rec, env: environ(vars)}, nil
}

// environ returns vars as KEY=VALUE entries, sorted by name.
func environ(vars map[string]string) []string {
	out := make([]string, 0, len(vars))
	for k, v := range vars {
		out = append(out, k+"="+v)
	}
	slices.Sort(out)
	return out
}

// launch starts r in its own goroutine, with a context that ends with base, the
// coordinator's own. The caller holds mu.
func (c *Coordinator) launch(base context.Context, r *run) {
	var ctx context.Context
	ctx, r.cancel = context.WithCancel(base)
	r.done, r.ready = make(chan struct{}), make(chan struct{})
	r.running, r.reason = false, ""
	c.projects[r.rec.Name] = r
	p := Project{Name: r.rec.Name, Clone: r.rec.Clone, Config: r.rec.Config}
	var once sync.Once
	ready := func() {
		once.Do(func() {
			c.mu.Lock()
			r.running = true
			c.mu.Unlock()
			close(r.ready)
		})
	}
	c.wg.Add(1)
	go func() {
		defer c.wg.Done()
		err := c.start(ctx, p, r.env, ready)
		c.mu.Lock()
		r.running = false
		switch {
		case err != nil:
			r.reason = err.Error()
		case ctx.Err() == nil:
			r.reason = "the project's run ended"
		}
		c.mu.Unlock()
		close(r.done)
	}()
}

// Add keeps the clone, with its configuration file and environment, under name,
// which stands for the clone's directory name when empty, and starts it, and
// returns the project once it runs or its start failed (requirement SVC-003).
// The same clone added again stops its run, replaces its file and environment
// and starts it again; another clone under a name in use is refused, naming the
// project that holds the name. A project that cannot start is kept, and Add
// returns it with its reason. The coordinator must be running.
func (c *Coordinator) Add(ctx context.Context, name, clone, config string, environment map[string]string) (Project, error) {
	c.addMu.Lock()
	defer c.addMu.Unlock()
	if name == "" {
		name = filepath.Base(filepath.Clean(clone))
	}
	if !namePattern.MatchString(name) {
		return Project{}, fmt.Errorf("%q is no name for a project: use letters, digits, '.', '_' and '-'", name)
	}
	if clone == "" || config == "" {
		return Project{}, errors.New("a project needs its clone and its configuration file")
	}
	old, spawn, err := c.admit(name, clone)
	if err != nil {
		return Project{}, err
	}
	if old != nil {
		old.cancel()
		<-old.done
	}
	r := &run{rec: record{Name: name, Clone: clone, Config: config}, env: environ(environment)}
	if err := c.keep(r, environment); err != nil {
		return Project{}, err
	}
	c.mu.Lock()
	spawn(r)
	c.mu.Unlock()
	select {
	case <-r.ready:
	case <-r.done:
	case <-ctx.Done():
		return Project{}, ctx.Err()
	}
	return c.snapshot(r), nil
}

// admit checks that the clone may be kept under name, and returns the run that
// it replaces, or nil, and the function that starts a run in the context that the
// coordinator runs in. It fails when the coordinator does not run, when another
// clone holds the name, and when the clone is kept under another name.
func (c *Coordinator) admit(name, clone string) (*run, func(*run), error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.ctx == nil {
		return nil, nil, errors.New("the coordinator does not run")
	}
	for _, other := range c.projects {
		switch {
		case other.rec.Name == name && other.rec.Clone != clone:
			return nil, nil, fmt.Errorf("the project %s holds the name: its clone is %s", name, other.rec.Clone)
		case other.rec.Name != name && other.rec.Clone == clone:
			return nil, nil, fmt.Errorf("the clone %s is kept as the project %s", clone, other.rec.Name)
		}
	}
	return c.projects[name], c.spawn, nil
}

// keep writes the record and the environment of r in its directory, which only
// the person may read: the directories have the mode 0700, the files 0600.
func (c *Coordinator) keep(r *run, environment map[string]string) error {
	if err := os.MkdirAll(c.dir, 0o700); err != nil {
		return fmt.Errorf("creating the data directory: %w", err)
	}
	root, err := os.OpenRoot(c.dir)
	if err != nil {
		return fmt.Errorf("opening the data directory: %w", err)
	}
	defer func() { _ = root.Close() }()
	dir := filepath.Join(projectsDir, r.rec.Name)
	if err := root.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("creating the directory of the project %s: %w", r.rec.Name, err)
	}
	for _, d := range []string{projectsDir, dir} {
		if err := root.Chmod(d, 0o700); err != nil {
			return fmt.Errorf("protecting the directory of the project %s: %w", r.rec.Name, err)
		}
	}
	// The environment first: a project with a record always has one.
	vars, err := json.Marshal(environment)
	if err != nil {
		return err
	}
	rec, err := json.Marshal(r.rec)
	if err != nil {
		return err
	}
	for file, content := range map[string][]byte{environmentFile: vars, recordFile: rec} {
		if err := replace(root, filepath.Join(dir, file), content); err != nil {
			return fmt.Errorf("keeping the project %s: %w", r.rec.Name, err)
		}
	}
	return nil
}

// replace writes content to path of root, readable only by the person, by a
// file that it renames over the old one.
func replace(root *os.Root, path string, content []byte) error {
	tmp := path + ".tmp"
	if err := root.WriteFile(tmp, content, 0o600); err != nil {
		return err
	}
	if err := root.Chmod(tmp, 0o600); err != nil {
		return err
	}
	return root.Rename(tmp, path)
}

// snapshot returns the project of r.
func (c *Coordinator) snapshot(r *run) Project {
	c.mu.Lock()
	defer c.mu.Unlock()
	return Project{Name: r.rec.Name, Clone: r.rec.Clone, Config: r.rec.Config, Running: r.running, Reason: r.reason}
}

// List returns the projects, sorted by name, each with whether it runs and why
// not (requirement SVC-005).
func (c *Coordinator) List() []Project {
	c.mu.Lock()
	out := make([]Project, 0, len(c.projects))
	for _, r := range c.projects {
		out = append(out, Project{Name: r.rec.Name, Clone: r.rec.Clone, Config: r.rec.Config, Running: r.running, Reason: r.reason})
	}
	c.mu.Unlock()
	sort.Slice(out, func(i, j int) bool { return strings.Compare(out[i].Name, out[j].Name) < 0 })
	return out
}
