package main

import (
	"go/ast"
	"go/constant"
	"go/parser"
	"go/token"
	"go/types"
	"path/filepath"
	"strconv"
	"strings"
)

// defaultBasicType returns the default type of an untyped basic type: the type a declared variable of an untyped constant takes.
func defaultBasicType(t types.Type) types.Type {
	b, ok := t.(*types.Basic)
	if !ok || b.Info()&types.IsUntyped == 0 {
		return t
	}

	switch b.Kind() {
	case types.UntypedBool:
		return types.Typ[types.Bool]
	case types.UntypedInt:
		return types.Typ[types.Int]
	case types.UntypedRune:
		return types.Typ[types.Rune]
	case types.UntypedFloat:
		return types.Typ[types.Float64]
	case types.UntypedComplex:
		return types.Typ[types.Complex128]
	case types.UntypedString:
		return types.Typ[types.String]
	}

	return t
}

// isZeroConstant reports whether v is the zero value of its kind.
func isZeroConstant(v constant.Value) bool {
	switch v.Kind() {
	case constant.Bool:
		return !constant.BoolVal(v)
	case constant.String:
		return constant.StringVal(v) == ""
	case constant.Int, constant.Float, constant.Complex:
		return constant.Sign(v) == 0
	}

	return false
}

// trailingCommentOf returns the comment group after stmt on the same line, if any.
func trailingCommentOf(fset *token.FileSet, file *ast.File, stmt ast.Stmt) *ast.CommentGroup {
	line := fset.Position(stmt.End()).Line

	for _, g := range file.Comments {
		if g.Pos() <= stmt.End() {
			continue
		}

		if fset.Position(g.Pos()).Line != line {
			return nil
		}

		return g
	}

	return nil
}

// typeExprOfType returns the type t written as an expression the way file can spell it, or false when it mentions a package the file does not import or does not parse.
func typeExprOfType(t types.Type, qualifier func(*types.Package) string) (ast.Expr, bool) {
	t = defaultBasicType(t)

	if _, untyped := t.(*types.Basic); untyped && t == types.Typ[types.UntypedNil] {
		return nil, false
	}

	s := types.TypeString(t, qualifier)
	if strings.Contains(s, "\x00") {
		return nil, false
	}

	e, err := parser.ParseExpr(s)
	if err != nil {
		return nil, false
	}

	return e, true
}

// typeQualifier returns a qualifier for types.TypeString that spells types the way file spells them: its own package unqualified, an imported package by the name the file imports it under (its alias, or its declared name), and a package the file does not import by a sentinel no type string can contain, so the caller can refuse it.
func typeQualifier(file *ast.File, dir string) func(*types.Package) string {
	byPath := map[string]string{}

	for _, spec := range file.Imports {
		importPath, err := strconv.Unquote(spec.Path.Value)
		if err != nil {
			continue
		}

		switch {
		case spec.Name == nil:
			if pkg, err := sharedImporter.ImportFrom(importPath, dir, 0); err == nil {
				byPath[importPath] = pkg.Name()
			}
		case spec.Name.Name == ".":
			byPath[importPath] = ""
		case spec.Name.Name == "_":
			// a blank import cannot be referred to
		default:
			byPath[importPath] = spec.Name.Name
		}
	}

	ownPath := file.Name.Name

	return func(pkg *types.Package) string {
		if pkg == nil || pkg.Path() == ownPath {
			return ""
		}

		if name, ok := byPath[pkg.Path()]; ok {
			return name
		}

		return "\x00"
	}
}

// writtenOut reports whether e spells its value out: a literal, the predeclared false or nil, or a conversion of one of those. A named constant or an expression of constants can change its value with an edit or a build target.
func writtenOut(info *types.Info, e ast.Expr) bool {
	switch x := ast.Unparen(e).(type) {
	case *ast.BasicLit:
		return true
	case *ast.CallExpr:
		return len(x.Args) == 1 && info.Types[x.Fun].IsType() && writtenOut(info, x.Args[0])
	case *ast.Ident:
		return (x.Name == "false" || x.Name == "nil") && info.Uses[x] == types.Universe.Lookup(x.Name)
	}

	return false
}

// isZeroValue reports whether e is written as the zero value of its type: a written out zero (see writtenOut), or a composite literal of a struct or array type whose elements are all zero values. A slice or map literal is not the zero value (it is non-nil), however empty.
func isZeroValue(info *types.Info, e ast.Expr) bool {
	e = ast.Unparen(e)

	if lit, ok := e.(*ast.CompositeLit); ok {
		tv, ok := info.Types[lit]
		if !ok || tv.Type == nil {
			return false
		}

		switch tv.Type.Underlying().(type) {
		case *types.Array, *types.Struct:
		default:
			return false
		}

		for _, elt := range lit.Elts {
			v := elt

			if kv, ok := elt.(*ast.KeyValueExpr); ok {
				v = kv.Value
			}

			if !isZeroValue(info, v) {
				return false
			}
		}

		return true
	}

	if !writtenOut(info, e) {
		return false
	}

	tv, ok := info.Types[e]

	return ok && (tv.IsNil() || tv.Value != nil && isZeroConstant(tv.Value))
}

