// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"form31.dev/form31/internal/controlplane"
	"form31.dev/form31/internal/controlplane/policysets"
)

// levelSet is set.txtpb of a project's own set in policy/own with the
// profile own, whose plan review has attempts and reviewers.
func levelSet(t *testing.T, attempts, reviewers int) string {
	t.Helper()
	version, digest := publicPin(t)
	return fmt.Sprintf(`name: "own"
version: "0.1.0"
public { name: "public" version: %q digest: %q }
profiles {
  key: "own"
  value {
    parallelism: 2
    gates { key: "planReview" value { max_attempts: %d reviewers: %d } }
  }
}
`, version, digest, attempts, reviewers)
}

// levelLock is the lock that pins the public set and the own set with the
// text set, and chooses the profile own.
func levelLock(t *testing.T, set string) string {
	t.Helper()
	version, digest := publicPin(t)
	return fmt.Sprintf(`profile: "own"
profile_set: "own"
sets { name: "public" version: %q digest: %q }
sets { name: "own" version: "0.1.0" digest: %q directory: "policy/own" }
`, version, digest, policysets.Digest([]byte(set), map[string][]byte{}))
}

// publicPin returns the version and the digest of the bundled public set.
func publicPin(t *testing.T) (version, digest string) {
	t.Helper()
	version, digest, err := policysets.PublicPin()
	if err != nil {
		t.Fatal(err)
	}
	return version, digest
}

// levelConfig is a configuration file with the trunk main, the project p1
// and one adapter, followed by the lines rest.
func levelConfig(rest string) string {
	return `workflow: "workflow.txtpb"
trunk: "main"
project { name: "p1" }
models {
  adapters { key: "a" value { executable: "a" sha256: "` + strings.Repeat("0", 64) + `" credential_mode: CREDENTIAL_MODE_SIGN_IN } }
}
` + rest
}

// levelClone is a clone that a test of a level writes and commits its lock
// and sets to. When it is made by newLevelClone, its configuration file names
// the lock form31.lock.txtpb, which the trunk main does not hold yet.
type levelClone struct {
	t      *testing.T
	dir    string
	config string
}

// newBareLevelClone returns a new levelClone with no configuration file.
func newBareLevelClone(t *testing.T) *levelClone {
	t.Helper()
	return &levelClone{t: t, dir: newClone(t)}
}

// newLevelClone returns a new levelClone whose configuration file names the
// lock form31.lock.txtpb.
func newLevelClone(t *testing.T) *levelClone {
	t.Helper()
	c := newBareLevelClone(t)
	c.config = filepath.Join(c.dir, "form31.txtpb")
	c.write("form31.txtpb", levelConfig(`policy_lock: "form31.lock.txtpb"
`))
	return c
}

// write writes text to the file at path in the working tree.
func (c *levelClone) write(path, text string) {
	c.t.Helper()
	p := filepath.Join(c.dir, filepath.FromSlash(path))
	if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
		c.t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
		c.t.Fatal(err)
	}
}

// writeLevel writes the own set with attempts and reviewers for plan
// review, and its lock, to the working tree.
func (c *levelClone) writeLevel(attempts, reviewers int) {
	c.t.Helper()
	set := levelSet(c.t, attempts, reviewers)
	c.write("policy/own/set.txtpb", set)
	c.write("form31.lock.txtpb", levelLock(c.t, set))
}

// commit commits every file of the working tree on the branch that is
// checked out.
func (c *levelClone) commit() {
	c.t.Helper()
	git(c.t, c.dir, exec.CommandContext(c.t.Context(), "git", "add", "--all"))
	git(c.t, c.dir, exec.CommandContext(c.t.Context(), "git", "commit", "--quiet", "--message=level"))
}

// level reads the configuration file and loads the plane with its level.
func (c *levelClone) level() (controlplane.Config, error) {
	c.t.Helper()
	cfg, err := readConfig(c.config)
	if err != nil {
		c.t.Fatal(err)
	}
	return cfg.plane(c.t.Context(), plainClone(c.dir))
}

