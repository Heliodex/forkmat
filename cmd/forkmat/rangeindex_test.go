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

// rangeIndexText returns src with its unused range indexes dropped, printed with white space collapsed.
func rangeIndexText(t *testing.T, src string) string {
	t.Helper()

	fset := token.NewFileSet()

	file, err := parser.ParseFile(fset, "x.go", src, parser.ParseComments|parser.SkipObjectResolution)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}

	dropRangeIndex(fset, file, func() *types.Info {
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

func TestDropRangeIndex(t *testing.T) {
	tests := []struct {
		name, src, want string
	}{
		{
			name: "index used only as blank",
			src: "package p\n\nfunc f(xs []int) {\n\tfor i, v := range xs {\n\t\t_ = i\n\t\t_ = v\n\t}\n}\n",
			want: "for _, v := range xs { _ = v }",
		},
		{
			name: "one variable range",
			src: "package p\n\nfunc f(xs []int) {\n\tfor i := range xs {\n\t\t_ = i\n\t}\n}\n",
			want: "for range xs { }",
		},
		{
			name: "blank assignments nested in the body go too",
			src: "package p\n\nfunc f(xs []int) {\n\tfor i, v := range xs {\n\t\tif v > 0 {\n\t\t\t_ = i\n\t\t}\n\t\t_ = i\n\t\t_ = v\n\t}\n}\n",
			want: "for _, v := range xs { if v > 0 { } _ = v }",
		},
		{
			name: "a closure blank assignment goes too",
			src: "package p\n\nfunc f(xs []int) {\n\tfor i, v := range xs {\n\t\tg := func() { _ = i }\n\t\tg()\n\t\t_ = v\n\t}\n}\n",
			want: "for _, v := range xs { g := func() {} g() _ = v }",
		},
		{
			name: "a real use keeps the index",
			src: "package p\n\nfunc f(xs []int) int {\n\ts := 0\n\tfor i, v := range xs {\n\t\ts += v + i\n\t}\n\treturn s\n}\n",
			want: "for i, v := range xs { s += v + i }",
		},
		{
			name: "an inner loop variable of the same name is its own",
			src: "package p\n\nfunc f(xs, ys []int) int {\n\ts := 0\n\tfor i, v := range xs {\n\t\tfor i := range ys {\n\t\t\t_ = i\n\t\t}\n\t\ts += v + i\n\t}\n\treturn s\n}\n",
			want: "for i, v := range xs { for range ys { } s += v + i }",
		},
		{
			name: "an index used to index is kept",
			src: "package p\n\nfunc f(xs []int) {\n\tfor i, v := range xs {\n\t\t_ = xs[i]\n\t\t_ = v\n\t}\n}\n",
			want: "for i, v := range xs { _ = xs[i] _ = v }",
		},
		{
			name: "an assignment form keeps its index",
			src: "package p\n\nfunc f(xs []int) {\n\tvar i, v int\n\tfor i, v = range xs {\n\t\t_ = i\n\t\t_ = v\n\t}\n}\n",
			want: "for i, v = range xs { _ = i _ = v }",
		},
		{
			name: "a comment on the blank assignment keeps the loop",
			src: "package p\n\nfunc f(xs []int) {\n\tfor i, v := range xs {\n\t\t_ = i // keep me\n\t\t_ = v\n\t}\n}\n",
			want: "for i, v := range xs { _ = i // keep me _ = v }",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := rangeIndexText(t, tt.src); !strings.Contains(got, tt.want) {
				t.Errorf("got: %s\nwant containing: %s", got, tt.want)
			}
		})
	}
}
