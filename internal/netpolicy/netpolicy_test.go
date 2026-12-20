package netpolicy

import (
	"bufio"
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"golang.org/x/tools/go/packages"
)

const module = "github.com/irisbooks/iris"

// A function "uses the network" when its body refers to one of the standard
// library's ways out (below), or to a function of another package in this
// module that can reach one. Calls inside its own package don't count: the
// function they lead to is the one that's declared, so a feature names the
// network where it first touches another package's client.
//
// Each edition is checked as it is built: the oss edition (-tags oss)
// against declared.txt, the online edition (the default build) against
// declared.txt and declared_online.txt. The published source has neither the
// online files nor declared_online.txt, so it runs the oss check alone.
func TestEveryNetworkUseIsDeclared(t *testing.T) {
	root := moduleRoot(t)
	dir := filepath.Join(root, "internal", "netpolicy")
	oss := readDeclared(t, filepath.Join(dir, "declared.txt"))
	t.Run("oss", func(t *testing.T) {
		checkDeclared(t, root, []string{"-tags", "oss"}, oss, oss)
	})
	onlinePath := filepath.Join(dir, "declared_online.txt")
	if _, err := os.Stat(onlinePath); err != nil {
		return
	}
	online := readDeclared(t, onlinePath)
	t.Run("online", func(t *testing.T) {
		checkDeclared(t, root, nil, append(slices.Clone(oss), online...), online)
	})
}

// checkDeclared fails on a network use in the build that declared doesn't
// cover, and on a line of own (this edition's file) that no use needs.
func checkDeclared(t *testing.T, root string, buildFlags []string, declared, own declarations) {
	uses := functionUses(t, root, buildFlags)
	for name, what := range dependencyUses(t, root, buildFlags) {
		uses[name] = what
	}

	matched := map[string]bool{}
	var undeclared []string
	for _, name := range sortedKeys(uses) {
		if pattern, ok := declared.match(name); ok {
			matched[pattern] = true
			continue
		}
		undeclared = append(undeclared, fmt.Sprintf("%s (uses %s)", name, strings.Join(uses[name], ", ")))
	}
	if len(undeclared) > 0 {
		t.Errorf("iris must work fully offline, and these reach the network without being declared:\n    %s\n"+
			"If the network is the feature's purpose (sync, the cloud API, sign-in, updates), declare each in\n"+
			"iris/internal/netpolicy/declared.txt (both editions) or declared_online.txt (the online edition's)\n"+
			"with the reason. Otherwise make the feature work without it: embed what it needs instead of\n"+
			"downloading it.", strings.Join(undeclared, "\n    "))
	}
	for _, d := range own {
		if !matched[d.pattern] {
			t.Errorf("%s:%d: %s no longer reaches the network; remove the line", d.file, d.line, d.pattern)
		}
	}
}

// networkFuncs are the standard library's package-level ways out.
var networkFuncs = map[string]bool{
	"net/http.Get": true, "net/http.Head": true, "net/http.Post": true, "net/http.PostForm": true,
	"net/http.DefaultClient": true, "net/http.DefaultTransport": true,
	"net.Dial": true, "net.DialTimeout": true, "net.DialIP": true, "net.DialTCP": true, "net.DialUDP": true, "net.DialUnix": true,
	"net.DefaultResolver": true,
	"crypto/tls.Dial":     true, "crypto/tls.DialWithDialer": true,
}

// networkTypes send or resolve when used; making one is already the intent.
var networkTypes = map[string]bool{
	"net/http.Client": true, "net/http.Transport": true,
	"net.Dialer": true, "net.Resolver": true, "crypto/tls.Dialer": true,
}

// networkPackages are standard packages that exist only to reach a network
// (net itself is also a local listener, so it's covered by name above).
var networkPackages = map[string]bool{
	"net/http": true, "crypto/tls": true, "net/smtp": true, "net/rpc": true, "net/rpc/jsonrpc": true,
}

func networkObject(obj types.Object) string {
	if obj == nil || obj.Pkg() == nil {
		return ""
	}
	path := obj.Pkg().Path()
	if path == "net/smtp" || path == "net/rpc" || path == "net/rpc/jsonrpc" {
		return path + "." + obj.Name()
	}
	if f, ok := obj.(*types.Func); ok {
		if recv := f.Signature().Recv(); recv != nil {
			if name := path + "." + typeName(recv.Type()); networkTypes[name] {
				return name + "." + f.Name()
			}
			return ""
		}
	}
	if obj.Parent() != obj.Pkg().Scope() {
		return ""
	}
	name := path + "." + obj.Name()
	if _, isType := obj.(*types.TypeName); isType && networkTypes[name] {
		return name
	}
	if networkFuncs[name] || (path == "net" && strings.HasPrefix(obj.Name(), "Lookup")) {
		return name
	}
	return ""
}

// node is one function, method or package-level variable of the module.
type node struct {
	pkg     string
	stdlib  []string        // standard ways out it refers to
	callees map[string]bool // module functions it refers to
}

