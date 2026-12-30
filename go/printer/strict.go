package printer

import (
	"bytes"
	"go/ast"
	"go/constant"
	"go/token"
	"slices"
	"sort"
	"strconv"
	"strings"
)

type (
	// mapKey is the sort key of a map literal's key: its rank, which orders the kinds, and its value.
	mapKey struct {
		rank int
		key any
	}

	// stmtKind classifies a statement for the blank lines of StrictLayout. A run of statements of one kind is printed without blank lines; two adjacent statements of different kinds are set off by one.
	stmtKind int
)

// Rules for StrictLayout. The source's line breaks are never consulted, except for comments:
//
//   - Expression lists (call arguments, right-hand sides, parameters, results) are one line. A composite literal is one line if it fits in strictMaxSize characters and holds no comment that must stand on a line of its own (a //-style comment, or a /*-style comment over several lines); otherwise each element is on its own line. A /*-style comment on one line breaks neither a list nor a literal.
//   - Binary expressions and selector chains are never broken.
//   - Struct and interface bodies are one line only when empty; otherwise each member is on its own line.
//   - Statements are one per line. A blank line goes between two statements when one of them is a block statement (if, for, range, switch, select, or a bare block), a return, or a grouped var declaration, unless the other is a call statement. Calls, assignments, const declarations and var declarations form runs: a blank line goes between two adjacent statements of different kinds, and none within a run.
//   - Top-level declarations are separated by a blank line when the token changes, when the next declaration has a doc comment, or when either declaration spans several lines (a grouped declaration, or a function with statements in its body).
//   - A function body with statements is always multi-line.
//   - A comment stays on its own line or trailing, as the source has it, but the blank lines around an own-line comment do not: it sits directly above the item it leads, and a blank line that sets that item off goes before the comment. Two comment groups before one item keep the blank line between them, and the blank lines before the package clause are kept.

// strictMaxSize is the width, in characters, of a composite literal that may stay on one line.
const strictMaxSize = 100

// The ranks that mapKeyOf gives a key: nil, booleans, numbers, strings, and then names, which are constants or variables.
const (
	rankNil = iota
	rankBool
	rankNumber
	rankString
	rankName
)

const (
	kindNone stmtKind = iota // any other statement, which never sets off a neighbour
	kindCall // an expression statement holding a call
	kindAssign // an assignment, := or op=, or an increment or decrement
	kindConst // a const declaration
	kindVar // a var declaration
)

var (
	// numericTypes are the predeclared numeric types, which a conversion of a zero value can name.
	numericTypes = map[string]bool{
		"byte": true,
		"complex128": true,
		"complex64": true,
		"float32": true,
		"float64": true,
		"int": true,
		"int16": true,
		"int32": true,
		"int64": true,
		"int8": true,
		"rune": true,
		"uint": true,
		"uint16": true,
		"uint32": true,
		"uint64": true,
		"uint8": true,
		"uintptr": true,
	}
	// pureTypeNames are the predeclared types, whose conversions have no side effects.
	pureTypeNames = map[string]bool{
		"bool": true,
		"byte": true,
		"complex128": true,
		"complex64": true,
		"float32": true,
		"float64": true,
		"int": true,
		"int16": true,
		"int32": true,
		"int64": true,
		"int8": true,
		"rune": true,
		"string": true,
		"uint": true,
		"uint16": true,
		"uint32": true,
		"uint64": true,
		"uint8": true,
		"uintptr": true,
	}
)

// bareReturn reports whether a statement of list holds a return with no values, outside function literals. Such a return gives the named results of the function, which an := moved into an if header would shadow.
func bareReturn(list []ast.Stmt) (found bool) {
	for _, s := range list {
		ast.Inspect(s, func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.FuncLit:
				return false
			case *ast.ReturnStmt:
				if len(x.Results) == 0 {
					found = true
				}
			}

			return !found
		})
	}

	return
}

// breakingComment reports whether c must stand on a line of its own: a //-style comment, which runs to the end of its line, or a /*-style comment holding a line break. A /*-style comment on one line needs no break and can sit inside a list or literal that prints on one line.
func breakingComment(c *ast.Comment) bool {
	return len(c.Text) > 1 && (c.Text[1] == '/' || strings.ContainsAny(c.Text, "\n\r"))
}

// capturedIn reports whether a function literal in n uses one of the names, or the address of one of them is taken in n.
func capturedIn(n ast.Node, names []string) (found bool) {
	set := map[string]bool{}

	for _, name := range names {
		set[name] = true
	}

	ast.Inspect(n, func(m ast.Node) bool {
		switch x := m.(type) {
		case *ast.FuncLit:
			ast.Inspect(x.Body, func(k ast.Node) bool {
				if id, ok := k.(*ast.Ident); ok && set[id.Name] {
					found = true
				}

				return !found
			})
		case *ast.UnaryExpr:
			if id, ok := x.X.(*ast.Ident); ok && x.Op == token.AND && set[id.Name] {
				found = true
			}
		}

		return !found
	})

	return
}

// compareMapKeys orders two map keys by rank, and within a rank by value: booleans false before true, numbers from the least, names and strings alphabetically.
func compareMapKeys(a, b mapKey) int {
	if a.rank != b.rank {
		return a.rank - b.rank
	}

	switch av := a.key.(type) {
	case string:
		return strings.Compare(av, b.key.(string))
	case constant.Value:
		switch {
		case constant.Compare(av, token.LSS, b.key.(constant.Value)):
			return -1
		case constant.Compare(b.key.(constant.Value), token.LSS, av):
			return 1
		}
	case bool:
		if av != b.key.(bool) {
			if !av {
				return -1
			}

			return 1
		}
	}

	return 0
}

// declEnd returns the end of d, including the trailing comment of its last spec.
func declEnd(d *ast.GenDecl) token.Pos {
	end := d.End()
	if vs, ok := d.Specs[len(d.Specs)-1].(*ast.ValueSpec); ok && vs.Comment != nil && vs.Comment.End() > end {
		end = vs.Comment.End()
	}

	if ts, ok := d.Specs[len(d.Specs)-1].(*ast.TypeSpec); ok && ts.Comment != nil && ts.Comment.End() > end {
		end = ts.Comment.End()
	}

	return end
}

// declNames returns the names that the declaration s declares with := or var, other than the blank identifier.
func declNames(s ast.Stmt) (names []string) {
	add := func(id *ast.Ident) {
		if id.Name != "_" {
			names = append(names, id.Name)
		}
	}

	switch s := s.(type) {
	case *ast.AssignStmt:
		if s.Tok == token.DEFINE {
			for _, l := range s.Lhs {
				if id, ok := l.(*ast.Ident); ok {
					add(id)
				}
			}
		}
	case *ast.DeclStmt:
		if d, ok := s.Decl.(*ast.GenDecl); ok && d.Tok == token.VAR {
			for _, sp := range d.Specs {
				for _, id := range sp.(*ast.ValueSpec).Names {
					add(id)
				}
			}
		}
	}

	return
}

// declaresUsedBy reports whether next is an if statement whose condition uses a name that prev declares, with := or a var declaration. Names are compared by spelling, so a shadowing name counts as a use: the blank line is only a layout choice.
func declaresUsedBy(prev, next ast.Stmt) bool {
	is, ok := next.(*ast.IfStmt)
	if !ok {
		return false
	}

	names := map[string]bool{}

	switch s := prev.(type) {
	case *ast.AssignStmt:
		if s.Tok == token.DEFINE {
			for _, l := range s.Lhs {
				if id, ok := l.(*ast.Ident); ok && id.Name != "_" {
					names[id.Name] = true
				}
			}
		}
	case *ast.DeclStmt:
		if d, ok := s.Decl.(*ast.GenDecl); ok && d.Tok == token.VAR {
			for _, sp := range d.Specs {
				for _, id := range sp.(*ast.ValueSpec).Names {
					if id.Name != "_" {
						names[id.Name] = true
					}
				}
			}
		}
	}

	if len(names) == 0 {
		return false
	}

	var used bool

	ast.Inspect(is.Cond, func(n ast.Node) bool {
		if id, ok := n.(*ast.Ident); ok && names[id.Name] {
			used = true
		}

		return !used
	})

	return used
}

