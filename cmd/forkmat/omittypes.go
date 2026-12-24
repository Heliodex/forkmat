package main

import (
	"bytes"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"go/version"
	"slices"
	"strings"
)

// This file implements -omittypes: the type of a composite literal is removed where go1.28 can infer it from the assignment context, so var p Point = Point{1, 2} becomes var p Point = {1, 2}, and f(&Point{}) becomes f({}) where f takes a *Point.
//
// The rules of the language are left to the type checker: the types are removed, the package is checked again, and a removal is kept only when the literal still has the type it had, and the package has no new type error. It is applied to the printed source, since the layout of a literal can change once its type is gone, so the output is then formatted again.

type (
	// omission is a composite literal whose type may be removed. The offsets are those of the source.
	omission struct {
		start, lbrace int // the bytes to remove: the type, and the & before it
		rbrace int // where the literal ends
		typ string // the type of the expression, which it must keep
	}

	// omitCheck is what type-checking a source gives.
	omitCheck struct {
		errs map[string]int // the type errors, counted by message
		types map[int]string // the types of the untyped composite literals, by the offset of their brace
	}
)

// checkOmitted type-checks src as the file at filename, with the other files of its package.
func checkOmitted(filename, goVersion string, src []byte) (*ast.File, *types.Info, omitCheck, bool) {
	fset := sharedFset
	res := omitCheck{
		errs: map[string]int{},
		types: map[int]string{},
	}

	file, err := parser.ParseFile(fset, filename, src, parser.ParseComments)
	if err != nil {
		return nil, nil, res, false
	}

	files, ok := packageFiles(filename, file, strings.HasSuffix(filename, "_test.go"), false)
	if !ok {
		return nil, nil, res, false
	}

	info := &types.Info{
		Types: map[ast.Expr]types.TypeAndValue{},
	}
	conf := types.Config{
		Importer: sharedImporter,
		GoVersion: goVersion,
		Error: func(err error) {
			if te, ok := errors.AsType[types.Error](err); ok {
				res.errs[te.Msg]++
			}
		},
	}
	_, _ = conf.Check("forkmat.invalid/"+files[0].Name.Name, fset, files, info)

	ast.Inspect(file, func(n ast.Node) bool {
		if lit, ok := n.(*ast.CompositeLit); ok && lit.Type == nil {
			if t := info.Types[lit].Type; t != nil {
				res.types[fset.Position(lit.Lbrace).Offset] = types.TypeString(t, nil)
			}
		}

		return true
	})

	return file, info, res, true
}

// hasKeyed reports whether an element of lit is a key: value pair.
func hasKeyed(lit *ast.CompositeLit) bool {
	return slices.ContainsFunc(lit.Elts, func(e ast.Expr) bool {
		_, ok := e.(*ast.KeyValueExpr)

		return ok
	})
}

// omissions returns the typed composite literals of file, in source order.
func omissions(file *ast.File, info *types.Info, fset func(token.Pos) int, keep func(*ast.CompositeLit, types.Type) bool) (out []omission) {
	var end int

	seen := map[*ast.CompositeLit]bool{}
	add := func(expr ast.Expr, lit *ast.CompositeLit) {
		seen[lit] = true
		t := info.Types[expr].Type

		if t == nil || info.Types[lit].Type == nil || keep(lit, info.Types[lit].Type) {
			return
		}

		typ := types.TypeString(t, nil)

		// a type that could not be resolved, such as one from a failed import, looks the same whether or not it can be inferred
		if strings.Contains(typ, types.Typ[types.Invalid].String()) {
			return
		}

		o := omission{
			start: fset(expr.Pos()),
			lbrace: fset(lit.Lbrace),
			rbrace: fset(lit.Rbrace),
			typ: typ,
		}

		// a literal in the type of another, such as in an array length, goes with that type
		if o.start < end {
			return
		}

		for _, c := range file.Comments {
			if fset(c.End()) > o.start && fset(c.Pos()) < o.lbrace {
				return
			}
		}

		end = o.lbrace
		out = append(out, o)
	}

	ast.Inspect(file, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.CompositeLit:
			if x.Type != nil && !seen[x] {
				add(x, x)
			}
		case *ast.UnaryExpr:
			if lit, ok := x.X.(*ast.CompositeLit); ok && x.Op == token.AND && lit.Type != nil {
				add(x, lit)
			}
		}

		return true
	})

	return
}

