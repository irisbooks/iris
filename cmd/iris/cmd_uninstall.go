package main

import (
	"bufio"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/irisbooks/iris/internal/claudeskill"
	"github.com/irisbooks/iris/internal/iriscli"
	"github.com/irisbooks/iris/internal/mcpregister"
	"github.com/irisbooks/iris/internal/pricestore"
	"github.com/irisbooks/iris/internal/userconfig"
)

// The online edition's part of iris uninstall: the sign-in, the session it
// revokes and iris view's files (cmd_uninstall_online.go). gatherOnlineUninstall
// adds to the plan; executeOnlineUninstall runs before the files are removed
// and reports whether everything it tried went.
var (
	gatherOnlineUninstall  func(p *uninstallPlan, addFile func(path string))
	executeOnlineUninstall func(p uninstallPlan, out, errOut io.Writer) bool
)

// osExecutable is stubbed in tests — the real value would point at the
// `go test` binary, which uninstall would then try to delete.
var osExecutable = os.Executable

// uninstallRemovesHelp is what `iris uninstall --help` says it removes. The
// online edition sets its own, which adds the sign-in and iris view.
var uninstallRemovesHelp = "Removes iris from this machine: the iris binaries where iris installs them\n" +
	"and the one you run (another iris on PATH is named, not deleted), the price\n" +
	"log and settings under ~/.config/irisbooks, the Claude Code skill,\n" +
	"machine-level MCP registrations (Claude Desktop, Codex CLI) and the PATH\n" +
	"entry from `iris onboard --install-path`."

// `iris uninstall` removes iris itself from this machine: the iris binaries
// in the places iris installs to plus the one running, the sign-in + config files under ~/.config/irisbooks
// (the CLI session is revoked server-side first, while a token still
// exists to revoke with), the Claude Code skill, the machine-level MCP
// registrations (Claude Desktop, Codex CLI), and the PATH wiring written
// by `iris onboard --install-path` / install.ps1.
//
// It always prints the exact set of deletions it resolved on this host and
// asks for confirmation before removing anything (--yes skips the prompt,
// --dry-run stops after the plan).
//
// Books are never touched — they are the user's files, not ours. Per-book
// agent wiring (<book>/.mcp.json and friends) is also left alone: `iris
// offboard` owns that, and it needs the binary, so it has to run first.
//
//	iris uninstall [--yes] [--dry-run]
func cmdUninstall(args []string) int {
	const cmd = "iris uninstall"
	fs := flag.NewFlagSet(cmd, flag.ContinueOnError)
	yes := fs.Bool("yes", false, "Skip the confirmation prompt.")
	dryRun := fs.Bool("dry-run", false, "Print what would be removed without removing anything.")
	fs.Usage = func() {
		fmt.Fprintf(fs.Output(), "Usage: %s [--yes] [--dry-run]\n", cmd)
		fmt.Fprintln(fs.Output(), "")
		fmt.Fprintln(fs.Output(), uninstallRemovesHelp)
		fmt.Fprintln(fs.Output(), "")
		fmt.Fprintln(fs.Output(), "Prints exactly what will be deleted and asks before removing anything.")
		fmt.Fprintln(fs.Output(), "Your books are never touched, nor is a folder's own .irisbooks/. Per-book")
		fmt.Fprintln(fs.Output(), "agent wiring (<book>/.mcp.json and friends) is left in place — run")
		fmt.Fprintln(fs.Output(), "`iris offboard --book-path PATH` first to remove it while iris is still installed.")
	}
	if err := parseFlags(fs, args); err != nil {
		return flagExitCode(err)
	}
	if fs.NArg() > 0 {
		fs.Usage()
		return 2
	}

	out := os.Stdout
	p := gatherUninstallPlan(os.Stderr)
	if p.empty() {
		fmt.Fprintln(out, "Nothing to uninstall — no iris binaries, configuration, or integrations found on this machine.")
		printOtherCopies(out, p.others)
		return 0
	}
	printUninstallPlan(out, p)

	if *dryRun {
		fmt.Fprintln(out, "")
		fmt.Fprintln(out, "Dry run: nothing was removed.")
		return 0
	}
	if !*yes {
		fmt.Fprint(out, "\nProceed? [y/N] ")
		// EOF (piped stdin without --yes) reads as "no": deleting
		// credentials and binaries needs an explicit yes.
		line, _ := bufio.NewReader(os.Stdin).ReadString('\n')
		switch strings.ToLower(strings.TrimSpace(line)) {
		case "y", "yes":
		default:
			fmt.Fprintln(out, "Aborted — nothing was removed.")
			return 1
		}
	}
	fmt.Fprintln(out, "")
	return executeUninstall(p, out, os.Stderr)
}

