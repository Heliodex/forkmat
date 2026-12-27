package main

import (
	"go/ast"
	"go/types"
)

// structLitKeyable reports whether the unkeyed literal lit, of struct type st declared in the package at declaringPath (the file's own package for an anonymous struct), takes field names from types.Info. It reports false for a literal of another package's struct (the composite analyzer's domain, frozen types included), for one whose element count is not the field count, and for one naming a field this package cannot.
func structLitKeyable(lit *ast.CompositeLit, st *types.Struct, declaringPath, ownPath string) bool {
	if lit.Incomplete || len(lit.Elts) == 0 || len(lit.Elts) != st.NumFields() || declaringPath != ownPath {
		return false
	}

	for _, elt := range lit.Elts {
		if _, keyed := elt.(*ast.KeyValueExpr); keyed {
			return false
		}
	}

	for i := range st.NumFields() {
		field := st.Field(i)
		if field.Embedded() {
			// an embedded field is keyed by its type name, which the field's name already is
			continue
		}

		if !field.Exported() && field.Pkg() != nil && field.Pkg().Path() != ownPath {
			return false
		}
	}

	return true
}

// mayKeyStructLiterals reports whether file holds an unkeyed composite literal with elements, so that keyStructLiterals need not type-check a file with none. The scan is by spelling only; the type checker decides each candidate.
func mayKeyStructLiterals(file *ast.File) (found bool) {
	ast.Inspect(file, func(n ast.Node) bool {
		lit, ok := n.(*ast.CompositeLit)
		if !ok || len(lit.Elts) == 0 {
			return true
		}

		for _, elt := range lit.Elts {
			if _, keyed := elt.(*ast.KeyValueExpr); keyed {
				return true
			}
		}

		found = true

		return false
	})

	return
}

// This file implements the same-package half of -composite: an unkeyed literal of a struct type declared in this package (or an anonymous struct type) is rewritten with field names, so Point{1, 2} becomes Point{X: 1, Y: 2}, including nested and elided literals such as []Point{{1, 2}}. The composite analyzer already keys literals of imported struct types, so those are left to it. The types come from type-checking the file on its own, shared with the other passes that need them (see typesOf in forkmat.go); a literal whose type cannot be found, that already names a field, that holds a comment, or whose element count is not the field count is left alone. Under -strict the printer then lays a keyed literal out as field initialisation, over several lines.
//
// keyStructLiterals keys the unkeyed struct literals of file in place.
func keyStructLiterals(file *ast.File, typesOf func() *types.Info) {
	if !mayKeyStructLiterals(file) {
		return
	}

	info := typesOf()
	ownPath := file.Name.Name

	ast.Inspect(file, func(n ast.Node) bool {
		lit, ok := n.(*ast.CompositeLit)
		if !ok || hasComment(file, lit.Lbrace, lit.Rbrace) {
			return true
		}

		tv, ok := info.Types[lit]
		if !ok || tv.Type == nil {
			return true
		}

		st, ok := tv.Type.Underlying().(*types.Struct)
		if !ok {
			return true
		}

		declaringPath := ownPath

		switch t := tv.Type.(type) {
		case *types.Named:
			declaringPath = t.Obj().Pkg().Path()
		case *types.Alias:
			declaringPath = t.Obj().Pkg().Path()
		}

		if !structLitKeyable(lit, st, declaringPath, ownPath) {
			return true
		}

		for i, elt := range lit.Elts {
			lit.Elts[i] = &ast.KeyValueExpr{
				Key: &ast.Ident{NamePos: elt.Pos(), Name: st.Field(i).Name()},
				Colon: elt.Pos(),
				Value: elt,
			}
		}

		return true
	})
}
