package main

import (
	"flag"
	"fmt"
	"os"

	"github.com/irisbooks/iris/book"
)

func cmdHash(args []string) int {
	fs := flag.NewFlagSet("iris hash", flag.ContinueOnError)
	raw := fs.Bool("raw", false, "Hash raw bytes (no canonicalization) — for binary files")
	fs.Usage = func() {
		fmt.Fprintln(fs.Output(), "Usage: iris hash [--raw] <file>")
	}
	if err := parseFlags(fs, args); err != nil {
		return flagExitCode(err)
	}
	if fs.NArg() != 1 {
		fs.Usage()
		return 2
	}
	path := fs.Arg(0)

	var h string
	var err error
	if *raw {
		h, err = book.HashRawFile(path)
	} else {
		h, err = book.HashFile(path)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "iris hash: %v\n", err)
		return 1
	}
	fmt.Println(h)
	return 0
}
