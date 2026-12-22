// Package netpolicy keeps iris working fully offline.
//
// Every command works on a book folder with no network. Only features whose
// purpose is the network (sync, the cloud API, sign-in, iris update,
// fetching an overlay) may reach it, and each function that does is declared
// with the reason: in declared.txt for the oss edition, which never contacts
// IrisBooks, and in declared_online.txt for what the online edition adds.
// Each command that can get to one is listed too, in commands.txt and
// commands_online.txt. The test in this package finds every function in the
// module that uses the network directly, and every command whose calls lead
// to one, and fails on one that isn't listed, so a feature can't come to
// depend on the internet by accident; it also fails on a line nothing needs
// any more.
package netpolicy
