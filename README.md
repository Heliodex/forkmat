# forkmat: gofmt, forked out of the Go tree

forkmat is a fork of Go's formatter, `cmd/gofmt`, taken from the **go1.28rc1** release tag and made to build as a standalone module so it can be modified, instrumented and stepped through.

Source: <https://pkg.go.dev/cmd/gofmt> documents the command; the code itself lives at <https://github.com/golang/go/tree/go1.28rc1/src/cmd/gofmt>.

## Layout

```
cmd/forkmat/           the command, from src/cmd/gofmt
  forkmat.go           flags, walking files, concurrent processing, exit codes
  internal.go          parse() and format() – the actual format pipeline
  rewrite.go           -r rewrite rules (reflection-based pattern matching)
  simplify.go          -s simplifications (a[b:len(a)] -> a[b:], range, composite literals, empty decls)
  doc.go               package docs / usage text
  testdata/            .input/.golden pairs used by the tests
go/printer/            src/go/printer – the layout engine, and forkmat builds against it
  printer.go           Config/Mode, output buffering, whitespace, comments glue
  nodes.go             per-node layout: decls, stmts, exprs, struct tags, number normalisation
  comment.go           comment placement and reflow
  gobuild.go           //go:build line formatting
  testdata/            printer golden tests (go test ./go/printer)
internal/diff/         std src/internal/diff, needed by -d
internal/{cfg,goarch,platform,testenv}/   std internals, needed by long_test.go
internal/telemetry/counter/               no-op stand-in for cmd/internal/telemetry/counter
```

`cmd/forkmat` imports `forkmat/go/printer`, so edits to `go/printer` take effect on the next build. Everything else is still the standard library (`go/ast`, `go/token`, `go/parser`, `go/scanner`, `text/tabwriter`), so the vendored copy sits on top of the same AST you already have. To go back to the standard printer, change the three `forkmat/go/printer` imports in `cmd/forkmat/` back to `go/printer`.

## Build, run, test

```sh
go install ./cmd/forkmat   # install forkmat into GOBIN
go build ./cmd/forkmat     # or build ./forkmat here
forkmat -l -w .            # list then rewrite
forkmat -d file.go         # unified diff, like diff -u
forkmat -s -w .            # with simplifications
forkmat -r 'a[b:len(a)] -> a[b:]' file.go   # experimental rewrite
go test ./cmd/forkmat      # upstream tests + golden files
```

`cmd/gofmt` is byte-identical between go1.27.4 and go1.28rc1. The go1.28 changes to `src/go/printer` are merged into `go/printer`:

- composite literals with an omitted type, such as `var p Point = {1, 2}`, get the parentheses they need in the header of an `if`, `for` or `switch`
- a function type with an unparenthesised result keeps the parentheses that the next token would otherwise change the meaning of, such as `(func() T)[x]`
- parentheses around a condition are dropped in more cases

The parser for omitted types and the end of smart quotes in doc comments come from the standard library, so they apply when built with go1.28.

`forkmat -all` enables `-strict`, `-s`, `-modernise`, `-vetfix`, `-inline`, `-composite`, `-constants`, `-unused`, `-unconvert`, `-flatten`, `-namedresults`, `-wsl`, `-testnames`, `-mergecases`, `-omitcases` and `-omittypes` together. Each of them is described below. Under `-all`, `-s` leaves generated files alone like the other passes; an explicit `-s` still applies to them, as it does upstream.

## Local changes

### gofmt's column alignment is removed

Standard gofmt pads structurally similar consecutive lines into columns using `text/tabwriter` (via the `vtab` separators the printer emits, and the tabs `writeCommentPrefix` writes before a trailing comment). This tree removes that padding. What is single-spaced now:

- struct fields, their tags, and their trailing comments
- the specs of a `const`/`var` group: names, type, `=`, values, trailing comments
- trailing comments after any line of code: import specs, statements, call arguments, interface methods, composite literal elements
- keys in multi-line composite literals (`Foo: "foo"`, `"key": 1`)
- `=` and the type column in grouped type declarations (`type ( A = int; LongName = string )`)
- the `{` of consecutive empty one-line functions

Before, with standard gofmt:

```go
type Server struct {
	Name        string
	Addr        string   `json:"addr"`
	IdleTimeout Duration // zero means no timeout
}

var (
	x              = 1 // one
	longerName int = 2
)
```

After, with this tree:

```go
type Server struct {
	Name string
	Addr string `json:"addr"`
	IdleTimeout Duration // zero means no timeout
}

var (
	x = 1 // one
	longerName int = 2
)
```

The point is not only tidiness: column padding only lines up in a monospaced font. In a variable-width font the extra blanks push text around without aligning anything, so single spaces keep the source looking the same everywhere.

Files touched:

| file | change |
| --- | --- |
| `go/printer/printer.go` | `writeCommentPrefix` always writes a blank, never a tab; the `noCommentAlign` state that used to gate this is gone |
| `go/printer/nodes.go` | `fieldList` separates struct fields by a blank; `valueSpec` does the same for `const`/`var` specs, and `keepTypeColumn` (64 lines) plus `keepType`/`extraTabs` are deleted; `exprList` prints `key: value` with a blank; `spec` drops the TypeSpec column; `funcDecl` passes a blank before the body |
| `cmd/forkmat/*.go`, `go/printer/*.go` | mechanically reformatted by the new binary, so the tree stays self-consistent |
| `cmd/forkmat/testdata/*.golden`, `go/printer/testdata/*.golden`, `*.x`, `*.raw`, `*.norm` | regenerated (`go test ./go/printer -run TestFiles -update`, same for `cmd/forkmat`); three hardcoded `\t` expectations in `printer_test.go` updated |

Nothing is padded into a column now. `text/tabwriter` still runs – it is what implements `TabIndent` indentation and the `UseSpaces`/`RawFormat` modes – but the printer emits no `vtab` separators and no bare tabs between tokens any more. Inside a comment the marker spacing is canonical too: one blank after `//`, and one blank before and after the text of a one-line `/* */` comment, with a tab replaced by a blank (a run of them by one), so comments render the same however they were spaced and at every tab stop. A run of two or more blanks after the marker is indentation – a doc comment list item, a hanging continuation, an aligned comment – and is kept, since collapsing it would change how the doc comment reads. Directives keep their text exactly (a `//go:generate` line, a build constraint, a `//line` directive, a `//gofmt` test marker, `//nolint`), as do doc comment code lines and a `/*` comment over several lines, whose tabs and blanks are usually the alignment of the text it holds. One-line structs such as `struct{ A int }` are unchanged, since they were never column-aligned.

