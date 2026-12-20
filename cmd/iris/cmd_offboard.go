package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/internal/claudeskill"
	"github.com/irisbooks/iris/internal/iriscli"
)

// `iris offboard` is the inverse of `iris onboard`: it removes the Claude Code
// skill, any `irisbooks` MCP registration for the book (removeMCPRegistrations)
// and, opt-in, the `--install-path` binary + PATH entry. Idempotent: removing
// an absent entry is a no-op, so it doubles as "clean before reinstall".
//
// It never touches the book's own data or the cloud credential
// (`iris api logout` is separate).
//
//	iris offboard [--book-path PATH] [--keep-skill] [--remove-path] [--dry-run]
func cmdOffboard(args []string) int {
	const cmd = "iris offboard"
	fs := flag.NewFlagSet(cmd, flag.ContinueOnError)
	bookFlag := fs.String("book-path", "", "Book directory to unwire (default: walk up from cwd).")
	keepSkill := fs.Bool("keep-skill", false, "Keep the Claude Code skill (~/.claude/skills/iris/).")
	removePath := fs.Bool("remove-path", false, "Also remove the iris binary installed by iris onboard --install-path and revert its PATH entry.")
	dryRun := fs.Bool("dry-run", false, "Print what would happen without removing anything.")
	fs.Usage = func() {
		fmt.Fprintf(fs.Output(), "Usage: %s [--book-path PATH] [--keep-skill] [--remove-path] [--dry-run]\n", cmd)
		fmt.Fprintln(fs.Output(), "")
		fmt.Fprintln(fs.Output(), "Removes the Claude Code skill and any `irisbooks` MCP server registered")
		fmt.Fprintln(fs.Output(), "for the book in an AI client. Does not touch the book's data or your sign-in.")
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
		fmt.Fprintf(os.Stderr, "%s: %s is not an IrisBooks book\n", cmd, bookPath)
		return 1
	}
	bookAbs, err := filepath.Abs(bookPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "%s: resolve book path: %v\n", cmd, err)
		return 1
	}

	out := os.Stdout
	fmt.Fprintf(out, "Offboarding book: %s\n\n", bookAbs)
	if *dryRun {
		fmt.Fprintln(out, "(dry run — nothing will be removed)")
	}
	removed := removeMCPRegistrations(bookAbs, *dryRun, out, os.Stderr)

	// The Claude Code skill is machine-scoped, not book-scoped: --keep-skill
	// exists for the "offboarding one book of several" case.
	if !*keepSkill {
		st, err := claudeskill.CurrentStatus()
		switch {
		case err != nil:
			fmt.Fprintf(os.Stderr, "  (skill not checked: %v)\n", err)
		case !st.Installed:
			// nothing to remove
		case *dryRun:
			fmt.Fprintf(out, "would remove the Claude Code skill at %s\n", st.SkillPath)
			removed++
		default:
			if err := claudeskill.Uninstall(); err != nil {
				fmt.Fprintf(os.Stderr, "  (skill not removed: %v)\n", err)
			} else {
				fmt.Fprintf(out, "✓ removed Claude Code skill %s\n", st.SkillPath)
				removed++
			}
		}
	}

	// The user-scope binary copy + PATH entry from `onboard --install-path`.
	// Opt-in because it may be the very binary running this command (fine on
	// unix; on Windows the locked file makes Uninstall error, surfaced as a
	// warning).
	if *removePath {
		st, err := iriscli.CurrentStatus(iriscli.Bundle{})
		switch {
		case err != nil:
			fmt.Fprintf(os.Stderr, "  (installed binary not checked: %v)\n", err)
		case !st.Installed && !st.OnPath:
			// nothing to remove
		case *dryRun:
			fmt.Fprintf(out, "would remove installed binary %s and revert its PATH entry\n", st.BinaryPath)
			removed++
		default:
			if err := iriscli.Uninstall(); err != nil {
				fmt.Fprintf(os.Stderr, "  (install not removed: %v)\n", err)
			} else {
				fmt.Fprintf(out, "✓ removed installed binary %s (PATH entry reverted)\n", st.BinaryPath)
				removed++
			}
		}
	}

	fmt.Fprintln(out, "")
	switch {
	case removed == 0:
		fmt.Fprintln(out, "Nothing to offboard — no integrations found.")
	case *dryRun:
		fmt.Fprintf(out, "Dry run: %d integration(s) would be removed.\n", removed)
	default:
		fmt.Fprintln(out, "Done. Restart your agent if it was running so it drops the removed MCP server.")
	}
	return 0
}
