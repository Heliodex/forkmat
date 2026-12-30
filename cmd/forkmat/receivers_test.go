package main

import (
	"bytes"
	"go/parser"
	"go/token"
	"go/types"
	"strings"
	"testing"

	"forkmat/go/printer"
)

func TestReceiverCanonical(t *testing.T) {
	tests := map[string]string{
		"HTTP2": "h",
		"HTTPServer": "s",
		"IsSet": "s",
		"Server": "s",
		"ServerURL": "u",
		"URL": "u",
		"UserID": "i",
		"UserIDs": "i",
		"_": "",
		"depImporter": "i",
		"rollbackJournal": "j",
		"server": "s",
		"sha256Sum": "s",
		"snake_case": "c",
		"thingReceiver": "r",
		"trailing_": "t",
		"uidAllocator": "a",
	}

	for base, want := range tests {
		if got := receiverCanonical(base); got != want {
			t.Errorf("receiverCanonical(%q) = %q, want %q", base, got, want)
		}
	}
}

// receiversText returns src with its receiver names canonicalised, printed with white space collapsed.
func receiversText(t *testing.T, src string) string {
	t.Helper()

	fset := token.NewFileSet()

	file, err := parser.ParseFile(fset, "x.go", src, parser.ParseComments|parser.SkipObjectResolution)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}

	canonicalReceivers(file, func() *types.Info {
		return checkTypes(fset, file)
	})

	var buf bytes.Buffer

	cfg := printer.Config{
		Mode: printer.UseSpaces | printer.TabIndent,
		Tabwidth: 8,
	}

	if err := cfg.Fprint(&buf, fset, file); err != nil {
		t.Fatalf("print: %v", err)
	}

	return strings.Join(strings.Fields(buf.String()), " ")
}

func TestCanonicalReceivers(t *testing.T) {
	tests := []struct {
		name, src, want string
	}{
		{
			name: "an unused receiver name is dropped",
			src: "package p\n\ntype Server struct{}\n\nfunc (s *Server) M() {}\n\nfunc (_ *Server) N() {}\n",
			want: "func (*Server) M() {} func (*Server) N() {}",
		},
		{
			name: "a used receiver is renamed to the name for its type",
			src: "package p\n\ntype Server struct{ Addr string }\n\nfunc (srv *Server) Listen() string {\n\tf := func() string { return srv.Addr }\n\treturn f()\n}\n\nfunc (server Server) Value() string { return server.Addr }\n",
			want: "func (s *Server) Listen() string { f := func() string { return s.Addr } return f() } func (s Server) Value() string { return s.Addr }",
		},
		{
			name: "a generic receiver takes the type name's initial",
			src: "package p\n\ntype Pair[T any] struct{ A T }\n\nfunc (pair *Pair[int]) Get() int { return pair.A }\n",
			want: "func (p *Pair[int]) Get() int { return p.A }",
		},
		{
			name: "a parameter with the canonical name keeps the receiver name",
			src: "package p\n\ntype Server struct{ Addr string }\n\nfunc (srv *Server) M(s int) string {\n\t_ = s\n\treturn srv.Addr\n}\n",
			want: "func (srv *Server) M(s int) string { _ = s return srv.Addr }",
		},
		{
			name: "a local with the canonical name keeps the receiver name",
			src: "package p\n\ntype Server struct{ Addr string }\n\nfunc (srv *Server) M() string {\n\ts := \"x\"\n\treturn srv.Addr + s\n}\n",
			want: `func (srv *Server) M() string { s := "x" return srv.Addr + s }`,
		},
		{
			name: "a package-level name the body refers to keeps the receiver name",
			src: "package p\n\ntype Server struct{ Addr string }\n\nvar s int\n\nfunc (srv *Server) M() int { return s + len(srv.Addr) }\n",
			want: "func (srv *Server) M() int { return s + len(srv.Addr) }",
		},
		{
			name: "a field with the canonical name keeps the receiver name",
			src: "package p\n\ntype Server struct{ Addr string }\n\ntype Inner struct{ s int }\n\nfunc (srv *Server) M(in Inner) int {\n\t_ = in.s\n\treturn len(srv.Addr)\n}\n",
			want: "func (srv *Server) M(in Inner) int { _ = in.s return len(srv.Addr) }",
		},
		{
			name: "an already canonical receiver is left alone",
			src: "package p\n\ntype Server struct{ Addr string }\n\nfunc (s *Server) M() string { return s.Addr }\n",
			want: "func (s *Server) M() string { return s.Addr }",
		},
		{
			name: "a method without a body drops an unused name",
			src: "package p\n\ntype Server struct{}\n\nfunc (s *Server) M()\n",
			want: "func (*Server) M()",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := receiversText(t, tt.src); !strings.Contains(got, tt.want) {
				t.Errorf("got: %s\nwant containing: %s", got, tt.want)
			}
		})
	}
}
