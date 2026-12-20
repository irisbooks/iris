package main

import (
	"fmt"
	"io"
	"os"
	"strings"
)

// cmd is one command in the command tree: a top-level command in
// `commands`, or a subcommand in its parent's subcommands table.
type cmd struct {
	name    string
	summary string
	// run is nil for a command only the online edition has, in the oss
	// edition: help leaves it out and running it names the edition that has
	// it. Online files set it from init (registerOnline).
	run func(args []string) int
	// group selects the purpose section in `iris --help`; top level only.
	group string
	// subcommands is the only list of this command's subcommands: run
	// dispatches through it, and `--help --full` and the typo hints walk
	// it. A parent's help page names each one (cmd_help_test.go checks).
	subcommands []cmd
}

// dispatch runs the subcommand args[0] names from subs: the whole job of a
// parent that only routes. -h and --help print usage to stdout. A near miss
// gets one line naming the subcommand it most likely meant; no subcommand or
// an unrecognisable one prints usage to stderr. Both exit 2.
func dispatch(parent string, subs []cmd, args []string, usage func(io.Writer)) int {
	if len(args) == 0 {
		usage(os.Stderr)
		return 2
	}
	if isHelpArg(args[0]) {
		usage(os.Stdout)
		return 0
	}
	if sub := findSubcommand(subs, args[0]); sub != nil {
		return sub.run(args[1:])
	}
	if isOnlineOnly(subs, args[0]) {
		return onlineOnly(strings.TrimPrefix(parent, "iris ") + " " + args[0])
	}
	if best := nearestName(args[0], subcommandNames(subs)); best != "" {
		fmt.Fprintf(os.Stderr, "%s: unknown subcommand %q. Did you mean `%s %s`?\n", parent, args[0], parent, best)
		return 2
	}
	fmt.Fprintf(os.Stderr, "%s: unknown subcommand %q\n\n", parent, args[0])
	usage(os.Stderr)
	return 2
}

// findSubcommand returns the subcommand called name, or nil, also for one
// this edition doesn't have. Parents whose subcommand is optional use it
// before running their own default form.
func findSubcommand(subs []cmd, name string) *cmd {
	for i := range subs {
		if subs[i].name == name && subs[i].run != nil {
			return &subs[i]
		}
	}
	return nil
}

// isOnlineOnly reports that subs lists name but this edition doesn't have
// it: the oss edition, for a command of the online one.
func isOnlineOnly(subs []cmd, name string) bool {
	for _, sub := range subs {
		if sub.name == name && sub.run == nil {
			return true
		}
	}
	return false
}

func isHelpArg(arg string) bool { return arg == "-h" || arg == "--help" }

// subcommandNames are the names of the subcommands this edition has.
func subcommandNames(subs []cmd) []string {
	names := make([]string, 0, len(subs))
	for _, sub := range subs {
		if sub.run != nil {
			names = append(names, sub.name)
		}
	}
	return names
}
