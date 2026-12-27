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

// interfaceRunEdits returns the edits that sort each run of consecutive methods of it alphabetically by name. Embedded interfaces and type elements are not methods: they stay where they are and end a run, so a run's methods sort among themselves and nothing crosses an embedded element.
func interfaceRunEdits(l layout, it *ast.InterfaceType) (edits []edit) {
	fields := it.Methods.List

	segments := make([]interfaceSegment, len(fields))

	for i := range fields {
		seg, ok := interfaceSegmentOf(l, it, fields, i)
		if !ok {
			return nil
		}

		segments[i] = seg
	}

	for i := 0; i < len(segments); {
		if segments[i].name == "" {
			i++
			continue
		}

		j := i + 1

		for j < len(segments) && segments[j].name != "" {
			j++
		}

		run := slices.Clone(segments[i:j])

		slices.SortStableFunc(run, func(a, b interfaceSegment) int {
			return strings.Compare(a.name, b.name)
		})

		var text []byte

		for k, seg := range run {
			if k > 0 {
				text = append(text, '\n')
			}

			text = append(text, seg.text...)
		}

		lo, hi := segments[i].lo, segments[j-1].hi

		if !bytes.Equal(text, l.src[lo:hi]) {
			edits = append(edits, edit{
				start: lo,
				end: hi,
				text: text,
			})
		}

		i = j
	}

	return
}

// This file implements the interface method sorting of -strict: the methods of an interface are written in alphabetical order, like the functions of a file, each moving with the lines of its doc, lead-in and trailing comments. Sorting happens in the source text, before printing, for the same reason import sorting does (see importsort.go): the printer flushes comments in source order. An interface whose fields share lines with each other or with its braces keeps its order, since a field's lines cannot then move whole.

// sortInterfaceMethods sorts the methods of every interface of the file in the source text.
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
			edits = append(edits, interfaceRunEdits(l, it)...)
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
