// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

// Package golang splits a Go file into its declarations, then the statements
// of a function, then the statements inside a block statement, with the Go
// parser (quote-index QIX-002).
package golang

import (
	"go/ast"
	"go/parser"
	"go/token"
	"strings"

	"form31.dev/form31/internal/runner/quote/unit"
)

// Units returns the units of the Go source src, or the parser's error when it
// does not parse.
func Units(src []byte) ([]unit.Unit, error) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "", src, parser.SkipObjectResolution)
	if err != nil {
		return nil, err
	}
	p := &splitter{file: fset.File(f.Pos())}
	out := make([]unit.Unit, 0, len(f.Decls))
	for _, d := range f.Decls {
		out = append(out, p.decl(d))
	}
	return out, nil
}

// splitter turns nodes of one file into units.
type splitter struct{ file *token.File }

// span returns the unit of the node n, with the name and the units inside it.
func (p *splitter) span(n ast.Node, name string, units []unit.Unit) unit.Unit {
	return unit.Unit{Name: name, Start: p.file.Offset(n.Pos()), End: p.file.Offset(n.End()), Units: units}
}

// decl returns the unit of a declaration.
func (p *splitter) decl(d ast.Decl) unit.Unit {
	switch d := d.(type) {
	case *ast.FuncDecl:
		var body []unit.Unit
		if d.Body != nil {
			body = p.stmts(d.Body.List)
		}
		return p.span(d, funcName(d), body)
	case *ast.GenDecl:
		if len(d.Specs) == 1 {
			name, inner := p.spec(d.Specs[0])
			if d.Tok == token.IMPORT {
				name = "import"
			}
			return p.span(d, name, inner)
		}
		var specs []unit.Unit
		for _, s := range d.Specs {
			name, inner := p.spec(s)
			specs = append(specs, p.span(s, name, inner))
		}
		name := ""
		if d.Tok == token.IMPORT {
			name = "import"
		}
		return p.span(d, name, specs)
	}
	return p.span(d, "", nil)
}

// funcName returns a function's name, or Type.name for a method.
func funcName(d *ast.FuncDecl) string {
	if d.Recv == nil || len(d.Recv.List) == 0 {
		return d.Name.Name
	}
	t := d.Recv.List[0].Type
	for {
		switch x := t.(type) {
		case *ast.StarExpr:
			t = x.X
			continue
		case *ast.IndexExpr:
			t = x.X
			continue
		case *ast.IndexListExpr:
			t = x.X
			continue
		case *ast.Ident:
			return x.Name + "." + d.Name.Name
		}
		return d.Name.Name
	}
}

// spec returns the name of a spec and the units inside it: the fields of a
// struct type and the methods of an interface type.
func (p *splitter) spec(s ast.Spec) (string, []unit.Unit) {
	switch s := s.(type) {
	case *ast.TypeSpec:
		var fields *ast.FieldList
		switch t := s.Type.(type) {
		case *ast.StructType:
			fields = t.Fields
		case *ast.InterfaceType:
			fields = t.Methods
		}
		var inner []unit.Unit
		if fields != nil {
			for _, f := range fields.List {
				inner = append(inner, p.span(f, fieldName(f), nil))
			}
		}
		return s.Name.Name, inner
	case *ast.ValueSpec:
		names := make([]string, len(s.Names))
		for i, n := range s.Names {
			names[i] = n.Name
		}
		return strings.Join(names, ","), nil
	}
	return "", nil
}

// fieldName returns the name of a field with one name, and nothing otherwise.
func fieldName(f *ast.Field) string {
	if len(f.Names) == 1 {
		return f.Names[0].Name
	}
	return ""
}

// stmts returns the units of a list of statements.
func (p *splitter) stmts(list []ast.Stmt) []unit.Unit {
	out := make([]unit.Unit, 0, len(list))
	for _, s := range list {
		out = append(out, p.span(s, "", p.inner(s)))
	}
	return out
}

// inner returns the units inside a statement: the statements of its blocks,
// the clauses of a switch or select and the else branch of an if.
func (p *splitter) inner(s ast.Stmt) []unit.Unit {
	switch s := s.(type) {
	case *ast.BlockStmt:
		return p.stmts(s.List)
	case *ast.IfStmt:
		out := p.stmts(s.Body.List)
		if s.Else != nil {
			out = append(out, p.span(s.Else, "else", p.inner(s.Else)))
		}
		return out
	case *ast.ForStmt:
		return p.stmts(s.Body.List)
	case *ast.RangeStmt:
		return p.stmts(s.Body.List)
	case *ast.SwitchStmt:
		return p.stmts(s.Body.List)
	case *ast.TypeSwitchStmt:
		return p.stmts(s.Body.List)
	case *ast.SelectStmt:
		return p.stmts(s.Body.List)
	case *ast.CaseClause:
		return p.stmts(s.Body)
	case *ast.CommClause:
		return p.stmts(s.Body)
	case *ast.LabeledStmt:
		return p.inner(s.Stmt)
	}
	return nil
}
