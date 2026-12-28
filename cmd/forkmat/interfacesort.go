package main

import (
	"bytes"
	"go/ast"
	"go/token"
	"slices"
	"strings"
)

// interfaceSegment is one field of an interface with the lines it stands on in the source, from the line after the field before it (its doc and lead-in comments included) through the end of its trailing comment's line.
type interfaceSegment struct {
	text []byte // the lines of the field, without a trailing newline
	lo int // the offset of the first line of text
	hi int // the offset just past the last line of text, at its newline or the end of the source
	name string // the method name, or "" for an embedded interface or type element
}

// fieldLineStart returns the offset of the first line of the segment of the field at index i of fields, which begins after the field before it ends at endPrev (the opening brace for the first field).
func interfaceSegmentOf(l layout, it *ast.InterfaceType, fields []*ast.Field, i int) (interfaceSegment, bool) {
	f := fields[i]
	start := f.Pos()

	if f.Doc != nil {
		start = f.Doc.Pos()
	}

	end := f.End()

	if f.Comment != nil {
		end = f.Comment.End()
	}

	prevEnd := it.Methods.Opening

	if i > 0 {
		prevEnd = fields[i-1].End()

		if c := fields[i-1].Comment; c != nil {
			prevEnd = c.End()
		}
	}

	if l.line(prevEnd) >= l.line(start) || l.line(end) >= l.line(it.Methods.Closing) {
		// the field shares a line with its neighbour or with a brace, so its lines cannot move whole
		return interfaceSegment{}, false
	}

	lo := l.lineEnd(l.off(prevEnd))

	if i == 0 {
		lo = bytes.LastIndexByte(l.src[:l.off(start)], '\n') + 1
	}

	hi := l.off(end)

	if nl := bytes.IndexByte(l.src[hi:], '\n'); nl >= 0 {
		hi += nl
	} else {
		hi = len(l.src)
	}

	var name string

	if len(f.Names) > 0 {
		name = f.Names[0].Name
	}

	return interfaceSegment{
		text: l.src[lo:hi],
		lo: lo,
		hi: hi,
		name: name,
	}, true
}

// interfaceSortEdits returns the edit that puts the fields of it in canonical order: embedded interfaces and type elements first, in their source order, then methods sorted alphabetically by name. The sort is stable within each group, so embedded elements keep their relative order and equal method names keep theirs.
func interfaceSortEdits(l layout, it *ast.InterfaceType) (edits []edit) {
	fields := it.Methods.List

	segments := make([]interfaceSegment, len(fields))

	for i := range fields {
		seg, ok := interfaceSegmentOf(l, it, fields, i)
		if !ok {
			return nil
		}

		segments[i] = seg
	}

	sorted := slices.Clone(segments)

	slices.SortStableFunc(sorted, func(a, b interfaceSegment) int {
		// an embedded element (name "") sorts before every method, and among themselves by source order (stable)
		if a.name == "" != (b.name == "") {
			if a.name == "" {
				return -1
			}

			return 1
		}

		return strings.Compare(a.name, b.name)
	})

	var text []byte

	for k, seg := range sorted {
		if k > 0 {
			text = append(text, '\n')
		}

		segText := seg.text

		if k == 0 {
			// a segment that stood below another carries the blank lines above it; none belongs above the first field
			for len(segText) > 0 && segText[0] == '\n' {
				segText = segText[1:]
			}
		}

		text = append(text, segText...)
	}

	lo, hi := segments[0].lo, segments[len(segments)-1].hi

	if !bytes.Equal(text, l.src[lo:hi]) {
		edits = append(edits, edit{
			start: lo,
			end: hi,
			text: text,
		})
	}

	return
}

// flattenUnion appends the terms of the union e to out. A parenthesized union is one term as written.
func flattenUnion(e ast.Expr, out *[]ast.Expr) {
	if b, ok := e.(*ast.BinaryExpr); ok && b.Op == token.OR {
		flattenUnion(b.X, out)
		flattenUnion(b.Y, out)

		return
	}

	*out = append(*out, e)
}

