package main

import (
	"bytes"
	"go/parser"
	"go/token"
	"go/types"
	"strings"
	"testing"

	"forkmat/go/printer"
)

// structKeyText returns src with its same-package struct literals keyed, printed with white space collapsed.
func structKeyText(t *testing.T, src string) string {
	t.Helper()

	fset := token.NewFileSet()

	file, err := parser.ParseFile(fset, "x.go", src, parser.ParseComments|parser.SkipObjectResolution)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}

	keyStructLiterals(file, func() *types.Info {
		return checkTypes(fset, file)
	})

	var buf bytes.Buffer

	cfg := printer.Config{
		Mode: printer.UseSpaces | printer.TabIndent,
		Tabwidth: 8,
	}

	if err := cfg.Fprint(&buf, fset, file); err != nil {
		t.Fatalf("print: %v", err)
	}

	return strings.Join(strings.Fields(buf.String()), " ")
}

func TestKeyStructLiterals(t *testing.T) {
	tests := []struct {
		name, src, want string
	}{
		{
			name: "a same-package literal is keyed",
			src: "package p\n\ntype Point struct{ X, Y int }\n\nfunc f() {\n\t_ = Point{1, 2}\n\t_ = &Point{3, 4}\n}\n",
			want: "package p type Point struct{ X, Y int } func f() { _ = Point{X: 1, Y: 2} _ = &Point{X: 3, Y: 4} }",
		},
		{
			name: "nested and elided literals are keyed",
			src: "package p\n\ntype Point struct{ X, Y int }\n\nfunc f() {\n\t_ = []Point{{1, 2}}\n}\n",
			want: "package p type Point struct{ X, Y int } func f() { _ = []Point{{X: 1, Y: 2}} }",
		},
		{
			name: "an anonymous struct literal is keyed",
			src: "package p\n\nfunc f() {\n\t_ = struct{ X, Y int }{1, 2}\n}\n",
			want: "package p func f() { _ = struct{ X, Y int }{X: 1, Y: 2} }",
		},
		{
			name: "an embedded field is keyed by its type name",
			src: "package p\n\ntype E struct{ A int }\n\ntype S struct {\n\tE\n\tB int\n}\n\nfunc f() {\n\t_ = S{E{1}, 2}\n}\n",
			want: "package p type E struct{ A int } type S struct { E B int } func f() { _ = S{E: E{A: 1}, B: 2} }",
		},
		{
			name: "an instantiated generic literal is keyed",
			src: "package p\n\ntype Pair[T any] struct{ A, B T }\n\nfunc f() {\n\t_ = Pair[int]{1, 2}\n}\n",
			want: "package p type Pair[T any] struct{ A, B T } func f() { _ = Pair[int]{A: 1, B: 2} }",
		},
		{
			name: "an imported literal is left to the analyzer",
			src: "package p\n\nimport \"image\"\n\nfunc f() {\n\t_ = image.Point{1, 2}\n}\n",
			want: `package p import "image" func f() { _ = image.Point{1, 2} }`,
		},
		{
			name: "a keyed literal is left alone",
			src: "package p\n\ntype Point struct{ X, Y int }\n\nfunc f() {\n\t_ = Point{Y: 2, X: 1}\n}\n",
			want: "package p type Point struct{ X, Y int } func f() { _ = Point{Y: 2, X: 1} }",
		},
		{
			name: "a literal with a comment inside is left alone",
			src: "package p\n\ntype Point struct{ X, Y int }\n\nfunc f() {\n\t_ = Point{1, /* two */ 2}\n}\n",
			want: "Point{1 /* two */, 2}",
		},
		{
			name: "a literal with the wrong element count is left alone",
			src: "package p\n\ntype Point struct{ X, Y int }\n\nfunc f() {\n\t_ = Point{1}\n}\n",
			want: "Point{1}",
		},
		{
			name: "a slice literal is left alone",
			src: "package p\n\nfunc f() {\n\t_ = []int{1, 2}\n}\n",
			want: "[]int{1, 2}",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := structKeyText(t, tt.src); !strings.Contains(got, tt.want) {
				t.Errorf("got: %s\nwant containing: %s", got, tt.want)
			}
		})
	}
}
