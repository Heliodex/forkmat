package main

import (
	"bytes"
	"forkmat/go/printer"
	"go/parser"
	"go/token"
	"go/types"
	"strings"
	"testing"
)

// identitiesText returns src with its bool and nil identities rewritten, printed with white space collapsed, so that layout does not matter.
func identitiesText(t *testing.T, src string) string {
	t.Helper()

	fset := token.NewFileSet()

	file, err := parser.ParseFile(fset, "x.go", src, parser.ParseComments|parser.SkipObjectResolution)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}

	boolIdentities(file, func() *types.Info {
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

func TestBoolIdentities(t *testing.T) {
	tests := []struct {
		name, src, want string
	}{
		{
			name: "comparisons with true and false",
			src: "package p\n\nfunc f(x, y bool) bool {\n\t_ = x == true\n\t_ = true == y\n\t_ = x != false\n\t_ = x == false\n\t_ = y != true\n\treturn x\n}\n",
			want: "package p func f(x, y bool) bool { _ = x _ = y _ = x _ = !x _ = !y return x }",
		},
		{
			name: "double negation",
			src: "package p\n\nfunc f(x bool) bool {\n\t_ = !!x\n\t_ = !(!x)\n\treturn x\n}\n",
			want: "package p func f(x bool) bool { _ = x _ = x return x }",
		},
		{
			name: "and true and or false",
			src: "package p\n\nfunc f(x, y bool) bool {\n\t_ = x && true\n\t_ = true && y\n\t_ = x || false\n\t_ = false || y\n\treturn x\n}\n",
			want: "package p func f(x, y bool) bool { _ = x _ = y _ = x _ = y return x }",
		},
		{
			name: "the absorbing forms keep their operand",
			src: "package p\n\nfunc f(x bool) bool {\n\t_ = x && false\n\t_ = x || true\n\treturn x\n}\n",
			want: "package p func f(x bool) bool { _ = x && false _ = x || true return x }",
		},
		{
			name: "a defined bool type is kept",
			src: "package p\n\ntype B bool\n\nfunc f(b B) B {\n\t_ = b == true\n\t_ = !!b\n\t_ = b && true\n\treturn b\n}\n",
			want: "package p type B bool func f(b B) B { _ = b == true _ = !!b _ = b && true return b }",
		},
		{
			name: "nil goes second",
			src: "package p\n\nfunc f(p *int, ch chan int) bool {\n\t_ = nil == p\n\t_ = nil != ch\n\t_ = p == nil\n\treturn true\n}\n",
			want: "package p func f(p *int, ch chan int) bool { _ = p == nil _ = ch != nil _ = p == nil return true }",
		},
		{
			name: "constant comparisons are kept",
			src: "package p\n\nfunc f() bool {\n\t_ = true == true\n\t_ = true == false\n\treturn true\n}\n",
			want: "package p func f() bool { _ = true == true _ = true == false return true }",
		},
		{
			name: "a shadowed true is kept",
			src: "package p\n\nfunc f() bool {\n\ttrue := false\n\t_ = true\n\tx := true\n\t_ = x == true\n\treturn x\n}\n",
			want: "package p func f() bool { true := false _ = true x := true _ = x == true return x }",
		},
		{
			name: "nested identities",
			src: "package p\n\nfunc f(x, y bool) bool {\n\t_ = (x && y) == true\n\t_ = !!(x || y)\n\treturn x\n}\n",
			want: "package p func f(x, y bool) bool { _ = x && y _ = x || y return x }",
		},
		{
			name: "an identity followed by a plain comparison still folds",
			src: "package p\n\nfunc f(x, y bool) bool {\n\t_ = x == true\n\t_ = x == y\n\treturn x\n}\n",
			want: "package p func f(x, y bool) bool { _ = x _ = x == y return x }",
		},
		{
			name: "platform constant conditions are kept",
			src: "package p\n\nconst goos = \"linux\"\n\nfunc f(x bool) bool {\n\t_ = x && goos != \"js\" && goos != \"wasip1\"\n\t_ = x || goos == \"windows\"\n\treturn x\n}\n",
			want: "package p const goos = \"linux\" func f(x bool) bool { _ = x && goos != \"js\" && goos != \"wasip1\" _ = x || goos == \"windows\" return x }",
		},
		{
			name: "named constants are kept",
			src: "package p\n\nconst on, off = true, false\n\nfunc f(x bool) bool {\n\t_ = x == on\n\t_ = x != off\n\t_ = x == off\n\t_ = x && on\n\t_ = off || x\n\treturn x\n}\n",
			want: "package p const on, off = true, false func f(x bool) bool { _ = x == on _ = x != off _ = x == off _ = x && on _ = off || x return x }",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := identitiesText(t, tt.src); got != tt.want {
				t.Errorf("got: %s\nwant: %s", got, tt.want)
			}
		})
	}
}
