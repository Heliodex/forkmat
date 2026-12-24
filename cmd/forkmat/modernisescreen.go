package main

import (
	"bytes"
	"go/ast"
	"go/token"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"golang.org/x/tools/go/analysis"
)

type (
	// screenKey is a package as -modernise checks it: its directory, whether its test files are part of it, and what it is analysed with.
	screenKey struct {
		dir string
		tests bool
		goVersion, suite string
	}

	// screened is a file of a package that was analysed as a whole: its source then, and whether any fix edits it.
	screened struct {
		src []byte
		fixable bool
	}
)

// This file saves -modernise from type-checking a whole package for each of its files, function bodies included, only to find that there is nothing to fix, as is so for most files. Each package is checked and analysed once, and a file that no fix edits is left alone. A file that a fix does edit is checked and analysed on its own (see moderniseOnce), as is one that no longer has the source that was analysed, such as the output of an earlier round.

var screens memo[screenKey, map[string]screened]

// markFixable marks the files that the first fix of d edits, which is the one that is applied.
func markFixable(files map[string]screened, fset *token.FileSet, d analysis.Diagnostic) {
	if len(d.SuggestedFixes) == 0 {
		return
	}

	for _, e := range d.SuggestedFixes[0].TextEdits {
		f := fset.File(e.Pos)
		if f == nil {
			continue
		}

		name := filepath.Base(f.Name())

		if s, ok := files[name]; ok {
			s.fixable = true
			files[name] = s
		}
	}
}

// screenPackage checks and analyses the package of key once, and returns its files by base name. The result is nil when that cannot be done for every file, so that each one is checked on its own.
func screenPackage(key screenKey, suite []*analysis.Analyzer) map[string]screened {
	listed := listDir(key.dir)
	bp := listed.pkg

	if listed.err != nil || len(bp.CgoFiles) > 0 {
		return nil
	}

	names := bp.GoFiles

	if key.tests {
		names = slices.Concat(bp.GoFiles, bp.TestGoFiles)
	}

	var files []*ast.File

	out := map[string]screened{}

	for _, name := range names {
		path := filepath.Join(key.dir, name)

		src, err := os.ReadFile(path)
		if err != nil {
			return nil
		}

		f := packageSibling(path, true)
		if f == nil {
			return nil
		}

		files = append(files, f)
		out[name] = {
			src: src,
		}
	}

	if len(files) == 0 {
		return nil
	}

	pkg, info := checkModerniseFiles(sharedFset, files, key.goVersion)
	run := newModeniseRun("", nil, files, pkg, info, suite)

	for _, a := range suite {
		// an analyzer that fails on the package may not fail on the check of one file, so its silence means nothing
		if run.analyze(a).err != nil {
			return nil
		}
	}

	for _, d := range run.diags {
		markFixable(out, sharedFset, d)
	}

	return out
}

// nothingToFix reports whether the analysis of the whole package of filename, with src as the file, found no fix for it.
func nothingToFix(filename string, src []byte, goVersion string, suite []*analysis.Analyzer) bool {
	if !onDisk(filename) {
		return false
	}

	names := make([]string, len(suite))

	for i, a := range suite {
		names[i] = a.Name
	}

	key := screenKey{
		dir: filepath.Dir(filename),
		tests: strings.HasSuffix(filename, "_test.go"),
		goVersion: goVersion,
		suite: strings.Join(names, " "),
	}
	files := screens.get(key, func() map[string]screened {
		return screenPackage(key, suite)
	})
	s, ok := files[filepath.Base(filename)]

	return ok && !s.fixable && bytes.Equal(s.src, src)
}
