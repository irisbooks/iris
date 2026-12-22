package main

import (
	"errors"
	"flag"
	"fmt"

	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/internal/nextbook"
)

// usageError is a mistake in how a command was called: a bad argument, or a
// flag it needs and didn't get. Nothing in the book is wrong.
type usageError struct{ err error }

func (u usageError) Error() string { return u.err.Error() }
func (u usageError) Unwrap() error { return u.err }

// usagef is fmt.Errorf for a usageError.
func usagef(format string, args ...any) error {
	return usageError{fmt.Errorf(format, args...)}
}

// exitCode is the one place an error becomes a process exit code: 2 for a
// mistake in the call or no book where one was named or expected, 1 for
// everything else (a refusal, findings, reading or writing). The manual's
// "Common exit codes" says the same. Sync's 3 is its own.
func exitCode(err error) int {
	var usage usageError
	var notInBook *book.NotInBookError
	var notBook *book.NotBookError
	var refusal *nextbook.Refusal
	switch {
	case err == nil, errors.Is(err, flag.ErrHelp):
		return 0
	case errors.As(err, &usage), errors.As(err, &notInBook), errors.As(err, &notBook):
		return 2
	case errors.As(err, &refusal) && refusal.Usage:
		return 2
	}
	return 1
}

// failed prints why cmd stopped and returns its exit code.
func failed(e *env, cmd string, err error) int {
	fmt.Fprintf(e.Err, "%s: %v\n", cmd, err)
	return exitCode(err)
}

// flagExitCode is the exit code for what parsing the flags returned, which
// has already printed its message.
func flagExitCode(err error) int {
	if err == nil || errors.Is(err, flag.ErrHelp) {
		return 0
	}
	return 2
}
