package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestOmitTypes(t *testing.T) {
	const decls string = "type P struct{ x, y int }\n\nfunc g[X any](a, b X) {}\n\n"

	tests := []struct {
		name, goVersion, in, want string
	}{
		{"declaration", "1.28", "var a P = P{1, 2}", "var a P = {1, 2}"},
		{"pointer", "1.28", "var a *P = &P{}", "var a *P = {}"},
		{
			"return",
			"1.28",
			"func f() (P, *P) {\n\treturn P{}, &P{1, 2}\n}",
			"func f() (P, *P) {\n\treturn {}, {1, 2}\n}",
		},
		{
			"field of a literal that keeps its type",
			"1.28",
			"type c struct{ p, q P }\n\nvar a = c{p: P{1, 2}, q: P{}}",
			"type c struct{ p, q P }\n\nvar a = c{p: {1, 2}, q: {}}",
		},
		{"no context", "1.28", "func f() {\n\ta := P{}\n\t_ = a\n}", "func f() {\n\ta := P{}\n\t_ = a\n}"},
		{"unresolved type", "1.28", "func f() {\n\tF(T{})\n}", "func f() {\n\tF(T{})\n}"},
		{"interface", "1.28", "var a any = P{}", "var a any = P{}"},
		{"inferred type argument", "1.28", "func f() {\n\tg(P{}, P{})\n}", "func f() {\n\tg(P{}, P{})\n}"},
		{"comment in type", "1.28", "var a P = P /* c */ {}", "var a P = P /* c */ {}"},
		{"old module", "1.27", "var a P = P{}", "var a P = P{}"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			name := filepath.Join(dir, "x.go")
			src := "package p\n\n" + decls + tt.in + "\n"

			if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module p\n\ngo "+tt.goVersion+"\n"), 0o600); err != nil {
				t.Fatal(err)
			}

			if err := os.WriteFile(name, []byte(src), 0o600); err != nil {
				t.Fatal(err)
			}

			if got, want := string(omitTypes(name, []byte(src))), "package p\n\n"+decls+tt.want+"\n"; got != want {
				t.Errorf("got:\n%s\nwant:\n%s", got, want)
			}
		})
	}
}