// Verifies: LVL-005, LVL-004
func TestTheLevelIsReadFromTrunk(t *testing.T) {
	t.Parallel()
	c := newLevelClone(t)
	c.writeLevel(2, 1)
	c.commit()
	// The working tree's copy loosens plan review to 5 attempts.
	c.writeLevel(5, 1)
	level, err := c.level()
	if err != nil {
		t.Fatal(err)
	}
	if got := level.Settings.MaxAttempts["planReview"]; got != 2 {
		t.Errorf("plan review gets %d attempts, want the trunk's 2", got)
	}
	if level.Settings.Parallelism != 2 {
		t.Errorf("the parallelism is %d, want the profile's 2", level.Settings.Parallelism)
	}
	if level.Lock.Name != "form31.lock.txtpb" || level.Lock.Text != levelLock(t, levelSet(t, 2, 1)) {
		t.Errorf("the lock is %+v, want the trunk's", level.Lock)
	}
	if len(level.Policies) == 0 || level.Policies[0].Name != "public/gates.cedar" {
		t.Errorf("the policies are %v, want the public set's first", level.Policies)
	}
}

// Verifies: LVL-005
func TestALockOnlyInTheWorkingTreeIsRefused(t *testing.T) {
	t.Parallel()
	c := newLevelClone(t)
	c.writeLevel(2, 1)
	_, err := c.level()
	if err == nil || !strings.Contains(err.Error(), "form31.lock.txtpb") || !strings.Contains(err.Error(), "main") {
		t.Errorf("the level is read with %v, want a refusal that names the lock and the trunk", err)
	}
}

// Verifies: LVL-006, LVL-007, LVL-008
func TestAPlanThatEditsItsLevelIsJudgedByTrunks(t *testing.T) {
	t.Parallel()
	c := newLevelClone(t)
	c.writeLevel(1, 1)
	c.commit()
	before, err := c.level()
	if err != nil {
		t.Fatal(err)
	}
	// A plan's branch raises plan review to 5 attempts and 2 reviewers.
	git(t, c.dir, exec.CommandContext(t.Context(), "git", "checkout", "--quiet", "-b", "plan"))
	c.writeLevel(5, 2)
	c.commit()
	during, err := c.level()
	if err != nil {
		t.Fatal(err)
	}
	if during.Settings.MaxAttempts["planReview"] != 1 || during.Settings.Reviewers["planReview"] != 1 {
		t.Errorf("with the plan's change on its branch, plan review has %d attempts and %d reviewers, want the trunk's 1 and 1",
			during.Settings.MaxAttempts["planReview"], during.Settings.Reviewers["planReview"])
	}
	if digest(t, during) != digest(t, before) {
		t.Error("the plan's change changed the policy set digest")
	}
	// The change is on trunk: the next level is the tighter one.
	git(t, c.dir, exec.CommandContext(t.Context(), "git", "checkout", "--quiet", "main"))
	git(t, c.dir, exec.CommandContext(t.Context(), "git", "merge", "--quiet", "--ff-only", "plan"))
	after, err := c.level()
	if err != nil {
		t.Fatal(err)
	}
	if after.Settings.Reviewers["planReview"] != 2 || after.Settings.MaxAttempts["planReview"] != 5 {
		t.Errorf("after the change is on trunk, plan review has %d attempts and %d reviewers, want 5 and 2",
			after.Settings.MaxAttempts["planReview"], after.Settings.Reviewers["planReview"])
	}
	if digest(t, after) == digest(t, before) {
		t.Error("the new level has the old policy set digest")
	}
}