// uninstallPlan is everything gather resolved on this host. Only entries
// that actually exist are listed, so the plan the user confirms is exactly
// the set of deletions that will run.
type uninstallPlan struct {
	binaries   []string // existing binary files; the running executable is last
	others     []string // an iris on PATH that iris did not install: named, never deleted
	selfPath   string   // resolved running executable ("" when unresolvable)
	cliBinary  string   // resolved user-scope install binary ("" when absent); iriscli.Uninstall owns its deletion
	userFiles  []string // credential/config/price files that exist
	priceDir   string
	userDir    string         // their parent dir (removed once empty)
	tokenPath  string         // the credential file among userFiles ("" when absent)
	hasSession bool           // a CLI session credential exists → revoke server-side first
	skillPath  string         // installed Claude Code skill ("" when absent)
	claudeCfg  string         // Claude Desktop config holding an irisbooks entry ("" when none)
	codex      bool           // Codex CLI currently has an irisbooks registration
	cli        iriscli.Status // user-scope install state (binary + PATH wiring)
	launchers  []string       // `iris view` launchers that still exist
	viewWindow string         // the `iris view` window's browser profile
	viewDir    string         // `iris view` state folder (removed once empty)
}

func (p uninstallPlan) empty() bool {
	return len(p.binaries) == 0 && len(p.userFiles) == 0 && p.skillPath == "" &&
		p.claudeCfg == "" && !p.codex && !p.cli.OnPath && len(p.launchers) == 0 && p.viewWindow == ""
}

// gatherUninstallPlan probes every location install scripts and onboard can
// have written to. Probe failures (unreadable configs, no home dir) are
// warnings, not fatal — whatever else was found can still be removed.
func gatherUninstallPlan(warn io.Writer) uninstallPlan {
	var p uninstallPlan

	if self, err := osExecutable(); err == nil {
		if r, rerr := filepath.EvalSymlinks(self); rerr == nil {
			self = r
		}
		p.selfPath = filepath.Clean(self)
	}

	// Binaries, deduped via symlink-resolved paths so one file reached
	// through two names (`iris` on PATH == ~/.local/bin/iris) lists once.
	seen := map[string]bool{}
	addBinary := func(path string) {
		if path == "" {
			return
		}
		if r, err := filepath.EvalSymlinks(path); err == nil {
			path = r
		}
		path = filepath.Clean(path)
		if seen[path] {
			return
		}
		info, err := os.Stat(path)
		if err != nil || info.IsDir() {
			return
		}
		seen[path] = true
		p.binaries = append(p.binaries, path)
	}

	if cli, err := iriscli.CurrentStatus(iriscli.Bundle{}); err != nil {
		fmt.Fprintf(warn, "  (installed binary not checked: %v)\n", err)
	} else {
		p.cli = cli
		if cli.Installed {
			before := len(p.binaries)
			addBinary(cli.BinaryPath)
			if len(p.binaries) > before {
				p.cliBinary = p.binaries[len(p.binaries)-1]
			}
		}
	}
	if dir := os.Getenv("IRIS_INSTALL_DIR"); dir != "" { // install.sh's target override
		addBinary(filepath.Join(dir, irisBinaryName()))
	}
	if home, err := os.UserHomeDir(); err == nil && runtime.GOOS != "windows" {
		addBinary(filepath.Join(home, ".local", "bin", "iris")) // install.sh default
	}
	addBinary(p.selfPath)
	// The iris a shell runs may be one a package manager or the user put
	// there. Uninstall deletes only what iris installed (and the copy
	// running), so another copy is named for the user to remove, not deleted.
	if onPath, err := exec.LookPath("iris"); err == nil {
		if r, err := filepath.EvalSymlinks(onPath); err == nil {
			onPath = r
		}
		if onPath = filepath.Clean(onPath); !seen[onPath] {
			p.others = append(p.others, onPath)
		}
	}

	// The running executable must go last — everything else is deleted
	// while a binary still exists to do the deleting.
	for i, b := range p.binaries {
		if b == p.selfPath && i != len(p.binaries)-1 {
			p.binaries = append(append(p.binaries[:i:i], p.binaries[i+1:]...), b)
			break
		}
	}

	// The per-user files: the price log and settings, and in the online
	// edition the sign-in, its endpoint config and iris view's records and
	// windows. Only these known files are removed (never a blind RemoveAll)
	// so an IRISBOOKS_TOKEN_FILE pointing into a shared dir can't take
	// neighbours with it.
	if dir, err := userconfig.Dir(); err == nil {
		p.userDir = dir
		addFile := func(path string) {
			if info, err := os.Stat(path); err == nil && !info.IsDir() {
				p.userFiles = append(p.userFiles, path)
			}
		}
		if gatherOnlineUninstall != nil {
			gatherOnlineUninstall(&p, addFile)
		}
		if st, err := pricestore.Open(); err == nil {
			files, err := st.Files()
			if err == nil {
				for _, path := range files {
					addFile(path)
				}
				p.priceDir = st.Path()
			}
		}
		if settings, err := userSettingsPath(); err == nil {
			addFile(settings)
		}
	}

	if st, err := claudeskill.CurrentStatus(); err != nil {
		fmt.Fprintf(warn, "  (skill not checked: %v)\n", err)
	} else if st.Installed {
		p.skillPath = st.SkillPath
	}

	if cfgPath, err := mcpregister.ClaudeDesktopConfigPath(); err == nil {
		if ok, err := mcpregister.Registered(cfgPath, "mcpServers", mcpregister.ServerName); err != nil {
			fmt.Fprintf(warn, "  (Claude Desktop config not checked: %v)\n", err)
		} else if ok {
			p.claudeCfg = cfgPath
		}
	}
	if registered, err := mcpregister.CodexRegistered(); err != nil {
		fmt.Fprintf(warn, "  (Codex not checked: %v)\n", err)
	} else {
		p.codex = registered
	}
	return p
}

