// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

// Package unit holds a unit of a file as a parser writes it, and writes the
// units as a parser module does (quote-index QIX-001).
package unit

import (
	"io"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Unit is one piece of a file: a name, which may be empty, the byte offsets
// of its first byte and of the byte after its last, and the units inside it.
type Unit struct {
	Name  string `json:"name"`
	Start int    `json:"start"`
	End   int    `json:"end"`
	Units []Unit `json:"units"`
}

// Index is what a parser module writes on standard output.
type Index struct {
	Units []Unit `json:"units"`
}

// Write writes units to w as a parser module does. It writes the JSON
// itself, without encoding/json, which keeps the modules small.
func Write(w io.Writer, units []Unit) error {
	var b []byte
	b = append(b, `{"units":`...)
	b = appendUnits(b, units)
	b = append(b, "}\n"...)
	_, err := w.Write(b)
	return err
}

func appendUnits(b []byte, units []Unit) []byte {
	b = append(b, '[')
	for i, u := range units {
		if i > 0 {
			b = append(b, ',')
		}
		b = append(b, `{"name":`...)
		b = appendString(b, u.Name)
		b = append(b, `,"start":`...)
		b = strconv.AppendInt(b, int64(u.Start), 10)
		b = append(b, `,"end":`...)
		b = strconv.AppendInt(b, int64(u.End), 10)
		b = append(b, `,"units":`...)
		b = appendUnits(b, u.Units)
		b = append(b, '}')
	}
	return append(b, ']')
}

// appendString appends s as a JSON string, escaping the quote, the backslash
// and every control character, and writing anything that is not valid UTF-8
// as U+FFFD.
func appendString(b []byte, s string) []byte {
	const hex = "0123456789abcdef"
	b = append(b, '"')
	for _, r := range strings.ToValidUTF8(s, "\uFFFD") {
		switch {
		case r == '"' || r == '\\':
			b = append(b, '\\', byte(r))
		case r < 0x20:
			b = append(b, '\\', 'u', '0', '0', hex[r>>4], hex[r&0xf])
		default:
			b = utf8.AppendRune(b, r)
		}
	}
	return append(b, '"')
}
