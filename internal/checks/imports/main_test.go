// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package imports

import (
	"os"
	"testing"
)

// TestMain runs go list with GOPROXY=off for every test of the package, so
// that the tests show that the check needs no network, and with no GOFLAGS of
// the user's. It sets them once, before any test runs, so that the tests can
// run in parallel (decision 0587).
func TestMain(m *testing.M) {
	if err := os.Setenv("GOPROXY", "off"); err != nil {
		panic(err)
	}
	if err := os.Setenv("GOFLAGS", ""); err != nil {
		panic(err)
	}
	os.Exit(m.Run())
}
