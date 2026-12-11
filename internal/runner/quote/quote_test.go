// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Pumi Authors

package quote_test

import (
	"context"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"getpumi.dev/pumi/internal/runner/quote"
	"getpumi.dev/pumi/internal/runner/quote/golang"
	"getpumi.dev/pumi/internal/runner/quote/unit"
)

const goSource = `package p

func f(err error) error {
	x := 1
	if err != nil {
		return err
	}
	_ = x
	return nil
}
`

var (
	sharedOnce sync.Once
	shared     *quote.Host
	sharedErr  error
)

// host returns the host that the tests share, so that each module is
// compiled once.
func host(t *testing.T) *quote.Host {
	t.Helper()
	sharedOnce.Do(func() { shared, sharedErr = quote.NewHost(context.Background()) })
	if sharedErr != nil {
		t.Fatal(sharedErr)
	}
	return shared
}

// ownHost returns a host for one test, closed at its end.
func ownHost(t *testing.T) *quote.Host {
	t.Helper()
	h, err := quote.NewHost(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = h.Close(context.Background()) })
	return h
}

// Verifies: QIX-001, QIX-002
func TestTheBuiltModuleIndexesAsThePackageDoes(t *testing.T) {
	t.Parallel()
	h := host(t)
	ix, err := h.Index(t.Context(), quote.Builtin("go"), []byte(goSource))
	if err != nil {
		t.Fatal(err)
	}
	want, err := golang.Units([]byte(goSource))
	if err != nil {
		t.Fatal(err)
	}
	if got := plain(ix.Units); !reflect.DeepEqual(got, norm(want)) {
		t.Fatalf("the module's units are %+v, want %+v", got, want)
	}
	again, err := h.Index(t.Context(), quote.Builtin("go"), []byte(goSource))
	if err != nil || !reflect.DeepEqual(again, ix) {
		t.Fatalf("a second index differs: %+v, %v", again, err)
	}
}

// plain turns indexed units back into a parser's units.
func plain(units []*quote.Unit) []unit.Unit {
	if len(units) == 0 {
		return nil
	}
	out := make([]unit.Unit, 0, len(units))
	for _, u := range units {
		out = append(out, unit.Unit{Name: u.Name, Start: u.Start, End: u.End, Units: plain(u.Units)})
	}
	return out
}

// norm gives every empty list of units as nil.
func norm(units []unit.Unit) []unit.Unit {
	if len(units) == 0 {
		return nil
	}
	out := make([]unit.Unit, len(units))
	for i, u := range units {
		u.Units = norm(u.Units)
		out[i] = u
	}
	return out
}

// Verifies: QIX-004
func TestUnitIDsAreNamesThenPositions(t *testing.T) {
	t.Parallel()
	ix, err := host(t).Index(t.Context(), quote.Builtin("go"), []byte(goSource))
	if err != nil {
		t.Fatal(err)
	}
	u := ix.Find("f/2/1")
	if u == nil || ix.Text(u) != "return err" || u.FirstLine != 6 || u.LastLine != 6 {
		t.Fatalf("f/2/1 is %+v, want the return on line 6", u)
	}
	if f := ix.Find("f"); f == nil || f.FirstLine != 3 || f.LastLine != 10 {
		t.Fatalf("f is %+v, want lines 3 to 10", f)
	}
	md, err := host(t).Index(t.Context(), quote.Builtin("markdown"), []byte("## Notes\n\na\n\n## Notes\n\nb\n\n## A/B\n\nc\n"))
	if err != nil {
		t.Fatal(err)
	}
	if md.Find("Notes") != nil || md.Find("1/1") == nil || md.Text(md.Find("2/1")) != "b" || md.Find("3") == nil {
		t.Fatalf("the units of duplicate names and a name with / are %+v", md.Units)
	}
}

// Verifies: QIX-004
func TestAQuoteResolvesOneUnitOrARunOfSiblings(t *testing.T) {
	t.Parallel()
	ix, err := host(t).Index(t.Context(), quote.Builtin("go"), []byte(goSource))
	if err != nil {
		t.Fatal(err)
	}
	span, err := ix.Resolve("f/2", "f/4")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(span.Text, "if err != nil {") || !strings.HasSuffix(span.Text, "return nil") || span.FirstLine != 5 || span.LastLine != 9 {
		t.Fatalf("the run is %+v", span)
	}
	for _, c := range [][2]string{{"f/9", ""}, {"f/3", "f/2"}, {"f/2", "f/2/1"}, {"f", "f/2"}} {
		if _, err := ix.Resolve(c[0], c[1]); err == nil {
			t.Errorf("Resolve(%q, %q) resolved", c[0], c[1])
		}
	}
}

// Verifies: QIX-003
func TestTheFirstMatchingGlobChoosesTheParser(t *testing.T) {
	t.Parallel()
	sql := quote.Parser{Name: ".pumi/parsers/sql.wasm", Module: []byte("x")}
	p := quote.NewParsers([]quote.Rule{{Glob: "*.sql", Parser: sql}, {Glob: "docs/*.md", Parser: quote.Builtin("lines")}})
	for path, want := range map[string]string{
		"db/a.sql": ".pumi/parsers/sql.wasm", "a.go": "go", "x/README.md": "markdown", "docs/a.md": "lines", "Makefile": "lines",
	} {
		if got := p.For(path).Name; got != want {
			t.Errorf("the parser of %s is %s, want %s", path, got, want)
		}
	}
}

var (
	misbehaveOnce sync.Once
	misbehave     []byte
)

// misbehaving builds the test module in testdata/misbehave once.
func misbehaving(t *testing.T) quote.Parser {
	t.Helper()
	misbehaveOnce.Do(func() {
		misbehave = buildModule(t, filepath.Join("testdata", "misbehave"))
	})
	if misbehave == nil {
		t.Fatal("the test module in testdata/misbehave did not build")
	}
	return quote.Parser{Name: "misbehave", Module: misbehave}
}

// Verifies: QIX-001
// Slow: it builds a WebAssembly module with the go command, about two seconds.
func TestAModuleThatMisbehavesCannotIndex(t *testing.T) {
	t.Parallel()
	h := ownHost(t)
	h.Time = time.Second
	p := misbehaving(t)
	if _, err := h.Index(t.Context(), p, []byte("fine")); err != nil {
		t.Fatalf("a good index failed: %v", err)
	}
	for input, want := range map[string]string{
		"exit": "exit", "text": "JSON", "outside": "outside", "overlap": "overlap", "loop": "time", "memory": "",
	} {
		_, err := h.Index(t.Context(), p, []byte(input))
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("the input %q gave %v, want an error with %q", input, err, want)
		}
	}
}
