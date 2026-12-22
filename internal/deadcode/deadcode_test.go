package deadcode

import (
	"bufio"
	"go/ast"
	"go/token"
	"go/types"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"golang.org/x/tools/go/callgraph/rta"
	"golang.org/x/tools/go/packages"
	"golang.org/x/tools/go/ssa"
	"golang.org/x/tools/go/ssa/ssautil"
)

const module = "github.com/irisbooks/iris"

// TestEveryFunctionIsUsed finds the functions nothing in the oss edition
// calls, in the commands or the tests, as golang.org/x/tools/cmd/deadcode
// -test does, and holds them to unused.txt.
func TestEveryFunctionIsUsed(t *testing.T) {
	listed := readList(t, "unused.txt")
	found := unused(t, filepath.Join("..", ".."))
	var unlisted []string
	for _, name := range found {
		if !listed[name] {
			unlisted = append(unlisted, name)
		}
		delete(listed, name)
	}
	if len(unlisted) > 0 {
		t.Errorf("nothing in the oss edition calls these, not even a test:\n    %s\n"+
			"Delete each, or, when the online edition or the server calls it, list it in\n"+
			"internal/deadcode/unused.txt under the one that does.", strings.Join(unlisted, "\n    "))
	}
	for name := range listed {
		t.Errorf("unused.txt lists %s, which is called now or is gone; remove the line", name)
	}
}

// unused lists the module's functions and methods no command or test
// reaches, as package.Function or package.Type.Method.
func unused(t *testing.T, root string) []string {
	t.Helper()
	cfg := &packages.Config{Mode: packages.LoadAllSyntax, Dir: root, BuildFlags: []string{"-tags=oss"}, Tests: true}
	pkgs, err := packages.Load(cfg, "./...")
	if err != nil {
		t.Fatal(err)
	}
	if packages.PrintErrors(pkgs) > 0 {
		t.Fatal("the module doesn't load")
	}
	prog, built := ssautil.AllPackages(pkgs, ssa.InstantiateGenerics)
	prog.Build()
	var roots []*ssa.Function
	for _, main := range ssautil.MainPackages(built) {
		roots = append(roots, main.Func("init"), main.Func("main"))
	}
	if len(roots) == 0 {
		t.Fatal("no commands or tests to start from")
	}

	// A package is built again for each test that extends it, so a function
	// is known by where it is declared.
	reached := map[token.Position]bool{}
	for fn := range rta.Analyze(roots, false).Reachable {
		if fn.Pos().IsValid() {
			reached[prog.Fset.Position(fn.Pos())] = true
		}
	}
	names := map[string]bool{}
	for _, pkg := range pkgs {
		for _, file := range pkg.Syntax {
			for _, decl := range file.Decls {
				fn, ok := decl.(*ast.FuncDecl)
				if !ok || fn.Name.Name == "init" || fn.Name.Name == "_" || reached[prog.Fset.Position(fn.Name.Pos())] {
					continue
				}
				if name := declaredName(pkg.TypesInfo.Defs[fn.Name]); name != "" {
					names[name] = true
				}
			}
		}
	}
	out := make([]string, 0, len(names))
	for name := range names {
		out = append(out, name)
	}
	slices.Sort(out)
	return out
}

func declaredName(obj types.Object) string {
	fn, ok := obj.(*types.Func)
	if !ok {
		return ""
	}
	name := strings.TrimPrefix(fn.Pkg().Path(), module+"/") + "."
	if recv := fn.Signature().Recv(); recv != nil {
		t := recv.Type()
		if p, ok := t.(*types.Pointer); ok {
			t = p.Elem()
		}
		if named, ok := t.(*types.Named); ok {
			name += named.Obj().Name() + "."
		}
	}
	return name + fn.Name()
}

// readList reads the names in path: one a line, # comments.
func readList(t *testing.T, path string) map[string]bool {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	names := map[string]bool{}
	for lines := bufio.NewScanner(f); lines.Scan(); {
		line, _, _ := strings.Cut(lines.Text(), "#")
		if line = strings.TrimSpace(line); line == "" {
			continue
		}
		if names[line] {
			t.Errorf("%s lists %s twice", path, line)
		}
		names[line] = true
	}
	return names
}