// defaultNumeric returns the type that := gives an untyped numeric literal of the given kind.
func defaultNumeric(kind token.Token) string {
	switch kind {
	case token.FLOAT:
		return "float64"
	case token.IMAG:
		return "complex128"
	}

	return "int"
}

// embeddedThen reports whether StrictLayout puts a blank line between the embedded field prev and the named field cur that follows it, as embeddedstructfieldcheck asks for an empty line between the two groups. The fields are not reordered, since their order is the layout of the struct.
func embeddedThen(prev, cur *ast.Field) bool {
	return len(prev.Names) == 0 && len(cur.Names) > 0
}

// fieldNames returns the names declared by the field lists, other than the blank identifier.
func fieldNames(lists []*ast.FieldList) map[string]bool {
	names := map[string]bool{}

	for _, fl := range lists {
		if fl == nil {
			continue
		}

		for _, f := range fl.List {
			for _, id := range f.Names {
				if id.Name != "_" {
					names[id.Name] = true
				}
			}
		}
	}

	return names
}

// hasCompositeLit reports whether x holds a composite literal with a type that is not enclosed in parentheses of its own.
func hasCompositeLit(x ast.Expr) (found bool) {
	ast.Inspect(x, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.CompositeLit:
			// an untyped literal that starts a control clause is parenthesized again by expr0cc, so it doesn't count
			found = found || n.Type != nil
		case *ast.ParenExpr:
			return false
		}

		return !found
	})

	return
}

// hasKeyedElt reports whether any element of a composite literal is a key: value pair.
func hasKeyedElt(elts []ast.Expr) bool {
	for _, e := range elts {
		if _, ok := e.(*ast.KeyValueExpr); ok {
			return true
		}
	}

	return false
}

// headAmbiguous reports whether e holds a composite literal of a named type outside any parentheses, brackets or call arguments. In an if header the parser reads the braces of such a literal as the body of the if, so the literal would not parse there. Inside those brackets it is fine.
func headAmbiguous(e ast.Expr) bool {
	switch x := e.(type) {
	case *ast.BinaryExpr:
		return headAmbiguous(x.X) || headAmbiguous(x.Y)
	case *ast.CallExpr:
		return headAmbiguous(x.Fun)
	case *ast.CompositeLit:
		switch x.Type.(type) {
		case *ast.Ident, *ast.IndexExpr, *ast.IndexListExpr, *ast.SelectorExpr:
			return true
		}

		return false
	case *ast.IndexExpr:
		return headAmbiguous(x.X)
	case *ast.SelectorExpr:
		return headAmbiguous(x.X)
	case *ast.StarExpr:
		return headAmbiguous(x.X)
	case *ast.UnaryExpr:
		return headAmbiguous(x.X)
	}

	return false
}

// headAmbiguousList reports whether one of the values holds a composite literal that cannot stand in an if header unparenthesized (see headAmbiguous).
func headAmbiguousList(list []ast.Expr) bool {
	return slices.ContainsFunc(list, headAmbiguous)
}

// importGroupOfPath returns the import group of a path under StrictLayout: 0 for a standard library package (the first element of its path has no dot), 1 for another external package, and 2 for a package of the module own, when own is set. Own is tested first, since a module path such as forkmat/... has no dot in its first element and would otherwise count as standard library.
func importGroupOfPath(path, own string) int {
	if own != "" && (path == own || strings.HasPrefix(path, own+"/")) {
		return 2
	}

	if first, _, _ := strings.Cut(path, "/"); !strings.Contains(first, ".") {
		return 0
	}

	return 1
}

// importPath returns the path of an import spec, without its quotes.
func importPath(s *ast.ImportSpec) string {
	if p, err := strconv.Unquote(s.Path.Value); err == nil {
		return p
	}

	return s.Path.Value
}

// importGroup returns the import group of an import spec (see importGroupOfPath).
func importGroup(s *ast.ImportSpec, own string) int {
	return importGroupOfPath(importPath(s), own)
}

// isGoOrDefer reports whether s is a go or defer statement.
func isGoOrDefer(s ast.Stmt) bool {
	switch s.(type) {
	case *ast.DeferStmt, *ast.GoStmt:
		return true
	}

	return false
}

// keepParens reports whether x, printed where an operator of precedence prec1 binds, must keep parentheses. Primary expressions never need them. Types, composite and function literals, and unary <- and ~ always keep theirs: for those, dropping the parentheses could change how the code parses. A parenthesized typed composite literal also keeps its parentheses wherever one appears inside, so that a control clause still parses. An expression whose right end is a function type whose result the following token would extend also keeps its parentheses, however the precedence looks: (x * func()) * y must not drop them, or the y is read as the result type.
func keepParens(x ast.Expr, prec1 int) bool {
	if hasCompositeLit(x) {
		return true
	}

	for _, tok := range []token.Token{token.PERIOD, token.LBRACK, token.LPAREN, token.MUL, token.ARROW} {
		if continuesResult(x, tok) {
			return true
		}
	}

	switch x := x.(type) {
	case *ast.BasicLit, *ast.CallExpr, *ast.Ident, *ast.IndexExpr, *ast.IndexListExpr, *ast.SelectorExpr, *ast.SliceExpr, *ast.TypeAssertExpr:
		return false
	case *ast.BinaryExpr:
		return x.Op.Precedence() < prec1
	case *ast.StarExpr:
		return token.UnaryPrec < prec1
	case *ast.UnaryExpr:
		return x.Op == token.ARROW || x.Op == token.TILDE || token.UnaryPrec < prec1
	}

	return true
}

// kindOf returns the kind of s.
func kindOf(s ast.Stmt) stmtKind {
	switch s := s.(type) {
	case *ast.AssignStmt, *ast.IncDecStmt:
		return kindAssign
	case *ast.DeclStmt:
		if d, ok := s.Decl.(*ast.GenDecl); ok {
			switch d.Tok {
			case token.CONST:
				return kindConst
			case token.VAR:
				return kindVar
			}
		}
	case *ast.ExprStmt:
		if _, ok := s.X.(*ast.CallExpr); ok {
			return kindCall
		}
	}

	return kindNone
}

// isCallStmt reports whether s is an expression statement holding a call.
func isCallStmt(s ast.Stmt) bool {
	return kindOf(s) == kindCall
}

// mergeDoc returns the comment group of a followed by that of b.
func mergeDoc(a, b *ast.CommentGroup) *ast.CommentGroup {
	if b == nil {
		return a
	}

	return {
		List: append(append([]*ast.Comment{}, a.List...), b.List...),
	}
}

// numberLiteral returns the value of an integer or floating-point literal, with an optional minus sign, or nil if e is anything else.
func numberLiteral(e ast.Expr) constant.Value {
	switch x := e.(type) {
	case *ast.BasicLit:
		if x.Kind != token.INT && x.Kind != token.FLOAT {
			return nil
		}

		v := constant.MakeFromLiteral(x.Value, x.Kind, 0)

		if k := v.Kind(); k != constant.Int && k != constant.Float {
			return nil
		}

		return v
	case *ast.UnaryExpr:
		if x.Op != token.SUB {
			return nil
		}

		if v := numberLiteral(x.X); v != nil {
			return constant.UnaryOp(token.SUB, v, 0)
		}
	}

	return nil
}

