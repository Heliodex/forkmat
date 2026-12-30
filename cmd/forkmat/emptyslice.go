package main

import (
	"go/ast"
	"go/token"
)

// blankAssign reports whether s is _ = name.
func blankAssign(s *ast.AssignStmt, name string) bool {
	return s.Tok == token.ASSIGN && len(s.Lhs) == 1 && len(s.Rhs) == 1 && isIdent(s.Lhs[0], "_") && isIdent(s.Rhs[0], name)
}

// emptyDecl returns the name and type of s if s declares x with an empty slice or map that var x T spells the same way: x := []T{}, x := map[K]V{}, x := make([]T, 0) or make([]T, 0, 0), or x := make(map[K]V) with no hint or a literal one. A make with a nonzero length or capacity allocates differently from nil, and a hint that is not a literal might have effects the make carries, so both keep their declarations.
func emptyDecl(s ast.Stmt) (name *ast.Ident, typ ast.Expr, isMap, ok bool) {
	as, ok := s.(*ast.AssignStmt)
	if !ok || as.Tok != token.DEFINE || len(as.Lhs) != 1 || len(as.Rhs) != 1 {
		return nil, nil, false, false
	}

	name, ok = as.Lhs[0].(*ast.Ident)

	if !ok || name.Name == "_" {
		return nil, nil, false, false
	}

	switch rhs := as.Rhs[0].(type) {
	case *ast.CallExpr:
		if !isBuiltinCall(rhs, "make") || rhs.Ellipsis.IsValid() || len(rhs.Args) == 0 {
			return nil, nil, false, false
		}

		switch t := rhs.Args[0].(type) {
		case *ast.ArrayType:
			if t.Len != nil || len(rhs.Args) < 2 || len(rhs.Args) > 3 || !isZeroLit(rhs.Args[1]) {
				return nil, nil, false, false
			}

			if len(rhs.Args) == 3 && !isZeroLit(rhs.Args[2]) {
				return nil, nil, false, false
			}

			return name, t, false, true
		case *ast.MapType:
			if len(rhs.Args) > 2 {
				return nil, nil, false, false
			}

			if len(rhs.Args) == 2 {
				if _, isLit := rhs.Args[1].(*ast.BasicLit); !isLit {
					return nil, nil, false, false
				}
			}

			return name, t, true, true
		}
	case *ast.CompositeLit:
		if len(rhs.Elts) != 0 {
			return nil, nil, false, false
		}

		switch t := rhs.Type.(type) {
		case *ast.ArrayType:
			if t.Len != nil {
				return nil, nil, false, false
			}

			return name, t, false, true
		case *ast.MapType:
			return name, t, true, true
		}
	}

	return nil, nil, false, false
}

// onlyNilSafeMapUses reports whether every use of the identifier name in list behaves the same for a nil map and an empty one: a range, a len, an index read, or a blank assignment. Writing to a nil map panics, so an index on the left of an assignment or an increment, a delete or clear, and every other use (a nil comparison, a return, a call argument, an address) keeps the declaration.
func onlyNilSafeMapUses(list []ast.Stmt, name string) bool {
	var safe, total int

	writes := map[*ast.IndexExpr]bool{}

	for _, s := range list {
		ast.Inspect(s, func(n ast.Node) bool {
			if id, ok := n.(*ast.Ident); ok && id.Name == name {
				total++
			}

			switch x := n.(type) {
			case *ast.AssignStmt:
				if blankAssign(x, name) {
					safe++
				}

				// the indexes on the left of an assignment are written, not read
				for _, lhs := range x.Lhs {
					if ix, ok := lhs.(*ast.IndexExpr); ok && isIdent(ix.X, name) {
						writes[ix] = true
					}
				}
			case *ast.IncDecStmt:
				if ix, ok := x.X.(*ast.IndexExpr); ok && isIdent(ix.X, name) {
					writes[ix] = true
				}
			case *ast.RangeStmt:
				if isIdent(x.X, name) {
					safe++
				}
			case *ast.CallExpr:
				if isBuiltinCall(x, "len") && len(x.Args) == 1 && isIdent(x.Args[0], name) {
					safe++
				}
			case *ast.IndexExpr:
				if isIdent(x.X, name) && !writes[x] {
					safe++
				}
			}

			return true
		})
	}

	return total == safe
}

// onlyNilSafeUses reports whether every use of the identifier name in list is one
// that behaves the same for a nil slice and an empty one: an append assigned back to
// the name, a range, a len or cap, or an index, or a blank assignment. Every occurrence must be such a use.
func onlyNilSafeUses(list []ast.Stmt, name string) bool {
	var safe, total int

	for _, s := range list {
		ast.Inspect(s, func(n ast.Node) bool {
			if id, ok := n.(*ast.Ident); ok && id.Name == name {
				total++
			}

			switch x := n.(type) {
			case *ast.AssignStmt:
				// x = append(x, ...)
				if x.Tok == token.ASSIGN && len(x.Lhs) == 1 && len(x.Rhs) == 1 && isIdent(x.Lhs[0], name) {
					if call, ok := x.Rhs[0].(*ast.CallExpr); ok && isBuiltinCall(call, "append") && len(call.Args) > 0 && isIdent(call.Args[0], name) {
						safe += 2
					}
				}

				if blankAssign(x, name) {
					safe++
				}
			case *ast.RangeStmt:
				if isIdent(x.X, name) {
					safe++
				}
			case *ast.CallExpr:
				if (isBuiltinCall(x, "len") || isBuiltinCall(x, "cap")) && len(x.Args) == 1 && isIdent(x.Args[0], name) {
					safe++
				}
			case *ast.IndexExpr:
				if isIdent(x.X, name) {
					safe++
				}
			}

			return true
		})
	}

	return total == safe
}

// emptyList rewrites the declarations of list that qualify: an empty slice or map spelled with var, when the rest of the block cannot tell nil from empty.
func emptyList(file *ast.File, list []ast.Stmt) []ast.Stmt {
	for i, s := range list {
		name, typ, isMap, ok := emptyDecl(s)
		if !ok || hasComment(file, s.Pos(), s.End()) {
			continue
		}

		safe := onlyNilSafeUses(list[i+1:], name.Name)

		if isMap {
			safe = onlyNilSafeMapUses(list[i+1:], name.Name)
		}

		if !safe {
			continue
		}

		list[i] = &ast.DeclStmt{
			Decl: &ast.GenDecl{
				TokPos: s.Pos(),
				Tok: token.VAR,
				Specs: {
					&ast.ValueSpec{
						Names: {name},
						Type: typ,
					},
				},
			},
		}
	}

	return list
}

// This file implements the empty allocation rewrite of -strict: x := []T{}, x := make([]T, 0), x := map[K]V{} and x := make(map[K]V) become var x []T or var x map[K]V when nil and empty are not told apart by the rest of the block. A slice that is only appended to, ranged over, measured with len or cap, indexed, or assigned to the blank identifier behaves the same from nil as from empty; a map must in addition never be written to. Any other use keeps the declaration: a comparison with nil, a return, a call argument, a slice expression, an address, or a further declaration of the name.

// emptyAllocs rewrites the empty slice and map declarations of the statement lists of file.
func emptyAllocs(file *ast.File) {
	ast.Inspect(file, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.BlockStmt:
			x.List = emptyList(file, x.List)
		case *ast.CaseClause:
			x.Body = emptyList(file, x.Body)
		case *ast.CommClause:
			x.Body = emptyList(file, x.Body)
		}

		return true
	})
}
