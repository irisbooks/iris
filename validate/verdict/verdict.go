// Package verdict holds the pure, offline half of write-path validation
// (architecture/2026-05-01-server-validation-hardening.md): the decision
// functions that compute a pass/fail from a parsed payload alone, plus the
// Violation type they produce and the offline driver `iris validate` runs.
//
// It has NO dependency on DSQL — that is the whole point. The stateful,
// DB-backed half (the Check registry and the queries that read prior server
// state) lives in internal/validate/invariants, which imports THIS package
// for Violation + the shared verdict helpers. Keeping the pure decisions here
// lets the offline CLI surface (`iris validate`) reuse the exact server-side
// reject logic without linking the generated sqlc/DSQL code — which is also
// what keeps the open-source CLI's dependency closure free of server schema.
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
