package printer_test

import (
	"forkmat/go/printer"
	"go/parser"
	"go/token"
	"strings"
	"testing"
)

func TestStrictUntypedLitParens(t *testing.T) {
	for _, tt := range []struct {
		src, want string
	}{
		{"if (x != {1}) {\n}", "if x != {1} {\n}"},
		{"for (x == {}) {\n}", "for x == {} {\n}"},
		{"switch (x == {}) {\n}", "switch x == {} {\n}"},
		{"if ok && (x != {1}) {\n}", "if ok && x != {1} {\n}"},
		{"y = (x == {})", "y = x == {}"},
		{"if ({} == x) {\n}", "if ({} == x) {\n}"},
		{"if ({} == x) && ok {\n}", "if ({} == x && ok) {\n}"},
		{"if x == (T{}) {\n}", "if x == (T{}) {\n}"},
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
