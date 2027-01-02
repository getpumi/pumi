// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

//go:build !linux

package conformance

import "os"

// awaitExit reports that it cannot wait for an exit without ending the hold on
// the process's number, for which the standard library has no call here.
func awaitExit(*os.Process) bool { return false }
