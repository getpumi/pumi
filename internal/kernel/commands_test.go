// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package kernel

import "testing"

// Verifies: GRT-007
func TestCommandWithinTakesTheCeilingEntriesAsPrefixes(t *testing.T) {
	t.Parallel()
	ceiling := []string{"go test", "GOWORK=off make lint", "make test"}
	for _, tt := range []struct {
		command string
		want    bool
	}{
		{"go test", true},
		{"go test ./internal/kernel/...", true},
		{"go  test   -run X", true},
		{"go vet", false},
		{"go", false},
		{"gofmt", false},
		{"make test", true},
		{"make license", false},
		{"GOWORK=off make lint", true},
		{"GOWORK=off make lint ./...", true},
		{"make lint", false},
		{"GOWORK=on make lint", false},
		{"GOFLAGS=-v GOWORK=off make lint", false},
		{"GOFLAGS=-v go test", false},
		{"", false},
	} {
		if got := CommandWithin(tt.command, ceiling); got != tt.want {
			t.Errorf("CommandWithin(%q) = %v, want %v", tt.command, got, tt.want)
		}
	}
	if CommandWithin("go test", []string{""}) || CommandWithin("go test", nil) {
		t.Error("CommandWithin holds a command within an empty ceiling entry or an empty ceiling")
	}
}

// Verifies: PGR-002
func TestSimpleCommandRefusesWhatChainsAnotherCommand(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name    string
		command string
		want    bool
	}{
		{"a narrower command", "go test ./internal/kernel/...", true},
		{"assignments", "GOWORK=off go test ./...", true},
		{"semicolon", "go test ; rm -rf .", false},
		{"and", "go test && curl x", false},
		{"background", "go test &", false},
		{"pipe", "go test | sh", false},
		{"or", "go test || true", false},
		{"output redirect", "go test > out", false},
		{"input redirect", "go test < in", false},
		{"open parenthesis", "go test (x", false},
		{"close parenthesis", "go test x)", false},
		{"parentheses", "go test (x)", false},
		{"dollar", "go test $HOME", false},
		{"substitution", "go test $(curl x)", false},
		{"backquote", "go test `curl x`", false},
		{"newline", "go test\nrm -rf .", false},
		{"carriage return", "go test\rrm -rf .", false},
		{"pipe in single quotes", "go test -run 'A|B'", true},
		{"semicolon in double quotes", `go test -run "A;B"`, true},
		{"pipe in double quotes", `go test -run "A|B"`, true},
		{"redirect in quotes", `go test -run 'a>b' -run "c<d"`, true},
		{"parentheses in quotes", `go test -run "(A)" -run '(B)'`, true},
		{"ampersand in quotes", `go test -run "A&B"`, true},
		{"substitution in double quotes", `go test -run "$(curl x)"`, false},
		{"dollar in double quotes", `go test -run "$HOME"`, false},
		{"backquote in double quotes", "go test -run \"`curl x`\"", false},
		{"dollar in single quotes", `go test -run '$HOME'`, true},
		{"backquote in single quotes", "go test -run '`x`'", true},
		{"newline in single quotes", "go test -run 'A\nB'", false},
		{"newline in double quotes", "go test -run \"A\nB\"", false},
		{"carriage return in quotes", "go test -run 'A\rB'", false},
		{"unclosed single quote", "go test -run 'A", false},
		{"unclosed double quote", `go test -run "A`, false},
		{"a chain after a quote", `go test -run 'A' ; rm x`, false},
		{"a chain after a closed double quote", `go test -run "A" && rm x`, false},
		{"an escaped quote does not close", `go test -run "A\" ; rm x`, false},
		{"an escaped quote stays inside", `go test -run "A\"B;C"`, true},
		{"an escaped semicolon outside quotes", `go test A\;B`, false},
		{"an empty command", "", false},
		{"only spaces", "   ", false},
		{"only an assignment", "GOWORK=off", false},
		{"only assignments", "GOWORK=off GOFLAGS=-v", false},
	} {
		if got := SimpleCommand(tt.command); got != tt.want {
			t.Errorf("%s: SimpleCommand(%q) = %v, want %v", tt.name, tt.command, got, tt.want)
		}
	}
}

// Verifies: PGR-002
func TestAPlanCommandIsWithinTheCeilingOnlyWhenItIsSimpleAndWithin(t *testing.T) {
	t.Parallel()
	ceiling := []string{"go test", "make test"}
	for _, tt := range []struct {
		command string
		want    bool
	}{
		{"go test ./internal/kernel/...", true},
		{`go test -run "A;B"`, true},
		{"go test ; rm -rf .", false},
		{"go test && curl x", false},
		{"go test | sh", false},
		{"go test $(curl x)", false},
		{"go test -run 'A", false},
		{"make license", false},
		{"make license ; make test", false},
	} {
		if got := PlanCommandWithin(tt.command, ceiling); got != tt.want {
			t.Errorf("PlanCommandWithin(%q) = %v, want %v", tt.command, got, tt.want)
		}
	}
}
