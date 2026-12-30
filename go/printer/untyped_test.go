package printer_test

import (
	"go/parser"
	"go/token"
	"strings"
	"testing"

	"forkmat/go/printer"
)

func TestStrictUntypedLitParens(t *testing.T) {
	for _, tt := range []struct {
		src, want string
	}{
		{
			src: "if (x != {1}) {\n}",
			want: "if x != {1} {\n}",
		},
		{
			src: "for (x == {}) {\n}",
			want: "for x == {} {\n}",
		},
		{
			src: "switch (x == {}) {\n}",
			want: "switch x == {} {\n}",
		},
		{
			src: "if ok && (x != {1}) {\n}",
			want: "if ok && x != {1} {\n}",
		},
		{
			src: "y = (x == {})",
			want: "y = x == {}",
		},
		{
			src: "if ({} == x) {\n}",
			want: "if ({} == x) {\n}",
		},
		{
			src: "if ({} == x) && ok {\n}",
			want: "if ({} == x && ok) {\n}",
		},
		{
			src: "if x == (T{}) {\n}",
			want: "if x == (T{}) {\n}",
		},
	} {
		src := "package p\n\nfunc f() {\n\t" + strings.ReplaceAll(tt.src, "\n", "\n\t") + "\n}\n"
		fset := token.NewFileSet()

		file, err := parser.ParseFile(fset, "", src, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}

		var out strings.Builder

		cfg := printer.Config{
			Mode: printer.UseSpaces | printer.TabIndent | printer.StrictLayout,
			Tabwidth: 8,
		}

		if err := cfg.Fprint(&out, fset, file); err != nil {
			t.Fatal(err)
		}

		want := "package p\n\nfunc f() {\n\t" + strings.ReplaceAll(tt.want, "\n", "\n\t") + "\n}\n"
		if got := out.String(); got != want {
			t.Errorf("%q: got %q, want %q", tt.src, got, want)
		}

		if _, err := parser.ParseFile(token.NewFileSet(), "", out.String(), parser.SkipObjectResolution); err != nil {
			t.Errorf("%q: output does not parse: %v", tt.src, err)
		}
	}
}
