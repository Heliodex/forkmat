package main

import (
	"bytes"
	"go/parser"
	"go/token"
	"strings"
	"testing"

	"forkmat/go/printer"
)

// emptyText returns src with its empty slice declarations rewritten, printed with
// white space collapsed.
func emptyText(t *testing.T, src string) string {
	t.Helper()

	fset := token.NewFileSet()

	file, err := parser.ParseFile(fset, "x.go", src, parser.ParseComments)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}

	emptyAllocs(file)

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

func TestEmptyAllocs(t *testing.T) {
	tests := []struct {
		name, body, want string
	}{
		{
			name: "only appended to and ranged over",
			body: "x := []int{}\n\tfor _, v := range xs {\n\t\tx = append(x, v)\n\t}\n\t_ = len(x)",
			want: "var x []int for _, v := range xs { x = append(x, v) } _ = len(x)",
		},
		{
			name: "returned keeps the declaration",
			body: "x := []int{}\n\treturn x",
			want: "x := []int{} return x",
		},
		{
			name: "a comparison with nil keeps the declaration",
			body: "x := []int{}\n\t_ = x == nil",
			want: "x := []int{} _ = x == nil",
		},
		{
			name: "a slice expression keeps the declaration",
			body: "x := []int{}\n\t_ = x[:0]",
			want: "x := []int{} _ = x[:0]",
		},
		{
			name: "made with length zero",
			body: "x := make([]int, 0)\n\tx = append(x, 1)",
			want: "var x []int",
		},
		{
			name: "made with a capacity keeps the declaration",
			body: "x := make([]int, 0, 4)\n\tx = append(x, 1)",
			want: "x := make([]int, 0, 4)",
		},
		{
			name: "only assigned to the blank identifier",
			body: "x := []int{}\n\t_ = x",
			want: "var x []int",
		},
		{
			name: "a map only ranged over, measured and read",
			body: "x := map[string]int{}\n\tfor k := range x {\n\t\t_ = k\n\t}\n\t_ = len(x)\n\t_ = x[\"a\"]",
			want: "var x map[string]int",
		},
		{
			name: "a map made with a literal hint",
			body: "x := make(map[string]int, 8)\n\t_ = len(x)",
			want: "var x map[string]int",
		},
		{
			name: "a written map keeps the declaration",
			body: "x := map[string]int{}\n\tx[\"a\"] = 1",
			want: `x := map[string]int{} x["a"] = 1`,
		},
		{
			name: "a map deleted from keeps the declaration",
			body: "x := make(map[string]int)\n\tdelete(x, \"a\")",
			want: `x := make(map[string]int) delete(x, "a")`,
		},
		{
			name: "a map made with a computed hint keeps the declaration",
			body: "x := make(map[string]int, len(xs))\n\t_ = len(x)",
			want: "x := make(map[string]int, len(xs))",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			src := "package p\n\nfunc f(xs []int) {\n\t" + tt.body + "\n}\n"

			if got := emptyText(t, src); !strings.Contains(got, tt.want) {
				t.Errorf("got:\n%s\nwant:\n%s", got, tt.want)
			}
		})
	}
}
