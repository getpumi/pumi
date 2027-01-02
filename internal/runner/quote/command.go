// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package quote

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// Name is the name of the program that judges run (quote-index QIX-005).
const Name = "form31-quote"

// HandoffFlag names the run's handoff document in place of a path.
const HandoffFlag = "--handoff"

// The files of the directory of form31-quote.
const (
	manifestFile = "manifest.json"
	handoffFile  = "handoff.md"
	parsersDir   = "parsers"
)

// Setup is what the directory of form31-quote holds for one run: the program
// that the link form31-quote names, the workspace whose paths it reads, the
// handoff document's Markdown, or none, and the project's parsers.
type Setup struct {
	Program   string
	Workspace string
	Handoff   string
	Rules     []Rule
}

// manifest is the JSON that tells form31-quote the run's workspace, handoff
// document and parsers.
type manifest struct {
	Workspace string         `json:"workspace"`
	Handoff   bool           `json:"handoff"`
	Rules     []manifestRule `json:"rules"`
}

// manifestRule is a project's rule, with the file that holds its module, or
// none when the base commit does not hold it.
type manifestRule struct {
	Glob string `json:"glob"`
	Name string `json:"name"`
	File string `json:"file"`
}

// WriteDir makes the directory dir for form31-quote: a link named form31-quote
// to the program, the manifest, the project's modules and the handoff
// document, read-only (quote-index QIX-005, QIX-006).
func WriteDir(dir string, s Setup) error {
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	if err := root.Mkdir(parsersDir, 0o750); err != nil {
		return err
	}
	m := manifest{Workspace: s.Workspace, Handoff: s.Handoff != "", Rules: []manifestRule{}}
	for i, r := range s.Rules {
		rule := manifestRule{Glob: r.Glob, Name: r.Parser.Name}
		if r.Parser.Module != nil {
			rule.File = parsersDir + "/" + strconv.Itoa(i+1) + ".wasm"
			if err := root.WriteFile(rule.File, r.Parser.Module, 0o444); err != nil {
				return err
			}
		}
		m.Rules = append(m.Rules, rule)
	}
	if s.Handoff != "" {
		if err := root.WriteFile(handoffFile, []byte(s.Handoff), 0o444); err != nil {
			return err
		}
	}
	data, err := json.Marshal(m)
	if err != nil {
		return err
	}
	if err := root.WriteFile(manifestFile, data, 0o444); err != nil {
		return err
	}
	return root.Symlink(s.Program, Name)
}

// Dir is the directory of form31-quote as WriteDir wrote it.
type Dir struct {
	Workspace string
	Parsers   Parsers
	dir       string
	handoff   bool
}

// LoadDir reads the directory of form31-quote.
func LoadDir(dir string) (*Dir, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer func() { _ = root.Close() }()
	data, err := root.ReadFile(manifestFile)
	if err != nil {
		return nil, fmt.Errorf("%s has no manifest: %w", dir, err)
	}
	var m manifest
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, fmt.Errorf("the manifest of %s: %w", dir, err)
	}
	var rules []Rule
	for _, r := range m.Rules {
		p := Parser{Name: r.Name}
		if r.File != "" {
			if p.Module, err = root.ReadFile(r.File); err != nil {
				return nil, err
			}
		}
		rules = append(rules, Rule{Glob: r.Glob, Parser: p})
	}
	return &Dir{Workspace: m.Workspace, Parsers: NewParsers(rules), dir: dir, handoff: m.Handoff}, nil
}

// File returns the bytes and the parser of the file at the slash-separated
// path of the workspace, or of the handoff document for HandoffFlag.
func (d *Dir) File(path string) ([]byte, Parser, error) {
	if path == HandoffFlag {
		if !d.handoff {
			return nil, Parser{}, errors.New("this run has no handoff document")
		}
		data, err := ReadTreeFile(d.dir, handoffFile)
		return data, Builtin("markdown"), err
	}
	data, err := ReadTreeFile(d.Workspace, path)
	return data, d.Parsers.For(path), err
}

