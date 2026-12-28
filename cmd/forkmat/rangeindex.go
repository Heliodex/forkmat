package main

import (
	"go/ast"
	"go/token"
	"go/types"
)

// blankAssignOf reports whether s is _ = obj, where the right-hand identifier is a use of obj itself (not merely spelled alike: an inner loop variable of the same name is a different object).
func blankAssignOf(s ast.Stmt, info *types.Info, obj types.Object) bool {
	as, ok := s.(*ast.AssignStmt)
	if !ok || as.Tok != token.ASSIGN || len(as.Lhs) != 1 || len(as.Rhs) != 1 {
		return false
	}

	if id, ok := as.Lhs[0].(*ast.Ident); !ok || id.Name != "_" {
		return false
	}

	id, ok := as.Rhs[0].(*ast.Ident)

	return ok && info.Uses[id] == obj
}

// dropRangeIndexOf drops the index variable of rs and the blank assignments of it in its body, when every use of the index in the body is one of those blank assignments. The range must declare its variables with :=: with = the index lives on after the loop, where a blank at the head would leave it reading its old value.
func dropRangeIndexOf(fset *token.FileSet, file *ast.File, rs *ast.RangeStmt, info *types.Info) {
	if rs.Tok != token.DEFINE || rs.Key == nil || rs.Body == nil {
		return
	}

	key, ok := rs.Key.(*ast.Ident)
	if !ok || key.Name == "_" {
		return
	}

	obj := info.Defs[key]
	if obj == nil {
		return
	}

	blanks := map[ast.Stmt]bool{}
	commented := false

	ast.Inspect(rs.Body, func(n ast.Node) bool {
		if s, ok := n.(ast.Stmt); ok && blankAssignOf(s, info, obj) {
			if boolReturnComment(fset, file, s.Pos(), s.End()) {
				commented = true // a comment on a blank assignment keeps the whole loop as written
			} else {
				blanks[s] = true
			}
		}

		return true
	})

	if commented {
		return
	}

	for id, used := range info.Uses {
		if used != obj {
			continue
		}

		if id.Pos() < rs.Body.Pos() || id.Pos() > rs.Body.End() {
			return
		}

		found := false

		for s := range blanks {
			if as := s.(*ast.AssignStmt); as.Rhs[0] == ast.Expr(id) {
				found = true
			}
		}

		if !found {
			return
		}
	}

	// every use is a blank assignment: drop those statements wherever they stand in the body, and the index itself (the whole clause, for a one-variable range)
	filter := func(list []ast.Stmt) []ast.Stmt {
		out := list[:0]

		for _, s := range list {
			if !blanks[s] {
				out = append(out, s)
			}
		}

		return out
	}

	ast.Inspect(rs.Body, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.BlockStmt:
			x.List = filter(x.List)
		case *ast.CaseClause:
			x.Body = filter(x.Body)
		case *ast.CommClause:
			x.Body = filter(x.Body)
		}

		return true
	})

	if rs.Value == nil {
		rs.Key = nil
	} else {
		rs.Key = &ast.Ident{
			NamePos: key.Pos(),
			Name: "_",
		}
	}
}

// mayDropRangeIndex reports whether file holds a range loop with a named index that its body assigns to the blank identifier, so that dropRangeIndex need not type-check a file with none. The scan is by spelling only; the type checker decides each candidate.
func mayDropRangeIndex(file *ast.File) (found bool) {
	ast.Inspect(file, func(n ast.Node) bool {
		rs, ok := n.(*ast.RangeStmt)
		if !ok || rs.Tok != token.DEFINE || rs.Body == nil {
			return true
		}

		key, ok := rs.Key.(*ast.Ident)
		if !ok || key.Name == "_" {
			return true
		}

		ast.Inspect(rs.Body, func(n ast.Node) bool {
			as, isAssign := n.(*ast.AssignStmt)
			if isAssign && as.Tok == token.ASSIGN && len(as.Lhs) == 1 && len(as.Rhs) == 1 && isIdent(as.Lhs[0], "_") && isIdent(as.Rhs[0], key.Name) {
				found = true
			}

			return !found
		})

		return !found
	})

	return
}

// This file implements the range index dropping of -strict: for i, v := range xs whose body uses i only as _ = i is written for _, v := range xs, with those blank assignments gone, and for i := range xs is written for range xs. Whether a use is of the index itself comes from the type checker (see dropRangeIndexOf), so an inner loop variable of the same name is never mistaken for it. The types come from type-checking the file on its own, shared with the other passes that need them (see typesOf in forkmat.go).
//
// dropRangeIndex drops such indexes throughout file.
func dropRangeIndex(fset *token.FileSet, file *ast.File, typesOf func() *types.Info) {
	if !mayDropRangeIndex(file) {
		return
	}

	info := typesOf()

	ast.Inspect(file, func(n ast.Node) bool {
		if rs, ok := n.(*ast.RangeStmt); ok {
			dropRangeIndexOf(fset, file, rs, info)
		}

		return true
	})
}
