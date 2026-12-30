// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package printer

import (
	"go/ast"
	"go/token"
	"testing"
)

func TestStripParens1(t *testing.T) {
	paren := func(x ast.Expr) *ast.ParenExpr {
		return {
			X: x,
		}
	}
	pnil := paren(nil)
	x := ast.NewIdent("x")
	px := paren(x)
	bin := &ast.BinaryExpr{
		X: paren(ast.NewIdent("a")),
		Op: token.ADD,
		Y: paren(ast.NewIdent("b")),
	}
	pbin := paren(bin)
	tests := []struct {
		name string
		in ast.Expr
		px *ast.ParenExpr
		x ast.Expr
	}{
		{
			name: "nil",
			in: nil,
			px: nil,
			x: nil,
		},
		{
			name: "(nil)",
			in: pnil,
			px: pnil,
			x: nil,
		},
		{
			name: "(((nil)))",
			in: paren(paren(pnil)),
			px: pnil,
			x: nil,
		},
		{
			name: "x",
			in: x,
			px: nil,
			x: x,
		},
		{
			name: "(x)",
			in: px,
			px: px,
			x: x,
		},
		{
			name: "((x))",
			in: paren(px),
			px: px,
			x: x,
		},
		{
			name: "(((x)))",
			in: paren(paren(px)),
			px: px,
			x: x,
		},
		{
			name: "(a) + (b)",
			in: bin,
			px: nil,
			x: bin,
		},
		{
			name: "((a) + (b))",
			in: pbin,
			px: pbin,
			x: bin,
		},
		{
			name: "(((a) + (b)))",
			in: paren(pbin),
			px: pbin,
			x: bin,
		},
		{
			name: "((((a) + (b))))",
			in: paren(paren(pbin)),
			px: pbin,
			x: bin,
		},
	}

	for _, test := range tests {
		if px, x := stripParens1(test.in); px != test.px || x != test.x {
			t.Errorf("stripParens1(%s): got %v, %v; want %v, %v", test.name, px, x, test.px, test.x)
		}
	}
}
