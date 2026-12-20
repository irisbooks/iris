// Package notices holds the licence texts every iris binary carries, which
// `iris --version --licenses` prints: iris's LICENSE and NOTICE, Go's
// licence, and the licence files of the modules the oss edition links.
// notices.txt is generated: after changing go.mod, LICENSE or NOTICE, run
// `go run generate.go` here; TestNoticesAreCurrent fails until then.
package notices

import _ "embed"

//go:embed notices.txt
var text string

// Rule separates the sections of every notices text (generate.go writes the
// same line).
const Rule = "\n\n------------------------------------------------------------------------------\n\n"

// Text is the notices of the oss edition, which the online edition carries
// too: it links every module the oss edition does.
func Text() string { return text }