// zeroCandidate reports whether e, spelled as it is, could be a zero value worth a type check: a zero literal, false, nil, a composite literal, or a conversion of one of those.
func zeroCandidate(e ast.Expr) bool {
	switch x := ast.Unparen(e).(type) {
	case *ast.BasicLit:
		switch x.Kind {
		case token.INT, token.FLOAT, token.IMAG:
			v := constant.MakeFromLiteral(x.Value, x.Kind, 0)

			return v.Kind() != constant.Unknown && constant.Sign(v) == 0
		case token.STRING:
			s, err := strconv.Unquote(x.Value)

			return err == nil && s == ""
		}
	case *ast.CallExpr:
		return len(x.Args) == 1 && zeroCandidate(x.Args[0])
	case *ast.CompositeLit:
		return true
	case *ast.Ident:
		return x.Name == "false" || x.Name == "nil"
	}

	return false
}

// mayZeroVars reports whether file holds a declaration zeroVars could rewrite, so that it need not type-check a file with none. The scan is by spelling only; the type checker decides each candidate.
func mayZeroVars(file *ast.File) (found bool) {
	ast.Inspect(file, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.AssignStmt:
			if x.Tok == token.DEFINE {
				for _, rhs := range x.Rhs {
					found = found || zeroCandidate(rhs)
				}
			}
		case *ast.ValueSpec:
			for _, v := range x.Values {
				found = found || zeroCandidate(v)
			}
		}

		return !found
	})

	return
}

// zeroTypeExpr returns the type that a declaration of e as a var would write, when e is a zero value (see isZeroValue): the type of a conversion or composite literal as written, or e's type as the type checker spells it.
func zeroTypeExpr(info *types.Info, e ast.Expr, qualifier func(*types.Package) string) (ast.Expr, bool) {
	e = ast.Unparen(e)

	if !isZeroValue(info, e) {
		return nil, false
	}

	if lit, ok := e.(*ast.CompositeLit); ok && lit.Type != nil {
		return lit.Type, true
	}

	if call, ok := e.(*ast.CallExpr); ok && len(call.Args) == 1 {
		if tv, ok := info.Types[call.Fun]; ok && tv.IsType() {
			return ast.Unparen(call.Fun), true
		}
	}

	tv, ok := info.Types[e]
	if !ok || tv.Type == nil {
		return nil, false
	}

	return typeExprOfType(tv.Type, qualifier)
}

// zeroVarsList rewrites the := declarations of list whose values are all zero values as var declarations naming their types, and drops the zero values of var specs that already name a type. A := that redeclares a name already in scope assigns it rather than declaring it (its Defs entry is nil), so it keeps its place: written as a var it would shadow the name instead.
func zeroVarsList(fset *token.FileSet, file *ast.File, list []ast.Stmt, info *types.Info, qualifier func(*types.Package) string) (out []ast.Stmt) {
	for _, s := range list {
		switch stmt := s.(type) {
		case *ast.AssignStmt:
			if stmt.Tok != token.DEFINE || len(stmt.Lhs) != len(stmt.Rhs) || hasComment(file, stmt.Pos(), stmt.End()) {
				out = append(out, s)
				continue
			}

			var decls []ast.Stmt

			ok := true

			for j, lhs := range stmt.Lhs {
				name, isIdent := lhs.(*ast.Ident)
				if !isIdent || name.Name == "_" || info.Defs[name] == nil {
					ok = false
					break
				}

				typ, isZero := zeroTypeExpr(info, stmt.Rhs[j], qualifier)
				if !isZero {
					ok = false
					break
				}

				spec := &ast.ValueSpec{
					Names: {name},
					Type: typ,
				}

				if j == len(stmt.Lhs)-1 {
					spec.Comment = trailingCommentOf(fset, file, stmt)
				}

				decls = append(decls, &ast.DeclStmt{
					Decl: &ast.GenDecl{
						TokPos: stmt.Pos(),
						Tok: token.VAR,
						Specs: {spec},
					},
				})
			}

			if ok {
				out = append(out, decls...)
			} else {
				out = append(out, s)
			}
		case *ast.DeclStmt:
			if g, ok := stmt.Decl.(*ast.GenDecl); ok && g.Tok == token.VAR {
				for _, sp := range g.Specs {
					vs := sp.(*ast.ValueSpec)
					if vs.Type == nil || len(vs.Values) == 0 || len(vs.Values) != len(vs.Names) {
						continue
					}

					zero := true

					for _, v := range vs.Values {
						zero = zero && isZeroValue(info, v)
					}

					if zero {
						vs.Values = nil
					}
				}
			}

			out = append(out, s)
		default:
			out = append(out, s)
		}
	}

	return out
}

// This file implements the zero initialiser canonicalisation of -strict: a variable declared with a zero value is written as a var declaration without one, so var x int = 0, var x int, x := 0, x := MyInt(0) and x := T{} (for a struct or array T) all print the same way. The printer's own pass (strictZeroVars in go/printer/strict.go) handles the plain literal forms it can see without types; this pass, with the types of the file, handles the rest: several names at once, constants of named types, typed nils, and all-zero struct and array literals. The type is written as the source spells it where it can (a conversion's type, a literal's type) and otherwise as the type checker spells it in this file's own imports.
//
// zeroValueVars rewrites the zero initialisers of the statement lists of file.
func zeroValueVars(fset *token.FileSet, filename string, file *ast.File, typesOf func() *types.Info) {
	if !mayZeroVars(file) {
		return
	}

	info := typesOf()
	qualifier := typeQualifier(file, filepath.Dir(filename))

	ast.Inspect(file, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.BlockStmt:
			x.List = zeroVarsList(fset, file, x.List, info, qualifier)
		case *ast.CaseClause:
			x.Body = zeroVarsList(fset, file, x.Body, info, qualifier)
		case *ast.CommClause:
			x.Body = zeroVarsList(fset, file, x.Body, info, qualifier)
		}

		return true
	})
}
