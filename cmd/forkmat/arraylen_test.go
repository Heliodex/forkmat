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

// arrayLenText returns src with its array lengths written out, printed with white space collapsed.
func arrayLenText(t *testing.T, src string) string {
	t.Helper()

	fset := token.NewFileSet()

	file, err := parser.ParseFile(fset, "x.go", src, parser.ParseComments|parser.SkipObjectResolution)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}

	arrayLengths(file, func() *types.Info {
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

func TestArrayLengths(t *testing.T) {
	tests := []struct {
		name, src, want string
	}{
		{
			name: "an ellipsis length is written out",
			src: "package p\n\nfunc f() {\n\t_ = [...]int{1, 2}\n}\n",
			want: "_ = [2]int{1, 2}",
		},
		{
			name: "a keyed element gives the length",
			src: "package p\n\nfunc f() {\n\t_ = [...]int{2: 5}\n}\n",
			want: "_ = [3]int{2: 5}",
		},
		{
			name: "an empty literal is zero",
			src: "package p\n\nfunc f() {\n\t_ = [...]int{}\n}\n",
			want: "_ = [0]int{}",
		},
		{
			name: "written inner lengths are written out too",
			src: "package p\n\nfunc f() {\n\t_ = [...][...]int{[...]int{1}, [...]int{2}}\n}\n",
			want: "_ = [2][1]int{[1]int{1}, [1]int{2}}",
		},
		{
			name: "a named length is kept",
			src: "package p\n\nconst N = 2\n\nfunc f() {\n\t_ = [N]int{1, 2}\n}\n",
			want: "_ = [N]int{1, 2}",
		},
		{
			name: "an explicit length is kept",
			src: "package p\n\nfunc f() {\n\t_ = [2]int{1, 2}\n}\n",
			want: "_ = [2]int{1, 2}",
		},
		{
			name: "a slice literal is kept",
			src: "package p\n\nfunc f() {\n\t_ = []int{1, 2}\n}\n",
			want: "_ = []int{1, 2}",
		},
		{
			name: "a named array type is kept",
			src: "package p\n\ntype A [2]int\n\nfunc f() {\n\t_ = A{1, 2}\n}\n",
			want: "_ = A{1, 2}",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := arrayLenText(t, tt.src); !strings.Contains(got, tt.want) {
				t.Errorf("got: %s\nwant containing: %s", got, tt.want)
			}
		})
	}
}
