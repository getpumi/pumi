// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestRunWritesNameAndVersion(t *testing.T) {
	t.Parallel()
	var buf bytes.Buffer
	if err := run(&buf); err != nil {
		t.Fatalf("run() error = %v", err)
	}
	if got := buf.String(); !strings.HasPrefix(got, "form31-gateway ") || !strings.HasSuffix(got, "\n") {
		t.Errorf("run() wrote %q, want a line starting with %q", got, "form31-gateway ")
	}
}
