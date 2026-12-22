package main

import (
	"flag"
	"fmt"

	"github.com/irisbooks/iris/internal/notices"
)

// version is the iris binary version.
// In release builds this is overridden via -ldflags "-X main.version=..."
var version = "0.1.0-dev"

// runVersion is `iris --version [--json | --licenses]`; args are the flags
// besides --version. The text names the edition: "iris 1.2.0 (oss)".
// withEdition is false for the bare `iris version`, which prints
// "iris 1.2.0" alone: every installed `iris update` checks a download by
// comparing that line.
func runVersion(e *env, args []string, withEdition bool) int {
	fs := flag.NewFlagSet("iris --version", flag.ContinueOnError)
	asJSON := fs.Bool("json", false, "Print the result as JSON instead of text: {\"version\": …, \"edition\": …}")
	licences := fs.Bool("licenses", false, "Print the licences of iris and of the software built into it")
	fs.Usage = func() {
		fmt.Fprintln(fs.Output(), "Usage: iris --version [--json | --licenses]")
		fmt.Fprintln(fs.Output(), "Prints the running iris version and its edition: oss, or online.")
		fmt.Fprintln(fs.Output(), "--licenses prints instead the licence of each piece of software in this binary.")
	}
	if err := parseFlags(e, fs, args); err != nil {
		return flagExitCode(err)
	}
	if fs.NArg() > 0 {
		fs.Usage()
		return 2
	}
	if *licences {
		if *asJSON {
			fmt.Fprintln(e.Err, "iris: --licenses prints text; leave out --json")
			return 2
		}
		fmt.Fprint(e.Out, licenceText())
		return 0
	}
	if *asJSON {
		return emitJSON(e, struct {
			Version string `json:"version"`
			Edition string `json:"edition"`
		}{version, edition.name})
	}
	if !withEdition {
		fmt.Fprintf(e.Out, "iris %s\n", version)
		return 0
	}
	fmt.Fprintf(e.Out, "iris %s (%s)\n", version, edition.name)
	return 0
}

// licenceText is what `iris --version --licenses` prints: iris's licence
// first, then each piece of software built into this binary.
func licenceText() string {
	text := fmt.Sprintf("iris %s (%s) includes the software below, each under the licence shown.%s%s",
		version, edition.name, notices.Rule, notices.Text())
	if more := edition.notices(); more != "" {
		text += notices.Rule[2:] + more
	}
	return text
}
