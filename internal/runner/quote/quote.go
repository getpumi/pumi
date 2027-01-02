// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

// Package quote indexes a file into units with a parser, a WebAssembly
// module, and resolves the units that a judge cites (quote-index QIX-001 to
// QIX-004, decisions 0602 to 0605). The runner and form31-quote both use it, so
// that what a judge saw and what Form 31 checks come from the same code.
package quote

import (
	"bytes"
	"context"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/imports/wasi_snapshot_preview1"
	"github.com/tetratelabs/wazero/sys"

	"form31.dev/form31/internal/runner/quote/lines"
	"form31.dev/form31/internal/runner/quote/unit"
)

// The limits of one run of a parser (quote-index QIX-001).
const (
	memoryPages = 4096 // 256 MiB of 64 KiB pages
	parserTime  = time.Minute
	outputLimit = 64 << 20
)

//go:embed wasm/go.wasm wasm/markdown.wasm wasm/lines.wasm
var builtins embed.FS

// Parser is a parser module: its name, which is the path of a project's
// module or the name of one of Form 31's own, its bytes and their SHA-256.
type Parser struct {
	Name   string
	Module []byte
}

// SHA256 returns the SHA-256 of the module, in hex.
func (p Parser) SHA256() string {
	sum := sha256.Sum256(p.Module)
	return hex.EncodeToString(sum[:])
}

// Builtins are the names of Form 31's own parsers (quote-index QIX-002).
var Builtins = []string{"go", "markdown", "lines"}

// Builtin returns Form 31's own parser of the name, go, markdown or lines.
func Builtin(name string) Parser {
	data, err := builtins.ReadFile("wasm/" + name + ".wasm")
	if err != nil {
		panic(fmt.Sprintf("no built-in parser %q", name))
	}
	return Parser{Name: name, Module: data}
}

// Rule maps a path glob to a parser.
type Rule struct {
	Glob   string
	Parser Parser
}

// Parsers chooses the parser of a path: the first rule whose glob matches,
// then *.go, *.md and lines (quote-index QIX-003).
type Parsers struct{ rules []Rule }

// NewParsers returns the parsers of a project's rules, followed by Form 31's
// own.
func NewParsers(project []Rule) Parsers {
	rules := slices.Clone(project)
	rules = append(rules, Rule{Glob: "*.go", Parser: Builtin("go")}, Rule{Glob: "*.md", Parser: Builtin("markdown")})
	return Parsers{rules: rules}
}

// For returns the parser of the slash-separated path p. A glob without a
// slash matches the path's last element, one with a slash the whole path.
func (ps Parsers) For(p string) Parser {
	for _, r := range ps.rules {
		target := p
		if !strings.Contains(r.Glob, "/") {
			target = path.Base(p)
		}
		if ok, _ := path.Match(r.Glob, target); ok {
			return r.Parser
		}
	}
	return Builtin("lines")
}

// Host runs parser modules in one WebAssembly runtime and keeps each module
// compiled.
type Host struct {
	// Time is the most a parser may run, a minute unless a test sets it.
	Time time.Duration
	// OutputLimit is the most a parser may write to its standard output,
	// 64 MiB unless a test sets it.
	OutputLimit int

	runtime  wazero.Runtime
	mu       sync.Mutex
	compiled map[string]wazero.CompiledModule
}

// newRuntime serializes the making of runtimes: wazero v1.12.0 reads and
// writes its version in a global without a lock when it makes one, which the
// race detector reports when two hosts are made at once.
var newRuntime sync.Mutex

// compilations is the process's cache of compiled modules, which every host
// shares, so that a process compiles each module once however many hosts it
// makes, as the runner does for each judge's run.
var compilations = wazero.NewCompilationCache()

