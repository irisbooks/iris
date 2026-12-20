package main

import (
	"errors"
	"fmt"
	"os"

	"github.com/irisbooks/iris/book"
)

// refuseIfArchiveCWD checks the current working directory for an
// archive-marked config/book.yaml. When found, it returns an error
// formatted with the calling command's name so the user knows which
// CLI invocation got blocked.
//
// Used by every server-bound subcommand (iris seal, iris archive
// download, eventually iris pull/push/sync) so that running them from
// inside a downloaded archive folder never reaches out to the API.
//
// Returns nil for live books AND for non-book directories — the user
// might be running these commands from anywhere on disk; only an
// active archive marker should block.
func refuseIfArchiveCWD(cmdName string) error {
	cwd, err := os.Getwd()
	if err != nil {
		// Refusing to call the server when we can't even read CWD is
		// safer than guessing.
		return fmt.Errorf("%s: getwd: %w", cmdName, err)
	}
	if err := book.EnsureWritable(cwd); err != nil {
		if errors.Is(err, book.ErrArchiveReadOnly) {
			return fmt.Errorf("%s: %w", cmdName, err)
		}
		return fmt.Errorf("%s: %w", cmdName, err)
	}
	return nil
}
