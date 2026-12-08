// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Pumi Authors

//go:build !linux

package runner

// hideEnvironment does nothing where there is no /proc/<pid>/environ to hide.
func hideEnvironment() error { return nil }