// NewHost returns a host. It runs modules with wazero's interpreter, which
// compiles Form 31's Go parser in about a tenth of a second where its compiler
// takes about a second, and form31-quote is a new process for each call.
func NewHost(ctx context.Context) (*Host, error) {
	newRuntime.Lock()
	defer newRuntime.Unlock()
	config := wazero.NewRuntimeConfigInterpreter().WithMemoryLimitPages(memoryPages).WithCloseOnContextDone(true).
		WithCompilationCache(compilations)
	r := wazero.NewRuntimeWithConfig(ctx, config)
	if _, err := wasi_snapshot_preview1.Instantiate(ctx, r); err != nil {
		_ = r.Close(ctx)
		return nil, fmt.Errorf("the WASI functions: %w", err)
	}
	return &Host{Time: parserTime, OutputLimit: outputLimit, runtime: r, compiled: map[string]wazero.CompiledModule{}}, nil
}

// Close closes the runtime.
func (h *Host) Close(ctx context.Context) error { return h.runtime.Close(ctx) }

// compile returns the compiled module of p.
func (h *Host) compile(ctx context.Context, p Parser) (wazero.CompiledModule, error) {
	key := p.SHA256()
	h.mu.Lock()
	defer h.mu.Unlock()
	if m, ok := h.compiled[key]; ok {
		return m, nil
	}
	m, err := h.runtime.CompileModule(ctx, p.Module)
	if err != nil {
		return nil, fmt.Errorf("the parser %s is not a WebAssembly module: %w", p.Name, err)
	}
	h.compiled[key] = m
	return m, nil
}

// limited is a writer that refuses more than its limit and remembers that it
// did, since the parser, not Index, sees the error of the write.
type limited struct {
	buf      bytes.Buffer
	limit    int
	exceeded bool
}

func (l *limited) Write(p []byte) (int, error) {
	if l.buf.Len()+len(p) > l.limit {
		l.exceeded = true
		return 0, errors.New("the parser wrote too much")
	}
	return l.buf.Write(p)
}

// Index runs the parser p on data, with nothing but data on its standard
// input, and returns the file's units with their IDs and lines, or why the
// file cannot be indexed (quote-index QIX-001).
func (h *Host) Index(ctx context.Context, p Parser, data []byte) (*Index, error) {
	if p.Module == nil {
		return nil, fmt.Errorf("the plan's base commit does not hold the parser %s", p.Name)
	}
	m, err := h.compile(ctx, p)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, h.Time)
	defer cancel()
	stdout := &limited{limit: h.OutputLimit}
	stderr := &limited{limit: 4096}
	config := wazero.NewModuleConfig().WithName("").WithStdin(bytes.NewReader(data)).WithStdout(stdout).WithStderr(stderr)
	mod, err := h.runtime.InstantiateModule(ctx, m, config)
	if mod != nil {
		_ = mod.Close(context.WithoutCancel(ctx))
	}
	var exit *sys.ExitError
	switch {
	case stdout.exceeded:
		return nil, fmt.Errorf("the parser %s wrote more than %d bytes", p.Name, h.OutputLimit)
	case ctx.Err() != nil:
		return nil, fmt.Errorf("the parser %s ran past its time of %v", p.Name, h.Time)
	case errors.As(err, &exit) && exit.ExitCode() != 0:
		return nil, fmt.Errorf("the parser %s ended with exit status %d: %s", p.Name, exit.ExitCode(), strings.TrimSpace(stderr.buf.String()))
	case err != nil && !errors.As(err, &exit):
		return nil, fmt.Errorf("the parser %s failed: %w", p.Name, err)
	}
	var out unit.Index
	dec := json.NewDecoder(&stdout.buf)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&out); err != nil {
		return nil, fmt.Errorf("the parser %s did not write its units as JSON: %w", p.Name, err)
	}
	return newIndex(data, out.Units)
}

// Index is a file's units, with their IDs and lines.
type Index struct {
	Data  []byte
	Units []*Unit
}

// Unit is a unit of an index.
type Unit struct {
	ID, Name            string
	Start, End          int
	FirstLine, LastLine int
	Units               []*Unit
}

// newIndex checks the parser's units and gives each its ID and lines.
func newIndex(data []byte, units []unit.Unit) (*Index, error) {
	starts := lineStarts(data)
	ix := &Index{Data: data}
	var err error
	ix.Units, err = build(starts, units, "", 0, len(data))
	if err != nil {
		return nil, err
	}
	return ix, nil
}

