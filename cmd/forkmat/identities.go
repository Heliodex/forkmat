package main

import (
	"go/ast"
	"go/token"
	"go/types"
	"reflect"
	"slices"
)

// boolType reports whether the type of e is exactly bool, the predeclared type. A defined bool type does not qualify: a comparison of one has type bool, so replacing it with the operand would change the type of the expression.
func boolType(info *types.Info, e ast.Expr) bool {
	tv, ok := info.Types[e]

	return ok && tv.Type != nil && types.Identical(tv.Type, types.Typ[types.Bool])
}

// constBool reports whether e is the predeclared true or false, and its value. Other boolean constants, such as debug or runtime.GOOS == "js", do not qualify: their values can change with an edit or a build target.
func constBool(info *types.Info, e ast.Expr) (value, ok bool) {
	id, ok := e.(*ast.Ident)
	if !ok || id.Name != "true" && id.Name != "false" || info.Uses[id] != types.Universe.Lookup(id.Name) {
		return false, false
	}

	return id.Name == "true", true
}

// mayIdentities reports whether file holds an expression identityOperand could rewrite, so that boolIdentities need not type-check a file with none. The scan is by spelling only; the type checker decides each candidate.
func mayIdentities(file *ast.File) (found bool) {
	isName := func(e ast.Expr, names ...string) bool {
		id, ok := ast.Unparen(e).(*ast.Ident)
		if !ok {
			return false
		}

		return slices.Contains(names, id.Name)
	}

	ast.Inspect(file, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.BinaryExpr:
			if x.Op == token.EQL || x.Op == token.NEQ || x.Op == token.LAND || x.Op == token.LOR {
				found = found || isName(x.X, "true", "false", "nil") || isName(x.Y, "true", "false", "nil")
			}
		case *ast.UnaryExpr:
			if x.Op == token.NOT {
				if inner, ok := ast.Unparen(x.X).(*ast.UnaryExpr); ok && inner.Op == token.NOT {
					found = true
				}
			}
		}

		return !found
	})

	return
}

// nilOperand reports whether e is the predeclared nil: an identifier nil that the type checker resolved to the untyped nil type, rather than a variable shadowing the name.
func nilOperand(info *types.Info, e ast.Expr) bool {
	id, ok := e.(*ast.Ident)
	if !ok || id.Name != "nil" {
		return false
	}

	tv, ok := info.Types[id]

	return ok && tv.Type != nil && types.Identical(tv.Type, types.Typ[types.UntypedNil])
}

// nonConstBoolOperand returns e as a replacement operand when e has type bool and is not a constant (a constant operand, such as the other true in true == true, keeps the expression as written rather than folding it by hand), or nil.
func nonConstBoolOperand(info *types.Info, e ast.Expr) ast.Expr {
	if !boolType(info, e) {
		return nil
	}

	if tv := info.Types[e]; tv.Value != nil {
		return nil
	}

	return operand(e)
}

// identityOperand returns the replacement for a binary or unary expression e when it is an identity of bool or nil comparison, or nil when e is none. Every form keeps its operands evaluated exactly once, so no purity condition is needed.
func identityOperand(e ast.Expr, info *types.Info) ast.Expr {
	switch e := e.(type) {
	case *ast.BinaryExpr:
		x := ast.Unparen(e.X)
		y := ast.Unparen(e.Y)

		// x == nil and x != nil put the nil second.
		switch {
		case e.Op == token.EQL || e.Op == token.NEQ:
			if nilOperand(info, x) != nilOperand(info, y) {
				other, nilSide := y, x

				if nilOperand(info, y) {
					other, nilSide = x, y
				}

				if tv, ok := info.Types[other]; ok && tv.Type != nil {
					return &ast.BinaryExpr{
						X: operand(other),
						OpPos: e.OpPos,
						Op: e.Op,
						Y: nilSide,
					}
				}
			}
		case e.Op == token.LAND || e.Op == token.LOR:
			// a && true and a || false are a. The absorbing forms (a && false, a || true) are not identities: they would drop the evaluation of a.
			for _, side := range []struct {
				expr, other ast.Expr
			}{
				{
					expr: x,
					other: y,
				},
				{
					expr: y,
					other: x,
				},
			} {
				if v, isConst := constBool(info, side.expr); !isConst || e.Op == token.LAND && !v || e.Op == token.LOR && v {
					continue
				}

				return nonConstBoolOperand(info, side.other)
			}
		}

		if e.Op != token.EQL && e.Op != token.NEQ {
			return nil
		}

		// x == true and x != false are x; x == false and x != true are !x.
		for _, side := range []struct {
			expr, other ast.Expr
		}{
			{
				expr: x,
				other: y,
			},
			{
				expr: y,
				other: x,
			},
		} {
			v, isConst := constBool(info, side.expr)
			if !isConst {
				continue
			}

			other := nonConstBoolOperand(info, side.other)
			if other == nil {
				return nil
			}

			if e.Op == token.EQL == v {
				return other
			}

			return operand(&ast.UnaryExpr{
				OpPos: e.OpPos,
				Op: token.NOT,
				X: ast.Unparen(side.other),
			})
		}
	case *ast.UnaryExpr:
		// !!x is x.
		if e.Op != token.NOT {
			return nil
		}

		inner, ok := ast.Unparen(e.X).(*ast.UnaryExpr)
		if !ok || inner.Op != token.NOT || !boolType(info, inner.X) {
			return nil
		}

		return operand(inner.X)
	}

	return nil
}

// This file implements the bool and nil identities of -strict: comparisons with true and false, && true and || false, double negation, and nil on the right of a comparison are written in their canonical form (see identityOperand). The types come from type-checking the file on its own, shared with the other passes that need them (see typesOf in forkmat.go); an operand whose type cannot be found is left alone.
//
// boolIdentities rewrites the identities of file in place.
func boolIdentities(file *ast.File, typesOf func() *types.Info) {
	if !mayIdentities(file) {
		return
	}

	info := typesOf()
	repl := map[ast.Node]ast.Expr{}

	ast.Inspect(file, func(n ast.Node) bool {
		switch e := n.(type) {
		case *ast.BinaryExpr:
			if r := identityOperand(e, info); r != nil {
				repl[e] = r
			}
		case *ast.UnaryExpr:
			if r := identityOperand(e, info); r != nil {
				repl[e] = r
			}
		}

		return true
	})

	if len(repl) == 0 {
		return
	}

	var rewriteVal func(val reflect.Value) reflect.Value

	rewriteVal = func(val reflect.Value) reflect.Value {
		if val.IsValid() && val.CanInterface() {
			if node, ok := reflect.TypeAssert[ast.Node](val); ok {
				if r, ok := repl[node]; ok {
					// the replacement may hold further identities to rewrite
					return rewriteVal(reflect.ValueOf(r))
				}
			}
		}

		return apply(rewriteVal, val)
	}

	apply(rewriteVal, reflect.ValueOf(file))
}