// writeShown writes the own set whose ambiguity gate sets show_answers when
// shown is true, and its lock, to the working tree.
func (c *levelClone) writeShown(shown bool) {
	c.t.Helper()
	version, digest := publicPin(c.t)
	set := fmt.Sprintf(`name: "own"
version: "0.1.0"
public { name: "public" version: %q digest: %q }
profiles {
  key: "own"
  value {
    parallelism: 2
    gates { key: "ambiguity" value { max_attempts: 2 show_answers: %t } }
  }
}
`, version, digest, shown)
	c.write("policy/own/set.txtpb", set)
	c.write("form31.lock.txtpb", levelLock(c.t, set))
}

// Verifies: BSO-007
func TestShowingTheAnswersIsJudgedByTrunksLevel(t *testing.T) {
	t.Parallel()
	c := newLevelClone(t)
	c.writeShown(false)
	c.commit()
	before, err := c.level()
	if err != nil {
		t.Fatal(err)
	}
	if before.Settings.AnswersShown {
		t.Fatal("the trunk's level shows the answers, want it blind")
	}
	// A plan's branch shows the answers in the ambiguity gate's settings.
	git(t, c.dir, exec.CommandContext(t.Context(), "git", "checkout", "--quiet", "-b", "plan"))
	c.writeShown(true)
	c.commit()
	during, err := c.level()
	if err != nil {
		t.Fatal(err)
	}
	if during.Settings.AnswersShown {
		t.Error("with the plan's change on its branch, the level shows the answers, want the trunk's blind level")
	}
	// The change is on trunk: the next level shows them.
	git(t, c.dir, exec.CommandContext(t.Context(), "git", "checkout", "--quiet", "main"))
	git(t, c.dir, exec.CommandContext(t.Context(), "git", "merge", "--quiet", "--ff-only", "plan"))
	after, err := c.level()
	if err != nil {
		t.Fatal(err)
	}
	if !after.Settings.AnswersShown {
		t.Error("after the change is on trunk, the level is blind, want it to show the answers")
	}
}

// digest returns the policy set digest that the control plane of level
// records in each decision.made.
func digest(t *testing.T, level controlplane.Config) string {
	t.Helper()
	return controlplane.Digest(level)
}

// Verifies: LVL-004
func TestALockAndSettingsAreRefused(t *testing.T) {
	t.Parallel()
	c := newLevelClone(t)
	c.write("form31.txtpb", levelConfig(`policy_lock: "form31.lock.txtpb"
settings { parallelism: 2 }
`))
	_, err := readConfig(c.config)
	if err == nil || !strings.Contains(err.Error(), "settings") {
		t.Errorf("readConfig = %v, want a refusal that names the settings section", err)
	}
}

func TestALockOutsideTheRepositoryIsRefused(t *testing.T) {
	t.Parallel()
	for _, lock := range []string{"../form31.lock.txtpb", "/etc/form31.lock.txtpb", `policy\form31.lock.txtpb`} {
		c := newLevelClone(t)
		c.write("form31.txtpb", levelConfig(fmt.Sprintf("policy_lock: %q\n", lock)))
		if _, err := readConfig(c.config); err == nil || !strings.Contains(err.Error(), "policy_lock") {
			t.Errorf("readConfig with the lock %q = %v, want a refusal that names policy_lock", lock, err)
		}
	}
}

// Verifies: LVL-010
func TestAFileWithNoLockKeepsItsSettings(t *testing.T) {
	t.Parallel()
	c := newLevelClone(t)
	c.write("form31.txtpb", levelConfig(`settings { parallelism: 2 max_attempts { key: "spec" value: 4 } }
`))
	level, err := c.level()
	if err != nil {
		t.Fatal(err)
	}
	if level.Settings.Parallelism != 2 || level.Settings.MaxAttempts["spec"] != 4 {
		t.Errorf("the settings are %+v, want the file's", level.Settings)
	}
	if len(level.Policies) != 1 || level.Policies[0].Name != "public/gates.cedar" || level.Lock.Name != "" {
		t.Errorf("the policies are %v and the lock %+v, want the public set's policies and no lock", level.Policies, level.Lock)
	}
}