// lineStarts returns the offset of the first byte of each line of data.
func lineStarts(data []byte) []int {
	starts := []int{0}
	for _, l := range lines.Of(data) {
		if l.Start > 0 {
			starts = append(starts, l.Start)
		}
	}
	return starts
}

// lineOf returns the line, counted from 1, that the offset is on.
func lineOf(starts []int, offset int) int {
	i, found := slices.BinarySearch(starts, offset)
	if found {
		return i + 1
	}
	return i
}

// build checks that the units lie in order, without overlap, within the
// parent's start and end, and gives them IDs under the parent's ID prefix.
func build(starts []int, units []unit.Unit, prefix string, lo, hi int) ([]*Unit, error) {
	names := map[string]int{}
	for _, u := range units {
		names[u.Name]++
	}
	out := make([]*Unit, 0, len(units))
	prev := lo
	for i, u := range units {
		switch {
		case u.Start < lo || u.End > hi || u.Start >= u.End:
			return nil, fmt.Errorf("the unit %q, bytes %d to %d, lies outside its parent, bytes %d to %d, or is empty", u.Name, u.Start, u.End, lo, hi)
		case u.Start < prev:
			return nil, fmt.Errorf("the unit %q, from byte %d, overlaps the unit before it, which ends at byte %d", u.Name, u.Start, prev)
		}
		prev = u.End
		id := strconv.Itoa(i + 1)
		if namesUnit(u.Name) && names[u.Name] == 1 {
			id = u.Name
		}
		id = prefix + id
		children, err := build(starts, u.Units, id+"/", u.Start, u.End)
		if err != nil {
			return nil, err
		}
		out = append(out, &Unit{ID: id, Name: u.Name, Start: u.Start, End: u.End, FirstLine: lineOf(starts, u.Start), LastLine: lineOf(starts, u.End-1), Units: children})
	}
	return out, nil
}

// namesUnit reports whether a unit's name can be its ID: it is not empty,
// holds no /, which joins IDs, and is not only digits, which a position's ID
// is, so that a heading named 1 never takes the ID of the first unit.
func namesUnit(name string) bool {
	if name == "" || strings.Contains(name, "/") {
		return false
	}
	return strings.ContainsFunc(name, func(r rune) bool { return r < '0' || r > '9' })
}

// Text returns the text of a unit.
func (ix *Index) Text(u *Unit) string { return string(ix.Data[u.Start:u.End]) }

// Find returns the unit with the ID, or nil.
func (ix *Index) Find(id string) *Unit {
	u, _, _ := ix.find(id)
	return u
}

// find returns the unit with the ID, its siblings and its place among them.
func (ix *Index) find(id string) (*Unit, []*Unit, int) {
	siblings := ix.Units
	parts := strings.Split(id, "/")
	for n := range parts {
		prefix := strings.Join(parts[:n+1], "/")
		i := slices.IndexFunc(siblings, func(u *Unit) bool { return u.ID == prefix })
		if i < 0 {
			return nil, nil, -1
		}
		if n == len(parts)-1 {
			return siblings[i], siblings, i
		}
		siblings = siblings[i].Units
	}
	return nil, nil, -1
}

// Span is the text and lines of a quote.
type Span struct {
	Text                string
	FirstLine, LastLine int
}

// Resolve returns the span of the unit first, or of the run from first to
// last when last is not empty: siblings, first before last (quote-index
// QIX-004, judging-evidence EVD-010).
func (ix *Index) Resolve(first, last string) (Span, error) {
	u, siblings, i := ix.find(first)
	if u == nil {
		return Span{}, fmt.Errorf("the file has no unit %q", first)
	}
	end := u
	if last != "" && last != first {
		j := slices.IndexFunc(siblings, func(s *Unit) bool { return s.ID == last })
		switch {
		case j < 0:
			return Span{}, fmt.Errorf("the unit %q is not a sibling of %q", last, first)
		case j < i:
			return Span{}, fmt.Errorf("the unit %q comes before %q", last, first)
		}
		end = siblings[j]
	}
	return Span{Text: string(ix.Data[u.Start:end.End]), FirstLine: u.FirstLine, LastLine: end.LastLine}, nil
}