// mapKeyOf returns the sort key of a map key, or false if the key is neither a literal of a basic type nor an identifier.
func mapKeyOf(e ast.Expr) (mapKey, bool) {
	switch x := e.(type) {
	case *ast.BasicLit:
		if x.Kind == token.STRING {
			s, err := strconv.Unquote(x.Value)
			if err != nil {
				return {}, false
			}

			return {
				rank: rankString,
				key: s,
			}, true
		}
	case *ast.Ident:
		switch x.Name {
		case "nil":
			return {
				rank: rankNil,
			}, true
		case "false":
			return {
				rank: rankBool,
				key: false,
			}, true
		case "true":
			return {
				rank: rankBool,
				key: true,
			}, true
		}

		return {
			rank: rankName,
			key: x.Name,
		}, true
	}

	if v := numberLiteral(e); v != nil {
		return {
			rank: rankNumber,
			key: v,
		}, true
	}

	return {}, false
}

// caseKeyOf returns the sort key of an expression of a case list: a map key (see mapKeyOf), or a character literal, which sorts among the numbers by its code point.
func caseKeyOf(e ast.Expr) (mapKey, bool) {
	if lit, ok := e.(*ast.BasicLit); ok && lit.Kind == token.CHAR {
		v := constant.MakeFromLiteral(lit.Value, lit.Kind, 0)
		if v.Kind() != constant.Int {
			return {}, false
		}

		return {
			rank: rankNumber,
			key: v,
		}, true
	}

	return mapKeyOf(e)
}

// SortCaseList returns the expressions of a case list ordered the way StrictLayout orders the keys of a map literal: nil, booleans, numbers and characters, strings, and then names, each kind by value. The list is returned as it is, unless every expression is a literal of a basic type or a name: other expressions may have effects, and a case list evaluates them in order.
func SortCaseList(list []ast.Expr) []ast.Expr {
	keys := make(map[ast.Expr]mapKey, len(list))

	for _, e := range list {
		k, ok := caseKeyOf(e)
		if !ok {
			return list
		}

		keys[e] = k
	}

	out := slices.Clone(list)

	slices.SortStableFunc(out, func(a, b ast.Expr) int {
		return compareMapKeys(keys[a], keys[b])
	})

	return out
}

// onlyUsedIn reports whether every name that the declaration list[i] declares, with := or var, is used only inside scope, which is the if or for statement that follows it, among the statements of list other than list[i] itself. A name declared earlier in the block is a use outside scope, so it keeps the declaration where it is.
func onlyUsedIn(list []ast.Stmt, i int, scope ast.Node) bool {
	names := map[string]bool{}

	for _, name := range declNames(list[i]) {
		names[name] = true
	}

	if len(names) == 0 {
		return false
	}

	// the identifiers of scope itself, by identity rather than position: -flatten moves a clause of a switch out after it, and the moved identifiers keep their positions inside the switch
	inScope := map[*ast.Ident]bool{}

	ast.Inspect(scope, func(n ast.Node) bool {
		if id, ok := n.(*ast.Ident); ok {
			inScope[id] = true
		}

		return true
	})

	for k, s := range list {
		if k == i {
			continue
		}

		var outside bool

		ast.Inspect(s, func(n ast.Node) bool {
			if id, ok := n.(*ast.Ident); ok && names[id.Name] && !inScope[id] {
				outside = true
			}

			return !outside
		})

		if outside {
			return false
		}
	}

	return true
}

// headerStmt returns the statement that follows list[i] with as as its init statement, or nil when as cannot move into it: a name it declares is used outside that statement, the statement has an init statement of its own, or the move would change the program.
func headerStmt(list []ast.Stmt, i int, as *ast.AssignStmt) ast.Stmt {
	next := list[i+1]
	if !onlyUsedIn(list, i, next) {
		return nil
	}

	if as.Tok == token.DEFINE && (headAmbiguousList(as.Rhs) || bareReturn(list[i+1:])) {
		return nil
	}

	switch s := next.(type) {
	case *ast.IfStmt:
		if s.Init == nil && s.Cond != nil {
			return &ast.IfStmt{
				If: s.If,
				Init: as,
				Cond: s.Cond,
				Body: s.Body,
				Else: s.Else,
			}
		}
	case *ast.ForStmt:
		// each iteration of a for loop has its own copy of the variables of its init statement, so a name that a function literal captures, or whose address is taken, keeps the declaration: it would then not be the variable declared before the loop
		if s.Init == nil && !capturedIn(s, declNames(as)) {
			return &ast.ForStmt{
				For: s.For,
				Init: as,
				Cond: s.Cond,
				Post: s.Post,
				Body: s.Body,
			}
		}
	case *ast.SwitchStmt:
		if s.Init == nil {
			return &ast.SwitchStmt{
				Switch: s.Switch,
				Init: as,
				Tag: s.Tag,
				Body: s.Body,
			}
		}
	}

	return nil
}

// afterDeclParen reports whether the parenthesis that opens the declaration group being printed is the last token written, with only white space after it. A comment there sits right after the parenthesis, as after a brace (see afterOpenBrace).
func (p *printer) afterDeclParen() bool {
	if p.declOpen <= 0 || p.declOpen >= len(p.output) {
		return false
	}

	for _, c := range p.output[p.declOpen+1:] {
		switch c {
		case '\t', '\n', '\v', '\f', '\r', ' ':
			continue
		}

		return false
	}

	return true
}

// afterOpenBrace reports whether the last token written, ignoring white space, is an opening brace. The printer's lastTok does not serve here: white space clears it.
func (p *printer) afterOpenBrace() bool {
	for _, c := range slices.Backward(p.output) {
		switch c {
		case '\t', '\n', '\v', '\f', '\r', ' ':
			continue
		}

		return c == '{'
	}

	return false
}

// breakingCommentIn reports whether a comment starting in [from, to) must stand on a line of its own (see breakingComment).
func (p *printer) breakingCommentIn(from, to token.Pos) bool {
	if !from.IsValid() || !to.IsValid() || to <= from {
		return false
	}

	cs := p.allComments

	for i := sort.Search(len(cs), func(i int) bool {
		return cs[i].Pos() >= from
	}); i < len(cs) && cs[i].Pos() < to; i++ {
		if slices.ContainsFunc(cs[i].List, breakingComment) {
			return true
		}
	}

	return false
}

// commentIn reports whether a comment starts in the source range [from, to).
func (p *printer) commentIn(from, to token.Pos) bool {
	if !from.IsValid() || !to.IsValid() || to <= from {
		return false
	}

	cs := p.allComments
	i := sort.Search(len(cs), func(i int) bool {
		return cs[i].Pos() >= from
	})

	return i < len(cs) && cs[i].Pos() < to
}

// commentInExcepts reports whether a comment starts in the source range [from, to), other than the comment groups in except, which are printed where they stand.
func (p *printer) commentInExcepts(from, to token.Pos, except []*ast.CommentGroup) bool {
	cs := p.allComments

	for i := sort.Search(len(cs), func(i int) bool {
		return cs[i].Pos() >= from
	}); i < len(cs) && cs[i].Pos() < to; i++ {
		if !slices.Contains(except, cs[i]) {
			return true
		}
	}

	return false
}

// commentInExcept reports whether a comment starts in the source range [from, to), other than the comment group except, which is printed where it stands.
func (p *printer) commentInExcept(from, to token.Pos, except *ast.CommentGroup) bool {
	return p.commentInExcepts(from, to, {except})
}