func functionUses(t *testing.T, root string, buildFlags []string) map[string][]string {
	cfg := &packages.Config{
		Mode:       packages.NeedName | packages.NeedFiles | packages.NeedSyntax | packages.NeedTypes | packages.NeedTypesInfo,
		Dir:        root,
		BuildFlags: buildFlags,
	}
	pkgs, err := packages.Load(cfg, "./...")
	if err != nil {
		t.Fatal(err)
	}
	if packages.PrintErrors(pkgs) > 0 {
		t.Fatal("the module doesn't load")
	}
	nodes := map[string]*node{}
	for _, pkg := range pkgs {
		for _, file := range pkg.Syntax {
			for _, decl := range file.Decls {
				switch decl := decl.(type) {
				case *ast.FuncDecl:
					if decl.Body != nil {
						fn := pkg.TypesInfo.Defs[decl.Name].(*types.Func)
						collect(nodes, pkg, funcName(fn), decl.Body)
					}
				case *ast.GenDecl:
					if decl.Tok != token.VAR {
						continue
					}
					for _, spec := range decl.Specs {
						vs := spec.(*ast.ValueSpec)
						for _, value := range vs.Values {
							collect(nodes, pkg, relPkg(pkg.PkgPath)+"."+vs.Names[0].Name, value)
						}
					}
				}
			}
		}
	}

	// reaches: the module functions that can get to a way out.
	callers := map[string][]string{}
	var queue []string
	reaches := map[string]bool{}
	for name, n := range nodes {
		for callee := range n.callees {
			callers[callee] = append(callers[callee], name)
		}
		if len(n.stdlib) > 0 {
			reaches[name] = true
			queue = append(queue, name)
		}
	}
	for len(queue) > 0 {
		name := queue[0]
		queue = queue[1:]
		for _, caller := range callers[name] {
			if !reaches[caller] {
				reaches[caller] = true
				queue = append(queue, caller)
			}
		}
	}

	uses := map[string][]string{}
	for name, n := range nodes {
		what := slices.Clone(n.stdlib)
		for callee := range n.callees {
			if reaches[callee] && nodes[callee] != nil && nodes[callee].pkg != n.pkg {
				what = append(what, callee)
			}
		}
		if len(what) > 0 {
			slices.Sort(what)
			uses[name] = slices.Compact(what)
		}
	}
	return uses
}

func collect(nodes map[string]*node, pkg *packages.Package, name string, body ast.Node) {
	n := nodes[name]
	if n == nil {
		n = &node{pkg: relPkg(pkg.PkgPath), callees: map[string]bool{}}
		nodes[name] = n
	}
	ast.Inspect(body, func(x ast.Node) bool {
		id, ok := x.(*ast.Ident)
		if !ok {
			return true
		}
		obj := pkg.TypesInfo.Uses[id]
		if way := networkObject(obj); way != "" {
			n.stdlib = append(n.stdlib, way)
		}
		if fn, ok := obj.(*types.Func); ok && inModule(fn.Pkg()) {
			n.callees[funcName(fn.Origin())] = true
		}
		return true
	})
}

// funcName is package.Function or package.Type.Method, with the package
// relative to the module. Each package is type-checked separately, so
// functions are matched by name rather than by object.
func funcName(fn *types.Func) string {
	if recv := fn.Signature().Recv(); recv != nil {
		return relPkg(fn.Pkg().Path()) + "." + typeName(recv.Type()) + "." + fn.Name()
	}
	return relPkg(fn.Pkg().Path()) + "." + fn.Name()
}

func typeName(t types.Type) string {
	if p, ok := types.Unalias(t).(*types.Pointer); ok {
		t = p.Elem()
	}
	if n, ok := types.Unalias(t).(*types.Named); ok {
		return n.Obj().Name()
	}
	return t.String()
}

func inModule(p *types.Package) bool {
	return p != nil && (p.Path() == module || strings.HasPrefix(p.Path(), module+"/"))
}

func relPkg(path string) string {
	return strings.TrimPrefix(path, module+"/")
}

// dependencyUses lists the third-party packages linked into iris that import
// a network package. The function check can't see inside them, so each must
// be declared by import path.
func dependencyUses(t *testing.T, root string, buildFlags []string) map[string][]string {
	args := append([]string{"list"}, buildFlags...)
	args = append(args, "-deps", "-f", `{{if not .Standard}}{{.ImportPath}} {{join .Imports " "}}{{end}}`, "./cmd/...")
	cmd := exec.Command("go", args...)
	cmd.Dir = root
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("go list: %v", err)
	}
	uses := map[string][]string{}
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		fields := strings.Fields(line)
		if len(fields) == 0 || strings.HasPrefix(fields[0], module) {
			continue
		}
		for _, imp := range fields[1:] {
			if imp == "net" || networkPackages[imp] {
				uses[fields[0]] = append(uses[fields[0]], imp)
			}
		}
	}
	return uses
}

type declaration struct {
	pattern string
	file    string
	line    int
}

type declarations []declaration

// match finds the declaration covering name: an exact name, or a pattern
// ending in * that covers every name with its prefix.
func (ds declarations) match(name string) (string, bool) {
	for _, d := range ds {
		if prefix, ok := strings.CutSuffix(d.pattern, "*"); ok && strings.HasPrefix(name, prefix) || d.pattern == name {
			return d.pattern, true
		}
	}
	return "", false
}

func readDeclared(t *testing.T, path string) declarations {
	file := filepath.Base(path)
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var ds declarations
	scanner := bufio.NewScanner(f)
	for line := 1; scanner.Scan(); line++ {
		text := strings.TrimSpace(scanner.Text())
		if text == "" || strings.HasPrefix(text, "#") {
			continue
		}
		fields := strings.Fields(text)
		pattern := fields[0]
		switch {
		case len(fields) == 1:
			t.Errorf("%s:%d: %s gives no reason", file, line, pattern)
		case pattern == "cmd/iris.*" || pattern == "*":
			// cmd/iris is where features are put together; each declares its own use.
			t.Errorf("%s:%d: %s would declare every feature at once; name the functions", file, line, pattern)
		}
		ds = append(ds, declaration{pattern: pattern, file: file, line: line})
	}
	if err := scanner.Err(); err != nil {
		t.Fatal(err)
	}
	return ds
}

func moduleRoot(t *testing.T) string {
	dir, err := filepath.Abs(".")
	if err != nil {
		t.Fatal(err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("no go.mod above the test")
		}
		dir = parent
	}
}

func sortedKeys(m map[string][]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}