### Literals print in canonical form

Numbers are normalised while printing, so equivalent spellings converge:

- Base prefixes and hexadecimal digits are lower-case (`0XCAFE` → `0xcafe`), and octal literals use the explicit `0o` prefix (`0777` → `0o777`, `0_123` → `0o123`, `00` → `0o0`). A lone `0` is untouched.
- Underscores are removed and the integer part is regrouped from the right: three digits at a time in decimal and octal (`1000000` and `1000_000` → `1_000_000`), four at a time in hexadecimal and binary (`0xdeadbeef` → `0xdead_beef`). Underscores in the fraction and exponent are removed rather than regrouped.
- Leading zeros of the integer part are dropped in decimal literals (`0123.5` → `123.5`), but kept in prefixed literals, where they can show a width (`0b00101101`). A fractional part keeps its trailing zeros (`1.2300` stays).
- A missing integer or fraction part beside the point becomes `0`: `.5` → `0.5`, `5.` → `5.0`, `0x.8p1` → `0x0.8p1`.
- Exponents lose their plus sign and leading zeros: `1E+06` → `1e6`, `0X1P+04` → `0x1p4`, `1e-06` → `1e-6`.

Imaginary literals follow the same rules with the `i` kept: the grammar is `imaginary_lit = (decimal_digits | int_lit | float_lit) "i"`, so `0777i` is the *decimal* 777i, not octal 511i – it must not become `0o777i`. It prints as `777i`, like any decimal literal with leading zeros. `0o777i`, being explicit, is valid and preserved.

String and rune literals are respelled from their value the way `strconv.Quote` and `strconv.QuoteRune` spell it, so `"\x61"`, `"a"` and `` `a` `` all print as `"a"`, and `'\x41'` as `'A'`. A string whose value holds a double quote or a backslash, and that `strconv.CanBackquote` can spell as a raw string, prints raw instead, which needs no escapes and keeps struct tags in their usual form. A raw string holding a newline is left alone.

This lives in `normalizedNumber` and `normalizedQuotedLit` (`go/printer/nodes.go`), i.e. it applies when the `normalizeLiterals` mode bit is set – always true for gofmt and `go/format`.

### Parentheses print only where precedence requires them

A parenthesised expression prints without its parentheses when the precedence of where it stands already groups it that way, and a chain of parentheses collapses to a single pair where a pair is kept: `(a * b) + c` prints as `a*b + c`, `((x))` as `x`, and `(f())` as `f()`. Types, composite and function literals, and unary `<-` and `~` always keep theirs, as does any expression holding a typed composite literal, and an expression whose right end is a function type whose result the following token would extend, such as `(x * func()) * y`. Binary spacing and the blanks around slice indices are decided as the expression prints, with the dropped parentheses gone. In a control clause, an expression that needs parentheses to protect a composite literal gets a fresh pair, whether or not the source had one.

This is `parenExpr` and `keepParens` (`go/printer/strict.go`), applied by `expr1` in `go/printer/nodes.go` in every mode, not only under `-strict`.

Revert with `git diff`-level surgery on those hunks, or by pointing `cmd/forkmat/` back at the standard `go/printer` (see above) – the goldens then need regenerating as well.

### Function bodies are never one line

Any function body holding a statement – declaration or literal, one statement or many – is printed over multiple lines. Only empty bodies stay on the header line:

Before, with standard gofmt:

```go
func f() { println(1) }

var g = func() int { return 1 }
```

After, with this tree:

```go
func f() {
	println(1)
}

var g = func() int {
	return 1
}
```

That covers callbacks too: `sort.Slice(s, func(i, j int) bool { return s[i] < s[j] })` and `defer func() { <-fdSem }()` are spread out as well.

`func f() {}` and `func f() { /* comment only */ }` keep their one-line form, since they hold no statements (a body whose only content is a line comment has to break anyway). The check is in `funcBody` (`go/printer/nodes.go`): `oneLine` requires `len(b.List) == 0`.

### `-strict`: lay code out from the AST

`forkmat -strict` ignores the source's line breaks wherever the AST alone can decide the layout. It is off by default; the default output is unchanged. The rules are documented in `go/printer/strict.go`, and the mode is `printer.StrictLayout`.

`-strict` also reorders declarations, in `cmd/forkmat/reorder.go`, so that each one comes after the declarations it refers to, and otherwise in alphabetical order. In `a` calling `b`, `b` is printed above `a`. Each of these kinds of run is sorted:

- consecutive plain functions, and consecutive methods, which are sorted by receiver type and then by name. A method that calls another method by name comes after it;
- consecutive `const`, `var` and `type` declarations. Each spec is rewritten as a single declaration, and the printer joins them into blocks. A `var` whose value calls a function or receives from a channel keeps its order within a run, because Go runs such initialisers in declaration order and a move would change the order of their effects. Conversions to predeclared types, `make` and `new` are not calls for this purpose. A `const` group whose specs take values from their position (a spec without a value, or `iota`) keeps its order;
- consecutive `:=` statements in a block, with values free of calls and receives. Statements are sorted by the names they declare, and one stays after an earlier one it uses or redeclares, compared by name.

Within a run, declarations that do not depend on each other are sorted by name, and a declaration always comes after the ones it refers to. A cycle keeps its source order. Declarations move with the comments that lead into them.

Types also move: a type declaration moves up to just after the imports when every name it uses is a predeclared type, an imported package, its own type parameter, a type declared in another file of the same package, a type that a dot-imported package exports, or another type that moves too. The other files and the dot-imported packages are read only to find which names are types. A package is found in the module of the file, or with `go/build`. A type that uses a constant, variable or function, or a name not declared in this file, stays where it is, and so does any type that depends on one. Declaration order at package level does not change what a type means, so the move is safe; the restriction keeps a type with a constant length below its constant.

