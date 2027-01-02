// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package coordinator

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
)

// The projects in the data directory: one directory for each, with its record and
// its environment (requirements SVC-001 and SVC-004).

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

// errNoRecord is the error of reading a project's directory that has no record.
var errNoRecord = errors.New("the project has no record")

// openData opens the data directory, and makes it when there is none.
func (c *Coordinator) openData() (*os.Root, error) {
	if err := os.MkdirAll(c.dir, 0o700); err != nil {
		return nil, fmt.Errorf("creating the data directory: %w", err)
	}
	root, err := os.OpenRoot(c.dir)
	if err != nil {
		return nil, fmt.Errorf("opening the data directory: %w", err)
	}
	return root, nil
}

// load reads the projects that the data directory keeps, sorted by name. One that
// cannot be read is kept with why, and does not run until it is added again
// (requirement SVC-005).
func (c *Coordinator) load() ([]*entry, error) {
	root, err := c.openData()
	if err != nil {
		return nil, err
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
	var out []*entry
	for _, d := range dirs {
		if !d.IsDir() {
			continue
		}
		r, err := readProject(root, d.Name())
		switch {
		case errors.Is(err, errNoRecord):
			// The service was stopped while it added the project, so it keeps
			// none there.
			continue
		case err != nil:
			r.unreadable = err
		}
		out = append(out, r)
	}
	return out, nil
}

// readProject reads the record and the environment of the project that the
// directory name of root holds. It returns errNoRecord when there is none. With
// another error it returns what it could read, at least the name, so that the
// project keeps its name and its clone.
func readProject(root *os.Root, name string) (*entry, error) {
	b, err := root.ReadFile(filepath.Join(projectsDir, name, recordFile))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, errNoRecord
	}
	if err != nil {
		return &entry{rec: record{Name: name}}, fmt.Errorf("reading the project %s: %w", name, err)
	}
	r := &entry{rec: record{Name: name}}
	var rec record
	if err := json.Unmarshal(b, &rec); err != nil {
		return r, fmt.Errorf("the record of the project %s: %w", name, err)
	}
	if rec.Name != name {
		return r, fmt.Errorf("the record of the project %s names the project %q", name, rec.Name)
	}
	r.rec = rec
	b, err = root.ReadFile(filepath.Join(projectsDir, name, environmentFile))
	if err != nil {
		return r, fmt.Errorf("reading the environment of the project %s: %w", name, err)
	}
	var vars map[string]string
	if err := json.Unmarshal(b, &vars); err != nil {
		return r, fmt.Errorf("the environment of the project %s: %w", name, err)
	}
	r.env = environ(vars)
	return r, nil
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

// keep writes the record and the environment of r in its directory, which only
// the person may read: the directories have the mode 0700, the files 0600.
func (c *Coordinator) keep(r *entry, environment map[string]string) error {
	root, err := c.openData()
	if err != nil {
		return err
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
	vars, err := json.Marshal(environment)
	if err != nil {
		return err
	}
	rec, err := json.Marshal(r.rec)
	if err != nil {
		return err
	}
	// The environment first, so that a project with a record always has one. A
	// stop between the two leaves a project that is added again with its new
	// environment and its old configuration file, until it is added once more.
	for _, f := range []struct {
		name    string
		content []byte
	}{{environmentFile, vars}, {recordFile, rec}} {
		if err := replace(root, filepath.Join(dir, f.name), f.content); err != nil {
			return fmt.Errorf("keeping the project %s: %w", r.rec.Name, err)
		}
	}
	return nil
}

// replace writes content to path of root, readable only by the person, by a
// file that it renames over the old one once the disk holds it, so that a
// computer that stops leaves the old content or the new.
func replace(root *os.Root, path string, content []byte) error {
	tmp := path + ".tmp"
	if err := root.Remove(tmp); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	f, err := root.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(content)
	if err = errors.Join(err, f.Sync(), f.Close()); err != nil {
		return err
	}
	return root.Rename(tmp, path)
}
