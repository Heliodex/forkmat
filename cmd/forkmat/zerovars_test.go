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

// TestZeroVarsCommentStaysAbove checks that the comment above a := of several zero values stays above the var declaration it becomes.
func TestZeroVarsCommentStaysAbove(t *testing.T) {
	const (
		src string = "package p\n\nfunc f() {\n\t// the indices\n\ti, j := 0, 0\n\tprintln(i, j)\n}\n"
		want string = "\t// the indices\n\tvar i, j int\n"
	)

	resetFlags()
	initParserMode()

	*strict = true
	mode := printerMode
	printerMode |= printer.StrictLayout

	t.Cleanup(func() {
		*strict = false
		printerMode = mode
	})

	out, err := formatSource("x.go", []byte(src), false, false, nil)
	if err != nil {
		t.Fatalf("format: %v", err)
	}

	if !strings.Contains(string(out), want) {
		t.Errorf("got:\n%s\nwant containing:\n%s", out, want)
	}
}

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
			src: "package p\n\ntype MyInt int\n\ntype Point struct{ X, Y int }\n\nconst Zero = 0\n\nfunc f() {\n\tvar a int = 0\n\tvar b *Point = nil\n\tvar c, d string = \"\", \"\"\n\tx := MyInt(0)\n\ty := Point{}\n\tz := Point{0, 0}\n\tw := [3]int{0, 0, 0}\n\tq, r := 0, \"\"\n\t_, _, _, _, _, _, _, _ = a, b, c, d, x, y, z, w\n\t_, _ = q, r\n}\n",
			want: "var a int var b *Point var c, d string var x MyInt var y Point var z Point var w [3]int var q int var r string",
		},
		{
			name: "named constants are not written out zeros",
			src: "package p\n\nconst (\n\tdebug = false\n\tzero = 0\n\tempty = \"\"\n)\n\ntype T struct{ n int }\n\nfunc f() {\n\ta := debug\n\tvar b int = zero\n\tc := string(empty)\n\td := T{zero}\n\te := zero * 2\n\tz := 0\n\t_, _, _, _, _, _ = a, b, c, d, e, z\n}\n",
			want: "a := debug var b int = zero c := string(empty) d := T{zero} e := zero * 2 var z int",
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
