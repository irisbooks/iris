// Package netpolicy keeps iris working fully offline.
//
// Every command works on a book folder with no network. Only features whose
// purpose is the network (sync, the cloud API, sign-in, iris update,
// fetching an overlay) may reach it, and each function that does is declared
// with the reason: in declared.txt for the oss edition, which never contacts
// IrisBooks, and in declared_online.txt for what the online edition adds. The test in this package finds every
// function in the module that uses the network directly and fails on one
// that isn't declared, so a feature can't come to depend on the internet by
// accident; it also fails on a declaration nothing needs any more.
package netpolicy