The top of a file reads types, then constants, then vars, then functions, unless a dependency keeps a declaration elsewhere. Constants move up the same way as types, to just after the imports and the types (`hoistConsts`); a group with `iota` moves as a whole. Vars move up to just after the constants at the top, and the printer joins the moved vars into one `var (...)` group. A `var` whose values have effects may move above functions and any other declaration that takes no part in initialisation, but it may not move above a `var` that stays: initialisation runs those effects in declaration order. A pure `var` (no calls other than conversions to predeclared types, `make` and `new`, and no receives) may move above a pure `var` that stays, but not above one with effects that stays, whose effects it could read. A pure var may still move above a var it refers to, because initialisation follows references, and the vars of a run are sorted by dependency as above. Before, with `-strict`:

```go
var va = 1

func c() int { return 0 }

var (
	vb = 2
	vc = 3
)
```

After, with `-strict`:

```go
var (
	va = 1
	vb = 2
	vc = 3
)

func c() int {
	return 0
}
```

Methods, `init` functions and body-less functions are sorted only with other functions of the same kind, and a run of any one kind ends at a declaration of another kind. A reference is a use of the package-level name, including a function passed as a value, or a constant used in another constant. Local names that shadow a package-level one, selectors (`x.f`), struct-literal keys and labels are not references, except that a method call by name counts as a dependency. Without type information, a name shared by two statements is taken as a dependency, which keeps them in order rather than risking a change in meaning. This runs on the source text before printing, so it is applied by `forkmat`, not by `go/format`.

Before, with standard gofmt:

```go
func foo() {
    foo :=
        "bar"
    fmt.Println(
        "a",
        "b",
    )
}
```

After, with `forkmat -strict`:

```go
func foo() {
	foo := "bar"
	fmt.Println("a", "b")
}
```

The rules:

- Lists (call arguments, right-hand sides, parameters, results) are one line. A list is broken only if it holds a comment that must stand on a line of its own – a `//` comment, or a `/*` comment over several lines – with one element per line. A `/*` comment on one line does not break a list. A broken list ends with a trailing comma and its closing `)` or `}` on a line of its own, as a call or literal does when the source already breaks it, so a trailing comma is never left on a list that prints on one line.
- Composite literals are one line if they fit in 100 characters and hold no such comment; otherwise each element is on its own line with a trailing comma. A literal that sets fields by name (`T{X: 1}`) is always split over several lines, so that it reads as field initialisation. Map literals (`map[K]V{...}` written with an explicit map type) are exempt.
- An array literal writes its length (`arraylen.go`): `[...]T{...}` is `[N]T{...}`, with the length the type checker gives the literal, so a keyed element at index 2 makes it `[3]T`. The explicit length documents the size. A length written as a name keeps its spelling, as does an elided element type, which has none to rewrite.
- Binary expressions and selector chains are never broken.
- Consecutive named struct fields and parameters of the same type share one type: `x int, y int` prints as `x, y int`, and `struct{ x int; y int }` as a struct over three lines holding `x, y int`. A field's type is omitted when the field after it has the same type, and a trailing comment on the first field stays on its line between the names: `start, // comment` followed by `end token.Pos`, and a trailing comment on the second field stays on its line. Fields with a tag, or a doc comment on the second field, are not merged. Interface methods are never merged. The same applies to `var` specs in a group.
- The fields of an interface are in canonical order (`cmd/forkmat/interfacesort.go`, in the source before printing): embedded interfaces and type elements first, in their source order, then methods sorted alphabetically by name, each with its doc and trailing comments. An interface whose fields share lines keeps its order in that round. The terms of a union in a type element position – an interface field, or a type parameter constraint – are sorted by their printed form, unless a comment lies inside the union.
- The keys of a struct tag are sorted alphabetically, each with its value as written, so `xml:"b" json:"b" db:"b"` prints as `db:"b" json:"b" xml:"b"`. The sort is stable, so a repeated key keeps its order, and a tag that does not parse as `key:"value"` pairs is left alone.
- A map literal whose keys are all string literals is sorted alphabetically by key, and one whose keys are all number literals numerically (a minus sign is allowed). A map with an `any` key, whose keys are literals of several basic types (`nil`, `true`, `false`, numbers, strings), is grouped by kind in that order, and sorted within each kind the same way. Identifier keys, such as constants, come after the literal keys and are sorted by name, in a literal that has at least one literal key. A literal with only identifier keys may be a struct, so it is left to the rule below.
- The keys of a struct literal are put in the order of the struct's declaration (`cmd/forkmat/structorder.go`). The type is found from the literal itself (an anonymous struct), from the file, from the other files of its package, or from an imported package, by its qualifier or through a dot import. A literal whose type cannot be found, is generic, or is not a struct keeps its order. A literal is reordered only if each key is a field, no key repeats, it has no comment inside, and no value calls a function or receives from a channel.
- A `type (...)`, `const (...)` or `var (...)` group that holds one declaration is printed as that declaration, without parentheses, unless a comment lies inside them.
- An index loop `for i := 0; i < n; i++` is written `for i := range n` when the
  body changes neither `i` nor `n`. A bound `len(x)` of a slice or an array is
  written `range x`; of a string, `range len(x)`. An index the body does not use
  gives `for range n`. The types come from type-checking the file; a bound whose
  type cannot be found keeps its loop.
- A range index whose only uses in the body are blank assignments is dropped with them (`rangeindex.go`): `for i, v := range xs` with only `_ = i` becomes `for _, v := range xs`, and `for i := range xs` becomes `for range xs`. Whether a use is of the index itself comes from the type checker, so an inner loop variable of the same name is never mistaken for it. An assignment-form range (`for i, v = range`) keeps its index, since it lives on after the loop, as does a loop whose blank assignment carries a comment.
- An empty slice or map declared with `:=` is written as a `var` declaration when the rest of the block uses the name only where nil and empty behave the same. That is `x := []T{}`, `x := make([]T, 0)` (with no capacity, or a zero one), `x := map[K]V{}` and `x := make(map[K]V)` (with no hint, or a literal one) becoming `var x []T` or `var x map[K]V`. For a slice the safe uses are an append assigned back to the name, a range, `len` or `cap`, an index, or `_ = x`; for a map, a range, `len`, an index read, or `_ = x` – writing to a nil map panics, so an index assignment, an increment, a `delete` or a `clear` keeps the `:=`. Any other use (a comparison with nil, a return, a call argument, a slice expression, an address, or another declaration of the name) keeps the `:=` too.
- `interface{}` is written `any`, unless the file declares its own `any` at
  package level.
