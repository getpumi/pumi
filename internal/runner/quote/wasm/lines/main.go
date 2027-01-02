// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

// Command lines is Form 31's lines parser, built as a WebAssembly module with
// GOOS=wasip1 GOARCH=wasm (quote-index QIX-001, QIX-002): it reads a file on
// standard input and writes its units on standard output.
package main

import (
	"io"
	"os"

	"form31.dev/form31/internal/runner/quote/lines"
	"form31.dev/form31/internal/runner/quote/unit"
)

func main() {
	data, err := io.ReadAll(os.Stdin)
	if err != nil {
		_, _ = os.Stderr.WriteString(err.Error() + "\n")
		os.Exit(1)
	}
	units := lines.Units(data)
	if err := unit.Write(os.Stdout, units); err != nil {
		_, _ = os.Stderr.WriteString(err.Error() + "\n")
		os.Exit(1)
	}
}