// commentLenIn returns the length of the comments starting in [from, to), with one blank for the separator before each.
func (p *printer) commentLenIn(from, to token.Pos) (n int) {
	if !from.IsValid() || !to.IsValid() || to <= from {
		return 0
	}

	cs := p.allComments

	for i := sort.Search(len(cs), func(i int) bool {
		return cs[i].Pos() >= from
	}); i < len(cs) && cs[i].Pos() < to; i++ {
		for _, c := range cs[i].List {
			n += len(c.Text) + 1
		}
	}

	return
}

// parenExpr prints a parenthesized expression. The parentheses are dropped when the precedence of the context already groups the expression (see keepParens), and any chain of parentheses collapses to a single pair.
func (p *printer) parenExpr(x *ast.ParenExpr, prec1, depth int) {
	inner := x.X

	for {
		px, ok := inner.(*ast.ParenExpr)
		if !ok {
			break
		}

		inner = px.X
	}

	if !keepParens(inner, prec1) {
		p.expr1(inner.Pos(), inner, prec1, depth)
		return
	}

	p.print(token.LPAREN)

	p.exprLev++

	p.expr0(inner, reduceDepth(depth))

	p.exprLev--

	p.setPos(x.Rparen)
	p.print(token.RPAREN)
}

// strict reports whether the printer lays out code with StrictLayout.
func (p *printer) strict() bool {
	return p.Mode&StrictLayout != 0
}

// layoutLine returns the line argument for linebreak. Without StrictLayout it is the source line of pos. With StrictLayout it is gap lines below the current position, so that linebreak prints exactly gap newlines (gap is at most maxNewlines, which is the same cap the source would get).
func (p *printer) layoutLine(pos token.Pos, gap int) int {
	if p.strict() {
		return p.pos.Line + gap
	}

	return p.lineFor(pos)
}

// measured returns what to print to measure n. Under StrictLayout that is n with the comments inside it: a comment can force line breaks, so a node without its comments would be measured too small. Without StrictLayout it is n itself, so the default layout is unchanged.
func (p *printer) measured(n ast.Node) any {
	if !p.strict() {
		return n
	}

	cs := p.allComments
	i := sort.Search(len(cs), func(i int) bool {
		return cs[i].Pos() >= n.Pos()
	})
	j := i

	for j < len(cs) && cs[j].Pos() < n.End() {
		j++
	}

	if i == j {
		return n
	}

	return &CommentedNode{
		Node: n,
		Comments: cs[i:j],
	}
}

// sizeConfig is the configuration nodes are printed with to measure them. Sizes are cached per node (p.nodeSizes), so every measurement must use the same configuration. Under StrictLayout the measured text is that of the output, so number literals are spelled as they will be printed.
func (p *printer) sizeConfig() Config {
	if p.strict() {
		return {
			Mode: RawFormat | StrictLayout | p.Mode&normalizeLiterals,
		}
	}

	return {
		Mode: RawFormat,
	}
}

// printsLines reports whether n is printed over several lines under StrictLayout. Unlike nodeSize it is not limited to a width.
func (p *printer) printsLines(n ast.Node) bool {
	// the doc comment of a declaration is printed with it, but it is not part of the declaration's own lines: a declaration built from a := statement has none, and must measure the same
	if d, ok := n.(*ast.GenDecl); ok && d.Doc != nil {
		bare := *d
		bare.Doc = nil
		n = &bare
	}

	cfg := p.sizeConfig()

	var counter sizeCounter

	if err := cfg.fprint(&counter, p.fset, p.measured(n), p.nodeSizes); err != nil {
		return false
	}

	return counter.hasNewline
}

// blankStmt reports whether s gets a blank line on either side under StrictLayout (unless its neighbour is a call statement).
func (p *printer) blankStmt(s ast.Stmt) bool {
	switch s := s.(type) {
	case *ast.BlockStmt, *ast.ForStmt, *ast.IfStmt, *ast.RangeStmt, *ast.ReturnStmt, *ast.SelectStmt, *ast.SwitchStmt, *ast.TypeSwitchStmt:
		return true
	case *ast.DeclStmt:
		d, ok := s.Decl.(*ast.GenDecl)

		return ok && d.Tok == token.VAR && p.printsLines(d)
	}

	return false
}

// blankLineBetween reports whether StrictLayout puts a blank line between two adjacent statements.
func (p *printer) blankLineBetween(prev, next ast.Stmt) bool {
	// A run of go and defer statements is set off from the statements around it, but its members are not separated from each other.
	if isGoOrDefer(prev) || isGoOrDefer(next) {
		return !isGoOrDefer(prev) || !isGoOrDefer(next)
	}

	// An if statement whose condition uses a name that the statement before it declares stays with that declaration.
	if declaresUsedBy(prev, next) {
		return false
	}

	if p.blankStmt(prev) || p.blankStmt(next) {
		return !isCallStmt(prev) && !isCallStmt(next)
	}

	// Calls, assignments, and const and var declarations are each set off from the others. A statement of kindNone is never set off by this rule.
	kp, kn := kindOf(prev), kindOf(next)

	return kp != kindNone && kn != kindNone && kp != kn
}

// multiLineDecl reports whether a declaration is printed over several lines under StrictLayout (a grouped declaration, a function with statements, a multi-line type or call, and so on). It is decided by printing the node, so that it follows the same rules as the output.
func (p *printer) multiLineDecl(d ast.Decl) bool {
	if d == nil {
		return false // no previous declaration
	}

	return p.printsLines(d)
}

// sameType reports whether a and b print the same type, with no comment in either.
func (p *printer) sameType(a, b ast.Expr) bool {
	if p.commentIn(a.Pos(), a.End()) || p.commentIn(b.Pos(), b.End()) {
		return false
	}

	cfg := p.sizeConfig()

	var sa, sb bytes.Buffer
	if cfg.fprint(&sa, p.fset, a, p.nodeSizes) != nil || cfg.fprint(&sb, p.fset, b, p.nodeSizes) != nil {
		return false
	}

	return sa.String() == sb.String()
}

// mergeable reports whether field cur can join the names of prev.
func (p *printer) mergeable(prev, cur *ast.Field) bool {
	if len(prev.Names) == 0 || len(cur.Names) == 0 || prev.Tag != nil || cur.Tag != nil || cur.Doc != nil {
		return false
	}

	// the trailing comment of prev may sit between the names; it keeps its place
	return !p.commentInExcept(prev.End(), cur.Pos(), prev.Comment) && p.sameType(prev.Type, cur.Type)
}

// mergeableVars reports whether var spec cur can join the names of prev: both have the same type written out, and neither has values or comments.
func (p *printer) mergeableVars(prev, cur *ast.ValueSpec) bool {
	return prev.Type != nil && cur.Type != nil && len(prev.Values) == 0 && len(cur.Values) == 0 && prev.Doc == nil && cur.Doc == nil && prev.Comment == nil && cur.Comment == nil && p.sameType(prev.Type, cur.Type)
}

