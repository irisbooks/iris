package main

import (
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/overlay"
)

// A short entry point into the same context `iris status` reads. It is not a
// validation result or a second source of task metadata. Archived status skips
// this lookup; failures never hide the Book's basic identity or draft count.
type setupHints struct {
	Selected        []string                 `json:"selected"`
	Resolved        []string                 `json:"resolved"`
	LocalLayer      string                   `json:"localLayer,omitempty"`
	Tasks           []overlay.TaskIndexEntry `json:"tasks"`
	OmittedTasks    int                      `json:"omittedTasks,omitzero"`
	DiagnosticCount int                      `json:"diagnosticCount"`
	Unavailable     bool                     `json:"unavailable,omitzero"`
	Command         string                   `json:"command"`
}

func loadSetupHints(root string, cfg book.Config) setupHints {
	context, err := loadBookContext(root, "", "", nil)
	return setupHintsFrom(cfg, context, err)
}

// setupHintsFrom builds the hints from a context already read, so `iris
// status` reads the book's packages once.
func setupHintsFrom(cfg book.Config, context overlay.Context, err error) setupHints {
	hints := setupHints{Selected: append([]string{}, cfg.Overlays...), Resolved: []string{}, Tasks: []overlay.TaskIndexEntry{}, Command: "iris status"}
	if cfg.Overlays == nil && cfg.Overlay != "" {
		hints.Selected = []string{cfg.Overlay}
	}
	if err != nil {
		hints.Unavailable = true
		return hints
	}
	hints.Selected, hints.LocalLayer, hints.DiagnosticCount = context.Requested, context.LocalLayer, len(context.Diagnostics)
	for _, source := range context.Enabled {
		hints.Resolved = append(hints.Resolved, source.Pin)
	}
	for _, task := range context.Tasks {
		if len(hints.Tasks) < 3 {
			hints.Tasks = append(hints.Tasks, task)
		} else {
			hints.OmittedTasks++
		}
	}
	hints.OmittedTasks += context.OmittedTasks
	return hints
}

func printSetupHints(out io.Writer, hints setupHints) {
	switch {
	case len(hints.Selected) == 0:
		fmt.Fprintln(out, "  Packages:     no optional package pins selected")
	case slices.Equal(hints.Selected, hints.Resolved):
		fmt.Fprintf(out, "  Packages:     %s\n", strings.Join(hints.Selected, ", "))
	default:
		fmt.Fprintf(out, "  Selected:     %s\n", strings.Join(hints.Selected, ", "))
	}
	if len(hints.Resolved) > 0 && !slices.Equal(hints.Selected, hints.Resolved) {
		fmt.Fprintf(out, "  Resolved:     %s\n", strings.Join(hints.Resolved, ", "))
	}
	if hints.LocalLayer != "" {
		fmt.Fprintf(out, "  Local layer:  book:%s\n", hints.LocalLayer)
	}
	if hints.Unavailable {
		fmt.Fprintln(out, "  Task help:    unavailable; `iris status` shows the error")
	} else if hints.DiagnosticCount > 0 {
		fmt.Fprintf(out, "  Task help:    %d package diagnostic(s); `iris status` shows them\n", hints.DiagnosticCount)
	} else if len(hints.Tasks) == 0 {
		fmt.Fprintln(out, "  Task help:    selected sources declare no tasks; `iris status --packages` shows what they define")
	}
	for _, task := range hints.Tasks {
		fmt.Fprintf(out, "  Task:         %s — iris status --task %s\n", task.Title, task.ID)
	}
	if hints.OmittedTasks > 0 {
		fmt.Fprintf(out, "  More tasks:   %d; `iris status` lists them all\n", hints.OmittedTasks)
	}
	if len(hints.Tasks) > 0 {
		fmt.Fprintln(out, "  Task metadata guides work; it does not establish eligibility or posting authority.")
	}
}
