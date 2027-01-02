// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

// Package lines splits any text into the runs of lines that are not blank,
// then each line: the parser of a file type with no other parser
// (quote-index QIX-002).
package lines

import (
	"strings"

	"form31.dev/form31/internal/runner/quote/unit"
)

// Line is one line of a text: the offset of its first byte and of the byte
// after its last, without the line break.
type Line struct{ Start, End int }

// Of returns the lines of data, without a last empty line after a final line
// break.
func Of(data []byte) []Line {
	var out []Line
	start := 0
	for i, b := range data {
		if b == '\n' {
			end := i
			if end > start && data[end-1] == '\r' {
				end--
			}
			out = append(out, Line{start, end})
			start = i + 1
		}
	}
	if start < len(data) {
		out = append(out, Line{start, len(data)})
	}
	return out
}

// Blank reports whether the line l of data holds only white space.
func Blank(data []byte, l Line) bool {
	return strings.TrimSpace(string(data[l.Start:l.End])) == ""
}

// Units returns the runs of lines of data that are not blank, each holding
// its lines.
func Units(data []byte) []unit.Unit {
	var out []unit.Unit
	var run []unit.Unit
	flush := func() {
		if len(run) > 0 {
			out = append(out, unit.Unit{Start: run[0].Start, End: run[len(run)-1].End, Units: run})
			run = nil
		}
	}
	for _, l := range Of(data) {
		if Blank(data, l) {
			flush()
			continue
		}
		run = append(run, unit.Unit{Start: l.Start, End: l.End})
	}
	flush()
	return out
}