// mergeVarSpecs joins consecutive specs of a var declaration that name the same type and have no values, so that var pc int32; var top int32 is written as var pc, top int32. A declaration with a comment inside is left alone. When one spec is left, the parentheses of the group are dropped.
func (p *printer) mergeVarSpecs(d *ast.GenDecl) *ast.GenDecl {
	// a comment inside the group keeps it, unless it is the trailing comment of a spec
	if d.Tok != token.VAR {
		return d
	}

	var trailing []*ast.CommentGroup

	for _, sp := range d.Specs {
		if vs := sp.(*ast.ValueSpec); vs.Comment != nil {
			trailing = append(trailing, vs.Comment)
		}
	}

	if p.commentInExcepts(d.Pos(), d.End(), trailing) {
		return d
	}

	var (
		specs []ast.Spec
		merged bool
	)

	for _, sp := range d.Specs {
		vs := sp.(*ast.ValueSpec)

		if n := len(specs); n > 0 {
			if prev := specs[n-1].(*ast.ValueSpec); p.mergeableVars(prev, vs) {
				specs[n-1] = &ast.ValueSpec{
					Names: append(append([]*ast.Ident{}, prev.Names...), vs.Names...),
					// the type is vs's: it then sits on vs's line, with its comment
					Type: vs.Type,
				}
				merged = true

				continue
			}
		}

		specs = append(specs, sp)
	}

	if !merged {
		return d
	}

	out := &ast.GenDecl{
		Doc: d.Doc,
		TokPos: d.TokPos,
		Tok: token.VAR,
		Specs: specs,
	}

	if len(specs) > 1 {
		out.Lparen, out.Rparen = d.Lparen, d.Rparen
	} else if pos := specs[0].(*ast.ValueSpec).Names[0].Pos(); pos.IsValid() {
		// without parentheses the keyword sits on the line of the names, so that a comment above them is printed above it
		out.TokPos = pos
	}

	return out
}

// strictFields returns the fields of a parameter or struct list as they print under StrictLayout. Consecutive named fields of the same type are merged into one field with several names: x int, y int becomes x, y int. Fields with a tag or a comment, or with a comment between them, are not merged.
func (p *printer) strictFields(list []*ast.Field) []*ast.Field {
	if !p.strict() || len(list) < 2 {
		return list
	}

	out := make([]*ast.Field, 0, len(list))

	for _, f := range list {
		if n := len(out); n > 0 && p.mergeable(out[n-1], f) {
			prev := out[n-1]
			out[n-1] = {
				Doc: prev.Doc,
				Names: append(append([]*ast.Ident{}, prev.Names...), f.Names...),
				// the type is f's: it then sits on f's line, with f's comment
				Type: f.Type,
				Comment: f.Comment,
			}

			continue
		}

		out = append(out, f)
	}

	return out
}

// strictFitsOneLine reports whether a composite literal is printed on one line under StrictLayout: it holds no comment that must stand on a line of its own, and its type and elements each fit, with the whole literal within strictMaxSize. A literal that initialises fields by name (T{X: 1}) is never on one line, unless its type is a map type, whose keys are not fields.
func (p *printer) strictFitsOneLine(x *ast.CompositeLit) bool {
	if x.Incomplete || p.breakingCommentIn(x.Lbrace, x.Rbrace) {
		return false
	}

	if _, isMap := x.Type.(*ast.MapType); !isMap && hasKeyedElt(x.Elts) {
		return false
	}

	size := 2 + p.commentLenIn(x.Lbrace, x.Rbrace) // the braces and any comments that fit on the line with the elements

	if x.Type != nil {
		n := p.nodeSize(x.Type, strictMaxSize)
		if n > strictMaxSize {
			return false
		}

		size += n
	}

	for i, e := range x.Elts {
		n := p.nodeSize(e, strictMaxSize)
		if n > strictMaxSize {
			return false
		}

		size += n

		if i > 0 {
			size += len(", ")
		}
	}

	return size <= strictMaxSize
}

// strictImportSpecs returns the specs of an import declaration in the order StrictLayout prints them: standard library packages first, then other external packages, then packages of the file's own module (see Config.OwnModule), each group sorted by path and then by name. A declaration with a comment inside keeps its order: the printer flushes comments in source order, so printing the specs in another order would strand them, which is why forkmat sorts commented blocks in the source before printing (see importsort.go in cmd/forkmat).
func (p *printer) strictImportSpecs(d *ast.GenDecl) []ast.Spec {
	if p.commentIn(d.Pos(), d.End()) {
		return d.Specs
	}

	specs := slices.Clone(d.Specs)

	slices.SortStableFunc(specs, func(a, b ast.Spec) int {
		sa, sb := mustBe[*ast.ImportSpec](a), mustBe[*ast.ImportSpec](b)

		if ga, gb := importGroup(sa, p.OwnModule), importGroup(sb, p.OwnModule); ga != gb {
			if ga < gb {
				return -1
			}

			return 1
		}

		if c := strings.Compare(importPath(sa), importPath(sb)); c != 0 {
			return c
		}

		name := func(s *ast.ImportSpec) string {
			if s.Name == nil {
				return ""
			}

			return s.Name.Name
		}

		return strings.Compare(name(sa), name(sb))
	})

	return specs
}

// strictSingleSpec reports whether a parenthesized declaration with one spec is printed without its parentheses under StrictLayout: a group of one spec, with no comment inside its parentheses, reads as the single declaration it holds.
func (p *printer) strictSingleSpec(d *ast.GenDecl) bool {
	return p.strict() && len(d.Specs) == 1 && !p.commentIn(d.Lparen, d.Rparen)
}

// trailingComment returns the comment group that follows pos on the same line, or nil. A var spec keeps its trailing comment as its line comment, so the spec built from a := statement is given the one the statement had.
func (p *printer) trailingComment(pos token.Pos) *ast.CommentGroup {
	line := p.lineFor(pos)
	if i := sort.Search(len(p.allComments), func(i int) bool {
		return p.allComments[i].Pos() >= pos
	}); i < len(p.allComments) && p.lineFor(p.allComments[i].Pos()) == line {
		return p.allComments[i]
	}

	return nil
}

// typeBlockPos returns the position of the keyword and the parenthesis of a type block that starts with the declaration first, after the position before. The printer writes a comment before the first token that comes after it in the source, and writes a comment on the line of the previous token as a trailing one. So the position is on the line just above the first comment that leads into first, or above first itself: the block then opens on the line before, and the comments come after it, on lines of their own.
func (p *printer) typeBlockPos(before token.Pos, first *ast.GenDecl) token.Pos {
	anchor := first.TokPos

	if first.Doc != nil {
		anchor = first.Doc.Pos()
	}

	cs := p.allComments
	if i := sort.Search(len(cs), func(i int) bool {
		return cs[i].Pos() > before
	}); i < len(cs) && cs[i].Pos() < anchor {
		anchor = cs[i].Pos()
	}

	col := p.fset.Position(anchor).Column

	return token.Pos(int(anchor) - col) // the newline that ends the line above
}

// wantsBlank reports whether StrictLayout puts a blank line before next, the statement numbered k, which follows prev: the blank line that Config.StmtBlank gives it, if any, and otherwise the one blankLineBetween gives.
func (p *printer) wantsBlank(k int, prev, next ast.Stmt) bool {
	if blank, ok := p.StmtBlank[k]; ok {
		return blank
	}

	return p.blankLineBetween(prev, next)
}

// pureValue reports whether evaluating e has no side effects: it has no call, other than a conversion to a predeclared type, make or new, no receive, and no function literal.
func pureValue(e ast.Expr) bool {
	pure := true

	ast.Inspect(e, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.CallExpr:
			if id, ok := x.Fun.(*ast.Ident); !ok || !pureTypeNames[id.Name] && id.Name != "make" && id.Name != "new" {
				pure = false
			}
		case *ast.FuncLit:
			pure = false
		case *ast.UnaryExpr:
			if x.Op == token.ARROW {
				pure = false
			}
		}

		return pure
	})

	return pure
}

