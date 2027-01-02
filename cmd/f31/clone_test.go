// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package main

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"form31.dev/form31/internal/kernel"
)

// TestAPersonCommandWithAConfigurationRunsNoGitCommandWithACredential: f31 add
// with --config, in an environment that holds a provider's API key and the
// forge's token, runs every git command of its own without either variable and
// with the variable that holds no credential: the commands of its connection to
// the control plane and those of its callbacks, here the git user of --signoff.
// Git's trace of each of them says so.
//
// Verifies: CST-003
func TestAPersonCommandWithAConfigurationRunsNoGitCommandWithACredential(t *testing.T) {
	t.Parallel()
	traces := t.TempDir()
	setenv(t, testOtherVariable, testOtherValue)
	c := newCommandClone(t, "tracks", adapterWritesAFile).withWritePaths()
	env := c.environ()
	for _, name := range []string{testKeyEnv, testForgeVariable} {
		if env.getenv(name) == "" {
			t.Fatalf("the environment of the command has no %s, so the test would prove nothing", name)
		}
	}
	env.vars = append(env.vars, "GIT_TRACE2_EVENT="+traces,
		"GIT_TRACE2_ENV_VARS="+strings.Join([]string{testForgeVariable, testKeyEnv, testOtherVariable}, ","))
	var out bytes.Buffer
	args := []string{"add", "--config", c.config, "--track", "a", "--signoff", "a1"}
	if err := execute(t.Context(), env, c.dir, args, &out, &out); err != nil {
		t.Fatalf("f31 %s: %v\n%s", strings.Join(args, " "), err, out.String())
	}
	checkGitTraces(t, traces, []string{testForgeVariable, testKeyEnv}, []string{
		"rev-parse --path-format=absolute --git-common-dir", "config --get user.email", "config --get user.name",
	})
}

// TestTheConfigurationsCloneHasNoCredential: the clone that the configuration
// gives for its commands has neither a provider's API key nor the forge's token
// in its environment, and keeps every other variable.
//
// Verifies: CST-003
func TestTheConfigurationsCloneHasNoCredential(t *testing.T) {
	t.Parallel()
	setenv(t, testOtherVariable, testOtherValue)
	c := newCommandClone(t, "tracks", adapterWritesAFile)
	cfg, err := readConfig(c.config)
	if err != nil {
		t.Fatal(err)
	}
	env := c.environ()
	made := cfg.cloneWithoutCredentials(env, c.dir)
	if made.dir != c.dir {
		t.Errorf("the clone is at %s, want %s", made.dir, c.dir)
	}
	have := environment{vars: made.env}
	for _, name := range []string{testKeyEnv, testForgeVariable} {
		if env.getenv(name) == "" {
			t.Fatalf("the environment has no %s, so the test would prove nothing", name)
		}
		if got := have.getenv(name); got != "" {
			t.Errorf("the clone's environment holds %s as %q, want it removed", name, got)
		}
	}
	if got := have.getenv(testOtherVariable); got != testOtherValue {
		t.Errorf("the clone's environment holds %s as %q, want %q", testOtherVariable, got, testOtherValue)
	}
	// A command without a configuration knows no credential: its clone keeps the
	// environment as it is.
	if all := env.cloneWithAllVariables(c.dir); !slices.Equal(all.env, env.vars) {
		t.Errorf("the clone of a command without a configuration has another environment than the one given")
	}
}

