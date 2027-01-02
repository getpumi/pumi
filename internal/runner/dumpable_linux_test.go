// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package runner

import (
	"os"
	"syscall"
	"testing"
)

// TestARunnerWithAForgeHidesItsEnvironment: a runner with a forge adapter
// makes its process not dumpable, so that no process of the same user reads
// the forge's token from /proc/<pid>/environ.
//
// Verifies: FRG-004
func TestARunnerWithAForgeHidesItsEnvironment(t *testing.T) {
	t.Parallel()
	// An earlier test's runner may have hidden the process already.
	if _, _, errno := syscall.RawSyscall(syscall.SYS_PRCTL, syscall.PR_SET_DUMPABLE, 1, 0); errno != 0 {
		t.Fatal(errno)
	}
	f := newFixture(t, forgeTokenMode)
	f.withForge(t)
	f.runOne(t)
	dumpable, _, errno := syscall.RawSyscall(syscall.SYS_PRCTL, syscall.PR_GET_DUMPABLE, 0, 0)
	if errno != 0 {
		t.Fatal(errno)
	}
	if dumpable != 0 {
		t.Errorf("the runner's process is dumpable (%d), want not, so that its environment is hidden", dumpable)
	}
}

// TestARunnerWithAProviderAPIKeyHidesItsEnvironment: a runner whose
// environment holds a provider's API key makes its process not dumpable when
// it opens the repository, also without a forge adapter, so that no process
// of the same user reads the key from /proc/<pid>/environ.
//
// It runs alone, not in parallel: the dumpable flag belongs to the whole test
// process, and every runner with a forge adapter clears it, which would let
// this test pass with the behavior broken (decision 0587).
//
// Verifies: decision 0232 (the provider API key never reaches the adapter)
func TestARunnerWithAProviderAPIKeyHidesItsEnvironment(t *testing.T) {
	if _, _, errno := syscall.RawSyscall(syscall.SYS_PRCTL, syscall.PR_SET_DUMPABLE, 1, 0); errno != 0 {
		t.Fatal(errno)
	}
	variable := providerVariable()
	cfg := Config{
		Repository: newTestRepo(t).dir, Environ: append(os.Environ(), variable+"="+providerValue),
		CredentialVariables: []string{variable},
	}
	if _, err := openHidden(t.Context(), cfg); err != nil {
		t.Fatal(err)
	}
	dumpable, _, errno := syscall.RawSyscall(syscall.SYS_PRCTL, syscall.PR_GET_DUMPABLE, 0, 0)
	if errno != 0 {
		t.Fatal(errno)
	}
	if dumpable != 0 {
		t.Errorf("the runner's process is dumpable (%d), want not, so that its environment is hidden", dumpable)
	}
}
