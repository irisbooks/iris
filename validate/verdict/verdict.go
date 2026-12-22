// Package verdict holds the pure, offline half of write-path validation: the decision
// functions that compute a pass/fail from a parsed payload alone, plus the
// Violation type they produce and the offline driver `iris validate` runs.
//
// It must not depend on a database. The server's checks that read earlier
// state are built on this package's Violation and verdicts, so `iris
// validate` refuses offline exactly what the server would refuse from the
// payload alone.
package verdict

import (
	"errors"
	"fmt"

	"github.com/irisbooks/iris/validate"
)

// Violation is the concrete failure shape behind the `error` returned by a
// failing verdict helper (or a DB-backed Check in the invariants package).
// Code feeds the HTTP `code` field — IMMUTABLE, MISSING_REF, UNKNOWN_ACCOUNT,
// etc. Issues carry per-field detail in the existing PARSE_ERROR shape so the
// CLI rejections and the "needs attention" surface render identically to other
// write-time rejections.
//
// Named "Violation" rather than "Error" so functions can return `error`
// without dragging in the typed-nil-through-interface footgun. Callers reach
// this type via errors.As at the consumption boundary (handler layer, tests).
type Violation struct {
	Code   string
	Path   string
	Issues []validate.Issue
}

func (e *Violation) Error() string {
	if len(e.Issues) == 0 {
		return fmt.Sprintf("%s: %s (no detail)", e.Path, e.Code)
	}
	return fmt.Sprintf("%s: %s: %s (%d issue(s))",
		e.Path, e.Code, e.Issues[0].Message, len(e.Issues))
}

// collectViolationIssues appends a Violation's issues to out. No-op when err
// is nil or not a *Violation — keeps caller sites tight.
func collectViolationIssues(out *[]validate.Issue, err error) {
	if err == nil {
		return
	}
	var v *Violation
	if errors.As(err, &v) {
		*out = append(*out, v.Issues...)
	}
}
