package netpolicy

import (
	"bufio"
	"fmt"
	"go/ast"
	"go/constant"
	"go/types"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/tools/go/packages"
)

// command is one entry of the iris binary's command tree.
type command struct {
	name string
	path string   // the words typed to run it: "iris overlay fetch"
	run  ast.Expr // nil when this edition doesn't have the command
	fn   string   // or the module function it runs: main, for iris itself
	subs []*command
}

// checkCommands fails on a command that can reach a way out and that listed
// doesn't name, and on a line of own (this edition's file) that names no
// such command. A command is its run function and everything it calls,
// in every package and through every hook; a parent that only routes
// reaches nothing through its subcommands table, so each subcommand is
// checked on its own.
func checkCommands(t *testing.T, g *graph, listed, own []listedCommand) {
	pkg := packageOf(t, g, module+"/cmd/iris")
	root := commandTree(t, pkg)
	reaching := map[string][]string{}
	var walk func(c *command)
	walk = func(c *command) {
		if c.run != nil || c.fn != "" {
			n := &node{callees: map[string]bool{}}
			if c.run != nil {
				n.refer(pkg, c.run)
			} else {
				n.callees[c.fn] = true
			}
			if route := g.route(n); route != nil {
				reaching[c.path] = route
			}
		}
		for _, sub := range c.subs {
			walk(sub)
		}
	}
	walk(root)

	isListed := map[string]bool{}
	for _, c := range listed {
		isListed[c.path] = true
	}
	var unlisted []string
	for _, path := range sortedKeys(reaching) {
		if !isListed[path] {
			unlisted = append(unlisted, fmt.Sprintf("%s (%s)", path, strings.Join(reaching[path], " → ")))
		}
	}
	if len(unlisted) > 0 {
		t.Errorf("these commands can reach the network, and commands.txt doesn't list them:\n    %s\n"+
			"A command that works offline must not call a declared function: give it an offline path\n"+
			"instead. If the network is the command's purpose, list it in iris/internal/netpolicy/commands.txt\n"+
			"(both editions) or commands_online.txt (the online edition's).", strings.Join(unlisted, "\n    "))
	}
	for _, c := range own {
		if reaching[c.path] == nil {
			t.Errorf("%s:%d: %s no longer reaches the network; remove the line", c.file, c.line, c.path)
		}
	}
}

func packageOf(t *testing.T, g *graph, path string) *packages.Package {
	for _, pkg := range g.pkgs {
		if pkg.PkgPath == path {
			return pkg
		}
	}
	t.Fatalf("no package %s", path)
	return nil
}

