// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

// Command misbehave is a parser module for the tests that does what the file
// it reads says: exit, text, outside, overlap, empty, extra, chatty, digits,
// loop, memory, or a good index of the whole file.
package main

import (
	"io"
	"os"
	"strconv"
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
	case "empty":
		_, _ = os.Stdout.WriteString(`{"units":[{"name":"a","start":2,"end":2,"units":[]}]}`)
	case "extra":
		_, _ = os.Stdout.WriteString(`{"units":[],"kind":"go"}`)
	case "chatty":
		_, _ = os.Stdout.WriteString(strings.Repeat(" ", 1<<16))
		os.Exit(3)
	case "digits":
		// A unit named 1 at the second position, after an unnamed unit.
		_, _ = os.Stdout.WriteString(`{"units":[{"name":"","start":0,"end":2,"units":[]},{"name":"1","start":3,"end":6,"units":[]}]}`)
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
		_, _ = os.Stdout.WriteString(`{"units":[{"name":"whole","start":0,"end":` + strconv.Itoa(len(data)) + `,"units":[]}]}`)
	}
}
