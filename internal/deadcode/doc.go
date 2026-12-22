// Package deadcode holds the module to one rule: every function is called by
// a command or a test of the oss edition, or is listed in unused.txt with
// what outside this source calls it: the online edition, or the server.
//
// So a function nothing needs any more is found when its last caller goes,
// and an exported function with no caller here says why it is kept. Package
// deadcode's test needs no network and runs with go test ./...
package deadcode