- `new(T)` is written `&T{}` when `T` is a struct type, since a composite literal reads as the value it builds and can set fields by name. `new` stays for other types, such as `new(int)`. In the header of an `if`, `for` or `switch`, a literal that nothing else encloses is written in parentheses (`x == (&T{})`), since it would not parse bare. The type checker decides whether `new` is the builtin and whether `T` is a struct, so a shadowed `new` is left alone (`cmd/forkmat/newlit.go`).
- `x = x + 1` and `x = x - 1` are written `x++` and `x--`, when `x` is an identifier and the other operand is the integer literal `1`. This includes the post statement of a `for` loop.
- Bool and nil identities are written in canonical form (`identities.go`), when the operand has type `bool` exactly (a defined bool type keeps its comparisons, since they have type `bool`): `x == true` and `x != false` are `x`, `x == false` and `x != true` are `!x`, `a && true` and `a || false` are `a`, `!!x` is `x`, and `nil == x` is `x == nil`. Every form still evaluates its operand once. Constant comparisons are left alone.
- Boolean returns are folded (`boolreturn.go`): `if c { return true }` followed by `return false`, or the matching `else`, becomes `return c`, and the mirror becomes `return !c`. The branches must return boolean literals, the `if` must have no init statement and no comment in or trailing the removed statements, and the folded expression must be assignable to the function's single result type, so a `bool` condition in a function returning a defined bool type is kept. An `else if` chain is not folded.
- Min and max returns are folded to the builtins (`minmax.go`): `if a < b { return a }` followed by `return b`, or the matching `else`, becomes `return min(a, b)`, and the mirrors become `max`, for `<`, `<=`, `>` and `>=`. Both operands must be pure (the folded form evaluates each once), of one ordered non-float type (on a NaN, `min` returns the NaN where the `if` returns the other operand), and assignable to the result type; a `min` or `max` declared anywhere in the file keeps the fold. The file's module must be go1.21 or later.
- A method receiver is written with the canonical name for its type (`receivers.go`), the initial of the last word in the type's name (`j rollbackJournal`, `u ServerURL`), derived in every file the same way, so methods converge package-wide: `srv *Server` becomes `s *Server`, with every use renamed with it. A receiver the body never uses (a blank one included) is dropped instead: `func (*Server) M()`. The rename is not made when the canonical name is already spelled anywhere in the method – a parameter or local to shadow, a package-level name the body refers to, a field, a label, or a name in a nested function literal all keep the receiver's name.
- The `default` clause of every switch, type switch and select goes last, since it runs only when no other clause does, wherever it is written; in a select it also evaluates nothing, and the other clauses keep their order. It stays where it is when it ends in `fallthrough`, or when the clause before it does, since that clause would then fall into a different clause (`defaultLast` in `cmd/forkmat/switchorder.go`). A comment between clauses, or one inside the default clause, also keeps it in place.
- The clauses of a type switch are sorted alphabetically by their types, when every type is concrete: a pointer, slice, map, array, channel, function or struct type, a predeclared type other than an interface, or a named type whose declaration is not an interface. Interfaces may overlap, so a type switch with one is left alone. The clause bodies need not return: a type switch cannot fall through, and a `break` leaves the switch whichever clause it is in.
- The clauses of a switch whose cases are constants are put in the order those constants are declared in, typically an `iota` block (`cmd/forkmat/switchorder.go`). The constants may be declared in the package of the file, in its other files, or in an imported package: a switch over `token.Token` is ordered by the declarations in `go/token`. The switch is left alone unless:
	- every case is a package-level constant, with a value that differs from the value of every other case, since the clauses of a switch match in the order they are written, so two cases with one value would change which one runs;
	- every case names a constant of the same package, so that all the cases can be ordered by one declaration order;
	- no clause ends in `fallthrough`, since that would run the next clause in the source; the bodies need not return;
	- no comment lies between clauses, or after a clause's last statement, and no comment inside a clause would be printed in another clause once the clauses are reordered.

  Constants of the other files of the package are ordered after the file's own by file name, then by declaration, since declaration order across files is not defined. The constants of other files and packages are numbered as the `-strict` passes leave them, so the switch order does not change between runs. A constant's value comes from its package's own declarations: one that depends on another package has no value, and keeps the switch. An imported package is found by its name, which is its explicit name, or else the last element of its path (skipping a major version such as `v2`); a package named differently is not found this way, and keeps the switch.
