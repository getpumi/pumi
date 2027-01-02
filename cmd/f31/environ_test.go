// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package main

import (
	"maps"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"

	"form31.dev/form31/internal/gateway"
)

// A test does not change the process's environment for its f31 commands,
// so that the tests run in parallel (decision 0587). It sets each variable,
// such as the test adapter's mode or the forge's token, with setenv, and the
// providers with setProvider, and its commands run in environmentOf it.
// Only what every test needs is in the process's environment, which TestMain
// sets once.

// testEnv is what one test changes in the environment of its commands.
type testEnv struct {
	mu sync.Mutex
	// vars are the variables it sets, by name; a variable that it unsets
	// is here as nil.
	vars map[string]*string
	// providers are the base URLs of the providers that it serves, by API.
	providers map[gateway.API]string
}

// testEnvs holds the testEnv of each running test.
var testEnvs sync.Map

// envOf returns the testEnv of the test t.
func envOf(t *testing.T) *testEnv {
	t.Helper()
	e, loaded := testEnvs.LoadOrStore(t, &testEnv{vars: map[string]*string{}, providers: map[gateway.API]string{}})
	if !loaded {
		t.Cleanup(func() { testEnvs.Delete(t) })
	}
	found, _ := e.(*testEnv)
	return found
}

// setenv sets the variable name to value in the environment of the commands
// of the test t that start after it.
func setenv(t *testing.T, name, value string) {
	t.Helper()
	e := envOf(t)
	e.mu.Lock()
	defer e.mu.Unlock()
	e.vars[name] = &value
}

// unsetenv removes the variable name from the environment of the commands of
// the test t that start after it.
func unsetenv(t *testing.T, name string) {
	t.Helper()
	e := envOf(t)
	e.mu.Lock()
	defer e.mu.Unlock()
	e.vars[name] = nil
}

// setProvider makes the gateway of the commands of the test t send the calls
// of api to url.
func setProvider(t *testing.T, api gateway.API, url string) {
	t.Helper()
	e := envOf(t)
	e.mu.Lock()
	defer e.mu.Unlock()
	e.providers[api] = url
}

// environmentOf returns the environment of a command of the test t: the
// process's, with the variables and the providers that the test set.
func environmentOf(t *testing.T) environment {
	t.Helper()
	e := envOf(t)
	e.mu.Lock()
	defer e.mu.Unlock()
	vars := slices.DeleteFunc(os.Environ(), func(entry string) bool {
		name, _, _ := strings.Cut(entry, "=")
		_, set := e.vars[name]
		return set
	})
	for _, name := range slices.Sorted(maps.Keys(e.vars)) {
		if value := e.vars[name]; value != nil {
			vars = append(vars, name+"="+*value)
		}
	}
	providers := maps.Clone(providerURLs)
	maps.Copy(providers, e.providers)
	return environment{vars: vars, providers: providers}
}

// plainClone returns the clone at dir whose git commands run in the process's
// own environment, for a test of a function that takes a clone and whose
// environment does not matter to it.
func plainClone(dir string) clone {
	return clone{dir: dir, env: os.Environ()}
}

// environ returns the environment of the clone's commands.
func (c *commandClone) environ() environment {
	c.t.Helper()
	return environmentOf(c.t)
}

// getenv returns the value of the variable name in the environment of the
// commands of the test t.
func getenv(t *testing.T, name string) string {
	t.Helper()
	return environmentOf(t).getenv(name)
}

// TestGetenvReadsTheLastEntryOfAName: the value of a name that the environment
// lists twice is the last, as exec gives a process the last, and a name it
// does not list, or lists only as a prefix of another, has the value "".
func TestGetenvReadsTheLastEntryOfAName(t *testing.T) {
	t.Parallel()
	env := environment{vars: []string{"FORM31_A=first", "FORM31_AB=other", "FORM31_A=last", "FORM31_EMPTY="}}
	for name, want := range map[string]string{"FORM31_A": "last", "FORM31_AB": "other", "FORM31_EMPTY": "", "FORM31_MISSING": "", "FORM31": ""} {
		if got := env.getenv(name); got != want {
			t.Errorf("getenv(%q) = %q, want %q", name, got, want)
		}
	}
}
