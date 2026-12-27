package main

import (
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
	"reflect"
)

type simplifier struct{}

func isBlank(x ast.Expr) bool {
	ident, ok := x.(*ast.Ident)

	return ok && ident.Name == "_"
}

func isEmpty(f *ast.File, g *ast.GenDecl) bool {
	if g.Doc != nil || g.Specs != nil {
		return false
	}

	for _, c := range f.Comments {
		// if there is a comment in the declaration, it is not considered empty
		if g.Pos() <= c.Pos() && c.End() <= g.End() {
			return false
		}
	}

	return true
}

func removeEmptyDeclGroups(f *ast.File) {
	var i int

	for _, d := range f.Decls {
		if g, ok := d.(*ast.GenDecl); !ok || !isEmpty(f, g) {
			f.Decls[i] = d
			i++
		}
	}

	f.Decls = f.Decls[:i]
}

func (s simplifier) simplifyLiteral(typ reflect.Value, astType, x ast.Expr, px *ast.Expr) {
	ast.Walk(s, x) // simplify x

	// if the element is a composite literal and its literal type matches the outer literal's element type exactly, the inner literal type may be omitted
	if inner, ok := x.(*ast.CompositeLit); ok {
		if match(nil, typ, reflect.ValueOf(inner.Type)) {
			inner.Type = nil
		}
	}

	// if the outer literal's element type is a pointer type *T and the element is & of a composite literal of type T, the inner &T may be omitted.
	if ptr, ok := astType.(*ast.StarExpr); ok {
		if addr, ok := x.(*ast.UnaryExpr); ok && addr.Op == token.AND {
			if inner, ok := addr.X.(*ast.CompositeLit); ok {
				if match(nil, reflect.ValueOf(ptr.X), reflect.ValueOf(inner.Type)) {
					inner.Type = nil // drop T
					*px = inner // drop &
				}
			}
		}
	}
}

func (s simplifier) Visit(node ast.Node) ast.Visitor {
	switch n := node.(type) {
	case *ast.CompositeLit:
		// array, slice, and map composite literals may be simplified
		outer := n

		var keyType, eltType ast.Expr

		switch typ := outer.Type.(type) {
		case *ast.ArrayType:
			eltType = typ.Elt
		case *ast.MapType:
			keyType = typ.Key
			eltType = typ.Value
		}

		if eltType != nil {
			var ktyp reflect.Value

			if keyType != nil {
				ktyp = reflect.ValueOf(keyType)
			}

			typ := reflect.ValueOf(eltType)

			for i, x := range outer.Elts {
				px := &outer.Elts[i]

				// look at value of indexed/named elements
				if t, ok := x.(*ast.KeyValueExpr); ok {
					if keyType != nil {
						s.simplifyLiteral(ktyp, keyType, t.Key, &t.Key)
					}

					x = t.Value
					px = &t.Value
				}

				s.simplifyLiteral(typ, eltType, x, px)
			}

			// node was simplified - stop walk (there are no subnodes to simplify)
			return nil
		}
	case *ast.SliceExpr:
		// s[a:len(s)] can be simplified to s[a:], and s[0:b] to s[:b].
		//
		// Note: This may not be correct because len may have been redeclared in
		//       the same package. However, this is extremely unlikely and so far
		//       (April 2022, after years of supporting this rewrite feature)
		//       has never come up, so let's keep it working as is (see also #15153).
		//
		// Also note that this code used to use go/ast's object tracking, which was removed in exchange for go/parser.Mode.SkipObjectResolution. False positives are extremely unlikely as described above, and go/ast's object tracking is incomplete in any case.
		//
		// Parentheses are stripped wherever they are considered, because the printer drops the ones precedence does not need: looking only at the bare forms would leave a[3:(len(a))] for a second run to simplify.
		if n.Max == nil && n.High != nil {
			// a 3-index slice always requires its high index, so only a 2-index slice can drop the len(s) bound
			if call, _ := ast.Unparen(n.High).(*ast.CallExpr); call != nil && len(call.Args) == 1 && !call.Ellipsis.IsValid() {
				// the high expression is a function call with a single argument
				if fun, _ := ast.Unparen(call.Fun).(*ast.Ident); fun != nil && fun.Name == "len" {
					// the function called is "len": the bound goes when its argument is the sliced expression itself. The base is evaluated again by the len call in the source, so the two spellings must match and the base must be pure (no calls or receives), or the simplification would repeat or drop an effect: t.s[2:len(t.s)] simplifies, f()[2:len(f())] does not.
					base := ast.Unparen(n.X)
					arg := ast.Unparen(call.Args[0])

					if pureExpr(base, false) && types.ExprString(base) == types.ExprString(arg) {
						n.High = nil
					}
				}
			}
		}

		// A zero lower bound is written as no lower bound: s[0:b] is s[:b], in a 3-index slice as well. The bound that usually makes the 0 worth writing, a written range starting at the beginning such as b[0:2], b[2:4], is written the same way then: b[:2], b[2:4].
		if n.Low != nil {
			if lit, ok := ast.Unparen(n.Low).(*ast.BasicLit); ok && lit.Kind == token.INT {
				if v := constant.MakeFromLiteral(lit.Value, lit.Kind, 0); v.Kind() == constant.Int && constant.Sign(v) == 0 {
					n.Low = nil
				}
			}
		}
	case *ast.RangeStmt:
		// - a range of the form: for x, _ = range v {...}
		// can be simplified to: for x = range v {...}
		// - a range of the form: for _ = range v {...}
		// can be simplified to: for range v {...}
		if isBlank(n.Value) {
			n.Value = nil
		}

		if isBlank(n.Key) && n.Value == nil {
			n.Key = nil
		}
	}

	return s
}

func simplify(f *ast.File) {
	// remove empty declarations such as "const ()", etc
	removeEmptyDeclGroups(f)

	var s simplifier

	ast.Walk(s, f)
}