func printUninstallPlan(out io.Writer, p uninstallPlan) {
	fmt.Fprintln(out, "iris uninstall — the following will be removed from this machine:")
	if len(p.binaries) > 0 {
		fmt.Fprintln(out, "")
		fmt.Fprintln(out, "  Binaries:")
		for _, b := range p.binaries {
			if b == p.selfPath {
				fmt.Fprintf(out, "    %s   (currently running — deleted last)\n", b)
			} else {
				fmt.Fprintf(out, "    %s\n", b)
			}
		}
	}
	if len(p.userFiles) > 0 {
		fmt.Fprintln(out, "")
		fmt.Fprintf(out, "  Sign-in + local data (%s):\n", p.userDir)
		for _, f := range p.userFiles {
			if f == p.tokenPath && p.hasSession {
				fmt.Fprintf(out, "    %s   (CLI session — revoked server-side first)\n", f)
			} else {
				fmt.Fprintf(out, "    %s\n", f)
			}
		}
	}
	if p.viewWindow != "" {
		fmt.Fprintln(out, "")
		fmt.Fprintln(out, "  iris view window:")
		fmt.Fprintf(out, "    %s\n", p.viewWindow)
	}
	if len(p.launchers) > 0 {
		fmt.Fprintln(out, "")
		fmt.Fprintln(out, "  Launchers:")
		for _, path := range p.launchers {
			fmt.Fprintf(out, "    %s\n", path)
		}
	}
	if p.skillPath != "" || p.claudeCfg != "" || p.codex || p.cli.OnPath {
		fmt.Fprintln(out, "")
		fmt.Fprintln(out, "  Agent integrations (machine-level):")
		if p.skillPath != "" {
			fmt.Fprintf(out, "    Claude Code skill %s\n", p.skillPath)
		}
		if p.claudeCfg != "" {
			fmt.Fprintf(out, "    %q MCP entry in %s\n", mcpregister.ServerName, p.claudeCfg)
		}
		if p.codex {
			fmt.Fprintln(out, "    Codex CLI MCP registration (via `codex mcp remove`)")
		}
		if p.cli.OnPath {
			fmt.Fprintf(out, "    PATH entry for %s\n", filepath.Dir(p.cli.BinaryPath))
		}
	}
	printOtherCopies(out, p.others)
	fmt.Fprintln(out, "")
	fmt.Fprintln(out, "Never touched: your books. Per-book agent wiring (<book>/.mcp.json and")
	fmt.Fprintln(out, "friends) is also left in place — run `iris offboard --book-path PATH` first to")
	fmt.Fprintln(out, "remove it while iris is still installed.")
}