// TestEveryGitHelperRunsInTheEnvironmentOfItsClone: each function that runs git
// on a clone uses the clone's environment. The environment makes GIT_DIR the git
// directory of a second clone, which has a commit and a user that the first
// lacks, so a helper that ran git in the process's environment, or in the
// directory alone, would answer for the first clone and fail here at once.
//
// Verifies: CST-003
func TestEveryGitHelperRunsInTheEnvironmentOfItsClone(t *testing.T) {
	t.Parallel()
	here, there := newClone(t), newClone(t)
	git(t, here, exec.CommandContext(t.Context(), "git", "config", "user.name", "Here"))
	git(t, here, exec.CommandContext(t.Context(), "git", "config", "user.email", "here@example.com"))
	git(t, there, exec.CommandContext(t.Context(), "git", "config", "user.name", "There"))
	git(t, there, exec.CommandContext(t.Context(), "git", "config", "user.email", "there@example.com"))
	emptyTree := gitOutput(t, there, exec.CommandContext(t.Context(), "git", "rev-parse", "main^{tree}"))
	writeFile(t, there, "only-there.txt", "there\n")
	git(t, there, exec.CommandContext(t.Context(), "git", "add", "only-there.txt"))
	git(t, there, exec.CommandContext(t.Context(), "git", "commit", "--quiet", "--message=second"))
	head := gitOutput(t, there, exec.CommandContext(t.Context(), "git", "rev-parse", "main"))
	tree := gitOutput(t, there, exec.CommandContext(t.Context(), "git", "rev-parse", "main^{tree}"))
	// second is the clone at here whose environment makes git work on there.
	second := clone{dir: here, env: append(os.Environ(),
		"GIT_DIR="+filepath.Join(there, ".git"), "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1",
		"GIT_AUTHOR_NAME=Author", "GIT_AUTHOR_EMAIL=author@example.com",
		"GIT_COMMITTER_NAME=Committer", "GIT_COMMITTER_EMAIL=committer@example.com")}
	for name, check := range map[string]func(t *testing.T) error{
		"trunkHead": func(t *testing.T) error {
			got, err := trunkHead(t.Context(), second, "main")
			return want(err, got.Commit == head && got.Tree == tree, "the commit and tree of the second clone's trunk", got)
		},
		"hasFile": func(t *testing.T) error {
			got, err := hasFile(t.Context(), second, tree, "only-there.txt")
			return want(err, got, "the file of the second clone's tree", got)
		},
		"readTreeFile": func(t *testing.T) error {
			got, ok, err := readTreeFile(t.Context(), second, tree, "only-there.txt")
			return want(err, ok && string(got) == "there\n", "the file of the second clone's tree", string(got))
		},
		"changedPaths": func(t *testing.T) error {
			got, err := changedPaths(t.Context(), second, emptyTree, tree)
			return want(err, slices.Equal(got, []string{"only-there.txt"}), "the path of the second clone's tree", got)
		},
		"headCommit": func(t *testing.T) error {
			name, _, err := headCommit(t.Context(), second, kernel.PlanCommit{Plan: "p", Track: "t", Parent: head, Tree: tree, Title: "T"})
			if err != nil {
				return err
			}
			// The commit is written to the second clone's objects.
			check := exec.CommandContext(t.Context(), "git", "cat-file", "--batch-check=%(objecttype)")
			check.Stdin = strings.NewReader(name + "\n")
			kind := gitOutput(t, there, check)
			return want(nil, kind == "commit", "a commit in the second clone", kind)
		},
		"person": func(t *testing.T) error {
			got, err := person(t.Context(), second)
			return want(err, got.Principal == "there@example.com", "the user of the second clone", got.Principal)
		},
		"gitUser": func(t *testing.T) error {
			name, email, err := gitUser(t.Context(), second)
			return want(err, name == "There" && email == "there@example.com", "the user of the second clone", name+" <"+email+">")
		},
		"addChange": func(t *testing.T) error {
			got, err := addChange(t.Context(), second, tree, tree)
			return want(err, got == tree, "the tree of the second clone", got)
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if err := check(t); err != nil {
				t.Error(err)
			}
		})
	}
}

// want returns err, or an error that says what the helper gave when ok is
// false: that it is not what, of the second clone, it should give.
func want(err error, ok bool, what string, got any) error {
	switch {
	case err != nil:
		return err
	case !ok:
		return fmt.Errorf("the helper gave %v, want %s", got, what)
	}
	return nil
}