// ReadTreeFile reads the file at the slash-separated path of the directory
// root, refusing a path outside it or in a .git directory, and a link that
// leads out of it.
func ReadTreeFile(root, path string) ([]byte, error) {
	name := filepath.FromSlash(path)
	if !filepath.IsLocal(name) || slices.ContainsFunc(strings.Split(path, "/"), func(s string) bool { return strings.EqualFold(s, ".git") }) {
		return nil, fmt.Errorf("%s is not a path in the tree", path)
	}
	r, err := os.OpenRoot(root)
	if err != nil {
		return nil, err
	}
	defer func() { _ = r.Close() }()
	info, err := r.Stat(name)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%s is not a regular file", path)
	}
	return r.ReadFile(name)
}

// Main runs form31-quote with args, program being the path it was started by,
// whose directory holds its manifest, and returns its exit status
// (quote-index QIX-007).
func Main(ctx context.Context, program string, args []string, stdout, stderr io.Writer) int {
	if err := run(ctx, program, args, stdout); err != nil {
		_, _ = fmt.Fprintf(stderr, "%s: %v\n", Name, err)
		return 1
	}
	return 0
}

const usage = "usage: form31-quote index <path>|--handoff, or form31-quote show <path>|--handoff <unit> [<last unit>]"

// request is what the arguments of form31-quote ask for: the index of a file,
// or the text of a unit or a run of units of it.
type request struct {
	show             bool
	path, unit, last string
}

// parseArgs reads the arguments of form31-quote.
func parseArgs(args []string) (request, error) {
	switch {
	case len(args) == 2 && args[0] == "index":
		return request{path: args[1]}, nil
	case len(args) == 3 && args[0] == "show":
		return request{show: true, path: args[1], unit: args[2]}, nil
	case len(args) == 4 && args[0] == "show":
		return request{show: true, path: args[1], unit: args[2], last: args[3]}, nil
	}
	return request{}, errors.New(usage)
}

// programPath returns the path of the program started as program: itself
// when it holds a path separator, or else the first of that name on the PATH.
func programPath(program string) (string, error) {
	if strings.Contains(program, string(filepath.Separator)) {
		return program, nil
	}
	return exec.LookPath(program)
}

func run(ctx context.Context, program string, args []string, stdout io.Writer) error {
	req, err := parseArgs(args)
	if err != nil {
		return err
	}
	program, err = programPath(program)
	if err != nil {
		return err
	}
	d, err := LoadDir(filepath.Dir(program))
	if err != nil {
		return err
	}
	data, parser, err := d.File(req.path)
	if err != nil {
		return err
	}
	h, err := NewHost(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = h.Close(context.WithoutCancel(ctx)) }()
	ix, err := h.Index(ctx, parser, data)
	if err != nil {
		return err
	}
	if req.show {
		span, err := ix.Resolve(req.unit, req.last)
		if err != nil {
			return err
		}
		_, err = fmt.Fprintln(stdout, span.Text)
		return err
	}
	if _, err := fmt.Fprintf(stdout, "%s (parser %s, sha256 %s)\n", req.path, parser.Name, parser.SHA256()); err != nil {
		return err
	}
	return printUnits(stdout, ix, ix.Units, 0)
}

// printUnits prints each unit with its ID, its lines and its first line,
// indented by its depth.
func printUnits(w io.Writer, ix *Index, units []*Unit, depth int) error {
	for _, u := range units {
		first, _, _ := strings.Cut(ix.Text(u), "\n")
		lines := strconv.Itoa(u.FirstLine) + "-" + strconv.Itoa(u.LastLine)
		if _, err := fmt.Fprintf(w, "%s%s  %s  %s\n", strings.Repeat("  ", depth), u.ID, lines, strings.TrimSpace(first)); err != nil {
			return err
		}
		if err := printUnits(w, ix, u.Units, depth+1); err != nil {
			return err
		}
	}
	return nil
}
