package main

import (
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/tools/go/analysis/passes/modernize"
)

func TestNothingToFix(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{
		"clean.go": "package p\n\nfunc f() {}\n",
		"go.mod": "module p\n\ngo 1.27\n",
		"old.go": "package p\n\nvar a interface{}\n",
	}

	for name, src := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(src), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	tests := []struct {
		name, file, src string
		want bool
	}{
		{
			name: "nothing to fix",
			file: "clean.go",
			src: files["clean.go"],
			want: true,
		},
		{
			name: "a fix in the file",
			file: "old.go",
			src: files["old.go"],
			want: false,
		},
		{
			name: "not the source on disk",
			file: "clean.go",
			src: files["old.go"],
			want: false,
		},
		{
			name: "not on disk",
			file: "new.go",
			src: files["clean.go"],
			want: false,
		},
	}

	for _, tt := range tests {
		if got := nothingToFix(filepath.Join(dir, tt.file), []byte(tt.src), "go1.27", modernize.Suite); got != tt.want {
			t.Errorf("%s: got %t, want %t", tt.name, got, tt.want)
		}
	}
}
