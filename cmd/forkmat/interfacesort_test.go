package main

import (
	"go/parser"
	"go/token"
	"testing"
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
			name: "an embedded interface ends a run",
			src: "package p\n\nimport \"io\"\n\ntype I interface {\n\tZ()\n\tM()\n\tio.Reader\n\tY()\n\tB()\n}\n",
			want: "package p\n\nimport \"io\"\n\ntype I interface {\n\tM()\n\tZ()\n\tio.Reader\n\tB()\n\tY()\n}\n",
		},
		{
			name: "a type element ends a run",
			src: "package p\n\ntype I interface {\n\t~int | ~string\n\tZ()\n\tA()\n}\n",
			want: "package p\n\ntype I interface {\n\t~int | ~string\n\tA()\n\tZ()\n}\n",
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
