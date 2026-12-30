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

// minMaxText returns src with its min and max returns folded for the given go version, printed with white space collapsed.
func minMaxText(t *testing.T, src, goVersion string) string {
	t.Helper()

	fset := token.NewFileSet()

	file, err := parser.ParseFile(fset, "x.go", src, parser.ParseComments|parser.SkipObjectResolution)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}

	foldMinMax(fset, file, goVersion, func() *types.Info {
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

func TestFoldMinMax(t *testing.T) {
	tests := []struct {
		name, src, goVersion, want string
	}{
		{
			name: "less than returning the smaller",
			src: "package p\n\nfunc f(a, b int) int {\n\tif a < b {\n\t\treturn a\n\t}\n\treturn b\n}\n",
			goVersion: "go1.21",
			want: "func f(a, b int) int { return min(a, b) }",
		},
		{
			name: "a fold followed by a plain comparison still folds",
			src: "package p\n\nfunc f(a, b int) int {\n\tif a < b {\n\t\treturn a\n\t}\n\treturn b\n}\n\nfunc g(a, b, c int) int {\n\tif a < b {\n\t\treturn c\n\t}\n\treturn b\n}\n",
			goVersion: "go1.21",
			want: "func f(a, b int) int { return min(a, b) }",
		},
		{
			name: "less than returning the larger",
			src: "package p\n\nfunc f(a, b int) int {\n\tif a < b {\n\t\treturn b\n\t}\n\treturn a\n}\n",
			goVersion: "go1.21",
			want: "func f(a, b int) int { return max(a, b) }",
		},
		{
			name: "greater than in if else",
			src: "package p\n\nfunc f(a, b int) int {\n\tif a > b {\n\t\treturn b\n\t} else {\n\t\treturn a\n\t}\n}\n",
			goVersion: "go1.21",
			want: "func f(a, b int) int { return min(a, b) }",
		},
		{
			name: "less equal returning the larger",
			src: "package p\n\nfunc f(a, b int) int {\n\tif a <= b {\n\t\treturn b\n\t}\n\treturn a\n}\n",
			goVersion: "go1.24",
			want: "func f(a, b int) int { return max(a, b) }",
		},
		{
			name: "strings fold",
			src: "package p\n\nfunc f(a, b string) string {\n\tif a < b {\n\t\treturn a\n\t}\n\treturn b\n}\n",
			goVersion: "go1.21",
			want: "func f(a, b string) string { return min(a, b) }",
		},
		{
			name: "a defined type folds in its own function",
			src: "package p\n\ntype D int\n\nfunc f(a, b D) D {\n\tif a < b {\n\t\treturn a\n\t}\n\treturn b\n}\n",
			goVersion: "go1.21",
			want: "func f(a, b D) D { return min(a, b) }",
		},
		{
			name: "floats keep their if",
			src: "package p\n\nfunc f(a, b float64) float64 {\n\tif a < b {\n\t\treturn a\n\t}\n\treturn b\n}\n",
			goVersion: "go1.21",
			want: "if a < b { return a } return b",
		},
		{
			name: "impure operands keep their if",
			src: "package p\n\nfunc f(g, h func() int) int {\n\tif g() < h() {\n\t\treturn g()\n\t}\n\treturn h()\n}\n",
			goVersion: "go1.21",
			want: "if g() < h() { return g() } return h()",
		},
		{
			name: "an if with an init statement is kept",
			src: "package p\n\nfunc f(a, b int) int {\n\tif m := a; m < b {\n\t\treturn a\n\t}\n\treturn b\n}\n",
			goVersion: "go1.21",
			want: "if m := a; m < b { return a } return b",
		},
		{
			name: "a comment in the if is kept",
			src: "package p\n\nfunc f(a, b int) int {\n\tif a < b { // pick\n\t\treturn a\n\t}\n\treturn b\n}\n",
			goVersion: "go1.21",
			want: "if a < b { // pick return a } return b",
		},
		{
			name: "a branch returning another name is kept",
			src: "package p\n\nfunc f(a, b, c int) int {\n\tif a < b {\n\t\treturn a\n\t}\n\treturn c\n}\n",
			goVersion: "go1.21",
			want: "if a < b { return a } return c",
		},
		{
			name: "a result type the operands do not assign to is kept",
			src: "package p\n\ntype D int\n\nfunc f(a, b int) D {\n\tif a < b {\n\t\treturn a\n\t}\n\treturn b\n}\n",
			goVersion: "go1.21",
			want: "if a < b { return a } return b",
		},
		{
			name: "a shadowed min is kept",
			src: "package p\n\nfunc f(a, b int) int {\n\tif a < b {\n\t\treturn a\n\t}\n\treturn b\n}\n\nfunc min(a, b int) int { return a }\n",
			goVersion: "go1.21",
			want: "func f(a, b int) int { if a < b { return a } return b }",
		},
		{
			name: "before go1.21 is kept",
			src: "package p\n\nfunc f(a, b int) int {\n\tif a < b {\n\t\treturn a\n\t}\n\treturn b\n}\n",
			goVersion: "go1.20",
			want: "if a < b { return a } return b",
		},
		{
			name: "with no version is kept",
			src: "package p\n\nfunc f(a, b int) int {\n\tif a < b {\n\t\treturn a\n\t}\n\treturn b\n}\n",
			goVersion: "",
			want: "if a < b { return a } return b",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := minMaxText(t, tt.src, tt.goVersion); !strings.Contains(got, tt.want) {
				t.Errorf("got: %s\nwant containing: %s", got, tt.want)
			}
		})
	}
}