// strictSortedMapElts returns the elements of a map literal ordered by key. The literal is a map when every key is a literal of a basic type (nil, true or false, a number, or a string), since a struct names its fields with identifiers and an other key is not known to be a literal. Keys are grouped by kind, in the order nil, booleans, numbers, strings, and within a kind are sorted: booleans false before true, numbers from the least, strings alphabetically. A map with keys of one kind is sorted the same way. The elements are reordered only when the literal has no comment, and every value is free of calls and receives, which Go evaluates in order. Otherwise the elements are returned as they are.
func (p *printer) strictSortedMapElts(x *ast.CompositeLit) []ast.Expr {
	type keyed struct {
		rank int
		key any // nil, a bool, a constant.Value, or a string
		elt ast.Expr
	}

	if len(x.Elts) < 2 || p.commentIn(x.Lbrace, x.Rbrace) {
		return x.Elts
	}

	elts := make([]keyed, 0, len(x.Elts))

	// a literal with only identifier keys may be a struct, whose fields are put in declaration order by gofmt (see structorder.go): it is a map only if some key is a literal
	var literal bool

	for _, e := range x.Elts {
		kv, ok := e.(*ast.KeyValueExpr)
		if !ok || !pureValue(kv.Value) {
			return x.Elts
		}

		k, ok := mapKeyOf(kv.Key)
		if !ok {
			return x.Elts
		}

		if k.rank < rankName {
			literal = true
		}

		elts = append(elts, {
			rank: k.rank,
			key: k.key,
			elt: e,
		})
	}

	if !literal {
		return x.Elts
	}

	slices.SortStableFunc(elts, func(a, b keyed) int {
		return compareMapKeys({
			rank: a.rank,
			key: a.key,
		}, {
			rank: b.rank,
			key: b.key,
		})
	})

	out := make([]ast.Expr, len(elts))

	for i, k := range elts {
		out[i] = k.elt
	}

	return out
}

// redeclares reports whether as is a := declaration that declares one of the names in outer, so that it assigns that variable.
func redeclares(as *ast.AssignStmt, outer map[string]bool) bool {
	for _, name := range declNames(as) {
		if outer[name] {
			return true
		}
	}

	return false
}

// shortVarOK reports whether a var spec can be written as a := assignment: it has no type, has values, has no comment, and declares at least one new name (:= needs one, so var _ = x stays a declaration).
func shortVarOK(vs *ast.ValueSpec) bool {
	if vs.Type != nil || len(vs.Values) == 0 || vs.Doc != nil || vs.Comment != nil {
		return false
	}

	for _, n := range vs.Names {
		if n.Name != "_" {
			return true
		}
	}

	return false
}

// strictShortVars rewrites the var declarations of a block that qualify (see shortVarOK) as := assignments. A group keeps its other specs as a declaration.
func (p *printer) strictShortVars(list []ast.Stmt) (out []ast.Stmt) {
	for _, s := range list {
		ds, ok := s.(*ast.DeclStmt)
		if !ok {
			out = append(out, s)
			continue
		}

		g, ok := ds.Decl.(*ast.GenDecl)
		// a group with a comment inside is left alone: splitting it would move the comments
		if !ok || g.Tok != token.VAR || g.Doc != nil || p.commentIn(g.Pos(), g.End()) {
			out = append(out, s)
			continue
		}

		var converted bool

		for _, sp := range g.Specs {
			if vs := sp.(*ast.ValueSpec); shortVarOK(vs) {
				converted = true
			}
		}

		if !converted {
			out = append(out, s)
			continue
		}

		var pending []ast.Spec

		flush := func() {
			if len(pending) > 0 {
				d := &ast.GenDecl{
					TokPos: g.TokPos,
					Tok: token.VAR,
					Specs: pending,
				}

				if len(pending) > 1 { // a lone declaration needs no parentheses
					d.Lparen, d.Rparen = g.Lparen, g.Rparen
				}

				out = append(out, &ast.DeclStmt{
					Decl: d,
				})
				pending = nil
			}
		}

		for _, sp := range g.Specs {
			vs := sp.(*ast.ValueSpec)
			if !shortVarOK(vs) {
				pending = append(pending, sp)
				continue
			}

			flush()

			lhs := make([]ast.Expr, len(vs.Names))

			for i, n := range vs.Names {
				lhs[i] = n
			}

			out = append(out, &ast.AssignStmt{
				Lhs: lhs,
				TokPos: vs.Names[len(vs.Names)-1].End(),
				Tok: token.DEFINE,
				Rhs: vs.Values,
			})
		}

		flush()
	}

	return
}

// shownOperand returns the operand e as it prints when it is an operand of an operator of precedence prec1: if its parentheses are dropped, the naked operand, otherwise e itself.
func shownOperand(e ast.Expr, prec1 int) ast.Expr {
	px, ok := e.(*ast.ParenExpr)
	if !ok {
		return e
	}

	inner := px.X

	for {
		ipx, ok := inner.(*ast.ParenExpr)
		if !ok {
			break
		}

		inner = ipx.X
	}

	if keepParens(inner, prec1) {
		return e
	}

	return inner
}

// leftmostPos returns the position of the first token of e when it prints under StrictLayout. That can differ from e.Pos(): if the parentheses around the leftmost operand are dropped, the operand starts the expression.
func leftmostPos(e ast.Expr, prec int) token.Pos {
	e = shownOperand(e, prec)

	switch x := e.(type) {
	case *ast.BinaryExpr:
		return leftmostPos(x.X, x.Op.Precedence())
	case *ast.CallExpr:
		return leftmostPos(x.Fun, token.HighestPrec)
	case *ast.IndexExpr:
		return leftmostPos(x.X, token.HighestPrec)
	case *ast.SelectorExpr:
		return leftmostPos(x.X, token.HighestPrec)
	case *ast.SliceExpr:
		return leftmostPos(x.X, token.HighestPrec)
	case *ast.TypeAssertExpr:
		return leftmostPos(x.X, token.HighestPrec)
	}

	return e.Pos()
}

// elemSpan returns the source range of e as it prints under StrictLayout.
func (*printer) elemSpan(e ast.Expr) (token.Pos, token.Pos) {
	return leftmostPos(e, token.LowestPrec), e.End()
}

// listHasBreakingComment reports whether a comment that must stand on a line of its own sits between the tokens of a list: after the opening token prev0 (if known), between two elements, or before the closing token next0 (if known). Comments nested inside an element do not count, since they are that element's business, and neither does a /*-style comment on one line, which fits between two elements of a one-line list.
func (p *printer) listHasBreakingComment(list []ast.Expr, prev0, next0 token.Pos) bool {
	// Each element is measured as it prints: a parenthesized element whose parentheses are dropped starts at its content.
	first, _ := p.elemSpan(list[0])
	from := first

	if prev0.IsValid() {
		from = prev0
	}

	if p.breakingCommentIn(from, first) {
		return true
	}

	for i := 1; i < len(list); i++ {
		_, end := p.elemSpan(list[i-1])
		if start, _ := p.elemSpan(list[i]); p.breakingCommentIn(end, start) {
			return true
		}
	}

	_, last := p.elemSpan(list[len(list)-1])
	to := last

	if next0.IsValid() {
		to = next0
	}

	return p.breakingCommentIn(last, to)
}

// strictExprList prints an expression list under StrictLayout. Without the strictBreak mode the list is printed on one line. With it, each element is printed on its own line, and a trailing comma is added if commaTerm is set. A list with a comment that must stand on a line of its own in it is always broken, since such a comment cannot share a line with the code after it; a /*-style comment on one line does not break it.
func (p *printer) strictExprList(list []ast.Expr, depth int, mode exprListMode, prev0, next0 token.Pos) {
	if p.listHasBreakingComment(list, prev0, next0) {
		mode |= strictBreak
	}

	if mode&strictBreak == 0 {
		for i, x := range list {
			if i > 0 {
				p.print(token.COMMA, blank)
			}

			p.expr0(x, depth)
		}

		return
	}

	ws := indent

	if mode&noIndent != 0 {
		ws = ignore
	}

	for i, x := range list {
		if i > 0 {
			p.print(token.COMMA)
		}

		// Without an opening token there is no line break before the first element: after "return" a newline would end the statement.
		if i > 0 || prev0.IsValid() {
			p.linebreak(p.pos.Line+1, 1, ws, i == 0)

			ws = ignore
		}

		p.expr0(x, depth)
	}

	// wroteNewline reports whether a comment before the closing token already ended its line
	var wroteNewline bool

	if len(list) > 0 && mode&commaTerm != 0 {
		p.print(token.COMMA)
		// a comment before the closing token is written now, so that the line break queued below comes after it; a /*-style comment on the last element's line would otherwise swallow the break, and the closing token would follow the comment. The token is RPAREN, so that no extra line break follows the comment: the break below is the only one.
		if next0.IsValid() {
			wroteNewline, _ = p.flush(p.posFor(next0), token.RPAREN)
		}
	}

	if ws == ignore && mode&noIndent == 0 {
		p.print(unindent)
	}

	if mode&commaTerm != 0 && !wroteNewline {
		// the closing token starts a new line
		p.print(formfeed)
	}
}

