package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/irisbooks/iris/book"
)

// TestCommandsUseOnlyTheirEnv reads every file of the command: none reads,
// writes or replaces the process's stdin, stdout or stderr, except stdio,
// which main gives each command as its env. A command that wrote to
// os.Stdout would print into another's output when two run at once, as an
// MCP server's tool calls and `iris --help --full` run them.
func TestCommandsUseOnlyTheirEnv(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	banned := map[string]map[string]bool{
		"os":  {"Stdin": true, "Stdout": true, "Stderr": true},
		"fmt": {"Print": true, "Printf": true, "Println": true},
	}
	fset := token.NewFileSet()
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(f, func(n ast.Node) bool {
			if fn, ok := n.(*ast.FuncDecl); ok && name == "env.go" && fn.Name.Name == "stdio" {
				return false
			}
			sel, ok := n.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			if pkg, ok := sel.X.(*ast.Ident); ok && banned[pkg.Name][sel.Sel.Name] {
				t.Errorf("%s: %s.%s: use the command's env (e.In, e.Out, e.Err)", fset.Position(sel.Pos()), pkg.Name, sel.Sel.Name)
			}
			return true
		})
	}
}

// TestCommandsRunSideBySide runs commands at once, each with its own env,
// as an MCP server runs its tool calls: each prints what it prints alone.
// Under -race it also finds state the commands share.
func TestCommandsRunSideBySide(t *testing.T) {
	root := reportTestBook(t)
	runs := [][]string{
		{"status", "--json", root},
		{"validate", "--json", root},
		{"report", "tb", "--json", root},
		{"report", "pl", root},
		{"report", "bs", "--json", root},
		{"asset", "schedule", "--json", root},
		{"status", "--packages", "--book-path", root},
		{"hash", filepath.Join(root, filepath.FromSlash(book.FileChart))},
	}
	type result struct {
		out  string
		code int
	}
	want := make([]result, len(runs))
	for i, args := range runs {
		var out strings.Builder
		code := realMain(captured(&out, io.Discard), args)
		if out.Len() == 0 {
			t.Fatalf("iris %s printed nothing (exit %d)", strings.Join(args, " "), code)
		}
		want[i] = result{out.String(), code}
	}
	got := make([]result, 4*len(runs))
	var wg sync.WaitGroup
	for i := range got {
		wg.Go(func() {
			var out strings.Builder
			code := realMain(captured(&out, io.Discard), runs[i%len(runs)])
			got[i] = result{out.String(), code}
		})
	}
	wg.Wait()
	for i, r := range got {
		if args, alone := runs[i%len(runs)], want[i%len(runs)]; r != alone {
			t.Errorf("iris %s, run beside the others, exited %d and printed\n%s\nalone, %d and\n%s", strings.Join(args, " "), r.code, r.out, alone.code, alone.out)
		}
	}
}
