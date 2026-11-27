package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"strings"
	"testing"
)

// Final review, Important 1: the window's close question must tell the truth about a running
// backup copy. Contract (names chosen by the test writer):
//
//   - func makeCanCloseKind(kind func() string, ask ..., texts ..., logf ...) func() bool, same
//     parameters as makeCanClose except that the first one returns what runs: "" (nothing),
//     "change", "backup" or "copy" (as server.Server.BusyKind). makeCanClose stays as it is.
//   - kind "": no question. "change": the existing keys server.window.close.{title,text,yes,no}.
//     "copy": title, yes and no as above, but the text is the NEW key
//     server.window.close.copy_text.
//   - main.go wires the window's CanClose to the server's BusyKind, not to Busy.
//   - the partial-file removal after a confirmed close is already proven by
//     internal/engine TestCopyStopsCleanlyWhenTheProgramQuits (Quit during a copy leaves the
//     folder empty); not repeated here.
func TestFinalMainWiresTheCloseCheckToTheKind(t *testing.T) {
	b, err := os.ReadFile("main.go")
	if err != nil {
		t.Fatal(err)
	}
	src := string(b)
	if strings.Contains(src, "makeCanClose(s.Busy") {
		t.Fatal("main.go still gives the window the plain Busy check: a running copy would get the question about a change")
	}
	if !strings.Contains(src, "makeCanCloseKind(s.BusyKind") {
		t.Fatal("main.go does not wire the window's CanClose to makeCanCloseKind(s.BusyKind, ...)")
	}
}

// The seam exists (checked in source so that this package compiles before it does): a function
// makeCanCloseKind whose first parameter is a func() string, in a non-test file.
func TestFinalSeamExists(t *testing.T) {
	f, err := parser.ParseFile(token.NewFileSet(), "shell.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range f.Decls {
		if fd, ok := d.(*ast.FuncDecl); ok && fd.Name.Name == "makeCanCloseKind" && fd.Recv == nil {
			if ft, ok := fd.Type.Params.List[0].Type.(*ast.FuncType); ok && ft.Results != nil && len(ft.Results.List) == 1 {
				if id, ok := ft.Results.List[0].Type.(*ast.Ident); ok && id.Name == "string" {
					return
				}
			}
		}
	}
	t.Fatal("shell.go has no makeCanCloseKind(kind func() string, ...)")
}
