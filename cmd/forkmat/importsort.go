package main

import (
	"bytes"
	"go/ast"
	"go/token"
	"slices"
	"strconv"
	"strings"
)

// importSegment is one spec of an import block with the lines it stands on in the source, from its doc comment or its own line through the end of its trailing comment's line.
type importSegment struct {
	text []byte // the lines of the spec, without a trailing newline
	lo int // the offset of the first line of text
	hi int // the offset just past the last line of text, at its newline or the end of the source
	std bool // whether its path is a standard library package
	path string
	name string // the explicit name of the spec, or "" if it has none
}

// importIsStd reports whether path names a standard library package: the first element of its path has no dot.
func importIsStd(path string) bool {
	first, _, _ := strings.Cut(path, "/")

	return !strings.Contains(first, ".")
}

// importSegmentOf returns the segment of s in layout l, and reports false when sorting it could not move it whole: when it shares a line with the spec before it, whose end is endPrev.
func importSegmentOf(l layout, s *ast.ImportSpec, endPrev token.Pos) (importSegment, bool) {
	start := s.Pos()

	if s.Doc != nil {
		start = s.Doc.Pos()
	}

	end := s.End()

	if s.Comment != nil {
		end = s.Comment.End()
	}

	if endPrev.IsValid() && l.line(endPrev) >= l.line(start) {
		return importSegment{}, false
	}

	lo := bytes.LastIndexByte(l.src[:l.off(start)], '\n') + 1
	hi := bytes.IndexByte(l.src[l.off(end):], '\n')

	var hiOff int

	if hi < 0 {
		hiOff = len(l.src)
	} else {
		hiOff = l.off(end) + hi
	}

	text := l.src[lo:hiOff]
	if bytes.ContainsRune(text, '\r') {
		return importSegment{}, false
	}

	path, err := strconv.Unquote(s.Path.Value)
	if err != nil {
		path = s.Path.Value
	}

	var name string

	if s.Name != nil {
		name = s.Name.Name
	}

	return importSegment{
		text: text,
		lo: lo,
		hi: hiOff,
		std: importIsStd(path),
		path: path,
		name: name,
	}, true
}

// importHasFreeComment reports whether a comment starts inside the declaration d other than as the doc or trailing comment of one of its specs. Such a comment belongs to the block rather than to a spec, so moving the specs would strand it or put it against the wrong one.
func importHasFreeComment(file *ast.File, d *ast.GenDecl) bool {
	attached := make(map[*ast.CommentGroup]bool, 2*len(d.Specs))

	for _, sp := range d.Specs {
		s := sp.(*ast.ImportSpec)

		if s.Doc != nil {
			attached[s.Doc] = true
		}

		if s.Comment != nil {
			attached[s.Comment] = true
		}
	}

	for _, g := range file.Comments {
		if g.Pos() >= d.Pos() && g.Pos() < d.End() && !attached[g] {
			return true
		}
	}

	return false
}

// importBlockEdit returns the edit that sorts the specs of the import declaration d in layout l into standard library packages first and the rest after them, each group with no blank lines inside it and one between the groups. Each spec moves with the lines of its doc and trailing comments. It reports false when the declaration is not a parenthesized block, holds a free comment, or has a spec sharing a line with its neighbour.
func importBlockEdit(l layout, file *ast.File, d *ast.GenDecl) (edit, bool) {
	if !d.Lparen.IsValid() || len(d.Specs) < 2 || importHasFreeComment(file, d) {
		return edit{}, false
	}

	var (
		segments []importSegment
		endPrev token.Pos
	)

	for _, sp := range d.Specs {
		seg, ok := importSegmentOf(l, sp.(*ast.ImportSpec), endPrev)
		if !ok {
			return edit{}, false
		}

		segments = append(segments, seg)
		endPrev = sp.End()

		if s := sp.(*ast.ImportSpec); s.Comment != nil {
			endPrev = s.Comment.End()
		}
	}

	sorted := slices.Clone(segments)

	slices.SortStableFunc(sorted, func(a, b importSegment) int {
		if a.std != b.std {
			if a.std {
				return -1
			}

			return 1
		}

		if c := strings.Compare(a.path, b.path); c != 0 {
			return c
		}

		return strings.Compare(a.name, b.name)
	})

	var text []byte

	for i, seg := range sorted {
		if i > 0 {
			text = append(text, '\n')

			if seg.std != sorted[i-1].std {
				text = append(text, '\n')
			}
		}

		text = append(text, seg.text...)
	}

	// the region from the first line of the first spec to the last line of the last spec, in source order
	regionStart := segments[0].lo
	regionEnd := segments[len(segments)-1].hi

	if bytes.Equal(text, l.src[regionStart:regionEnd]) {
		return edit{}, false
	}

	return edit{
		start: regionStart,
		end: regionEnd,
		text: text,
	}, true
}

// sortImportBlocks sorts the specs of each import block of the file into standard library packages first and the rest after them, moving each spec with its doc and trailing comments, in the source text. It is a pass of the -strict reordering (see reorder.go): sorting there, before printing, is what lets a commented block be sorted at all, since the printer flushes comments in source order and a block it reorders at print time strands them. A block holding a free comment keeps its order and its groups, as it does in the printer.
func sortImportBlocks(fset *token.FileSet, file *ast.File, src []byte) []byte {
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

	for _, decl := range file.Decls {
		g, ok := decl.(*ast.GenDecl)
		if !ok || g.Tok != token.IMPORT {
			continue
		}

		if e, ok := importBlockEdit(l, file, g); ok {
			edits = append(edits, e)
		}
	}

	if len(edits) == 0 {
		return src
	}

	return applyEdits(src, edits)
}
