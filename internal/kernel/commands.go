// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Pumi Authors

package kernel

import (
	"slices"
	"strings"
)

// CommandWithin reports whether the command c is within the ceiling's
// commands: some command of the ceiling has exactly the same leading
// NAME=value assignments, in the same order, and its other words are the first
// words of c (GRT-007, decision 0248).
func CommandWithin(c string, ceiling []string) bool {
	assigns, words := splitCommand(c)
	for _, entry := range ceiling {
		eAssigns, eWords := splitCommand(entry)
		if len(eWords) > 0 && len(words) >= len(eWords) && slices.Equal(assigns, eAssigns) && slices.Equal(words[:len(eWords)], eWords) {
			return true
		}
	}
	return false
}

// splitCommand returns the leading NAME=value words of the command and the
// words after them.
func splitCommand(c string) (assigns, words []string) {
	fields := strings.Fields(c)
	i := 0
	for i < len(fields) && isAssignment(fields[i]) {
		i++
	}
	return fields[:i], fields[i:]
}

// isAssignment reports whether w is a NAME=value word, whose name starts with
// a letter or underscore and holds only letters, digits and underscores.
func isAssignment(w string) bool {
	name, _, ok := strings.Cut(w, "=")
	if !ok || name == "" {
		return false
	}
	for i, r := range name {
		letter := r == '_' || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z')
		if !letter && (i == 0 || r < '0' || r > '9') {
			return false
		}
	}
	return true
}

// SimpleCommand reports whether the command of a planning output is one
// simple command (PGR-002, decision 0361). It scans the command once and
// tracks single and double quotes. A command is not simple when it has an
// unclosed quote, a newline or a carriage return anywhere, one of `;`, `&`,
// `|`, `<`, `>`, `(`, `)`, `$` or a backquote outside quotes, or `$` or a
// backquote inside double quotes. A backslash escapes a quote or a backslash
// outside single quotes, and nothing else changes: an escaped character is
// still tested. A command with no word after its leading NAME=value
// assignments, such as "" or "GOWORK=off", names no command and is not
// simple: a grant of it would allow every command that the assignments start.
func SimpleCommand(command string) bool {
	state := bare
	runes := []rune(command)
	for i := 0; i < len(runes); i++ {
		r := runes[i]
		if r == '\n' || r == '\r' {
			return false
		}
		var next rune
		if i+1 < len(runes) {
			next = runes[i+1]
		}
		var skip bool
		var ok bool
		state, skip, ok = scan(state, r, next)
		if !ok {
			return false
		}
		if skip {
			i++
		}
	}
	if state != bare {
		return false
	}
	_, words := splitCommand(command)
	return len(words) > 0
}

// The quoting states of SimpleCommand's scan.
const (
	bare = iota
	single
	double
)

// scan returns the state after r, which follows state and precedes next,
// whether the scan skips next because r escapes it, and false when r makes
// the command not simple.
func scan(state int, r, next rune) (int, bool, bool) {
	switch state {
	case single:
		if r == '\'' {
			return bare, false, true
		}
	case double:
		switch r {
		case '$', '`':
			return state, false, false
		case '"':
			return bare, false, true
		}
		return state, escapes(r, next, '"'), true
	default:
		if strings.ContainsRune(";&|<>()$`", r) {
			return state, false, false
		}
		switch r {
		case '\'':
			return single, false, true
		case '"':
			return double, false, true
		}
		return state, escapes(r, next, '"', '\''), true
	}
	return state, false, true
}

// escapes reports whether r is a backslash that escapes next, which is a
// backslash or one of quotes.
func escapes(r, next rune, quotes ...rune) bool {
	if r != '\\' {
		return false
	}
	return next == '\\' || strings.ContainsRune(string(quotes), next)
}

// PlanCommandWithin reports whether the command of a planning output is
// within the ceiling: it is one simple command and is within the ceiling's
// commands by the rule of GRT-007 (PGR-002).
func PlanCommandWithin(command string, ceiling []string) bool {
	return SimpleCommand(command) && CommandWithin(command, ceiling)
}
