// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Pumi Authors

// Command misbehave is a parser module for the tests that does what the file
// it reads says: exit, text, outside, overlap, loop, memory, or a good index.
package main

import (
	"io"
	"os"
	"strings"
)

func main() {
	data, _ := io.ReadAll(os.Stdin)
	switch strings.TrimSpace(string(data)) {
	case "exit":
		os.Exit(1)
	case "text":
		_, _ = os.Stdout.WriteString("not json\n")
	case "outside":
		_, _ = os.Stdout.WriteString(`{"units":[{"name":"a","start":0,"end":3,"units":[{"name":"b","start":2,"end":5,"units":[]}]}]}`)
	case "overlap":
		_, _ = os.Stdout.WriteString(`{"units":[{"name":"a","start":0,"end":4,"units":[]},{"name":"b","start":3,"end":6,"units":[]}]}`)
	case "loop":
		for {
			_ = os.Getpid()
		}
	case "memory":
		var keep [][]byte
		for {
			keep = append(keep, make([]byte, 1<<24))
		}
	default:
		_, _ = os.Stdout.WriteString(`{"units":[{"name":"whole","start":0,"end":` + itoa(len(data)) + `,"units":[]}]}`)
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	return string(b)
}
