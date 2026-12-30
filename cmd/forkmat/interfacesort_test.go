package main

import (
	"bytes"
	"go/parser"
	"go/token"
	"strings"
	"testing"

	"forkmat/go/printer"
)

// interfaceSortOf returns src with the interface method pass applied, as reorderSource gives it.
func interfaceSortOf(t *testing.T, src string) string {
	t.Helper()

	fset := token.NewFileSet()

	file, err := parser.ParseFile(fset, "x.go", src, parser.ParseComments)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}

	return string(sortInterfaceMethods(fset, file, []byte(src)))
}

func TestSortInterfaceMethods(t *testing.T) {
	tests := []struct {
		name, src, want string
	}{
		{
			name: "methods sort by name with their comments",
			src: "package p\n\ntype I interface {\n\tZ()\n\t// doc for A\n\tA(x int) error // trailing A\n\tM()\n}\n",
			want: "package p\n\ntype I interface {\n\t// doc for A\n\tA(x int) error // trailing A\n\tM()\n\tZ()\n}\n",
		},
		{
			name: "embedded interfaces come first, then methods by name",
			src: "package p\n\nimport \"io\"\n\ntype I interface {\n\tZ()\n\tM()\n\tio.Reader\n\tY()\n\tB()\n}\n",
			want: "package p\n\nimport \"io\"\n\ntype I interface {\n\tio.Reader\n\tB()\n\tM()\n\tY()\n\tZ()\n}\n",
		},
		{
			name: "type elements come first, in their source order",
			src: "package p\n\nimport \"io\"\n\ntype I interface {\n\tZ()\n\tio.Reader\n\t~int | ~string\n\tM()\n\tcomparable\n\tA()\n}\n",
			want: "package p\n\nimport \"io\"\n\ntype I interface {\n\tio.Reader\n\t~int | ~string\n\tcomparable\n\tA()\n\tM()\n\tZ()\n}\n",
		},
		{
			name: "a multi-line signature moves whole",
			src: "package p\n\ntype I interface {\n\tZ(\n\t\tx int,\n\t) error\n\tA()\n}\n",
			want: "package p\n\ntype I interface {\n\tA()\n\tZ(\n\t\tx int,\n\t) error\n}\n",
		},
		{
			name: "methods sharing a line keep their order",
			src: "package p\n\ntype I interface {\n\tZ(); A()\n}\n",
			want: "package p\n\ntype I interface {\n\tZ(); A()\n}\n",
		},
		{
			name: "a nested interface sorts within its signature line",
			src: "package p\n\ntype J interface {\n\tM(interface {\n\t\tZ()\n\t\tA()\n\t})\n}\n",
			want: "package p\n\ntype J interface {\n\tM(interface {\n\t\tA()\n\t\tZ()\n\t})\n}\n",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := interfaceSortOf(t, tt.src); got != tt.want {
				t.Errorf("got:\n%s\nwant:\n%s", got, tt.want)
			}
		})
	}
}

// unionText returns src with its union terms sorted, printed with white space collapsed.
func unionText(t *testing.T, src string) string {
	t.Helper()

	fset := token.NewFileSet()

	file, err := parser.ParseFile(fset, "x.go", src, parser.ParseComments|parser.SkipObjectResolution)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}

	sortUnionTerms(file)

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

func TestSortUnionTerms(t *testing.T) {
	tests := []struct {
		name, src, want string
	}{
		{
			name: "terms of an interface union by printed form",
			src: "package p\n\ntype I interface {\n\t~string | int | ~int\n}\n",
			want: "type I interface { int | ~int | ~string }",
		},
		{
			name: "terms of a type parameter constraint",
			src: "package p\n\ntype C[T string | int] struct{ V T }\n\nfunc f[T ~string | ~int](v T) T { return v }\n",
			want: "type C[T int | string] struct{ V T } func f[T ~int | ~string](v T) T { return v }",
		},
		{
			name: "a comment inside the union keeps its order",
			src: "package p\n\ntype I interface {\n\t~string /* keep */ | ~int\n}\n",
			want: "~string /* keep */ | ~int",
		},
		{
			name: "a value union is kept",
			src: "package p\n\nfunc f(a, b int) int {\n\treturn b | a\n}\n",
			want: "return b | a",
		},
		{
			name: "an already sorted union is left alone",
			src: "package p\n\ntype I interface {\n\tint | ~int\n}\n",
			want: "int | ~int",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := unionText(t, tt.src); !strings.Contains(got, tt.want) {
				t.Errorf("got: %s\nwant containing: %s", got, tt.want)
			}
		})
	}
}
