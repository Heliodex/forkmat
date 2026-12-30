package main

import (
	"go/ast"
	"go/types"
	"slices"
	"unicode"
)

// mayCanonicalReceivers reports whether file holds a method with a named receiver, so that canonicalReceivers need not type-check a file with none.
func mayCanonicalReceivers(file *ast.File) (found bool) {
	for _, decl := range file.Decls {
		if fd, ok := decl.(*ast.FuncDecl); ok && fd.Recv != nil && len(fd.Recv.List) == 1 && len(fd.Recv.List[0].Names) > 0 {
			return true
		}
	}

	return false
}

// receiverBaseName returns the name of the type in a receiver type expression: the identifier of Server in *Server, of File in *os.File, and of Pair in *Pair[T].
func receiverBaseName(e ast.Expr) string {
	switch x := e.(type) {
	case *ast.Ident:
		return x.Name
	case *ast.IndexExpr:
		return receiverBaseName(x.X)
	case *ast.IndexListExpr:
		return receiverBaseName(x.X)
	case *ast.ParenExpr:
		return receiverBaseName(x.X)
	case *ast.SelectorExpr:
		return x.Sel.Name
	case *ast.StarExpr:
		return receiverBaseName(x.X)
	}

	return ""
}

// receiverNameTaken reports whether any identifier in decl other than the receiver name itself is spelled name. It is deliberately by spelling, like the testnames pass: a field or key with that name anywhere in the method keeps the receiver's name, rather than risking the renamed receiver being read as that field.
func receiverNameTaken(decl *ast.FuncDecl, recv *ast.Ident, name string) (taken bool) {
	ast.Inspect(decl, func(n ast.Node) bool {
		if id, ok := n.(*ast.Ident); ok && id != recv && id.Name == name {
			taken = true
		}

		return !taken
	})

	return
}

// startsWord reports whether a word of a mixed caps or snake case name starts at runes[i]. An acronym is one word, its plural included, so ServerURL is Server and URL, and UserIDs is User and IDs.
func startsWord(runes []rune, i int) bool {
	if !unicode.IsLetter(runes[i]) {
		return false
	}

	if i == 0 || runes[i-1] == '_' {
		return true
	}

	if !unicode.IsUpper(runes[i]) {
		return false
	}

	if !unicode.IsUpper(runes[i-1]) {
		return true
	}

	// the last capital of an acronym starts the next word when lower case follows, other than a plural s
	rest := runes[i+1:]

	return len(rest) > 0 && unicode.IsLower(rest[0]) && (rest[0] != 's' || len(rest) > 1 && unicode.IsLower(rest[1]))
}

// receiverCanonical returns the canonical receiver name for a method on a type with the given base name: the initial of its last word, lowered, so rollbackJournal becomes j and Server becomes s.
func receiverCanonical(base string) string {
	runes := []rune(base)

	for i, rune := range slices.Backward(runes) {
		if startsWord(runes, i) {
			return string(unicode.ToLower(rune))
		}
	}

	return ""
}

// This file implements the receiver canonicalisation of -strict: a receiver name that the method body never uses is dropped (func (s *Server) M becomes func (*Server) M, a blank receiver with it), and a receiver the body does use is renamed to the canonical name for its type (see receiverCanonical), every use renamed with it, so srv.Listen becomes s.Listen. The derivation depends only on the type's name, so a per-file pass converges package-wide. The types come from type-checking the file on its own, shared with the other passes that need them (see typesOf in forkmat.go); a receiver whose object cannot be found, or whose canonical name is already spelled anywhere in the method, keeps its name.
//
// canonicalReceivers rewrites the receivers of the methods of file in place.
func canonicalReceivers(file *ast.File, typesOf func() *types.Info) {
	if !mayCanonicalReceivers(file) {
		return
	}

	info := typesOf()

	for _, decl := range file.Decls {
		fd, ok := decl.(*ast.FuncDecl)
		if !ok || fd.Recv == nil || len(fd.Recv.List) != 1 {
			continue
		}

		field := fd.Recv.List[0]
		if len(field.Names) == 0 {
			continue
		}

		recv := field.Names[0]
		if recv.Name == "_" {
			field.Names = nil
			continue
		}

		obj := info.Defs[recv]
		if obj == nil {
			continue
		}

		var uses []*ast.Ident

		for id, used := range info.Uses {
			if used == obj {
				uses = append(uses, id)
			}
		}

		if len(uses) == 0 {
			field.Names = nil
			continue
		}

		canonical := receiverCanonical(receiverBaseName(field.Type))
		if canonical == "" || canonical == "_" || canonical == recv.Name {
			continue
		}

		if receiverNameTaken(fd, recv, canonical) {
			continue
		}

		recv.Name = canonical

		for _, id := range uses {
			id.Name = canonical
		}
	}
}
