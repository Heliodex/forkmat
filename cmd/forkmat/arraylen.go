package main

import (
	"go/ast"
	"go/token"
	"go/types"
	"strconv"
)

// mayArrayEllipsis reports whether file writes an array length with an ellipsis, so that arrayLengths need not type-check a file with none. An ellipsis length stands only in the type of a composite literal, nested in its element type as well as at its head.
func mayArrayEllipsis(file *ast.File) (found bool) {
	ast.Inspect(file, func(n ast.Node) bool {
		if at, ok := n.(*ast.ArrayType); ok {
			if _, isEllipsis := at.Len.(*ast.Ellipsis); isEllipsis {
				found = true
			}
		}

		return !found
	})

	return
}

// writeArrayLens writes the length of every ellipsis in the array type at from t, following the element types nested in at. The checker's type of the literal resolves the head length; a length nested in the element type it leaves unresolved, so it comes from the first element's type, which in a literal that checks has the one length every element has.
func writeArrayLens(at *ast.ArrayType, t types.Type, lit *ast.CompositeLit, info *types.Info) {
	setLen := func(at *ast.ArrayType, n int64) {
		if _, isEllipsis := at.Len.(*ast.Ellipsis); isEllipsis && n >= 0 {
			at.Len = &ast.BasicLit{
				ValuePos: at.Len.Pos(),
				Kind: token.INT,
				Value: strconv.FormatInt(n, 10),
			}
		}
	}

	for depth := 0; at != nil; {
		n := int64(-1)

		if arr, ok := t.(*types.Array); ok {
			n = arr.Len()
			t = arr.Elem()
		}

		if n < 0 && depth > 0 && len(lit.Elts) > 0 {
			if etv, ok := info.Types[lit.Elts[0]]; ok && etv.Type != nil {
				et := etv.Type

				for range depth - 1 {
					if arr, ok := et.(*types.Array); ok {
						et = arr.Elem()
					}
				}

				if arr, ok := et.(*types.Array); ok {
					n = arr.Len()
				}
			}
		}

		setLen(at, n)

		at, _ = ast.Unparen(at.Elt).(*ast.ArrayType)
		depth++
	}
}

// This file implements the array length spelling of -strict: an array literal writes its length, so [...]T{...} becomes [N]T{...} with N the length the type checker gives the literal (a keyed element at index 2 makes it 3, however few elements are written). The explicit length documents the size and cannot drift from the array it declares, since the checker rejects a literal of the wrong length. A length written as a name ([N]T) keeps its spelling, as does an elided element type, which has none to rewrite. The types come from type-checking the file on its own, shared with the other passes that need them (see typesOf in forkmat.go).
//
// arrayLengths rewrites the ellipsis lengths of file in place.
func arrayLengths(file *ast.File, typesOf func() *types.Info) {
	if !mayArrayEllipsis(file) {
		return
	}

	info := typesOf()

	ast.Inspect(file, func(n ast.Node) bool {
		lit, ok := n.(*ast.CompositeLit)
		if !ok || lit.Incomplete {
			return true
		}

		at, ok := ast.Unparen(lit.Type).(*ast.ArrayType)
		if !ok {
			return true
		}

		tv, ok := info.Types[lit]
		if !ok || tv.Type == nil {
			return true
		}

		writeArrayLens(at, tv.Type, lit, info)

		return true
	})
}
