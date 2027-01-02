// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package conformance

import (
	"os"
	"syscall"
)

// pPID is waitid's P_PID, which names a process by its number; the syscall
// package does not have it.
const pPID = 1

// awaitExit waits until the process p has exited and leaves it to be waited
// for, so that its number, which is also its group's, cannot go to another
// process until then. It reports whether it could.
func awaitExit(p *os.Process) bool {
	for {
		// Linux takes no siginfo and no rusage as zero.
		_, _, errno := syscall.Syscall6(syscall.SYS_WAITID, pPID, uintptr(p.Pid), 0, syscall.WEXITED|syscall.WNOWAIT, 0, 0)
		if errno != syscall.EINTR {
			return errno == 0
		}
	}
}