// sortedStructTag returns lit with the keys of its struct tag sorted alphabetically, each key with its value as written, or lit itself when the tag does not parse as key:"value" pairs (see reflect.StructTag). The sort is stable, so a repeated key keeps its relative order and a lookup still finds the same first value. A tag spelled with double quotes stays double-quoted; a raw tag becomes a double-quoted string when a value holds a backquote.
func sortedStructTag(lit *ast.BasicLit) *ast.BasicLit {
	type pair struct {
		key, text string
	}

	s, err := strconv.Unquote(lit.Value)
	if err != nil {
		return lit
	}

	var pairs []pair

	for i := 0; i < len(s); {
		for i < len(s) && s[i] == ' ' {
			i++
		}

		if i >= len(s) {
			break
		}

		start := i

		for i < len(s) && s[i] > ' ' && s[i] != ':' && s[i] != '"' && s[i] != 0x7f {
			i++
		}

		if i == start || i+1 >= len(s) || s[i] != ':' || s[i+1] != '"' {
			return lit // malformed: no key, or no quoted value after it
		}

		key := s[start:i]
		i++ // the colon
		j := i + 1

		for j < len(s) && s[j] != '"' {
			if s[j] == '\\' {
				j++
			}

			j++
		}

		if j >= len(s) {
			return lit // malformed: unterminated value
		}

		pairs = append(pairs, {
			key: key,
			text: s[start : j+1],
		})
		i = j + 1
	}

	if len(pairs) < 2 {
		return lit
	}

	slices.SortStableFunc(pairs, func(a, b pair) int {
		return strings.Compare(a.key, b.key)
	})

	texts := make([]string, len(pairs))

	for i, pr := range pairs {
		texts[i] = pr.text
	}

	joined := strings.Join(texts, " ")

	var value string

	if lit.Value[0] == '`' && !strings.Contains(joined, "`") {
		value = "`" + joined + "`"
	} else {
		value = strconv.Quote(joined)
	}

	if value == lit.Value {
		return lit
	}

	return {
		ValuePos: lit.ValuePos,
		Kind: lit.Kind,
		Value: value,
	}
}

// usesIota reports whether a declaration mentions iota.
func usesIota(d *ast.GenDecl) (found bool) {
	ast.Inspect(d, func(n ast.Node) bool {
		if id, ok := n.(*ast.Ident); ok && id.Name == "iota" {
			found = true
		}

		return !found
	})

	return
}

// constJoinable reports whether a const declaration can join a group. Its specs must all have values, since a spec without one repeats the value before it, and no value may use iota, which counts the specs of a group.
func constJoinable(g *ast.GenDecl) bool {
	for _, sp := range g.Specs {
		if len(sp.(*ast.ValueSpec).Values) == 0 {
			return false
		}
	}

	return !usesIota(g)
}

// withDoc returns spec s with the comment group doc placed before it, merged with any doc comment s already has.
func withDoc(s ast.Spec, doc *ast.CommentGroup) ast.Spec {
	if doc == nil {
		return s
	}

	switch s := s.(type) {
	case *ast.TypeSpec:
		c := *s
		c.Doc = mergeDoc(doc, c.Doc)

		return &c
	case *ast.ValueSpec:
		c := *s
		c.Doc = mergeDoc(doc, c.Doc)

		return &c
	}

	return s
}

// joinTypeDecls joins a run of type declarations into one type (...) declaration. Each declaration's doc comment moves onto its first spec, inside the group, so that no doc comment is left outside the block. pos is the position of the keyword and the parenthesis (see typeBlockPos).
func joinTypeDecls(run []*ast.GenDecl, pos token.Pos) *ast.GenDecl {
	var specs []ast.Spec

	for _, d := range run {
		for j, sp := range d.Specs {
			if j == 0 {
				sp = withDoc(sp, d.Doc)
			}

			specs = append(specs, sp)
		}
	}

	last := run[len(run)-1]

	return {
		TokPos: pos,
		Tok: run[0].Tok,
		Lparen: pos,
		Specs: specs,
		Rparen: declEnd(last),
	}
}

// groupTypes joins each run of adjacent type declarations into one type (...) declaration. A declaration may be a single one or a group already, and may carry doc comments. Comments between two declarations stay where they are, inside the block.
func groupTypes[T ast.Node](p *printer, list []T, head token.Pos, tok token.Token, joinable func(*ast.GenDecl) bool, decl func(T) *ast.GenDecl, wrap func(*ast.GenDecl) T) (out []T) {
	for i := 0; i < len(list); {
		j := i + 1

		var run []*ast.GenDecl

		if d := decl(list[i]); d != nil && d.Tok == tok && joinable(d) {
			run = append(run, d)

			for j < len(list) {
				d := decl(list[j])
				if d == nil || d.Tok != tok || !joinable(d) {
					break
				}

				run = append(run, d)
				j++
			}
		}

		// the block needs a position before the run (see joinTypeDecls); where there is none, a run that starts with a doc comment is left alone
		var before token.Pos

		if i > 0 {
			before = list[i-1].End()
		} else {
			before = head
		}

		if len(run) > 1 && (before.IsValid() || run[0].Doc == nil) {
			pos := run[0].TokPos

			if before.IsValid() {
				pos = p.typeBlockPos(before, run[0])
			}

			out = append(out, wrap(joinTypeDecls(run, pos)))
		} else {
			out = append(out, list[i:j]...)
		}

		i = j
	}

	return
}

// strictGroupDecls groups each run of adjacent type, const and var declarations at package level into one declaration of their keyword (see groupTypes). Singles and groups join alike, and doc comments move onto their specs inside the block. A const declaration whose values use iota stays apart.
func (p *printer) strictGroupDecls(list []ast.Decl) []ast.Decl {
	declOf := func(d ast.Decl) *ast.GenDecl {
		g, _ := d.(*ast.GenDecl)

		return g
	}
	wrap := func(g *ast.GenDecl) ast.Decl {
		return g
	}
	always := func(*ast.GenDecl) bool {
		return true
	}
	list = groupTypes(p, list, p.head, token.TYPE, always, declOf, wrap)
	// constants join as types do, when no value takes its meaning from its place in the group (see constJoinable)
	list = groupTypes(p, list, p.head, token.CONST, constJoinable, declOf, wrap)
	list = groupTypes(p, list, p.head, token.VAR, always, declOf, wrap)

	for i, d := range list {
		if g, ok := d.(*ast.GenDecl); ok {
			list[i] = p.mergeVarSpecs(g)
		}
	}

	return list
}

