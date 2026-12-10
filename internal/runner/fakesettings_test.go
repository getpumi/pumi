// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Pumi Authors

package runner

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

// The fake adapter takes its settings, such as its mode and its output, from a
// file that each test writes in the directory above its fixture's work
// directory, not from the test process's environment, so that the tests can
// run in parallel (decision 0587). The runner starts every adapter, check
// program and forge adapter in a workspace under the work directory, so the
// fake finds the file by looking up from its working directory.
const (
	// fakeAdapterChild is set in the test process before the tests run, so
	// that the test binary started again knows that it is the fake.
	fakeAdapterChild = "PUMI_FAKE_ADAPTER_CHILD"
	// fakeSettingsFile is the name of the file of the fake's settings.
	fakeSettingsFile = "fake-adapter.json"
)

// fakeSettings are the settings of the fake adapter of one test, by the name
// of the environment variable that the fake reads, and the directory of
// their file once the test's fixture has one.
type fakeSettings struct {
	mu     sync.Mutex
	dir    string
	values map[string]string
}

// settings holds the fakeSettings of each running test.
var settings sync.Map

// settingsOf returns the fake's settings of the test t.
func settingsOf(t *testing.T) *fakeSettings {
	t.Helper()
	s, loaded := settings.LoadOrStore(t, &fakeSettings{values: map[string]string{}})
	if !loaded {
		t.Cleanup(func() { settings.Delete(t) })
	}
	found, _ := s.(*fakeSettings)
	return found
}

// setFake sets the fake adapter's setting key to value for the test t.
func setFake(t *testing.T, key, value string) {
	t.Helper()
	s := settingsOf(t)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.values[key] = value
	s.write(t)
}

// placeFake writes the fake's settings of the test t to dir, and to dir again
// each time a setting changes.
func placeFake(t *testing.T, dir string) {
	t.Helper()
	s := settingsOf(t)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.dir = dir
	s.write(t)
}

// write writes the settings to their file, once they have a directory.
func (s *fakeSettings) write(t *testing.T) {
	t.Helper()
	if s.dir == "" {
		return
	}
	data, err := json.Marshal(s.values)
	if err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(s.dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close() }()
	if err := root.WriteFile(fakeSettingsFile, data, 0o600); err != nil {
		t.Fatal(err)
	}
}

// loadFakeSettings sets, in the fake's own environment, each setting of the
// nearest settings file above its working directory that the environment does
// not set already, such as the mode that startChild gives the process it
// starts.
func loadFakeSettings() error {
	dir, err := os.Getwd()
	if err != nil {
		return err
	}
	for {
		data, err := readSettings(dir)
		if err == nil {
			return applySettings(data)
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return errors.New("no " + fakeSettingsFile + " above the working directory")
		}
		dir = parent
	}
}

// applySettings sets each setting of the file's content data that the
// environment does not set already.
func applySettings(data []byte) error {
	values := map[string]string{}
	if err := json.Unmarshal(data, &values); err != nil {
		return err
	}
	for key, value := range values {
		if _, set := os.LookupEnv(key); set {
			continue
		}
		if err := os.Setenv(key, value); err != nil {
			return err
		}
	}
	return nil
}

// readSettings reads the settings file in dir.
func readSettings(dir string) ([]byte, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer func() { _ = root.Close() }()
	return root.ReadFile(fakeSettingsFile)
}
