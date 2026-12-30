package main

import (
	"go/parser"
	"go/token"
	"testing"
)

// importSortOf returns src with the import sorting pass applied.
func importSortOf(t *testing.T, src string) string {
	t.Helper()

	fset := token.NewFileSet()

	file, err := parser.ParseFile(fset, "x.go", src, parser.ParseComments)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}

	return string(sortImportBlocks(fset, file, []byte(src)))
}

func TestImportSortBlocks(t *testing.T) {
	tests := []struct {
		name, src, want string
	}{
		{
			name: "specs sort with their doc and trailing comments, standard library first",
			src: "package p\n\nimport (\n\t// doc for strings\n\t\"strings\"\n\n\tbb \"example.com/bb\"\n\n\t\"fmt\" // trailing fmt\n\taa \"example.com/aa\" // trailing aa\n\t// doc for os\n\t\"os\"\n)\n",
			want: "package p\n\nimport (\n\t\"fmt\" // trailing fmt\n\t// doc for os\n\t\"os\"\n\t// doc for strings\n\t\"strings\"\n\n\taa \"example.com/aa\" // trailing aa\n\tbb \"example.com/bb\"\n)\n",
		},
		{
			name: "blank lines inside a group go, the one between groups stays",
			src: "package p\n\nimport (\n\t\"strings\"\n\n\t\"fmt\"\n\n\t\"example.com/aa\"\n)\n",
			want: "package p\n\nimport (\n\t\"fmt\"\n\t\"strings\"\n\n\t\"example.com/aa\"\n)\n",
		},
		{
			name: "a block with a free comment keeps its order",
			src: "package p\n\nimport (\n\t\"strings\"\n\n\t// section header\n\n\t\"fmt\"\n)\n",
			want: "package p\n\nimport (\n\t\"strings\"\n\n\t// section header\n\n\t\"fmt\"\n)\n",
		},
		{
			name: "a block comment before a spec is a free comment and keeps its order",
			src: "package p\n\nimport (\n\t\"strings\"\n\t/* block */ \"fmt\"\n)\n",
			want: "package p\n\nimport (\n\t\"strings\"\n\t/* block */ \"fmt\"\n)\n",
		},
		{
			name: "specs sharing a line keep their order",
			src: "package p\n\nimport (\"strings\"; \"fmt\")\n",
			want: "package p\n\nimport (\"strings\"; \"fmt\")\n",
		},
		{
			name: "an already sorted block is left alone",
			src: "package p\n\nimport (\n\t// doc for fmt\n\t\"fmt\" // trailing fmt\n\t\"strings\"\n\n\taa \"example.com/aa\"\n)\n",
			want: "package p\n\nimport (\n\t// doc for fmt\n\t\"fmt\" // trailing fmt\n\t\"strings\"\n\n\taa \"example.com/aa\"\n)\n",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := importSortOf(t, tt.src); got != tt.want {
				t.Errorf("got:\n%s\nwant:\n%s", got, tt.want)
			}
		})
	}
}

// importSortOwnOf returns src with the import sorting pass applied for a file of the module own.
func importSortOwnOf(t *testing.T, src, own string) string {
	t.Helper()

	fset := token.NewFileSet()

	file, err := parser.ParseFile(fset, "x.go", src, parser.ParseComments)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}

	return string(sortImportBlocksOwn(fset, file, []byte(src), own))
}

func TestImportSortOwnModule(t *testing.T) {
	tests := []struct {
		name, src, own, want string
	}{
		{
			name: "own module packages form a third group",
			src: "package p\n\nimport (\n\t\"example.com/me/proj/pkg\"\n\t\"strings\"\n\t\"example.com/other/lib\"\n\t// doc for fmt\n\t\"fmt\"\n\t\"example.com/me/proj\" // the root\n)\n",
			own: "example.com/me/proj",
			want: "package p\n\nimport (\n\t// doc for fmt\n\t\"fmt\"\n\t\"strings\"\n\n\t\"example.com/other/lib\"\n\n\t\"example.com/me/proj\" // the root\n\t\"example.com/me/proj/pkg\"\n)\n",
		},
		{
			name: "a module without a dot is not standard library",
			src: "package p\n\nimport (\n\t\"forkmat/internal/diff\"\n\t\"fmt\"\n\t\"example.com/other/lib\"\n)\n",
			own: "forkmat",
			want: "package p\n\nimport (\n\t\"fmt\"\n\n\t\"example.com/other/lib\"\n\n\t\"forkmat/internal/diff\"\n)\n",
		},
		{
			name: "no own module keeps two groups",
			src: "package p\n\nimport (\n\t\"example.com/me/proj/pkg\"\n\t\"fmt\"\n)\n",
			own: "",
			want: "package p\n\nimport (\n\t\"fmt\"\n\n\t\"example.com/me/proj/pkg\"\n)\n",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := importSortOwnOf(t, tt.src, tt.own); got != tt.want {
				t.Errorf("got:\n%s\nwant:\n%s", got, tt.want)
			}
		})
	}
}
