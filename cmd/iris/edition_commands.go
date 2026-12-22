//go:build !js

package main

import "strings"

// The js build (the demo's engine) has no command table, so these live
// beside it rather than in edition.go.

// registerOnline gives the command at path ("sync", "price sync") its
// implementation, and its subcommands when it routes. Online files call it
// from init. A command whose run is still nil exists only in the online
// edition: help leaves it out and running it prints onlineOnly's line.
func registerOnline(path string, run func(*env, []string) int, subs []cmd) {
	node := findCommand(path)
	node.run = run
	if subs != nil {
		node.subcommands = subs
	}
}

// findCommand is the command table's entry at path, whether or not this
// edition has it. Online files use it to set what the online edition adds.
func findCommand(path string) *cmd {
	level := commands
	var node *cmd
	for _, name := range strings.Fields(path) {
		node = nil
		for i := range level {
			if level[i].name == name {
				node = &level[i]
				break
			}
		}
		if node == nil {
			panic("no command " + path)
		}
		level = node.subcommands
	}
	return node
}
