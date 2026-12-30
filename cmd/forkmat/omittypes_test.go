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
		{
			name: "declaration",
			goVersion: "1.28",
			in: "var a P = P{1, 2}",
			want: "var a P = {1, 2}",
		},
		{
			name: "pointer",
			goVersion: "1.28",
			in: "var a *P = &P{}",
			want: "var a *P = {}",
		},
		{
			name: "return",
			goVersion: "1.28",
			in: "func f() (P, *P) {\n\treturn P{}, &P{1, 2}\n}",
			want: "func f() (P, *P) {\n\treturn {}, {1, 2}\n}",
		},
		{
			name: "field of a literal that keeps its type",
			goVersion: "1.28",
			in: "type c struct{ p, q P }\n\nvar a = c{p: P{1, 2}, q: P{}}",
			want: "type c struct{ p, q P }\n\nvar a = c{p: {1, 2}, q: {}}",
		},
		{
			name: "no context",
			goVersion: "1.28",
			in: "func f() {\n\ta := P{}\n\t_ = a\n}",
			want: "func f() {\n\ta := P{}\n\t_ = a\n}",
		},
		{
			name: "unresolved type",
			goVersion: "1.28",
			in: "func f() {\n\tF(T{})\n}",
			want: "func f() {\n\tF(T{})\n}",
		},
		{
			name: "interface",
			goVersion: "1.28",
			in: "var a any = P{}",
			want: "var a any = P{}",
		},
		{
			name: "inferred type argument",
			goVersion: "1.28",
			in: "func f() {\n\tg(P{}, P{})\n}",
			want: "func f() {\n\tg(P{}, P{})\n}",
		},
		{
			name: "comment in type",
			goVersion: "1.28",
			in: "var a P = P /* c */ {}",
			want: "var a P = P /* c */ {}",
		},
		{
			name: "old module",
			goVersion: "1.27",
			in: "var a P = P{}",
			want: "var a P = P{}",
		},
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
