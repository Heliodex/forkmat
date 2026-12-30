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

// boolReturnText returns src with its boolean returns folded, printed with white space collapsed.
func boolReturnText(t *testing.T, src string) string {
	t.Helper()

	fset := token.NewFileSet()

	file, err := parser.ParseFile(fset, "x.go", src, parser.ParseComments|parser.SkipObjectResolution)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}

	foldBoolReturns(fset, file, func() *types.Info {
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

func TestFoldBoolReturns(t *testing.T) {
	tests := []struct {
		name, src, want string
	}{
		{
			name: "if true and return false",
			src: "package p\n\nfunc f(x bool) bool {\n\tif x {\n\t\treturn true\n\t}\n\treturn false\n}\n",
			want: "func f(x bool) bool { return x }",
		},
		{
			name: "if false and return true",
			src: "package p\n\nfunc f(x bool) bool {\n\tif x {\n\t\treturn false\n\t}\n\treturn true\n}\n",
			want: "func f(x bool) bool { return !x }",
		},
		{
			name: "if else true false",
			src: "package p\n\nfunc f(x bool) bool {\n\tif x {\n\t\treturn true\n\t} else {\n\t\treturn false\n\t}\n}\n",
			want: "func f(x bool) bool { return x }",
		},
		{
			name: "if else false true negates a compound condition",
			src: "package p\n\nfunc f(x, y bool) bool {\n\tif x && y {\n\t\treturn false\n\t} else {\n\t\treturn true\n\t}\n}\n",
			want: "func f(x, y bool) bool { return !(x && y) }",
		},
		{
			name: "an if with an init statement is kept",
			src: "package p\n\nfunc f(x bool) bool {\n\tif y := x; y {\n\t\treturn true\n\t}\n\treturn false\n}\n",
			want: "if y := x; y { return true } return false",
		},
		{
			name: "a comment in the if is kept",
			src: "package p\n\nfunc f(x bool) bool {\n\tif x { // trail\n\t\treturn true\n\t}\n\treturn false\n}\n",
			want: "if x { // trail return true } return false",
		},
		{
			name: "the same value in both branches is kept",
			src: "package p\n\nfunc f(x bool) bool {\n\tif x {\n\t\treturn true\n\t}\n\treturn true\n}\n",
			want: "if x { return true } return true",
		},
		{
			name: "a non-literal branch is kept",
			src: "package p\n\nfunc f(x, y bool) bool {\n\tif x {\n\t\treturn y\n\t}\n\treturn false\n}\n",
			want: "if x { return y } return false",
		},
		{
			name: "an else if chain is kept",
			src: "package p\n\nfunc f(x, y bool) bool {\n\tif x {\n\t\treturn true\n\t} else if y {\n\t\treturn false\n\t} else {\n\t\treturn true\n\t}\n}\n",
			want: "} else if y { return false } else { return true }",
		},
		{
			name: "a bool condition in a defined bool function is kept",
			src: "package p\n\ntype B bool\n\nfunc f(x bool) B {\n\tif x {\n\t\treturn true\n\t}\n\treturn false\n}\n",
			want: "func f(x bool) B { if x { return true } return false }",
		},
		{
			name: "a defined bool condition in its own function folds",
			src: "package p\n\ntype B bool\n\nfunc f(x B) B {\n\tif x {\n\t\treturn false\n\t}\n\treturn true\n}\n",
			want: "func f(x B) B { return !x }",
		},
		{
			name: "a returned named constant is kept",
			src: "package p\n\nconst debug = false\n\nfunc f(x bool) bool {\n\tif x {\n\t\treturn true\n\t}\n\treturn debug\n}\n",
			want: "if x { return true } return debug",
		},
		{
			name: "a constant condition is kept",
			src: "package p\n\nfunc f() bool {\n\tif true {\n\t\treturn true\n\t}\n\treturn false\n}\n",
			want: "if true { return true } return false",
		},
		{
			name: "a shadowed true is kept",
			src: "package p\n\nfunc f(x bool) bool {\n\ttrue := false\n\t_ = true\n\tif x {\n\t\treturn true\n\t}\n\treturn false\n}\n",
			want: "if x { return true } return false",
		},
		{
			name: "a fold followed by a non-literal branch still folds",
			src: "package p\n\nfunc f(x bool) bool {\n\tif x {\n\t\treturn true\n\t}\n\treturn false\n}\n\nfunc g(y, z bool) bool {\n\tif y {\n\t\treturn z\n\t}\n\treturn false\n}\n",
			want: "func f(x bool) bool { return x }",
		},
		{
			name: "inside a case clause",
			src: "package p\n\nfunc f(x bool) bool {\n\tswitch x {\n\tcase true:\n\t\tif x {\n\t\t\treturn false\n\t\t}\n\t\treturn true\n\t}\n\treturn false\n}\n",
			want: "case true: return !x } return false",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := boolReturnText(t, tt.src); !strings.Contains(got, tt.want) {
				t.Errorf("got: %s\nwant containing: %s", got, tt.want)
			}
		})
	}
}