// unionTerms returns the terms of the union e sorted by their printed form, or false when e is not a union of at least two terms, a term does not print, or a comment lies inside e (which sorting the terms would strand).
func unionTerms(file *ast.File, e ast.Expr) ([]ast.Expr, bool) {
	var terms []ast.Expr

	flattenUnion(e, &terms)

	if len(terms) < 2 || hasComment(file, e.Pos(), e.End()) {
		return nil, false
	}

	texts := make([]string, len(terms))

	for i, term := range terms {
		texts[i] = exprText(term)
		if texts[i] == "" {
			return nil, false
		}
	}

	idx := make([]int, len(terms))
	for i := range idx {
		idx[i] = i
	}

	slices.SortStableFunc(idx, func(a, b int) int {
		return strings.Compare(texts[a], texts[b])
	})

	sorted := make([]ast.Expr, len(terms))

	for i, j := range idx {
		sorted[i] = terms[j]
	}

	return sorted, true
}

// sortUnionExpr sorts the terms of the union e in place (see unionTerms) and returns the expression to stand in its place.
func sortUnionExpr(file *ast.File, e ast.Expr) ast.Expr {
	terms, ok := unionTerms(file, e)
	if !ok {
		return e
	}

	out := terms[0]

	for _, term := range terms[1:] {
		out = &ast.BinaryExpr{
			X: out,
			OpPos: term.Pos(),
			Op: token.OR,
			Y: term,
		}
	}

	return out
}

// sortUnionTerms sorts the terms of every union in a type element position of file by their printed form: a field of an interface without a method name, and the constraint of a type parameter. A union elsewhere (a value expression) keeps its order, since its terms may not be types at all.
func sortUnionTerms(file *ast.File) {
	ast.Inspect(file, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.InterfaceType:
			if x.Methods != nil {
				for _, f := range x.Methods.List {
					if len(f.Names) == 0 {
						f.Type = sortUnionExpr(file, f.Type)
					}
				}
			}
		case *ast.FuncType:
			if x.TypeParams != nil {
				for _, f := range x.TypeParams.List {
					f.Type = sortUnionExpr(file, f.Type)
				}
			}
		case *ast.TypeSpec:
			if x.TypeParams != nil {
				for _, f := range x.TypeParams.List {
					f.Type = sortUnionExpr(file, f.Type)
				}
			}
		}

		return true
	})
}

// This file implements the interface canonicalisation of -strict, in two halves. sortInterfaceMethods puts the fields of an interface in canonical order in the source text: embedded interfaces and type elements first, in their source order, then methods sorted alphabetically by name, like the functions of a file, each moving with the lines of its doc, lead-in and trailing comments. Sorting happens in the source text, before printing, for the same reason import sorting does (see importsort.go): the printer flushes comments in source order. An interface whose fields share lines with each other or with a brace keeps its order in that round, since a field's lines cannot then move whole. sortUnionTerms (above) sorts the terms of a union by their printed form in the AST, after printing-time comments can no longer be stranded by it, since a comment inside the union keeps it.

// sortInterfaceMethods sorts the fields of every interface of the file in the source text.
func sortInterfaceMethods(fset *token.FileSet, file *ast.File, src []byte) []byte {
	tf := fset.File(file.Pos())
	if tf == nil {
		return src
	}

	l := layout{
		tf: tf,
		src: src,
		comments: file.Comments,
	}

	var edits []edit

	ast.Inspect(file, func(n ast.Node) bool {
		if it, ok := n.(*ast.InterfaceType); ok && it.Methods != nil {
			edits = append(edits, interfaceSortEdits(l, it)...)
		}

		return true
	})

	if len(edits) == 0 {
		return src
	}

	// an interface inside a method signature of another interface sorts within the outer one's segment, which moves whole: keep the edits that do not overlap, outermost first
	slices.SortStableFunc(edits, func(a, b edit) int {
		if a.start != b.start {
			return a.start - b.start
		}

		return b.end - a.end
	})

	kept := edits[:0]

	for _, e := range edits {
		if len(kept) == 0 || e.start >= kept[len(kept)-1].end {
			kept = append(kept, e)
		}
	}

	if len(kept) == 0 {
		return src
	}

	return applyEdits(src, kept)
}