// executeUninstall runs the confirmed plan. Individual failures are
// reported and the rest still runs — a half-blocked uninstall should
// remove everything it can, then say what remains.
func executeUninstall(p uninstallPlan, out, errOut io.Writer) int {
	failed := false

	// The online edition first: revoking the session needs the token that is
	// about to be deleted, and a running iris view is stopped before its
	// files go.
	if executeOnlineUninstall != nil && !executeOnlineUninstall(p, out, errOut) {
		failed = true
	}
	for _, f := range p.userFiles {
		if err := os.Remove(f); err != nil && !os.IsNotExist(err) {
			fmt.Fprintf(errOut, "  (%s not removed: %v)\n", f, err)
			failed = true
			continue
		}
		fmt.Fprintf(out, "✓ removed %s\n", f)
	}
	if p.priceDir != "" {
		_ = os.Remove(p.priceDir)
	}
	if p.viewDir != "" {
		_ = os.Remove(p.viewDir)
	}
	if p.userDir != "" {
		// rmdir-best-effort: only succeeds once nothing else lives there.
		_ = os.Remove(p.userDir)
	}

	if p.skillPath != "" {
		if err := claudeskill.Uninstall(); err != nil {
			fmt.Fprintf(errOut, "  (skill not removed: %v)\n", err)
			failed = true
		} else {
			fmt.Fprintf(out, "✓ removed Claude Code skill %s\n", p.skillPath)
		}
	}
	if p.claudeCfg != "" {
		if _, err := mcpregister.RemoveFromFile(p.claudeCfg, "mcpServers", mcpregister.ServerName); err != nil {
			fmt.Fprintf(errOut, "  (Claude Desktop config not updated: %v)\n", err)
			failed = true
		} else {
			fmt.Fprintf(out, "✓ removed MCP entry from %s\n", p.claudeCfg)
		}
	}
	if p.codex {
		if _, err := mcpregister.UnregisterCodex(); err != nil {
			fmt.Fprintf(errOut, "  (Codex not updated: %v)\n", err)
			failed = true
		} else {
			fmt.Fprintln(out, "✓ removed MCP server from the Codex CLI")
		}
	}

	// The user-scope install: its binary + the PATH wiring, both owned by
	// iriscli.Uninstall.
	if p.cli.Installed || p.cli.OnPath {
		err := iriscli.Uninstall()
		switch {
		case err == nil:
			if p.cliBinary != "" {
				fmt.Fprintf(out, "✓ removed %s\n", p.cliBinary)
			}
			if p.cli.OnPath {
				fmt.Fprintf(out, "✓ reverted the PATH entry for %s\n", filepath.Dir(p.cli.BinaryPath))
			}
		case runtime.GOOS == "windows" && p.cliBinary == p.selfPath:
			// Windows locks the running executable; the PATH entry is
			// still reverted before the error. Hand the last file to the
			// user.
			printWindowsSelfDelete(out, p.cliBinary)
		default:
			fmt.Fprintf(errOut, "  (installed binary/PATH not fully removed: %v)\n", err)
			failed = true
		}
	}

	// Remaining binaries, the running executable last (unlinking a live
	// binary is fine on unix — the inode outlives the process).
	for _, b := range p.binaries {
		if b == p.cliBinary {
			continue // handled just above
		}
		if b == p.selfPath && runtime.GOOS == "windows" {
			printWindowsSelfDelete(out, b)
			continue
		}
		if err := os.Remove(b); err != nil {
			if os.IsNotExist(err) {
				continue
			}
			fmt.Fprintf(errOut, "  (%s not removed: %v)\n", b, err)
			failed = true
			continue
		}
		fmt.Fprintf(out, "✓ removed %s\n", b)
	}

	fmt.Fprintln(out, "")
	if failed {
		fmt.Fprintln(out, "Uninstall finished with warnings — see above for what remains.")
		return 1
	}
	fmt.Fprintln(out, "iris is uninstalled. Your books were not touched.")
	printOtherCopies(out, p.others)
	return 0
}

// printOtherCopies names the iris binaries uninstall leaves in place because
// iris did not install them.
func printOtherCopies(out io.Writer, others []string) {
	if len(others) == 0 {
		return
	}
	fmt.Fprintln(out, "")
	fmt.Fprintln(out, "  Left in place — iris did not install it; remove it yourself if you no longer want it:")
	for _, path := range others {
		fmt.Fprintf(out, "    %s\n", path)
	}
}

func printWindowsSelfDelete(out io.Writer, path string) {
	fmt.Fprintf(out, "! %s is the running binary — Windows keeps it locked. Finish with:\n", path)
	fmt.Fprintf(out, "    Remove-Item '%s'\n", path)
}

// irisBinaryName is the filename the install scripts drop.
func irisBinaryName() string {
	if runtime.GOOS == "windows" {
		return "iris.exe"
	}
	return "iris"
}
