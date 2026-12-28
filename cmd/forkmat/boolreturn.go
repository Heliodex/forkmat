package main

import (
	"go/ast"
	"go/token"
	"go/types"
)

// litBoolReturn reports whether s returns exactly one boolean constant, and its value. A return of a variable spelled true or false is not a constant (see constBool), so it does not qualify.
func litBoolReturn(s ast.Stmt, info *types.Info) (value bool, ok bool) {
	ret, isRet := s.(*ast.ReturnStmt)
	if !isRet || len(ret.Results) != 1 {
		return false, false
	}

	return constBool(info, ast.Unparen(ret.Results[0]))
}

// singleBoolReturn reports whether body is a block holding exactly one statement, which returns one boolean constant, and its value.
func singleBoolReturn(body *ast.BlockStmt, info *types.Info) (value bool, ok bool) {
	if body == nil || len(body.List) != 1 {
		return false, false
	}

	return litBoolReturn(body.List[0], info)
}

// singleResultType returns the type of the single result of ft, or false when ft has none, has several, or the type cannot be found.
func singleResultType(ft *ast.FuncType, info *types.Info) (types.Type, bool) {
	if ft == nil || ft.Results == nil || len(ft.Results.List) != 1 {
		return nil, false
	}

	field := ft.Results.List[0]
	if len(field.Names) > 1 {
		return nil, false
	}

	tv, ok := info.Types[field.Type]

	return tv.Type, ok && tv.Type != nil
}

// boolReturnComment reports whether a comment starts at or after from and before to (end of the statement the fold would remove), or trails that statement on its line. Such a comment belongs to a removed branch, so the fold is not made.
func boolReturnComment(fset *token.FileSet, file *ast.File, from, to token.Pos) bool {
	for _, g := range file.Comments {
		if g.Pos() >= from && g.Pos() < to {
			return true
		}

		if g.Pos() >= to && fset.Position(g.Pos()).Line == fset.Position(to).Line {
			return true
		}
	}

	return false
}

// foldedBoolReturn returns the return statement for cond when thenVal is the value its branch returns and the other branch returns the opposite: return cond for true, return !cond for false. It reports false when the condition's type cannot take the place of the literals in a return of resultType: the folded expression must be assignable to it, and a constant condition is left as written.
func foldedBoolReturn(ifs *ast.IfStmt, thenVal bool, info *types.Info, resultType types.Type) (*ast.ReturnStmt, bool) {
	tv, ok := info.Types[ifs.Cond]
	if !ok || tv.Type == nil || tv.Value != nil {
		return nil, false
	}

	basic, isBasic := tv.Type.Underlying().(*types.Basic)
	if !isBasic || basic.Info()&types.IsBoolean == 0 {
		return nil, false
	}

	// the type of !cond is the type of cond, for bool and for a defined bool type alike
	if !types.AssignableTo(tv.Type, resultType) {
		return nil, false
	}

	expr := ifs.Cond

	if !thenVal {
		expr = &ast.UnaryExpr{
			OpPos: ifs.Cond.Pos(),
			Op: token.NOT,
			X: operand(ifs.Cond),
		}
	}

	return &ast.ReturnStmt{
		Return: ifs.Pos(),
		Results: []ast.Expr{expr},
	}, true
}

// boolReturnsList folds the boolean returns of list (see foldBoolReturns) whose function has the single result resultType.
func boolReturnsList(fset *token.FileSet, file *ast.File, list []ast.Stmt, info *types.Info, resultType types.Type) (out []ast.Stmt) {
	for i := 0; i < len(list); {
		ifs, ok := list[i].(*ast.IfStmt)
		if !ok || ifs.Init != nil {
			out = append(out, list[i])
			i++
			continue
		}

		thenVal, thenOK := singleBoolReturn(ifs.Body, info)
		if !thenOK {
			out = append(out, list[i])
			i++
			continue
		}

		if ifs.Else != nil {
			elseBlock, isBlock := ifs.Else.(*ast.BlockStmt)

			elseVal, elseOK := singleBoolReturn(elseBlock, info)
			if !isBlock || !elseOK || elseVal == thenVal || boolReturnComment(fset, file, ifs.Pos(), ifs.End()) {
				out = append(out, list[i])
				i++
				continue
			}

			if folded, ok := foldedBoolReturn(ifs, thenVal, info, resultType); ok {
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

		elseVal, elseOK := litBoolReturn(list[i+1], info)
		if !elseOK || elseVal == thenVal || boolReturnComment(fset, file, ifs.Pos(), list[i+1].End()) {
			out = append(out, list[i])
			i++
			continue
		}

		if folded, ok := foldedBoolReturn(ifs, thenVal, info, resultType); ok {
			out = append(out, folded)
			i += 2
		} else {
			out = append(out, list[i])
			i++
		}
	}

	return out
}

// mayBoolReturns reports whether file holds an if whose body returns a literal spelled true or false, so that foldBoolReturns need not type-check a file with none. The scan is by spelling only; the type checker decides each candidate.
func mayBoolReturns(file *ast.File) (found bool) {
	ast.Inspect(file, func(n ast.Node) bool {
		ifs, ok := n.(*ast.IfStmt)
		if !ok || ifs.Body == nil || len(ifs.Body.List) != 1 {
			return true
		}

		ret, isRet := ifs.Body.List[0].(*ast.ReturnStmt)
		if !isRet || len(ret.Results) != 1 {
			return true
		}

		id, isIdent := ast.Unparen(ret.Results[0]).(*ast.Ident)
		found = found || isIdent && (id.Name == "true" || id.Name == "false")

		return !found
	})

	return
}

// This file implements the boolean-return folding of -strict: if c { return true } followed by return false (or the else form) becomes return c, and the mirror becomes return !c. The condition is evaluated exactly once either way, so no purity condition is needed. The branches must return boolean literals, the if must have no init statement, and no comment may lie in or trail the removed statements. The types come from type-checking the file on its own, shared with the other passes that need them (see typesOf in forkmat.go): the condition must not be a constant, and the folded expression must be assignable to the function's single result type, so a bool condition in a function returning a defined bool type is kept (see foldedBoolReturn).
//
// foldBoolReturns folds the boolean returns of file.
func foldBoolReturns(fset *token.FileSet, file *ast.File, typesOf func() *types.Info) {
	if !mayBoolReturns(file) {
		return
	}

	info := typesOf()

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
				x.List = boolReturnsList(fset, file, x.List, info, resultType)
			case *ast.CaseClause:
				x.Body = boolReturnsList(fset, file, x.Body, info, resultType)
			case *ast.CommClause:
				x.Body = boolReturnsList(fset, file, x.Body, info, resultType)
			}
		}

		stack = append(stack, n)

		return true
	})
}
