// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package runner

import "syscall"

// hideEnvironment makes the runner's process not dumpable. A process that
// runs as the same user, such as a command of an agent run or a test that a
// check runs, can otherwise read the runner's environment, the forge's token
// included, from /proc/<pid>/environ, or attach to the runner with ptrace,
// although the runner removed the token from that process's own environment
// (proc(5), PR_SET_DUMPABLE in prctl(2); forge-adapter FRG-004). A process
// that the runner starts is dumpable again after its execve.
func hideEnvironment() error {
	if _, _, errno := syscall.RawSyscall(syscall.SYS_PRCTL, syscall.PR_SET_DUMPABLE, 0, 0); errno != 0 {
		return errno
	}
	return nil
}