- The expressions of a `case a, b, c:` clause are sorted (`cmd/forkmat/caseorder.go`). In a type switch the types are sorted alphabetically, as the clauses of a type switch are, and need not be concrete: any one of them matches, so their order cannot change which clause runs. In another switch the expressions are sorted as the keys of a map literal are: `nil`, booleans, numbers (a character literal counts as its code point), strings, and then names, each kind by value. A clause with an expression that is not a literal of a basic type or a name, such as a call, keeps its order, since the expressions of a clause are evaluated in order, and so does a clause with a comment inside its list. This runs after `-mergecases`, so merged lists are sorted too.
- Struct and interface bodies with members are always multi-line, even with a single simple field or method. An empty body stays `struct{}`.
- Statements are one per line. A blank line goes before and after a block statement (`if`, `for`, `range`, `switch`, `select`, a bare block), a `return`, and a grouped `var` declaration, but not next to a call statement. The exception is an `if` whose condition uses a name that the statement before it declares with `:=` or `var`: the two stay together, as in `err := f()` followed by `if err != nil {`.
- An `:=` declaration directly before an `if`, `for` or `switch` statement moves into the statement's header when every name it declares is used only inside that statement: `m := a * 2` followed by `if m > 3 {` becomes `if m := a * 2; m > 3 {`, and `x := g()` followed by `for x < 4 {` becomes `for x := g(); x < 4; {`. The statement must have no init statement of its own, and no comment may lie between the two. A name that is used anywhere else in the block keeps the declaration where it is. A value holding a composite literal of a named type outside brackets keeps it too, since the header would not parse, and so does a declaration followed by a bare `return`, which would otherwise return a shadowed named result. A `:=` that declares a parameter or named result of the function, at the top level of its body, assigns that variable rather than declaring a new one, so it keeps its place too. Calls, assignments (`=`, `:=`, `op=`, `++`, `--`), `const` declarations and `var` declarations form runs: a blank line goes between two adjacent statements of different kinds, and none within a run. A run of `go` or `defer` statements is set off by blank lines from the statements around it, but its members are not separated from each other.
- A `var` declaration with no value, of one name and a predeclared numeric, `string` or `bool` type, moves into the header of the `if`, `for` or `switch` statement that directly follows it, when that name is used nowhere else in the block: `var total int64` followed by `for {` becomes `for total := int64(0); ; {`, `var n int` followed by `for n < 4 {` becomes `for n := 0; n < 4; {`, and `var s string` followed by `if s == "" {` becomes `if s := ""; s == "" {`. It takes the same conditions as a `:=` above (`strictHeaders` in `go/printer/strict.go`).
- A `for` loop gives each iteration its own copy of its init variables, so a name that a function literal captures, or whose address is taken, inside the loop keeps its declaration.
- Parentheses are dropped where operator precedence already groups the expression (`(a * b) + c` prints as `a*b + c`). Types, composite and function literals, and unary `<-` and `~` keep theirs.
- Imports are sorted by path within three groups, with one blank line between the groups and none inside them: standard library packages first, then other external packages, then packages of the file's own module (from the `go.mod` enclosing it). A package is in the standard library when the first element of its path has no dot; the own module is tested first, so a module path such as `forkmat/...` goes in the third group rather than counting as standard library, and a file with no enclosing module has two groups. The sorting happens in the source (`sortImportBlocks` in `cmd/forkmat/importsort.go`), so a spec moves with its doc and trailing comments, and the printer sorts the same way (`Config.OwnModule` in `go/printer`). A block holding a comment that belongs to no spec – a section header, a `/*` comment before a spec – keeps its order and the blank lines between its groups, which gofmt sorts within.
- Top-level declarations get a blank line when the token changes, when the next one has a doc comment, or when either spans several lines.
- A function body holding a statement is always multi-line.
- Adjacent `type` declarations, at package level or in a block, are joined into one `type (...)` group, including declarations that are already in a group. Every doc comment moves onto its spec inside the group, so none is left above the `type (` line. A comment between two of them stays where it is, inside the group, so section comments do not split a run. Another statement between two of them keeps them apart. A group holds one keyword only, and a spec that spans several lines is set off from its neighbours by a blank line.
- A `const`, `var` or `type` group with a comment anywhere inside it is left alone by the sorting, since its comments would not follow their specs once sorted, and a second pass would sort them differently.
Adjacent `var` declarations, at package level or in a block, are joined into one `var (...)` group, with their doc comments and trailing comments kept on their specs inside it. Existing `var (...)` groups join the run too, with their specs kept in order, so two groups side by side become one. Another statement between two of them keeps them apart. A group holds one keyword only.
- Adjacent `const` declarations, singles and groups alike, are joined into one `const (...)` block, at package level or in a block, with their doc comments kept on their specs inside it. A declaration whose values use `iota`, or a group with a spec that takes its value from the one before it, stays apart: `iota` and the implicit repetition both depend on position in the group.
- Inside a function, a `var` with values and no type becomes `:=`: `var x = y` is `x := y`, and `var a, b = 1, 2` is `a, b := 1, 2`. A `var` with a type stays a declaration, and so does one whose names are all `_`, since `:=` needs a new name. A group with a comment inside is left alone.
- Consecutive `var` specs of one type with no values share one line: `var pc int32` then `var top int32` (or the same two in a group) is `var pc, top int32`. Specs with a value, or with a comment, stay apart. When one spec is left, the parentheses of its group are dropped.
- A declaration whose value is a zero value is written without one, with the type written out: `x := 0` is `var x int`, `x := 0.` is `var x float64`, `x := int32(0)` is `var x int32`, and `""`, `false` and `string("")`, `bool(false)` likewise give `string` and `bool`. With the types of the file (`zerovars.go`), the same holds for several names at once, for a conversion to a named type (`x := MyInt(0)`), for a typed nil, and for an all-zero struct or array literal (`x := T{}` or `x := [3]int{}` is a `var` of that type). Only written out zeros count: a named constant or an expression of constants keeps its place, since its value can change with an edit or a build target; a `var` spec that already names its type simply drops the zero value (`var x *T = nil` is `var x *T`). A slice or map literal is not a zero value, however empty. A `:=` that assigns a name already in scope (a parameter gets no new declaration) keeps its place. Adjacent results join a `var (...)` group, as above.

What still follows the source:

- Which line a comment sits on: a trailing comment stays trailing, and a comment of its own line stays on its own line, before the item the source put it before. The blank lines around it do not follow the source, though: an own-line comment sits directly above the item it leads, with no blank line between them, and the blank line that sets that item off from the one before – a block statement, a declaration of another kind, a multi-line spec, the second import group – goes before the comment instead. Two comment groups before one item keep the blank line between them, so a license comment stays apart from the documentation that follows it, and the blank lines before the package clause are kept too.
- Blank lines between the groups of an import block that holds a free comment, since such a block keeps its order and the groups come from those blank lines.
- Lines with several statements in the source (`a; b`) are split, and a trailing comment may move to a different node as a result.

Not done yet: breaking long lines to a column width.

### Generated files

Generated files are left exactly as they are. A file is generated when a comment before its package clause is `// Code generated ... DO NOT EDIT.` (the Go convention, go.dev/s/generatedcode) or `// Generated by ... DO NOT EDIT!` (written by `wit-bindgen`), or when the first comment line of the file, before the package clause, contains `@generated`. Such a file is not formatted at all, so the next regeneration does not differ. An explicit `-r` or `-s` still applies, and prints the file with the standard layout. The check is in `cmd/forkmat/generated.go`.

### Speed

Under `-strict` and `-all`, a whole tree is formatted in one run, and the passes share their work through caches that are computed once per run (`cmd/forkmat/memo.go`). A file's reordered source, its parsed siblings, the constants and types of each package directory, and the packages that files import are each computed by whichever file asks first; the others wait for that one result, not for every other file. The other files of a package are parsed once per run, without their function bodies except for `-modernise`, which needs them (`cmd/forkmat/packagecache.go`). Under a pass that type-checks, no more files are formatted at once than there are threads, since each holds the types of its whole package. `GOMAXPROCS=4 forkmat ...` uses fewer cores and less memory, and takes longer. `-modernise` first analyses each package once, and only checks a file on its own if that found a fix in it (`cmd/forkmat/modernisescreen.go`). Dependency packages are loaded from source in parallel, a file waiting only for the packages it imports (`cmd/forkmat/importer.go`). A `-unconvert` type check runs only for a file with a call that could be a conversion.

