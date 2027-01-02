// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package golang_test

import (
	"strings"
	"testing"

	"form31.dev/form31/internal/runner/quote/golang"
	"form31.dev/form31/internal/runner/quote/unit"
)

const src = `// Package p is a test.
package p

import "errors"

// changedPaths lists paths.
func changedPaths(changes []string, err error) ([]string, error) {
	out := []string{}
	if err != nil {
		return nil, err
	}
	for _, c := range changes {
		out = append(out, c)
	}
	switch len(out) {
	case 0:
		return nil, errors.New("none")
	default:
	}
	return out, nil
}

type T struct {
	A int
	B string
}

func (t *T) Get() int { return t.A }

var (
	x = 1
	y = 2
)
`

func text(u unit.Unit) string { return src[u.Start:u.End] }

// Verifies: QIX-002
func TestTheGoParserSplitsDeclarationsAndStatements(t *testing.T) {
	t.Parallel()
	units, err := golang.Units([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, u := range units {
		names = append(names, u.Name)
	}
	if got, want := strings.Join(names, ","), "import,changedPaths,T,T.Get,"; got != want {
		t.Fatalf("the top units are %q, want %q", got, want)
	}
	f := units[1]
	if !strings.HasPrefix(text(f), "func changedPaths(") || !strings.HasSuffix(text(f), "return out, nil\n}") {
		t.Fatalf("the function's unit is %q, want it from func to its closing brace", text(f))
	}
	if len(f.Units) != 5 {
		t.Fatalf("the function has %d statements, want 5", len(f.Units))
	}
	ifStmt := f.Units[1]
	if len(ifStmt.Units) != 1 || text(ifStmt.Units[0]) != "return nil, err" {
		t.Fatalf("the if statement holds %+v, want its return", ifStmt.Units)
	}
	sw := f.Units[3]
	if len(sw.Units) != 2 || !strings.HasPrefix(text(sw.Units[0]), "case 0:") || len(sw.Units[0].Units) != 1 {
		t.Fatalf("the switch holds %+v, want two clauses, the first with one statement", sw.Units)
	}
	if typ := units[2]; len(typ.Units) != 2 || text(typ.Units[0]) != "A int" {
		t.Fatalf("the struct holds %+v, want its two fields", typ.Units)
	}
	if v := units[4]; len(v.Units) != 2 || text(v.Units[1]) != "y = 2" {
		t.Fatalf("the var block holds %+v, want its two specs", v.Units)
	}
}

// Verifies: QIX-001
func TestAGoFileThatDoesNotParseCannotBeIndexed(t *testing.T) {
	t.Parallel()
	if _, err := golang.Units([]byte("package p\nfunc {")); err == nil {
		t.Fatal("a file with a syntax error was indexed")
	}
}