// removeTypes returns src without the types of the omissions, which are in source order, and the offset each brace moves to.
func removeTypes(src []byte, list []omission) ([]byte, []int) {
	var out []byte

	braces := make([]int, len(list))

	var last int

	for i, o := range list {
		out = append(out, src[last:o.start]...)
		braces[i] = len(out)
		last = o.lbrace
	}

	return append(out, src[last:]...), braces
}

// splitsOnceUntyped reports whether -strict would split the literal over several lines without its type: a keyed map literal on one line stays there only while the map type is written.
func splitsOnceUntyped(fset *token.FileSet, lit *ast.CompositeLit, t types.Type) bool {
	if !*strict || !hasKeyed(lit) || fset.Position(lit.Lbrace).Line != fset.Position(lit.Rbrace).Line {
		return false
	}

	_, isMap := t.Underlying().(*types.Map)

	return isMap
}

// unusedImportError reports whether msg is the type checker's error for an import that nothing uses.
func unusedImportError(msg string) bool {
	return strings.Contains(msg, "imported") && strings.Contains(msg, "not used")
}

// newErrors reports whether after has a type error that before does not, apart from unused imports.
func newErrors(before, after map[string]int) bool {
	for msg, n := range after {
		if n > before[msg] && !unusedImportError(msg) {
			return true
		}
	}

	return false
}

// keptOmissions returns the omissions of list that can be made together: each literal keeps its type, and no type error is added.
func keptOmissions(filename, goVersion string, src []byte, before omitCheck, kept, list []omission) []omission {
	for len(list) > 0 {
		all := slices.Concat(kept, list)

		slices.SortFunc(all, func(a, b omission) int {
			return a.start - b.start
		})

		out, braces := removeTypes(src, all)
		_, _, after, ok := checkOmitted(filename, goVersion, out)

		if !ok {
			break
		}

		lost := map[int]bool{}

		for i, o := range all {
			if after.types[braces[i]] != o.typ {
				lost[o.start] = true
			}
		}

		if fewer := slices.DeleteFunc(slices.Clone(list), func(o omission) bool {
			// a literal inside another lost one may only have lost its context, so it is tried again without that one
			return lost[o.start] && !slices.ContainsFunc(all, func(outer omission) bool {
				return lost[outer.start] && outer.start < o.start && o.start < outer.rbrace
			})
		}); len(fewer) < len(list) {
			list = fewer
			continue
		}

		if len(lost) == 0 && !newErrors(before.errs, after.errs) {
			return all
		}

		break
	}

	if len(list) < 2 {
		return kept
	}

	// the omissions cannot all be made, and the errors do not say which to leave, so each half is tried on its own
	half := len(list) / 2
	kept = keptOmissions(filename, goVersion, src, before, kept, list[:half])

	return keptOmissions(filename, goVersion, src, before, kept, list[half:])
}

// omitTypes returns src with the composite literal types that can be inferred removed. It needs a module of go 1.28 or later, and a package that can be checked as a whole; otherwise src is returned as is.
func omitTypes(filename string, src []byte) []byte {
	goVersion := moduleGoVersion(filename)
	if goVersion == "" || version.Compare(goVersion, "go1.28") < 0 {
		return src
	}

	if !bytes.ContainsRune(src, '{') {
		return src
	}

	file, info, before, ok := checkOmitted(filename, goVersion, src)
	if !ok || isGenerated(file) {
		return src
	}

	// the positions of the file are offsets from its start
	offset := func(p token.Pos) int {
		return int(p - file.FileStart)
	}
	lines := token.NewFileSet()

	lines.AddFile(filename, -1, len(src)).SetLinesForContent(src)

	list := omissions(file, info, offset, func(lit *ast.CompositeLit, t types.Type) bool {
		return splitsOnceUntyped(lines, {
			Lbrace: token.Pos(offset(lit.Lbrace) + 1),
			Rbrace: token.Pos(offset(lit.Rbrace) + 1),
			Elts: lit.Elts,
		}, t)
	})
	kept := keptOmissions(filename, goVersion, src, before, nil, list)

	if len(kept) == 0 {
		return src
	}

	out, _ := removeTypes(src, kept)

	if *importsFlag {
		out = removeUnusedImports(filename, out)
	}

	_, _, after, ok := checkOmitted(filename, goVersion, out)
	if !ok {
		return src
	}

	for msg, n := range after.errs {
		if n > before.errs[msg] {
			return src
		}
	}

	return out
}