// commandTree reads cmd/iris's commands from its source, as main builds
// them: the commands table, each entry's subcommands table, and the online
// edition's registerOnline calls. A cmd literal it can't place, or a table
// it can't follow, fails the test rather than going unchecked.
func commandTree(t *testing.T, pkg *packages.Package) *command {
	info := pkg.TypesInfo
	scope := pkg.Types.Scope()
	cmdType := scope.Lookup("cmd").Type()
	register := scope.Lookup("registerOnline")
	fields := cmdType.Underlying().(*types.Struct)

	values := map[types.Object]ast.Expr{}
	literals := map[*ast.CompositeLit]bool{}
	var registrations []*ast.CallExpr
	for _, file := range pkg.Syntax {
		ast.Inspect(file, func(x ast.Node) bool {
			switch x := x.(type) {
			case *ast.ValueSpec:
				for i, name := range x.Names {
					if i < len(x.Values) {
						values[info.Defs[name]] = x.Values[i]
					}
				}
			case *ast.CompositeLit:
				if tv, ok := info.Types[x]; ok && types.Identical(tv.Type, cmdType) {
					literals[x] = true
				}
			case *ast.CallExpr:
				if id, ok := ast.Unparen(x.Fun).(*ast.Ident); ok && register != nil && info.Uses[id] == register {
					registrations = append(registrations, x)
				}
			}
			return true
		})
	}
	at := func(x ast.Node) string { return pkg.Fset.Position(x.Pos()).String() }
	str := func(x ast.Expr) string {
		if tv := info.Types[x]; tv.Value != nil && tv.Value.Kind() == constant.String {
			return constant.StringVal(tv.Value)
		}
		t.Fatalf("%s: the test can't read this command name; write it as a constant", at(x))
		return ""
	}
	isNil := func(x ast.Expr) bool { return x == nil || info.Types[x].IsNil() }

	placed := map[*ast.CompositeLit]bool{}
	var table func(parent string, x ast.Expr) []*command
	entry := func(parent string, lit *ast.CompositeLit) *command {
		placed[lit] = true
		c := &command{}
		var subs ast.Expr
		for i, elt := range lit.Elts {
			field, value := "", elt
			if kv, ok := elt.(*ast.KeyValueExpr); ok {
				field, value = kv.Key.(*ast.Ident).Name, kv.Value
			} else {
				field = fields.Field(i).Name()
			}
			switch field {
			case "name":
				c.name = str(value)
				c.path = parent + " " + c.name
			case "run":
				if !isNil(value) {
					c.run = value
				}
			case "subcommands":
				subs = value
			}
		}
		c.subs = table(c.path, subs)
		return c
	}
	table = func(parent string, x ast.Expr) []*command {
		if isNil(x) {
			return nil
		}
		if id, ok := ast.Unparen(x).(*ast.Ident); ok {
			value, ok := values[info.Uses[id]]
			if !ok {
				t.Fatalf("%s: the test can't follow %s to its commands; give it a []cmd value", at(x), id.Name)
			}
			x = value
		}
		lit, ok := ast.Unparen(x).(*ast.CompositeLit)
		if !ok {
			t.Fatalf("%s: the test can't read this command table; write it as a []cmd literal", at(x))
		}
		var cmds []*command
		for _, elt := range lit.Elts {
			sub, ok := elt.(*ast.CompositeLit)
			if !ok {
				t.Fatalf("%s: the test can't read this command; write it as a cmd literal", at(elt))
			}
			cmds = append(cmds, entry(parent, sub))
		}
		return cmds
	}

	root := &command{path: "iris", fn: "cmd/iris.main", subs: table("iris", values[scope.Lookup("commands")])}
	for _, call := range registrations {
		path := str(call.Args[0])
		c := root
		for _, name := range strings.Fields(path) {
			var next *command
			for _, sub := range c.subs {
				if sub.name == name {
					next = sub
				}
			}
			if next == nil {
				t.Fatalf("%s: registerOnline names %q, which the commands table doesn't have", at(call), path)
			}
			c = next
		}
		if !isNil(call.Args[1]) {
			c.run = call.Args[1]
		}
		if !isNil(call.Args[2]) {
			c.subs = table(c.path, call.Args[2])
		}
	}
	for lit := range literals {
		if !placed[lit] {
			t.Errorf("%s: a cmd outside the command tree; the test reads commands, each table's subcommands and registerOnline", at(lit))
		}
	}
	return root
}

// listedCommand is a line of commands.txt or commands_online.txt.
type listedCommand struct {
	path string
	file string
	line int
}

func readCommands(t *testing.T, path string) []listedCommand {
	file := filepath.Base(path)
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var cmds []listedCommand
	scanner := bufio.NewScanner(f)
	for line := 1; scanner.Scan(); line++ {
		text := strings.TrimSpace(scanner.Text())
		if text == "" || strings.HasPrefix(text, "#") {
			continue
		}
		if text != "iris" && !strings.HasPrefix(text, "iris ") {
			t.Errorf("%s:%d: %s isn't a command; write the words typed to run it, from iris", file, line, text)
		}
		cmds = append(cmds, listedCommand{path: strings.Join(strings.Fields(text), " "), file: file, line: line})
	}
	if err := scanner.Err(); err != nil {
		t.Fatal(err)
	}
	return cmds
}