### Idempotence

A second run over the output of `-strict` or `-all` changes nothing. The printer's layout (a `var` written as `:=`, a zero value written as a `var`, a struct field merged with its neighbour) can change what the reorder passes would sort, so after the output is produced, its reorder passes are run on it; a file they still change is formatted again, up to three times (`maxStrictRounds`, `cmd/forkmat/reorder.go`). The printer measures a declaration without its doc comment, and gives a `var` spec made from a `:=` statement the trailing comment that statement had, so both forms of a declaration lay out the same.

A range over an integer is written only in a module of go 1.22 or later, and only for an index that the body refers to by its object, so a field named like the index does not keep it.

### `-unconvert`: remove redundant conversions

`forkmat -unconvert` removes a conversion `T(x)` when `x` already has the type `T`, so `string(string(s))` prints as `s` and `MyInt(m)` as `m` when `m` is a `MyInt`. This is the first check that uses type information: the file is type-checked on its own (`go/types`, with the source importer), and a name that cannot be resolved from the file has no type, so a conversion of it is kept.

A conversion is kept when:

- its operand is a constant, since `int64(5)` is not the same as `5` once untyped (`unconvert.go`);
- its operand's type differs, such as `string(b)` for a byte slice or `int(m)` for a `MyInt`;
- its type names a member of an imported package, such as `time.Duration(d)`, since removing it could leave the import unused.

Where the operand's operators would bind differently in the conversion's place, it is parenthesised; the printer then drops parentheses that are not needed.

It is off by default, and runs on complete files only. Type-checking a file loads its imports from source, so it is slower than the other passes. A package with cgo files, such as `net`, is read from its pure Go files, since running the cgo tool for each one cost about a second.

### `-flatten`: move a final else or default out

`forkmat -flatten` moves the final branch of an `if`/`else` chain, or the `default` clause of a `switch` or type switch, to after the statement, when every other branch ends in a `return`:

```go
if x {                          if x {
	y()                             y()
	return 1                        return 1
} else {                  =>    }
	return 2                    return 2
}
```

The statement must be the last one in its block. The move is skipped when it would change the meaning of the code: when the branch uses a name declared in the statement's header with `:=` (such as `if y := f(); y`, or a type switch's `v := x.(type)`), since that name is not in scope after the statement; when an unlabeled `break` in a `switch` default would leave the `switch`; or when a comment lies between the parts that move. It is applied after `-strict`, and off by default.

### `-namedresults`: return zero variables as named results

`forkmat -namedresults` makes the variables that a function returns its named results, when they are declared at the top of its body with `var` and no value:

```go
func compatDoc(t *testing.T, body string) map[string]any {                  func compatDoc(t *testing.T, body string) (doc map[string]any) {
	var doc map[string]any                                              =>
	if err := json.Unmarshal([]byte(body), &doc); err != nil {                 if err := json.Unmarshal([]byte(body), &doc); err != nil {
		t.Fatal(err)                                                               t.Fatal(err)
	}                                                                          }
	return doc                                                                 return
}                                                                          }
```

The function must have unnamed results and one `return` statement, which is its last statement, and each result must be returned as a plain name. A variable's type must be written the same as the result at its position, and the declaration is removed. Several variables become several results in return order. The change is skipped when it could change the meaning of the code: when the function has a `defer` (a recovered panic returns the named results, not zero values); when the name is declared again in the function, or used before its declaration; when the name appears in the signature; or when the declaration has a comment, which would otherwise be lost. It is applied after `-flatten`, and only under `-all` or when asked for.

### `-testnames`: name test parameters t, b and tb

`forkmat -testnames` renames a parameter of type `*testing.T` to `t`, of type `*testing.B` to `b`, and of type `testing.TB` to `tb`, which is the convention that the thelper linter checks:

```go
func helper(tt *testing.T, x testing.TB) {        func helper(t *testing.T, tb testing.TB) {
	tt.Helper()                              =>       t.Helper()
	x.Helper()                                        tb.Helper()
}                                                 }
```

A parameter is renamed only when the new name is not used anywhere in its function, including in a function literal inside it, so the rename cannot capture or hide another name. Every use of the parameter is renamed with it, as the type checker resolves them, so a field or method with the old name is left alone. The pass does not add `t.Helper()` calls, which thelper also checks. It is enabled by `-all`.

### `-wsl`: lay out blank lines for the wsl linter

