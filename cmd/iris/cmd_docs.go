package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/irisbooks/iris/bundleddocs"
)

type docsResponse struct {
	Version string `json:"version"`
	Source  string `json:"source"`
	bundleddocs.Result
}

func readDocs(query bundleddocs.Query) (docsResponse, error) {
	result, err := bundleddocs.Read(query)
	return docsResponse{Version: version, Source: "bundled", Result: result}, err
}

func cmdDocs(args []string) int { return runDocs(args, os.Stdout, os.Stderr) }

func runDocs(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("iris docs", flag.ContinueOnError)
	fs.SetOutput(stderr)
	section := fs.String("section", "", "Read one section ID from --list, including its subsections")
	outline := fs.Bool("list", false, "List a topic's section IDs instead of its text")
	full := fs.Bool("full", false, "Read the complete selected chapter instead of its outline")
	asJSON := addJSONFlag(fs)
	fs.Usage = func() {
		fmt.Fprintln(fs.Output(), "Usage: iris docs [--json] [topic] [--list | --section ID | --full]")
		fmt.Fprintln(fs.Output(), "Read the English LLM reference bundled with this executable, offline and without a book or login.")
		fmt.Fprintln(fs.Output(), "Region rules are not in the manual. The package-list topic lists the packages in this executable's package index; each documents itself at https://github.com/irisbooks/overlays.")
		fmt.Fprintln(fs.Output(), "No topic lists chapters; a topic lists sections and reading sizes. Select --section to read; --full explicitly reads the chapter.")
		fmt.Fprintln(fs.Output(), "Examples: iris docs; iris docs cli-reference --section iris-sync; iris docs concepts --json")
		fs.PrintDefaults()
	}
	if err := parseFlagsTo(fs, args, stdout); err != nil {
		return flagExitCode(err)
	}
	positional := fs.Args()
	if len(positional) > 1 {
		fs.Usage()
		return 2
	}
	topic := ""
	if len(positional) == 1 {
		topic = positional[0]
	}
	result, err := readDocs(bundleddocs.Query{Topic: topic, Section: *section, Outline: *outline, Full: *full})
	if err != nil {
		fmt.Fprintln(stderr, "iris docs:", err)
		return 2
	}
	if *asJSON {
		if err := writeOutputJSON(stdout, result); err != nil {
			fmt.Fprintln(stderr, "iris docs:", err)
			return 1
		}
		return 0
	}
	fmt.Fprintf(stdout, "IrisBooks docs · iris %s · %s · bundled/offline\n\n", result.Version, result.Language)
	if result.Topic == "" {
		overlayHeader := false
		for _, topic := range result.Topics {
			if topic.Kind == bundleddocs.KindOverlay && !overlayHeader {
				fmt.Fprintln(stdout, "\nPackages — not the manual; versioned separately, and a book runs the versions it pins:")
				overlayHeader = true
			}
			fmt.Fprintf(stdout, "  %s%s (%d words)\n", idColumn(topic.ID, 34), topic.Title, topic.Words)
		}
		fmt.Fprintln(stdout, "\nSections: iris docs <topic>\nRead: iris docs <topic> --section <id>\nFull chapter: iris docs <topic> --full\nCommand flags and arguments: iris <command> --help (every command: iris --help --full)\nCurrent cloud setup: https://irisbooks.io/start/cloud/")
	} else if result.Markdown == "" {
		if result.Kind == bundleddocs.KindOverlay {
			fmt.Fprintf(stdout, "%s · package index · full topic: %d words\n\n", result.Title, result.Words)
		} else {
			fmt.Fprintf(stdout, "%s · full chapter: %d words\n\n", result.Title, result.Words)
		}
		for _, section := range result.Sections {
			id := strings.Repeat("  ", max(section.Level-2, 0)) + section.ID
			fmt.Fprintf(stdout, "  %s%s (%d words)\n", idColumn(id, 38), section.Title, section.Words)
		}
		fmt.Fprintf(stdout, "\nRead: iris docs %s --section <id>\nFull chapter: iris docs %s --full\n", result.Topic, result.Topic)
	} else {
		fmt.Fprint(stdout, result.Markdown)
	}
	return 0
}

// idColumn pads an ID to its column. An ID as long as the column still gets
// two spaces, so it never reads as the start of its title (section titles
// such as "3. Link …" begin with a number too).
func idColumn(id string, width int) string {
	if len(id) >= width {
		return id + "  "
	}
	return fmt.Sprintf("%-*s ", width, id)
}
