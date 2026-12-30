package main

import (
	"go/ast"
	"go/build"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"slices"
	"time"
)

type (
	// siblingKey is a sibling file as it was parsed: its path, the state of the file, and whether its function bodies were kept.
	siblingKey struct {
		path string
		modified time.Time
		size int64
		bodies bool
	}

	// listedDir is the package that go/build finds in a directory.
	listedDir struct {
		pkg *build.Package
		err error
	}
)

// This file caches what a type check of a file needs from the rest of its package. Every file of a package is checked with all the others, several times over, so without the caches the parsing grows with the square of the package's size. A check needs one file set for all its files, so they all share one.
var (
	sharedFset = token.NewFileSet()
	checkSiblings memo[siblingKey, *ast.File]
	listedDirs memo[string, listedDir]
)

// listDir returns the package that go/build finds in dir, listed once per run.
func listDir(dir string) listedDir {
	return listedDirs.get(dir, func() listedDir {
		pkg, err := build.Default.ImportDir(dir, 0)

		return {
			pkg: pkg,
			err: err,
		}
	})
}

// packageSibling returns the parsed file at path, or nil if it cannot be parsed. Without bodies, the bodies of its functions are dropped, which leaves all that checking another file needs, and much less to check. The tree is shared, so it must not be changed.
func packageSibling(path string, bodies bool) *ast.File {
	info, err := os.Stat(path)
	if err != nil {
		return nil
	}

	key := siblingKey{
		path: path,
		modified: info.ModTime(),
		size: info.Size(),
		bodies: bodies,
	}

	return checkSiblings.get(key, func() *ast.File {
		f, err := parser.ParseFile(sharedFset, path, nil, parser.ParseComments)
		if err != nil {
			return nil
		}

		if !bodies {
			for _, d := range f.Decls {
				if fn, ok := d.(*ast.FuncDecl); ok {
					fn.Body = nil
				}
			}
		}

		return f
	})
}

// packageFiles returns the files of the package of filename, with file standing for filename, for type-checking. file must be parsed in sharedFset. bodies says whether the other files need their function bodies. It reports false when the package cannot be taken as a whole.
func packageFiles(filename string, file *ast.File, tests, bodies bool) ([]*ast.File, bool) {
	if !onDisk(filename) {
		return nil, false
	}

	dir := filepath.Dir(filename)
	listed := listDir(dir)
	bp := listed.pkg

	if listed.err != nil || bp.Name != file.Name.Name || len(bp.CgoFiles) > 0 {
		return nil, false
	}

	files := []*ast.File{file}
	names := bp.GoFiles

	if tests {
		names = slices.Concat(bp.GoFiles, bp.TestGoFiles)
	}

	for _, name := range names {
		if name == filepath.Base(filename) {
			continue
		}

		f := packageSibling(filepath.Join(dir, name), bodies)
		if f == nil {
			return nil, false
		}

		files = append(files, f)
	}

	return files, true
}
