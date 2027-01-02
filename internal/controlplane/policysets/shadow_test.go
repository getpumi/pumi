// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package policysets

import (
	"strings"
	"testing"
)

// withShadow returns repo(t), which chooses the profile own of the set own,
// with the shadow fields shadowLines added to its lock.
func withShadow(t *testing.T, shadowLines string) files {
	t.Helper()
	f := repo(t)
	f["form31.lock.txtpb"] = shadowLines + f["form31.lock.txtpb"]
	return f
}

// Verifies: SHD-001
func TestALockThatNamesAShadowProfileLoadsItsSettingsBesideTheChosenOnes(t *testing.T) {
	t.Parallel()
	level, err := load(withShadow(t, "shadow_profile: \"default\"\nshadow_profile_set: \"public\"\n"))
	if err != nil {
		t.Fatal(err)
	}
	if level.Shadow == nil {
		t.Fatal("the level has no shadow settings")
	}
	if level.Settings.WarningsCap != 7 || level.Settings.Parallelism != 2 {
		t.Errorf("the settings of the profile in use are warnings cap %d and parallelism %d, want own's 7 and 2", level.Settings.WarningsCap, level.Settings.Parallelism)
	}
	if level.Shadow.WarningsCap != 10 || level.Shadow.Parallelism != 3 || len(level.Shadow.OutsideChecksEnforced) != 0 {
		t.Errorf("the shadow settings are warnings cap %d, parallelism %d and outside checks %q, want default's 10, 3 and none", level.Shadow.WarningsCap, level.Shadow.Parallelism, level.Shadow.OutsideChecksEnforced)
	}
}

// Verifies: SHD-001
func TestAShadowProfileOfTheProjectsOwnSetLoads(t *testing.T) {
	t.Parallel()
	level, err := load(withShadow(t, "shadow_profile: \"own\"\nshadow_profile_set: \"own\"\n"))
	if err != nil {
		t.Fatal(err)
	}
	if level.Shadow == nil || level.Shadow.WarningsCap != 7 {
		t.Errorf("the shadow settings are %+v, want own's", level.Shadow)
	}
}

// Verifies: SHD-001
func TestAShadowProfileOfASetTheLockDoesNotPinIsRefusedNamingTheSet(t *testing.T) {
	t.Parallel()
	wantRefusal(t, withShadow(t, "shadow_profile: \"default\"\nshadow_profile_set: \"other\"\n"), []string{"other"})
}

// Verifies: SHD-001
func TestAShadowProfileTheSetDoesNotHaveIsRefusedNamingIt(t *testing.T) {
	t.Parallel()
	wantRefusal(t, withShadow(t, "shadow_profile: \"missing\"\nshadow_profile_set: \"public\"\n"), []string{"missing"})
}

// Verifies: SHD-001
func TestOneShadowFieldWithoutTheOtherIsRefused(t *testing.T) {
	t.Parallel()
	for name, lines := range map[string]string{
		"profile only": "shadow_profile: \"default\"\n",
		"set only":     "shadow_profile_set: \"public\"\n",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, err := load(withShadow(t, lines))
			if err == nil || !strings.Contains(err.Error(), "both") {
				t.Errorf("load = %v, want a refusal that says that both are needed", err)
			}
		})
	}
}

// Verifies: SHD-001
func TestAShadowProfileWithARefusedSettingIsRefusedNamingItAndTheGate(t *testing.T) {
	t.Parallel()
	f := withShadow(t, "shadow_profile: \"bad\"\nshadow_profile_set: \"own\"\n")
	f["policy/own/set.txtpb"] += "profiles { key: \"bad\" value { gates { key: \"spec\" value { max_attempts: 1 reviewers: 2 } } } }\n"
	repin(t, f)
	wantRefusal(t, f, []string{"bad", "spec"})
}

// Verifies: SHD-001
func TestALockWithNoShadowProfileLoadsNoShadowSettings(t *testing.T) {
	t.Parallel()
	level, err := load(repo(t))
	if err != nil {
		t.Fatal(err)
	}
	if level.Shadow != nil {
		t.Errorf("the shadow settings are %+v, want none", level.Shadow)
	}
}