`forkmat -wsl` sets the blank lines of `-strict` so that the [wsl](https://github.com/bombsimon/wsl) linter, version 5 (`wsl_v5` in golangci-lint), reports nothing. Its rules say which statements may be cuddled, that is, written with no blank line between them: an assignment may be followed by an `if` that uses it, and an `if err != nil` check must follow the assignment of `err` with no blank line between. Other statements need a blank line before them.

`-wsl` implies `-strict`. It prints the file, runs the wsl analyzer on the output, and sets the blank line before each statement that wsl reports, then prints again. This repeats until wsl reports nothing, or until the layout stops changing (at most eight rounds). The analyzer is the library's own, so its rules follow the version pinned in `go.mod`. It uses wsl's default checks, which is what golangci-lint runs when `.golangci.yml` sets no `wsl_v5` options.

Statements are matched by their order in the output, since the strict printer may build some of its own (it groups `var` declarations, for example). A file that wsl still reports after the rounds is printed as its last round left it. `-wsl` is off by default, and is enabled by `-all`. It does not apply to generated files, which keep the standard layout.

### `-mergecases`: merge adjacent cases with the same body

`forkmat -mergecases` joins two adjacent `case` clauses of a switch when their bodies are the same, so `case 1: f()` and `case 2: f()` become `case 1, 2: f()`. A type switch clause only merges when its body does not use the variable the switch binds, since in a clause with several types that variable has the type of the switch's operand. Clauses that are not adjacent, a `default` clause, a body that ends in `fallthrough`, and clauses with a comment are left alone. The case expressions are evaluated in order, so merging across another clause could change which of them run.

Under `-strict` the merged list is laid out on one line. Without it, the printer keeps the source's line breaks inside a case list, so the merged list may be split over lines.

### `-omitcases`: drop a case that repeats the code after its switch

`forkmat -omitcases` removes a `case` clause whose body is exactly the code that follows the switch in the same block, when that body ends in a `return`:

```go
switch x {                    switch x {
case 1:                  =>   }
	return 5                  return 5
}
return 5
```

The removal is made only when it cannot change which code runs. A value that the clause matched would reach a later clause or the `default` clause instead, so every other clause must have the same body, or the clause must be the last one with no `default` clause. The clause's case expressions must have no side effects, since they are no longer evaluated. The body must not declare names (they would clash with the code after the switch), must not use names the switch's header declares, and must not contain a `break` that leaves the switch.

### `-omittypes`: leave out composite literal types

`forkmat -omittypes` removes the type of a composite literal where Go 1.28 [infers it from the assignment context](https://go.dev/ref/spec#Omitting_composite_literal_types), along with the `&` of a pointer:

```go
var p Point = Point{1, 2}                 var p Point = {1, 2}
send(&Request{ID: id})               =>   send({ID: id})
return Point{}, nil                       return {}, nil
```

The type checker decides: the types are removed, the package is checked again, and a removal is kept only when the literal keeps its type and no type error is added. So `p := Point{}` and `var a any = Point{}` stay as they are. A type is also kept when a comment lies in it, and under `-strict` a keyed map literal on one line keeps its type, since it would be split without it. An import left unused is removed, unless `-imports=false`, in which case nothing in the file changes.

It needs a module of go 1.28 or later, and leaves generated files alone. It is enabled by `-all`.

### `-modernise`: apply the modernize analyzers

`forkmat -modernise` applies the fixes of the analyzers in `golang.org/x/tools/go/analysis/passes/modernize`, the suite that `go fix` runs: `interface{}` becomes `any`, a counting loop becomes a range over an int, a search loop becomes `slices.Contains`, and so on, with the import each fix needs added. The analyzers run over the package of the file, checked with `go/types` from the other files of its directory as they are on disk, so a type declared in a sibling file is known to them. Only the fixes that edit the file itself are applied. Their fixes are applied to the source text, which is then parsed again and checked again, since one fix can expose another. Fixes that overlap wait for the next round (`modernise.go`).

The fixes are held to the Go version of the module that governs the file, from its go.mod, so `any` is only written where the module is go 1.18 or later. A file outside any module is left alone. A file read from standard input gets no fixes, and neither does a file whose package cannot be taken as a whole, such as one that uses cgo or whose directory does not build as one package, or a file that its build constraints exclude from the package.

It is off by default, and runs on complete files only, not on fragments or generated files, like `-unconvert`.

### `-vetfix`: apply the fixes of four vet analyzers

`forkmat -vetfix` applies the fixes of the analyzers `assign`, `hostport`, `timeformat` and `unreachable` from `golang.org/x/tools/go/analysis/passes`. `assign` removes a self-assignment such as `x = x`. `hostport` turns `net.Dial("tcp", fmt.Sprintf("%s:%d", host, port))` into `net.JoinHostPort`. `timeformat` corrects a time layout such as `2006-02-01` to `2006-01-02`. `unreachable` removes code that follows a `return` or `panic`.

It runs through the same fix runner as `-modernise`, under the same Go version gate. `-all` enables it.

### `-unused`: remove local variables that are never referenced

`forkmat -unused` removes a local variable that is declared but never referenced, such as one left behind when the code that read it was deleted:

```go
func f() {
	x := 5
	y := 6
	_ = y
}
```

becomes:

```go
func f() {
	y := 6
	_ = y
}
```

A variable that is assigned to but never read, as in `x := 5` followed by `x = 6`, is referenced, and is kept: removing its declaration would leave the assignment without a variable. Package-level vars, parameters, results, struct fields, and the names declared by the header of a range, `if`, `for`, `switch` or `select` are kept too, since removing one of those changes a signature or a header.

The value is kept when evaluating it has an effect, or when it names an imported package, so `x := f()` becomes `_ = f()`, `x := <-ch` becomes `_ = <-ch`, and `x := pkg.T{}` becomes `_ = pkg.T{}`. A pure value goes with the declaration, so `x := 5` and `var x int` disappear, and `x := int64(5)` disappears as a conversion. In a declaration with several names, `x, y := f()` becomes `_, y := f()` when only `y` is used, and `_, _ = f()` when neither is; a `:=` that would be left with no new name becomes `=`. A call is written as an assignment to the blank identifier rather than as a statement, since without types a conversion to a type of an imported package looks the same as a call, and a conversion is not a valid statement.

A declaration is not removed when a comment lies in it or on the line before or after it, so that no comment is left behind. A `var` group keeps its other specs, and a spec whose value has effects stays in its place with its names blanked, which keeps the evaluation order of a group.

The pass needs the object links the parser writes, so it parses the file without `parser.SkipObjectResolution`. It is off by default. Without `-strict`, the printer keeps the source's line breaks, so a removed line may leave a blank line behind; `-strict` lays the block out from the AST and drops it.

### `-inline` and `-composite`: fixes for specific code

`forkmat -inline` applies the fixes of the `inline` analyzer, which replaces a call to a function marked `//go:fix inline` with the function's body, as `go fix` does. Because it works from the directive, it only changes code that carries one.

`forkmat -composite` applies the fixes of the `composite` analyzer, which adds field names to an unkeyed literal of an imported struct type, such as `&url.URL{"https", …}`. The analyzer leaves alone a short list of frozen stdlib types, such as `image.Point`, where unkeyed literals are safe.

It also keys unkeyed literals of struct types declared in the same package (and anonymous struct types), which the analyzer does not reach: `Point{1, 2}` becomes `Point{X: 1, Y: 2}`, nested and elided literals included (`[]Point{{1, 2}}` becomes `[]Point{{X: 1, Y: 2}}`, an embedded field is keyed by its type name). The type checker decides each literal; one that cannot be resolved, already names a field, holds a comment, or has the wrong number of elements is left alone, as is every literal of an imported struct type. Under `-strict` a keyed literal then prints as field initialisation, over several lines.

Both run through the same fix runner as `-modernise` (the analyzer half), and `-all` enables both. Each can also be turned on alone.

### `-imports`: remove unused imports

forkmat removes an import that the file does not use, on by default. An import is unused when nothing in the file selects from its name, so `"os"` goes when `os.Exit` appears nowhere. A named import goes when its name is unused, and a grouped import goes with its line, or with its whole declaration when the group empties. Blank and dot imports are kept, since they are used by their side effects or by their names.

An import without a name needs its package's name, which the package supplies, so it is only removed when the package can be imported. An import that cannot be resolved, such as one from a module that is not present, is kept. An import that shares its line with other code is kept too, so that no code is lost with it.

The same pass drops an import name that merely repeats the package's declared name, so `fmt "fmt"` becomes `"fmt"` – but only when the package can be imported and declares that name, so `bb "bytes"` keeps its name, as does an unresolvable import. The pass runs after the other fixes, since a fix such as `-modernise` can leave an import unused. `-imports=false` keeps unused imports and redundant names.

### `-constants`: declare unchanging variables with const

`forkmat -constants` declares a local variable with `const` when nothing assigns to it, takes its address, or ranges into it with `=`, and it holds a constant of a boolean, string or integer type: `x := 5` becomes `const x int = 5`, and `var s = "hi"` becomes `const s string = "hi"`. The type is written out, so the constant keeps the variable's type rather than an untyped one. A variable whose type was written keeps that type, which can be named.

An initialiser of an `if`, `for` or `switch` statement moves out in front of the statement, so `if n := 3; n > 2 {` becomes `const n int = 3` followed by `if n > 2 {`. It only moves when no other identifier of that name in the block would clash with it. Floats are left as variables, since constant arithmetic on them is exact where the variable's is rounded, and so are package-level variables, since other files can assign them.

The rewritten package is type-checked with its siblings, and the rewrite is not made when it adds a type error. That catches a use that would overflow or divide by zero once the value is a constant, which the variable hid until run time. A file read from standard input has no package to check, so it is left alone.

It is enabled by `-all`. The rewrite can make more variables constant, so it repeats until none change, up to a limit.

### `-stdin-filepath`: format a buffer from an editor

`forkmat -stdin-filepath PATH` reads the source from standard input and treats it as the file at `PATH`. The file on disk is not read, so an unsaved buffer is formatted as it is. The path still gives the package and module: the siblings of the file are read from disk, so the fixes that need the package (see `-modernise`) apply as they do when the file is formatted on its own. The result goes to standard output, and no paths or `-w` may be given with it.

An editor that sends the buffer on standard input should pass the path this way, rather than as an argument, so that an edit that is not saved is not lost. The constants of the file are numbered from the buffer too, so a constant that is only in the buffer orders the cases of a switch like any other. For Zed, the external formatter would take `"arguments": ["-all", "-stdin-filepath", "{buffer_path}"]`.

## What differs from upstream

Only import paths, so that code outside the Go tree can reach packages that used to be resolved as `std`/`cmd` internals:

| upstream import | here |
| --- | --- |
| `internal/diff` | `forkmat/internal/diff` |
| `internal/testenv` | `forkmat/internal/testenv` |
| `internal/cfg`, `internal/goarch`, `internal/platform` | `forkmat/internal/...` |
| `cmd/internal/telemetry/counter` | `forkmat/internal/telemetry/counter` (no-op shim) |
| `go/printer` (in `cmd/forkmat/`) | `forkmat/go/printer` (the vendored copy) |
| `internal/diff` (in `go/printer/printer_test.go`) | `forkmat/internal/diff` |

Nothing else is edited; the files were then run through the built formatter itself, which only re-sorted those import blocks. `internal/diff/diff_test.go` was dropped (it needs std `internal/txtar` and does not cover gofmt).

## Where the formatting actually happens

The rules you are probably after are now mostly in this tree:

- `go/printer` – layout: tabs vs spaces (`printer.Config`), line breaks, alignment via `text/tabwriter`, comment placement, number literal normalisation. `printerNormalizeNumbers = 1 << 30` in `forkmat.go` is a mode bit defined in `go/printer` for `go/format` and gofmt only.

Still in your GOROOT (`go env GOROOT`):

- `src/go/ast` – `SortImports`, used to keep import blocks grouped and sorted.
- `src/go/parser` – parser modes; `initParserMode()` turns on comments and skips object resolution, except for `-r` and `-unused`, which need the object links.
- `src/go/format` – the library version of the same pipeline.

The pipeline in `cmd/forkmat/internal.go`:

1. `parse` – `parser.ParseFile`; fragments (`-` stdin partial code) are tried as declarations/statements/expressions in turn.
2. `ast.SortImports` on the parsed file.
3. optional `simplify` (`-s`) and `rewriteFile` (`-r`).
4. `printer.Config.Fprint` with `tabWidth = 8`, `printerMode = UseSpaces | TabIndent | printerNormalizeNumbers`.
5. `processFile` compares output to input for `-l`, or emits a diff for `-d`.

## Notes for experimenting

- `sequencer` in `forkmat.go` bounds concurrency and orders output by input size; handy to know before adding prints.
- `reporter` collects the first 10 distinct error lines unless `-e` is given; it also decides the exit code (2 for usage, 1 for failed files).
- `writeFile` writes via a temp file and backs up the original; `-w` on a symlink or read-only tree can surprise you, so point it at scratch copies.
- Golden-file tests: `cmd/forkmat/testdata/*.input` with matching `*.golden`. To probe a printing rule, add a case there and run `go test ./cmd/forkmat -run TestRewrite` or the full package.
- Same idea in `go/printer/testdata/`, exercised by `go test ./go/printer`; `go test ./go/printer -run TestFiles -update` rewrites the `.golden` files from current behaviour, which is the quickest way to see what a printer tweak changed.
- The printer's knobs are `Config.Mode`: `RawFormat`, `TabIndent`, `UseSpaces`, `SourcePos`, plus the unexported `normalizeLiterals` (1 << 30) that gofmt and `go/format` pass numerically. `Config.Indent` and `Tabwidth` control the rest; gofmt uses `Tabwidth: 8`, `Indent: 0`.

## Licence

Go source, BSD 3-clause; see `LICENSE`.
