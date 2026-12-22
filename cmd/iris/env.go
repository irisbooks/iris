package main

import (
	"io"
	"os"
	"strings"
)

// env is where a command reads its input and writes: its result to Out,
// notes and errors to Err. main gives each command the process's stdin,
// stdout and stderr; `iris --help --full` and the tests give buffers, and so
// can a caller that runs commands side by side. A command reads and writes
// nothing else: never os.Stdin, os.Stdout or os.Stderr itself
// (TestCommandsUseOnlyTheirEnv).
type env struct {
	In  io.Reader
	Out io.Writer
	Err io.Writer
}

// stdio is the process's own stdin, stdout and stderr.
func stdio() *env { return &env{In: os.Stdin, Out: os.Stdout, Err: os.Stderr} }

// captured is an env that reads nothing and keeps what is written in out
// and errOut.
func captured(out, errOut io.Writer) *env {
	return &env{In: strings.NewReader(""), Out: out, Err: errOut}
}

// interactive reports whether the command's input is a terminal a person is
// typing at, so it may ask questions. init uses it to choose between the
// guided wizard and the one-shot path: a pipe, a file, a CI runner and input
// that isn't the process's own all read as not interactive and stay
// scriptable. /dev/null is a character device too, but an agent or test
// harness that feeds it can't answer a prompt, so it isn't interactive.
func (e *env) interactive() bool {
	f, ok := e.In.(*os.File)
	if !ok {
		return false
	}
	fi, err := f.Stat()
	if err != nil {
		return false
	}
	if devNull, err := os.Stat(os.DevNull); err == nil && os.SameFile(fi, devNull) {
		return false
	}
	return fi.Mode()&os.ModeCharDevice != 0
}

// asking is e when the command may ask its user a question (may: not --json,
// say) and someone is there to answer: its input is a terminal. Otherwise
// nil, for helpers that ask only when given someone to ask.
func (e *env) asking(may bool) *env {
	if may && e.interactive() {
		return e
	}
	return nil
}
