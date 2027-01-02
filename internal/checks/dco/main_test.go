// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package dco

import (
	"os"
	"testing"
)

// TestMain turns off the user's and the system's git configuration for every
// test of the package, once, before any test runs, so that a setting such as
// commit.gpgSign does not change the commits and the tests can run in
// parallel (decision 0587).
func TestMain(m *testing.M) {
	if err := os.Setenv("GIT_CONFIG_GLOBAL", os.DevNull); err != nil {
		panic(err)
	}
	if err := os.Setenv("GIT_CONFIG_NOSYSTEM", "1"); err != nil {
		panic(err)
	}
	os.Exit(m.Run())
}