// strictGroupStmts is strictGroupDecls for the statements of a block, where head is the position of the token that opens the block. A const declaration whose values use iota stays apart, as at package level.
func (p *printer) strictGroupStmts(list []ast.Stmt, head token.Pos) []ast.Stmt {
	declOf := func(s ast.Stmt) *ast.GenDecl {
		if ds, ok := s.(*ast.DeclStmt); ok {
			g, _ := ds.Decl.(*ast.GenDecl)

			return g
		}

		return nil
	}
	wrap := func(g *ast.GenDecl) ast.Stmt {
		return &ast.DeclStmt{
			Decl: g,
		}
	}
	always := func(*ast.GenDecl) bool {
		return true
	}
	list = groupTypes(p, list, head, token.TYPE, always, declOf, wrap)
	list = groupTypes(p, list, head, token.CONST, constJoinable, declOf, wrap)
	list = groupTypes(p, list, head, token.VAR, always, declOf, wrap)

	for i, s := range list {
		if g := declOf(s); g != nil {
			list[i] = wrap(p.mergeVarSpecs(g))
		}
	}

	return list
}

// zeroDecl reports whether s is a var declaration of one name, with no value, of a predeclared numeric, string or bool type. It returns the name and the zero value of the type as an expression: 0 for int, int64(0) or float64(0) for the other numeric types, "" for string, and false for bool.
func zeroDecl(s ast.Stmt) (*ast.Ident, ast.Expr, bool) {
	ds, ok := s.(*ast.DeclStmt)
	if !ok {
		return nil, nil, false
	}

	d, ok := ds.Decl.(*ast.GenDecl)
	if !ok || d.Tok != token.VAR || len(d.Specs) != 1 {
		return nil, nil, false
	}

	vs := d.Specs[0].(*ast.ValueSpec)
	if len(vs.Names) != 1 || len(vs.Values) != 0 || vs.Names[0].Name == "_" {
		return nil, nil, false
	}

	typ, ok := vs.Type.(*ast.Ident)
	if !ok {
		return nil, nil, false
	}

	switch name := vs.Names[0]; {
	case typ.Name == "int":
		return name, &ast.BasicLit{
			ValuePos: typ.Pos(),
			Kind: token.INT,
			Value: "0",
		}, true
	case numericTypes[typ.Name]:
		return name, &ast.CallExpr{
			Fun: typ,
			Args: {
				&ast.BasicLit{
					ValuePos: typ.Pos(),
					Kind: token.INT,
					Value: "0",
				},
			},
		}, true
	case typ.Name == "string":
		return name, &ast.BasicLit{
			ValuePos: typ.Pos(),
			Kind: token.STRING,
			Value: `""`,
		}, true
	case typ.Name == "bool":
		return name, &ast.Ident{
			NamePos: typ.Pos(),
			Name: "false",
		}, true
	}

	return nil, nil, false
}

// headerInit returns the statement s as the init statement of a header: an := declaration as it is, or a var declaration without a value as an := declaration of its zero value. It returns nil for any other statement.
func headerInit(s ast.Stmt) *ast.AssignStmt {
	if as, ok := s.(*ast.AssignStmt); ok {
		if as.Tok != token.DEFINE {
			return nil
		}

		return as
	}

	name, zero, ok := zeroDecl(s)
	if !ok {
		return nil
	}

	return {
		Lhs: {name},
		TokPos: name.Pos(),
		Tok: token.DEFINE,
		Rhs: {zero},
	}
}

// strictHeaders moves a declaration into the header of the if, for or switch statement that directly follows it, as its init statement, when the names it declares are used only inside that statement (see onlyUsedIn). An := declaration with a value moves as it is, and a var declaration without a value moves as an := declaration of its zero value (see headerInit). The statement must have no init statement of its own, and no comment may lie between the two.
//
// outer holds the names of the parameters and results when list is the body of a function (see funcBody). A := that declares one of them assigns it rather than declaring a new variable, so it keeps its place.
func (p *printer) strictHeaders(list []ast.Stmt, outer map[string]bool) []ast.Stmt {
	out := make([]ast.Stmt, 0, len(list))

	for i := 0; i < len(list); i++ {
		as := headerInit(list[i])
		if as == nil || i+1 >= len(list) || p.commentIn(list[i].Pos(), list[i+1].End()) || redeclares(as, outer) {
			out = append(out, list[i])
			continue
		}

		next := headerStmt(list, i, as)
		if next == nil {
			out = append(out, list[i])
			continue
		}

		out = append(out, next)
		i++
	}

	return out
}

// zeroNumber reports whether lit is a numeric literal with the value zero.
func zeroNumber(lit *ast.BasicLit) bool {
	switch lit.Kind {
	case token.INT, token.FLOAT, token.IMAG:
		v := constant.MakeFromLiteral(lit.Value, lit.Kind, 0)

		return v.Kind() != constant.Unknown && constant.Sign(v) == 0
	}

	return false
}

// zeroVarType returns the type that a := declaration of e takes, when e is a zero value that can be written as a var declaration with that type: a zero literal (0 is int, 0. is float64, 0i is complex128, "" is string), false, or a conversion of a zero value to a predeclared type (int32(0), string(""), bool(false)). It returns nil otherwise. The type is written as the source spells it, so it names the same type as := gives e.
func zeroVarType(e ast.Expr) ast.Expr {
	switch x := e.(type) {
	case *ast.BasicLit:
		if zeroNumber(x) {
			return &ast.Ident{
				NamePos: x.Pos(),
				Name: defaultNumeric(x.Kind),
			}
		}

		if x.Kind == token.STRING && constant.StringVal(constant.MakeFromLiteral(x.Value, x.Kind, 0)) == "" {
			return &ast.Ident{
				NamePos: x.Pos(),
				Name: "string",
			}
		}
	case *ast.CallExpr:
		fun, ok := x.Fun.(*ast.Ident)
		if !ok || len(x.Args) != 1 || x.Ellipsis.IsValid() {
			return nil
		}

		switch arg := x.Args[0].(type) {
		case *ast.BasicLit:
			if numericTypes[fun.Name] && zeroNumber(arg) {
				return fun
			}

			if fun.Name == "string" && arg.Kind == token.STRING && constant.StringVal(constant.MakeFromLiteral(arg.Value, arg.Kind, 0)) == "" {
				return fun
			}
		case *ast.Ident:
			if fun.Name == "bool" && arg.Name == "false" {
				return fun
			}
		}
	case *ast.Ident:
		if x.Name == "false" {
			return &ast.Ident{
				NamePos: x.Pos(),
				Name: "bool",
			}
		}
	}

	return nil
}

// strictZeroVars rewrites a := declaration of a block whose value is a zero value (see zeroVarType) as a var declaration that names the type. A name the enclosing function already has (a parameter or named result, see outer) is assigned by such a := rather than declared, so it keeps its place: written as a var it would shadow the name. Typed zero values of several names are rewritten before printing by forkmat's own pass (see zerovars.go in cmd/forkmat).
func (p *printer) strictZeroVars(list []ast.Stmt, outer map[string]bool) []ast.Stmt {
	out := make([]ast.Stmt, 0, len(list))

	for _, s := range list {
		as, ok := s.(*ast.AssignStmt)
		if !ok || as.Tok != token.DEFINE || len(as.Lhs) != 1 || len(as.Rhs) != 1 {
			out = append(out, s)
			continue
		}

		name, ok := as.Lhs[0].(*ast.Ident)
		if !ok || name.Name == "_" || outer[name.Name] || p.commentIn(as.Pos(), as.End()) {
			out = append(out, s)
			continue
		}

		typ := zeroVarType(as.Rhs[0])
		if typ == nil {
			out = append(out, s)
			continue
		}

		out = append(out, &ast.DeclStmt{
			Decl: &ast.GenDecl{
				TokPos: as.Pos(),
				Tok: token.VAR,
				Specs: {
					&ast.ValueSpec{
						Names: {name},
						Type: typ,
						Comment: p.trailingComment(as.End()),
					},
				},
			},
		})
	}

	return out
}
