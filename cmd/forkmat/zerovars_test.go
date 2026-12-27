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

// zeroVarsText returns src with its zero initialisers rewritten, printed with white space collapsed.
func zeroVarsText(t *testing.T, src string) string {
	t.Helper()

	fset := token.NewFileSet()

	file, err := parser.ParseFile(fset, "x.go", src, parser.ParseComments|parser.SkipObjectResolution)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}

	zeroValueVars(fset, "x.go", file, func() *types.Info {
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

func TestZeroValueVars(t *testing.T) {
	tests := []struct {
		name, src, want string
	}{
		{
			name: "typed zero values become var declarations without values",
			src: "package p\n\ntype MyInt int\n\ntype Point struct{ X, Y int }\n\nconst Zero = 0\n\nfunc f() {\n\tvar a int = 0\n\tvar b *Point = nil\n\tvar c, d string = \"\", \"\"\n\tx := MyInt(0)\n\ty := Point{}\n\tz := Point{0, 0}\n\tw := [3]int{0, 0, 0}\n\tu := Zero\n\tq, r := 0, \"\"\n\t_, _, _, _, _, _, _, _ = a, b, c, d, x, y, z, w\n\t_, _, _ = u, q, r\n}\n",
			want: "var a int var b *Point var c, d string var x MyInt var y Point var z Point var w [3]int var u int var q int var r string",
		},
		{
			name: "a slice of zeroes is not the zero value",
			src: "package p\n\nfunc f() {\n\tv := []int{0, 0}\n\t_ = v\n}\n",
			want: "v := []int{0, 0}",
		},
		{
			name: "a partially zero struct is kept",
			src: "package p\n\ntype Point struct{ X, Y int }\n\nfunc f() {\n\tp := Point{1, 0}\n\t_ = p\n}\n",
			want: "p := Point{1, 0}",
		},
		{
			name: "a := that assigns a parameter is kept",
			src: "package p\n\nfunc f(x int) int {\n\tx := 0\n\treturn x\n}\n",
			want: "x := 0 return x",
		},
		{
			name: "a trailing comment survives a dropped value",
			src: "package p\n\nfunc f() {\n\tvar a int = 0 // the count\n\t_ = a\n}\n",
			want: "var a int // the count",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := zeroVarsText(t, tt.src); !strings.Contains(got, tt.want) {
				t.Errorf("got: %s\nwant containing: %s", got, tt.want)
			}
		})
	}
}
