package main

import (
	"go/ast"
	"go/token"
	"go/types"
	"go/version"
)

// singleReturnExpr reports whether body is a block holding exactly one return statement with one result, returning that result.
func singleReturnExpr(body *ast.BlockStmt) (ast.Expr, bool) {
	if body == nil || len(body.List) != 1 {
		return nil, false
	}

	ret, ok := body.List[0].(*ast.ReturnStmt)
	if !ok || len(ret.Results) != 1 {
		return nil, false
	}

	return ret.Results[0], true
}

// singleReturnStmtExpr reports whether s is a return statement with one result, returning that result.
func singleReturnStmtExpr(s ast.Stmt) (ast.Expr, bool) {
	ret, ok := s.(*ast.ReturnStmt)
	if !ok || len(ret.Results) != 1 {
		return nil, false
	}

	return ret.Results[0], true
}

// minMaxName returns "min" or "max" for a comparison of lo and hi whose then branch returns thenExpr and whose other branch returns otherExpr, or "" when the comparison picks neither. lo and hi are the operands as written, <, <=, > or >= between them.
func minMaxName(lo, hi ast.Expr, op token.Token, thenExpr, otherExpr ast.Expr) string {
	is := func(e, operand ast.Expr) bool {
		return types.ExprString(ast.Unparen(e)) == types.ExprString(ast.Unparen(operand))
	}

	// thenPickLo, otherPickHi is the min for < and <=, the max for > and >=; the mirror picks the max for < and <=, the min otherwise.
	switch {
	case is(thenExpr, lo) && is(otherExpr, hi):
		if op == token.LSS || op == token.LEQ {
			return "min"
		}

		return "max"
	case is(thenExpr, hi) && is(otherExpr, lo):
		if op == token.LSS || op == token.LEQ {
			return "max"
		}

		return "min"
	}

	return ""
}

// foldedMinMax returns return min(lo, hi) or return max(lo, hi) for the if statement ifs when its branches return its operands as minMaxName describes and the fold is safe, or false. Safe means: no init statement, both operands pure (the folded form evaluates each once, as the comparison does, and never again), both of one ordered non-float type (min and max on NaN return the NaN, where the if form returns the other operand, so floats keep their if), and the result assignable to resultType.
func foldedMinMax(ifs *ast.IfStmt, thenExpr, otherExpr ast.Expr, info *types.Info, resultType types.Type) (*ast.ReturnStmt, bool) {
	cond, ok := ast.Unparen(ifs.Cond).(*ast.BinaryExpr)
	if !ok {
		return nil, false
	}

	switch cond.Op {
	case token.LSS, token.LEQ, token.GTR, token.GEQ:
	default:
		return nil, false
	}

	name := minMaxName(cond.X, cond.Y, cond.Op, thenExpr, otherExpr)
	if name == "" {
		return nil, false
	}

	if !pureExpr(ast.Unparen(cond.X), false) || !pureExpr(ast.Unparen(cond.Y), false) {
		return nil, false
	}

	xtv, xok := info.Types[cond.X]
	ytv, yok := info.Types[cond.Y]
	if !xok || !yok || xtv.Type == nil || ytv.Type == nil || !types.Identical(xtv.Type, ytv.Type) {
		return nil, false
	}

	basic, isBasic := xtv.Type.Underlying().(*types.Basic)
	if !isBasic || basic.Info()&types.IsOrdered == 0 || basic.Info()&(types.IsFloat|types.IsComplex) != 0 {
		return nil, false
	}

	if !types.AssignableTo(xtv.Type, resultType) {
		return nil, false
	}

	return &ast.ReturnStmt{
		Return: ifs.Pos(),
		Results: []ast.Expr{
			&ast.CallExpr{
				Fun: &ast.Ident{
					NamePos: ifs.Pos(),
					Name: name,
				},
				Lparen: ifs.Cond.Pos(),
				Args: []ast.Expr{cond.X, cond.Y},
				Rparen: ifs.Cond.End(),
			},
		},
	}, true
}

// minMaxShadowed reports whether the name name is declared anywhere in file, or brought in by a dot import, so that a folded min(name) call might not reach the predeclared builtin. It is deliberately by spelling anywhere: a use in another function keeps the fold out of this one.
func minMaxShadowed(file *ast.File, name string) (found bool) {
	for _, spec := range file.Imports {
		if spec.Name != nil && spec.Name.Name == "." {
			return true
		}
	}

	declared := func(id *ast.Ident) {
		found = found || id.Name == name
	}

	ast.Inspect(file, func(n ast.Node) bool {
		if found {
			return false
		}

		switch x := n.(type) {
		case *ast.FuncDecl:
			declared(x.Name)
		case *ast.Field:
			for _, id := range x.Names {
				declared(id)
			}
		case *ast.ValueSpec:
			for _, id := range x.Names {
				declared(id)
			}
		case *ast.TypeSpec:
			declared(x.Name)
		case *ast.AssignStmt:
			if x.Tok == token.DEFINE {
				for _, e := range x.Lhs {
					if id, ok := e.(*ast.Ident); ok {
						declared(id)
					}
				}
			}
		case *ast.RangeStmt:
			if x.Tok == token.DEFINE {
				for _, e := range []ast.Expr{x.Key, x.Value} {
					if id, ok := e.(*ast.Ident); ok {
						declared(id)
					}
				}
			}
		}

		return true
	})

	return
}

