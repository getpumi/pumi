// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Pumi Authors

package runner

import (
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
