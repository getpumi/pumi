// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package kernel

import "form31.dev/form31/internal/shared"

// CommandWithin reports whether the command c is within the ceiling's
// commands, by the rule of shared.CommandWithin (GRT-007, decision 0248).
func CommandWithin(c string, ceiling []string) bool {
	return shared.CommandWithin(c, ceiling)
}

// SimpleCommand reports whether the command of a planning output is one
// simple command, by the rule of shared.SimpleCommand (PGR-002, decision
// 0361).
func SimpleCommand(command string) bool {
	return shared.SimpleCommand(command)
}

// PlanCommandWithin reports whether the command of a planning output is
// within the ceiling: it is one simple command and is within the ceiling's
// commands by the rule of GRT-007 (PGR-002).
func PlanCommandWithin(command string, ceiling []string) bool {
	return SimpleCommand(command) && CommandWithin(command, ceiling)
}