// minMaxReturnsList folds the min and max returns of list (see foldMinMax) whose function has the single result resultType. shadowed names the builtins a declaration in the file shadows.
func minMaxReturnsList(fset *token.FileSet, file *ast.File, list []ast.Stmt, info *types.Info, resultType types.Type, shadowed func(string) bool) (out []ast.Stmt) {
	for i := 0; i < len(list); {
		ifs, ok := list[i].(*ast.IfStmt)
		if !ok || ifs.Init != nil {
			out = append(out, list[i])
			i++
			continue
		}

		thenExpr, thenOK := singleReturnExpr(ifs.Body)
		if !thenOK {
			out = append(out, list[i])
			i++
			continue
		}

		if ifs.Else != nil {
			elseBlock, isBlock := ifs.Else.(*ast.BlockStmt)

			var otherExpr ast.Expr
			var elseOK bool

			if isBlock {
				otherExpr, elseOK = singleReturnExpr(elseBlock)
			}

			if !isBlock || !elseOK || boolReturnComment(fset, file, ifs.Pos(), ifs.End()) {
				out = append(out, list[i])
				i++
				continue
			}

			name := minMaxNameFor(ifs, otherExpr)
			if folded, ok := foldedMinMax(ifs, thenExpr, otherExpr, info, resultType); ok && !shadowed(name) {
				out = append(out, folded)
			} else {
				out = append(out, list[i])
			}

			i++
			continue
		}

		if i+1 >= len(list) {
			out = append(out, list[i])
			i++
			continue
		}

		otherExpr, elseOK := singleReturnStmtExpr(list[i+1])
		if !elseOK || boolReturnComment(fset, file, ifs.Pos(), list[i+1].End()) {
			out = append(out, list[i])
			i++
			continue
		}

		name := minMaxNameFor(ifs, otherExpr)
		if folded, ok := foldedMinMax(ifs, thenExpr, otherExpr, info, resultType); ok && !shadowed(name) {
			out = append(out, folded)
			i += 2
		} else {
			out = append(out, list[i])
			i++
		}
	}

	return out
}

// minMaxNameFor returns the folded builtin name for ifs whose other branch returns otherExpr, without the safety checks of foldedMinMax.
func minMaxNameFor(ifs *ast.IfStmt, otherExpr ast.Expr) string {
	thenExpr, ok := singleReturnExpr(ifs.Body)
	if !ok {
		return ""
	}

	cond, ok := ast.Unparen(ifs.Cond).(*ast.BinaryExpr)
	if !ok {
		return ""
	}

	return minMaxName(cond.X, cond.Y, cond.Op, thenExpr, otherExpr)
}

// mayMinMax reports whether file holds an if comparing two operands (<, <=, > or >=) whose body returns a value, so that foldMinMax need not type-check a file with none. The scan is by spelling only; the type checker decides each candidate.
func mayMinMax(file *ast.File) (found bool) {
	ast.Inspect(file, func(n ast.Node) bool {
		ifs, ok := n.(*ast.IfStmt)
		if !ok {
			return true
		}

		cond, ok := ast.Unparen(ifs.Cond).(*ast.BinaryExpr)
		if !ok {
			return true
		}

		switch cond.Op {
		case token.LSS, token.LEQ, token.GTR, token.GEQ:
			if _, ok := singleReturnExpr(ifs.Body); ok {
				found = true
			}
		}

		return !found
	})

	return
}

// This file implements the min/max folding of -strict: if a < b { return a } followed by return b becomes return min(a, b), and the mirror forms become max (see foldedMinMax for the guards). The written form is the builtin of go1.21, so a file whose module is older, or with none to name its version, is left alone. The types come from type-checking the file on its own, shared with the other passes that need them (see typesOf in forkmat.go).
//
// foldMinMax folds the min and max returns of file.
func foldMinMax(fset *token.FileSet, file *ast.File, goVersion string, typesOf func() *types.Info) {
	if goVersion == "" || version.Compare(goVersion, "go1.21") < 0 || !mayMinMax(file) {
		return
	}

	info := typesOf()
	shadowed := map[string]bool{
		"min": minMaxShadowed(file, "min"),
		"max": minMaxShadowed(file, "max"),
	}

	isShadowed := func(name string) bool {
		return shadowed[name]
	}

	// stack holds the ancestors of the node being visited, so that each statement list is folded with the result type of its enclosing function
	var stack []ast.Node

	ast.Inspect(file, func(n ast.Node) bool {
		if n == nil {
			stack = stack[:len(stack)-1]

			return true
		}

		var resultType types.Type
		var haveResult bool

		for i := len(stack) - 1; i >= 0 && !haveResult; i-- {
			switch fn := stack[i].(type) {
			case *ast.FuncDecl:
				resultType, haveResult = singleResultType(fn.Type, info)
			case *ast.FuncLit:
				resultType, haveResult = singleResultType(fn.Type, info)
			}
		}

		if haveResult {
			switch x := n.(type) {
			case *ast.BlockStmt:
				x.List = minMaxReturnsList(fset, file, x.List, info, resultType, isShadowed)
			case *ast.CaseClause:
				x.Body = minMaxReturnsList(fset, file, x.Body, info, resultType, isShadowed)
			case *ast.CommClause:
				x.Body = minMaxReturnsList(fset, file, x.Body, info, resultType, isShadowed)
			}
		}

		stack = append(stack, n)

		return true
	})
}
