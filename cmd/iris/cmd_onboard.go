package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/internal/claudeskill"
	"github.com/irisbooks/iris/internal/iriscli"
)

// `iris onboard` is the one-shot setup that the no-terminal installer, the
// brew/winget/scoop wrappers, and the agent-led `curl … | sh; iris onboard`
// flow all converge on. It readies this machine's assistant for a book:
//
//   - adds the guide files an older book lacks;
//   - writes the Claude Code skill (~/.claude/skills/iris/);
//   - optionally installs iris on the user PATH so `iris` is typeable later;
//   - removes any `irisbooks` MCP server registered for the book, since
//     assistants run iris as a command (see removeMCPRegistrations).
//
// Every per-OS detail lives in internal/iriscli and internal/claudeskill
// (registry PATH on Windows, rc-files on unix). Cloud commands still need a
// credential (`iris api login`), which onboard does not touch. The inverse
// is `iris offboard` (cmd_offboard.go).
//
//	iris onboard [--book-path PATH] [--install-path] [--no-skill] [--dry-run]
func cmdOnboard(args []string) int {
	const cmd = "iris onboard"
	fs := flag.NewFlagSet(cmd, flag.ContinueOnError)
	bookFlag := fs.String("book-path", "", "Book directory to set up (default: walk up from cwd).")
	installPath := fs.Bool("install-path", false, "Copy iris to a user-scope dir and add it to PATH (for when iris was run from a download dir).")
	noSkill := fs.Bool("no-skill", false, "Skip writing the Claude Code skill.")
	dryRun := fs.Bool("dry-run", false, "Print what would happen without writing anything.")
	fs.Usage = func() {
		fmt.Fprintf(fs.Output(), "Usage: %s [--book-path PATH] [--install-path] [--no-skill] [--dry-run]\n", cmd)
		fmt.Fprintln(fs.Output(), "")
		fmt.Fprintln(fs.Output(), "Readies this machine's AI assistant for a book: adds the guide files an")
		fmt.Fprintln(fs.Output(), "older book lacks, writes the Claude Code skill, and (optionally) puts iris")
		fmt.Fprintln(fs.Output(), "on PATH. Assistants run iris as a command, so an `irisbooks` MCP server")
		fmt.Fprintln(fs.Output(), "registered for the book in an AI client is removed.")
		fmt.Fprintln(fs.Output(), "")
		fmt.Fprintln(fs.Output(), "`iris offboard` is the inverse.")
	}
	if err := parseFlags(fs, args); err != nil {
		return flagExitCode(err)
	}
	if fs.NArg() > 0 {
		fs.Usage()
		return 2
	}

	bookPath, code := resolveBookPath(cmd, *bookFlag, os.Stderr)
	if code != 0 {
		return code
	}
	if !book.IsBook(bookPath) {
		fmt.Fprintf(os.Stderr, "%s: %s is not an IrisBooks book — run `iris init` first\n", cmd, bookPath)
		return 1
	}
	bookAbs, err := filepath.Abs(bookPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "%s: resolve book path: %v\n", cmd, err)
		return 1
	}

	out := os.Stdout
	fmt.Fprintf(out, "Onboarding book: %s\n\n", bookAbs)
	if *dryRun {
		fmt.Fprintln(out, "(dry run — nothing will be written)")
	}

	if !*dryRun {
		cfg, _, err := book.LoadConfigForCommand(bookAbs)
		if err != nil {
			fmt.Fprintf(os.Stderr, "%s: load book: %v\n", cmd, err)
			return 1
		}
		if _, err := book.InstallGuides(bookAbs, cfg.Language); err != nil {
			fmt.Fprintf(os.Stderr, "%s: install book guides: %v\n", cmd, err)
			return 1
		}
	}

	if *installPath {
		if code := installOnPath(cmd, *dryRun, out); code != 0 {
			return code
		}
	}

	removed := removeMCPRegistrations(bookAbs, *dryRun, out, os.Stderr)

	if !*noSkill {
		if *dryRun {
			fmt.Fprintln(out, "would write the Claude Code skill to ~/.claude/skills/iris/")
		} else if st, err := claudeskill.Install(); err != nil {
			fmt.Fprintf(os.Stderr, "  (skill not written: %v)\n", err)
		} else {
			fmt.Fprintf(out, "✓ wrote Claude Code skill to %s\n", st.SkillPath)
		}
	}

	printOnboardNextSteps(out, removed > 0 && !*dryRun)
	return 0
}

// installOnPath copies the running binary into a user-scope dir and adds that
// dir to PATH, for the "agent downloaded iris to a temp dir" case.
func installOnPath(cmd string, dryRun bool, out io.Writer) int {
	if dryRun {
		fmt.Fprintln(out, "would install iris to a user-scope dir and add it to PATH")
		return 0
	}
	self, err := os.Executable()
	if err != nil {
		fmt.Fprintf(os.Stderr, "%s: locate running binary: %v\n", cmd, err)
		return 1
	}
	data, err := os.ReadFile(self)
	if err != nil {
		fmt.Fprintf(os.Stderr, "%s: read running binary: %v\n", cmd, err)
		return 1
	}
	st, err := iriscli.Install(iriscli.Bundle{Bytes: data, Label: version})
	if err != nil {
		fmt.Fprintf(os.Stderr, "%s: install to PATH: %v\n", cmd, err)
		return 1
	}
	fmt.Fprintf(out, "✓ installed iris to %s (added its dir to PATH)\n", st.BinaryPath)
	return 0
}

// The online edition's next steps after onboarding: the cloud, the
// connector and iris view (cmd_onboard_online.go).
var onboardCloudSteps, onboardViewStep func(out io.Writer)

func printOnboardNextSteps(out io.Writer, removedMCP bool) {
	fmt.Fprintln(out, "")
	fmt.Fprintln(out, "Done. Next steps:")
	fmt.Fprintln(out, "  • Open your assistant (Claude Code, Codex, Cursor, Gemini CLI, …) in this")
	fmt.Fprintln(out, "    book and ask it to get started — it runs iris commands here.")
	if onboardCloudSteps != nil {
		onboardCloudSteps(out)
	}
	if removedMCP {
		fmt.Fprintln(out, "  • Restart your assistant if it was running so it drops the removed MCP server.")
	}
	if onboardViewStep != nil {
		onboardViewStep(out)
	}
}
