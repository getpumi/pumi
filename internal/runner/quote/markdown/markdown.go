// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

// Package markdown splits a Markdown file into its headings, each holding
// what follows it up to the next heading of its level or higher, then the
// blocks, then the items of a list (quote-index QIX-002). It reads ATX
// headings, paragraphs, lists, fenced code and block quotes, which is what
// Form 31's documents use.
package markdown

import (
	"regexp"
	"strings"

	"form31.dev/form31/internal/runner/quote/lines"
	"form31.dev/form31/internal/runner/quote/unit"
)

var (
	heading = regexp.MustCompile(`^ {0,3}(#{1,6})(?:[ \t]+(.*?))?(?:[ \t]+#+)?[ \t]*$`)
	item    = regexp.MustCompile(`^( {0,3})([-*+]|[0-9]{1,9}[.)])([ \t]|$)`)
	fence   = regexp.MustCompile("^ {0,3}(```+|~~~+)")
)

// kind is what a line starts.
type kind int

const (
	blank kind = iota
	text
	head
	listItem
	fenceLine
	quoteLine
)

// doc is the text and its lines.
type doc struct {
	data  []byte
	lines []lines.Line
}

func (d *doc) line(i int) string { return string(d.data[d.lines[i].Start:d.lines[i].End]) }

func (d *doc) kindOf(i int) kind {
	l := d.line(i)
	switch {
	case strings.TrimSpace(l) == "":
		return blank
	case heading.MatchString(l):
		return head
	case fence.MatchString(l):
		return fenceLine
	case strings.HasPrefix(strings.TrimLeft(l, " "), ">"):
		return quoteLine
	case item.MatchString(l):
		return listItem
	}
	return text
}

// Units returns the units of the Markdown text data.
func Units(data []byte) []unit.Unit {
	d := &doc{data: data, lines: lines.Of(data)}
	units, _ := d.section(0, 0)
	return units
}

// level returns the level of a heading line, 0 for another line.
func (d *doc) level(i int) int {
	if d.kindOf(i) != head {
		return 0
	}
	return len(heading.FindStringSubmatch(d.line(i))[1])
}

// section returns the units from line i up to the first heading of the
// level or higher, for a level above 0, and the line after them.
func (d *doc) section(i, level int) ([]unit.Unit, int) {
	var out []unit.Unit
	for i < len(d.lines) {
		switch d.kindOf(i) {
		case blank:
			i++
		case head:
			l := d.level(i)
			if level > 0 && l <= level {
				return out, i
			}
			name := strings.TrimSpace(heading.FindStringSubmatch(d.line(i))[2])
			inner, next := d.section(i+1, l)
			out = append(out, unit.Unit{Name: name, Start: d.lines[i].Start, End: d.lastEnd(i, next), Units: inner})
			i = next
		case text, listItem, fenceLine, quoteLine:
			var u unit.Unit
			u, i = d.block(i)
			out = append(out, u)
		}
	}
	return out, i
}

// lastEnd returns the end of the last line from first, and before next,
// that is not blank.
func (d *doc) lastEnd(first, next int) int {
	for j := next - 1; j > first; j-- {
		if d.kindOf(j) != blank {
			return d.lines[j].End
		}
	}
	return d.lines[first].End
}

// block returns the block that starts on line i, which is not blank or a
// heading, and the line after it.
func (d *doc) block(i int) (unit.Unit, int) {
	start := i
	switch d.kindOf(i) {
	case fenceLine:
		marker := fence.FindStringSubmatch(d.line(i))[1]
		j := i + 1
		for j < len(d.lines) && !closesFence(d.line(j), marker) {
			j++
		}
		if j < len(d.lines) {
			j++
		}
		return unit.Unit{Start: d.lines[start].Start, End: d.lines[j-1].End}, j
	case quoteLine:
		j := i
		for j < len(d.lines) && d.kindOf(j) == quoteLine {
			j++
		}
		return unit.Unit{Start: d.lines[start].Start, End: d.lines[j-1].End}, j
	case listItem:
		return d.list(i)
	case blank, text, head:
	}
	j := i
	for j < len(d.lines) && d.kindOf(j) == text {
		j++
	}
	return unit.Unit{Start: d.lines[start].Start, End: d.lines[j-1].End}, j
}

// list returns the list that starts on line i and the line after it.
func (d *doc) list(i int) (unit.Unit, int) {
	indent := len(item.FindStringSubmatch(d.line(i))[1])
	var items []unit.Unit
	j := i
	for j < len(d.lines) {
		first := j
		j = d.itemEnd(j+1, indent)
		items = append(items, unit.Unit{Start: d.lines[first].Start, End: d.lastEnd(first, j)})
		if j >= len(d.lines) || !d.isItemAt(j, indent) {
			break
		}
	}
	return unit.Unit{Start: items[0].Start, End: items[len(items)-1].End, Units: items}, j
}

// itemEnd returns the line after the item of the list at the indent whose
// second line is j. An item runs up to the next item at the list's indent; a
// line after a blank line belongs to the list only when it is an item or
// indented.
func (d *doc) itemEnd(j, indent int) int {
	for j < len(d.lines) {
		k := d.kindOf(j)
		if k == blank {
			next := d.afterBlanks(j)
			if next < len(d.lines) && (d.isItemAt(next, indent) || d.indented(next, indent)) {
				j = next
				continue
			}
			return j
		}
		if d.isItemAt(j, indent) || k == head || (k != text && k != listItem && !d.indented(j, indent)) {
			return j
		}
		j++
	}
	return j
}

// afterBlanks returns the first line from j that is not blank.
func (d *doc) afterBlanks(j int) int {
	for j < len(d.lines) && d.kindOf(j) == blank {
		j++
	}
	return j
}

// closesFence reports whether the line closes the fence opened by marker: up
// to three spaces, the marker's character at least as many times as the
// marker, and nothing but blanks after it, so that a line such as ```go
// inside a ``` fence does not close it.
func closesFence(line, marker string) bool {
	rest := strings.TrimLeft(line, " ")
	if len(line)-len(rest) > 3 {
		return false
	}
	n := len(rest) - len(strings.TrimLeft(rest, marker[:1]))
	return n >= len(marker) && strings.TrimSpace(rest[n:]) == ""
}

// isItemAt reports whether line j is a list item at the indent.
func (d *doc) isItemAt(j, indent int) bool {
	m := item.FindStringSubmatch(d.line(j))
	return m != nil && len(m[1]) == indent
}

// indented reports whether line j is indented past the list's indent.
func (d *doc) indented(j, indent int) bool {
	l := d.line(j)
	return len(l)-len(strings.TrimLeft(l, " \t")) > indent
}
