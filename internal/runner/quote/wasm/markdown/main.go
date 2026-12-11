// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Pumi Authors

// Command markdown is Pumi's markdown parser, built as a WebAssembly module with
// GOOS=wasip1 GOARCH=wasm (quote-index QIX-001, QIX-002): it reads a file on
// standard input and writes its units on standard output.
package main

import (
	"io"
	"os"

	"getpumi.dev/pumi/internal/runner/quote/markdown"
	"getpumi.dev/pumi/internal/runner/quote/unit"
)

func main() {
	data, err := io.ReadAll(os.Stdin)
	if err != nil {
		_, _ = os.Stderr.WriteString(err.Error() + "\n")
		os.Exit(1)
	}
	units := markdown.Units(data)
	if err := unit.Write(os.Stdout, units); err != nil {
		_, _ = os.Stderr.WriteString(err.Error() + "\n")
		os.Exit(1)
	}
}
