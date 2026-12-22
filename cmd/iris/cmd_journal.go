package main

import (
	"fmt"
	"io"
)

func cmdJournal(e *env, args []string) int {
	return dispatch(e, "iris journal", journalSubcommands, args, printJournalUsage)
}

var journalSubcommands = []cmd{
	{name: "complete", run: cmdAutocomplete},
}

// printJournalUsage is the group's help: what the group is for and its
// subcommands, like every other group page. Each subcommand's page has its
// description and flags.
func printJournalUsage(w io.Writer) {
	fmt.Fprintln(w, "iris journal — work on one journal file")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Journals are files you or your AI write in journals/YYYY-MM/; edit them")
	fmt.Fprintln(w, "directly. This group holds the calculations iris does for one of them.")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Usage: iris journal <subcommand> [flags] <journal>")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Subcommands:")
	fmt.Fprintln(w, "  complete  Fill the amounts a journal leaves as null; writes only with --apply")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Run 'iris journal complete -h' for its description and flags.")
}
